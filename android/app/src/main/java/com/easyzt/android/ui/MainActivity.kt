package com.easyzt.android.ui

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Devices
import androidx.compose.material.icons.filled.Hub
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.core.content.ContextCompat
import androidx.lifecycle.lifecycleScope
import com.easyzt.android.core.ControllerApiClient
import com.easyzt.android.core.JoinedNetworkEntry
import com.easyzt.android.core.NodeIdentityStore
import com.easyzt.android.ui.screens.NetworksScreen
import com.easyzt.android.ui.screens.PeersScreen
import com.easyzt.android.ui.screens.SettingsScreen
import com.easyzt.android.ui.theme.EasyZtTheme
import com.easyzt.android.vpn.EasyZtVpnService
import com.easyzt.android.vpn.VpnStateRepository
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

class MainActivity : ComponentActivity() {
    private lateinit var store: NodeIdentityStore
    private val api = ControllerApiClient()

    private val vpnPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult()
    ) { result ->
        if (result.resultCode == Activity.RESULT_OK) {
            startVpnService()
        } else {
            toast("需要授予 VPN 权限才能启动组网")
        }
    }

    private val notificationPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.RequestPermission()
    ) { }

    private val profilePickerLauncher = registerForActivityResult(
        ActivityResultContracts.OpenDocument()
    ) { uri ->
        if (uri == null) return@registerForActivityResult
        try {
            val content = contentResolver.openInputStream(uri)?.bufferedReader()?.use { it.readText() } ?: return@registerForActivityResult
            val profile = store.importProfileJson(content)
            syncLocalToRepo()
            toast("已导入控制器: ${profile.name}")
            triggerSync()
        } catch (e: Exception) {
            toast("导入失败: ${e.message}")
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        store = NodeIdentityStore(this)
        syncLocalToRepo()
        requestNotificationPermissionIfNeeded()

        setContent {
            EasyZtTheme {
                val snapshot by VpnStateRepository.state.collectAsState()
                var currentTab by remember { mutableIntStateOf(0) }

                Scaffold(
                    bottomBar = {
                        NavigationBar {
                            NavigationBarItem(
                                selected = currentTab == 0,
                                onClick = { currentTab = 0 },
                                icon = { Icon(Icons.Default.Hub, contentDescription = null) },
                                label = { Text("网络") }
                            )
                            NavigationBarItem(
                                selected = currentTab == 1,
                                onClick = { currentTab = 1 },
                                icon = { Icon(Icons.Default.Devices, contentDescription = null) },
                                label = { Text("节点") }
                            )
                            NavigationBarItem(
                                selected = currentTab == 2,
                                onClick = { currentTab = 2 },
                                icon = { Icon(Icons.Default.Settings, contentDescription = null) },
                                label = { Text("控制器") }
                            )
                        }
                    }
                ) { padding ->
                    Box(modifier = Modifier.padding(padding)) {
                        when (currentTab) {
                            0 -> NetworksScreen(
                                snapshot = snapshot,
                                onToggleVpn = { enable ->
                                    if (enable) prepareAndStartVpn() else stopVpnService()
                                },
                                onJoinNetwork = { id -> joinNetwork(id) },
                                onToggleNetwork = { id, en -> toggleNetwork(id, en) },
                                onLeaveNetwork = { id -> leaveNetwork(id) },
                                onSyncNow = { triggerSync() }
                            )
                            1 -> PeersScreen(snapshot)
                            else -> SettingsScreen(
                                snapshot = snapshot,
                                onSaveControllerUrl = { url ->
                                    store.controllerUrl = url
                                    syncLocalToRepo()
                                    toast("控制器地址已保存")
                                    triggerSync()
                                },
                                onTestConnection = { url -> testConnection(url) },
                                onImportProfileUrl = { url -> importProfileFromUrl(url) },
                                onPickProfileFile = {
                                    profilePickerLauncher.launch(arrayOf("application/json", "*/*"))
                                }
                            )
                        }
                    }
                }
            }
        }
    }

    private fun syncLocalToRepo() {
        val id = store.loadOrCreateIdentity()
        VpnStateRepository.updateIdentity(
            nodeId = id.nodeId,
            hostname = id.hostname,
            controllerUrl = store.controllerUrl,
            controllerId = store.controllerId,
            controllerName = store.controllerName
        )
        VpnStateRepository.updateNetworks(store.loadNetworks())
    }

    private fun joinNetwork(networkId: String) {
        val current = store.loadNetworks().toMutableList()
        if (current.none { it.networkId == networkId }) {
            current.add(JoinedNetworkEntry(networkId = networkId, enabled = true))
        }
        store.saveNetworks(current)
        VpnStateRepository.updateNetworks(current)
        VpnStateRepository.appendLog("已添加网络 $networkId，等待同步与授权")
        triggerSync()
    }

    private fun toggleNetwork(networkId: String, enabled: Boolean) {
        val updated = store.loadNetworks().map {
            if (it.networkId == networkId) it.copy(enabled = enabled) else it
        }
        store.saveNetworks(updated)
        VpnStateRepository.updateNetworks(updated)
        triggerSync()
    }

    private fun leaveNetwork(networkId: String) {
        val id = store.loadOrCreateIdentity()
        val url = store.controllerUrl
        val remaining = store.loadNetworks().filter { it.networkId != networkId }
        store.saveNetworks(remaining)
        VpnStateRepository.updateNetworks(remaining)
        lifecycleScope.launch(Dispatchers.IO) {
            try {
                api.leave(url, id, networkId)
            } catch (_: Exception) {
            }
            if (VpnStateRepository.state.value.vpnRunning) {
                triggerSync()
            }
        }
    }

    private fun triggerSync() {
        if (VpnStateRepository.state.value.vpnRunning) {
            startService(Intent(this, EasyZtVpnService::class.java).setAction(EasyZtVpnService.ACTION_SYNC_NOW))
            return
        }
        lifecycleScope.launch(Dispatchers.IO) {
            try {
                val id = store.loadOrCreateIdentity()
                val nets = store.loadNetworks()
                val resp = api.sync(store.controllerUrl, id, nets, vpnRunning = false)
                val merged = nets.map { local ->
                    val r = resp.networks.find { it.networkId == local.networkId } ?: return@map local
                    local.copy(
                        name = r.name,
                        status = r.status,
                        revision = r.revision,
                        cidr = r.cidr,
                        assignedIp = r.assignedIp,
                        routes = r.routes,
                        relays = r.relays,
                        message = r.message,
                        easyTierToml = r.easyTierToml
                    )
                }
                store.saveNetworks(merged)
                VpnStateRepository.updateSyncSuccess(resp.controllerId, merged)
            } catch (e: Exception) {
                VpnStateRepository.updateSyncError(e.message ?: "sync failed")
            }
        }
    }

    private fun testConnection(url: String) {
        lifecycleScope.launch(Dispatchers.IO) {
            val msg = try {
                val info = api.getControllerInfo(url)
                "连接成功: ${info.name} (ID=${info.controllerId})"
            } catch (e: Exception) {
                "连接失败: ${e.message}"
            }
            withContext(Dispatchers.Main) { toast(msg) }
        }
    }

    private fun importProfileFromUrl(url: String) {
        lifecycleScope.launch(Dispatchers.IO) {
            val msg = try {
                val json = api.fetchProfileJson(url)
                val profile = store.importProfileJson(json)
                syncLocalToRepo()
                triggerSync()
                "已导入控制器: ${profile.name}"
            } catch (e: Exception) {
                "导入失败: ${e.message}"
            }
            withContext(Dispatchers.Main) { toast(msg) }
        }
    }

    private fun prepareAndStartVpn() {
        val intent = VpnService.prepare(this)
        if (intent != null) {
            vpnPermissionLauncher.launch(intent)
        } else {
            startVpnService()
        }
    }

    private fun startVpnService() {
        val intent = Intent(this, EasyZtVpnService::class.java).setAction(EasyZtVpnService.ACTION_START)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            startForegroundService(intent)
        } else {
            startService(intent)
        }
    }

    private fun stopVpnService() {
        startService(Intent(this, EasyZtVpnService::class.java).setAction(EasyZtVpnService.ACTION_STOP))
    }

    private fun requestNotificationPermissionIfNeeded() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            if (ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
            }
        }
    }

    private fun toast(msg: String) {
        Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()
    }
}
