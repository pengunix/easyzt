package com.easyzt.android.vpn

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.VpnService
import android.os.Build
import android.os.ParcelFileDescriptor
import android.service.quicksettings.TileService
import android.content.ComponentName
import androidx.core.app.NotificationCompat
import com.easytier.jni.EasyTierJNI
import com.easyzt.android.R
import com.easyzt.android.core.ControllerApiClient
import com.easyzt.android.core.EasyTierRuntimeParser
import com.easyzt.android.core.JoinedNetworkEntry
import com.easyzt.android.core.NodeIdentityStore
import com.easyzt.android.ui.MainActivity
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

class EasyZtVpnService : VpnService() {
    private val serviceScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private lateinit var store: NodeIdentityStore
    private val api = ControllerApiClient()

    private var vpnInterface: ParcelFileDescriptor? = null
    private var syncJob: Job? = null
    private var activeTunnelSignature: String = ""
    private val appliedRevisions = mutableMapOf<String, Long>()

    override fun onCreate() {
        super.onCreate()
        store = NodeIdentityStore(this)
        ensureNotificationChannel()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                stopVpnAndSelf()
                return START_NOT_STICKY
            }
            ACTION_SYNC_NOW -> {
                serviceScope.launch { syncOnce() }
                return START_STICKY
            }
            else -> {
                startForegroundCompat("正在连接自托管控制器...")
                VpnStateRepository.setVpnRunning(true)
                requestTileUpdate()
                if (syncJob == null || syncJob?.isActive != true) {
                    syncJob = serviceScope.launch {
                        while (isActive) {
                            syncOnce()
                            delay(10_000)
                        }
                    }
                }
                return START_STICKY
            }
        }
    }

    override fun onRevoke() {
        stopVpnAndSelf()
        super.onRevoke()
    }

    override fun onDestroy() {
        teardownEasyTier()
        VpnStateRepository.setVpnRunning(false)
        requestTileUpdate()
        serviceScope.cancel()
        super.onDestroy()
    }

    private fun stopVpnAndSelf() {
        teardownEasyTier()
        VpnStateRepository.setVpnRunning(false)
        requestTileUpdate()
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    private fun syncOnce() {
        val identity = store.loadOrCreateIdentity()
        val localNetworks = store.loadNetworks().toMutableList()
        val controllerUrl = store.controllerUrl
        try {
            val resp = api.sync(
                baseUrl = controllerUrl,
                identity = identity,
                desired = localNetworks,
                vpnRunning = VpnStateRepository.state.value.vpnRunning
            )
            if (resp.controllerId.isNotBlank()) {
                store.controllerId = resp.controllerId
            }

            val authorized = mutableListOf<JoinedNetworkEntry>()
            val merged = localNetworks.map { local ->
                val remote = resp.networks.find { it.networkId == local.networkId }
                if (remote == null) {
                    local
                } else {
                    val updated = local.copy(
                        name = remote.name,
                        status = remote.status,
                        revision = remote.revision,
                        cidr = remote.cidr,
                        assignedIp = remote.assignedIp,
                        routes = remote.routes,
                        relays = remote.relays,
                        message = remote.message,
                        easyTierToml = remote.easyTierToml
                    )
                    if (updated.enabled && updated.status == "authorized" && updated.easyTierToml.isNotBlank()) {
                        authorized.add(updated)
                    }
                    updated
                }
            }
            store.saveNetworks(merged)
            VpnStateRepository.updateSyncSuccess(resp.controllerId, merged)

            reconcileTunnelAndCore(authorized)
            pollPeers()
        } catch (e: Exception) {
            val msg = e.message ?: "sync failed"
            VpnStateRepository.updateSyncError(msg)
            VpnStateRepository.appendLog("同步失败: $msg")
        }
    }

    private fun reconcileTunnelAndCore(authorized: List<JoinedNetworkEntry>) {
        if (!EasyTierJNI.isNativeLoaded()) {
            VpnStateRepository.appendLog("原生库未加载 (libeasytier_android_jni.so)，仅保持控制面同步")
            return
        }

        // Remove instances that are no longer authorized or enabled.
        val desiredNames = authorized.map { "ezt-${it.networkId}" }.toSet()
        val stale = appliedRevisions.keys.filter { it !in desiredNames }
        for (instName in stale) {
            try {
                EasyTierJNI.deleteNetworkInstance(instName)
                VpnStateRepository.appendLog("已停止并清理实例 $instName")
            } catch (e: Exception) {
                VpnStateRepository.appendLog("停止 $instName 失败: ${e.message}")
            }
            appliedRevisions.remove(instName)
        }

        if (authorized.isEmpty()) {
            vpnInterface?.close()
            vpnInterface = null
            activeTunnelSignature = ""
            startForegroundCompat("等待网络授权或加入网络...")
            return
        }

        val signature = authorized.joinToString("|") {
            "${it.networkId}:${it.assignedIp}:${it.cidr}:${it.routes.joinToString(",") { r -> r.target }}"
        }
        val tunRebuilt = signature != activeTunnelSignature || vpnInterface == null
        if (tunRebuilt) {
            vpnInterface?.close()
            vpnInterface = establishTun(authorized)
            activeTunnelSignature = signature
            VpnStateRepository.appendLog("VPN TUN 已建立 (fd=${vpnInterface?.fd})")
        }

        val fd = vpnInterface?.fd ?: return
        for (net in authorized) {
            val instName = "ezt-${net.networkId}"
            val revChanged = appliedRevisions[instName] != net.revision
            if (revChanged || tunRebuilt) {
                try {
                    EasyTierJNI.deleteNetworkInstance(instName)
                    val parseRc = EasyTierJNI.parseConfig(net.easyTierToml)
                    if (parseRc != 0) {
                        throw IllegalStateException(EasyTierJNI.getLastError() ?: "parseConfig failed")
                    }
                    val runRc = EasyTierJNI.runNetworkInstance(net.easyTierToml)
                    if (runRc != 0) {
                        throw IllegalStateException(EasyTierJNI.getLastError() ?: "runNetworkInstance failed")
                    }
                    val tunRc = EasyTierJNI.setTunFd(instName, fd)
                    if (tunRc != 0) {
                        throw IllegalStateException(EasyTierJNI.getLastError() ?: "setTunFd failed")
                    }
                    appliedRevisions[instName] = net.revision
                    VpnStateRepository.appendLog("已启动 $instName (${net.assignedIp}, rev ${net.revision})")
                } catch (e: Exception) {
                    VpnStateRepository.appendLog("启动 $instName 失败: ${e.message}")
                }
            }
        }

        val summary = authorized.joinToString(", ") { "${it.name.ifBlank { it.networkId }}: ${it.assignedIp}" }
        startForegroundCompat(summary)
    }

    private fun establishTun(authorized: List<JoinedNetworkEntry>): ParcelFileDescriptor? {
        val builder = Builder()
            .setSession("EasyZT")
            .setBlocking(false)
            .setMtu(1380)
            .addDisallowedApplication(packageName)
        builder.allowFamily(android.system.OsConstants.AF_INET6)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            builder.setMetered(false)
        }

        for (net in authorized) {
            val ip = net.assignedIp.trim()
            if (ip.isEmpty()) continue
            val prefix = net.cidr.substringAfter('/', "24").toIntOrNull() ?: 24
            builder.addAddress(ip, prefix)
            val netAddr = net.cidr.substringBefore('/')
            if (netAddr.isNotBlank()) {
                builder.addRoute(netAddr, prefix)
            }
            for (r in net.routes) {
                val rIp = r.target.substringBefore('/')
                val rPrefix = r.target.substringAfter('/', "24").toIntOrNull() ?: 24
                if (rIp.isNotBlank()) {
                    builder.addRoute(rIp, rPrefix)
                }
            }
        }
        return builder.establish()
    }

    private fun pollPeers() {
        if (!EasyTierJNI.isNativeLoaded()) return
        try {
            val raw = EasyTierJNI.collectNetworkInfos(16)
            val peers = EasyTierRuntimeParser.parsePeers(raw)
            VpnStateRepository.updatePeers(peers)
        } catch (_: Exception) {
        }
    }

    private fun teardownEasyTier() {
        if (EasyTierJNI.isNativeLoaded()) {
            for (instName in appliedRevisions.keys.toList()) {
                try {
                    EasyTierJNI.deleteNetworkInstance(instName)
                } catch (_: Exception) {
                }
            }
        }
        appliedRevisions.clear()
        vpnInterface?.close()
        vpnInterface = null
        activeTunnelSignature = ""
    }

    private fun ensureNotificationChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val mgr = getSystemService(NotificationManager::class.java)
            val channel = NotificationChannel(
                CHANNEL_ID,
                getString(R.string.vpn_channel_name),
                NotificationManager.IMPORTANCE_LOW
            )
            mgr.createNotificationChannel(channel)
        }
    }

    private fun startForegroundCompat(contentText: String) {
        val notification = buildNotification(contentText)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(NOTIFICATION_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(NOTIFICATION_ID, notification)
        }
    }

    private fun buildNotification(contentText: String): Notification {
        val openIntent = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        val stopIntent = PendingIntent.getService(
            this,
            1,
            Intent(this, EasyZtVpnService::class.java).setAction(ACTION_STOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_vpn_tile)
            .setContentTitle(getString(R.string.vpn_notification_title))
            .setContentText(contentText)
            .setContentIntent(openIntent)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .addAction(0, "断开", stopIntent)
            .build()
    }

    private fun requestTileUpdate() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
            TileService.requestListeningState(this, ComponentName(this, EasyZtTileService::class.java))
        }
    }

    companion object {
        const val ACTION_START = "com.easyzt.android.vpn.START"
        const val ACTION_STOP = "com.easyzt.android.vpn.STOP"
        const val ACTION_SYNC_NOW = "com.easyzt.android.vpn.SYNC_NOW"
        private const val CHANNEL_ID = "easyzt_vpn_channel"
        private const val NOTIFICATION_ID = 2026
    }
}
