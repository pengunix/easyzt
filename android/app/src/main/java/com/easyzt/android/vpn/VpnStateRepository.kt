package com.easyzt.android.vpn

import com.easytier.jni.EasyTierJNI
import com.easyzt.android.core.JoinedNetworkEntry
import com.easyzt.android.core.PeerRuntimeInfo
import com.easyzt.android.core.VpnUiSnapshot
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

object VpnStateRepository {
    private const val MAX_LOGS = 200
    private val timeFmt = SimpleDateFormat("HH:mm:ss", Locale.US)

    private val _state = MutableStateFlow(
        VpnUiSnapshot(
            nativeLoaded = EasyTierJNI.isNativeLoaded(),
            nativeLoadError = EasyTierJNI.getLoadError()
        )
    )
    val state: StateFlow<VpnUiSnapshot> = _state.asStateFlow()

    fun updateIdentity(nodeId: String, hostname: String, controllerUrl: String, controllerId: String, controllerName: String) {
        _state.update {
            it.copy(
                nodeId = nodeId,
                hostname = hostname,
                controllerUrl = controllerUrl,
                controllerId = controllerId,
                controllerName = controllerName
            )
        }
    }

    fun updateNetworks(networks: List<JoinedNetworkEntry>) {
        _state.update { it.copy(networks = networks) }
    }

    fun updateSyncSuccess(controllerId: String, networks: List<JoinedNetworkEntry>) {
        _state.update {
            it.copy(
                controllerOnline = true,
                controllerId = controllerId.ifBlank { it.controllerId },
                lastSyncAt = timeFmt.format(Date()),
                lastError = null,
                networks = networks
            )
        }
    }

    fun updateSyncError(error: String) {
        _state.update {
            it.copy(
                controllerOnline = false,
                lastError = error
            )
        }
    }

    fun setVpnRunning(running: Boolean) {
        _state.update { it.copy(vpnRunning = running) }
    }

    fun updatePeers(peers: List<PeerRuntimeInfo>) {
        _state.update { it.copy(peers = peers) }
    }

    fun appendLog(msg: String) {
        val line = "[${timeFmt.format(Date())}] $msg"
        _state.update {
            val next = (it.logs + line).takeLast(MAX_LOGS)
            it.copy(logs = next)
        }
    }
}
