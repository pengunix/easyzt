package com.easyzt.android.core

data class NodeIdentity(
    val nodeId: String,
    val deviceSecret: String,
    val hostname: String
)

data class ControllerProfile(
    val version: String,
    val controllerId: String,
    val controllerUrl: String,
    val name: String,
    val defaultRelays: List<String>
)

data class ManagedRoute(
    val target: String,
    val mappedCidr: String = "",
    val viaNodeId: String = "",
    val comment: String = ""
)

data class JoinedNetworkEntry(
    val networkId: String,
    val enabled: Boolean = true,
    val name: String = "",
    val status: String = "pending_sync",
    val revision: Long = 0,
    val cidr: String = "",
    val assignedIp: String = "",
    val routes: List<ManagedRoute> = emptyList(),
    val relays: List<String> = emptyList(),
    val message: String = "",
    val easyTierToml: String = ""
)

data class SyncedNetwork(
    val networkId: String,
    val name: String,
    val status: String,
    val revision: Long,
    val cidr: String,
    val assignedIp: String,
    val routes: List<ManagedRoute>,
    val relays: List<String>,
    val easyTierToml: String,
    val message: String
)

data class SyncResponse(
    val controllerId: String,
    val serverTime: String,
    val syncInterval: Long,
    val networks: List<SyncedNetwork>
)

data class ControllerInfo(
    val version: String,
    val controllerId: String,
    val name: String,
    val publicUrl: String,
    val relayCount: Int
)

data class PeerRuntimeInfo(
    val instanceName: String,
    val virtualIp: String,
    val hostname: String,
    val connectionType: String,
    val latencyMs: Double,
    val natType: String,
    val rxBytes: Long,
    val txBytes: Long
)

data class VpnUiSnapshot(
    val nodeId: String = "",
    val hostname: String = "",
    val controllerUrl: String = "http://127.0.0.1:8080",
    val controllerId: String = "",
    val controllerName: String = "",
    val controllerOnline: Boolean = false,
    val vpnRunning: Boolean = false,
    val nativeLoaded: Boolean = false,
    val nativeLoadError: String? = null,
    val lastSyncAt: String? = null,
    val lastError: String? = null,
    val networks: List<JoinedNetworkEntry> = emptyList(),
    val peers: List<PeerRuntimeInfo> = emptyList(),
    val logs: List<String> = emptyList()
)

fun isValidNetworkId(id: String): Boolean {
    val clean = id.trim()
    return clean.length == 16 && clean.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' }
}

fun normalizeNetworkId(id: String): String = id.trim().lowercase()
