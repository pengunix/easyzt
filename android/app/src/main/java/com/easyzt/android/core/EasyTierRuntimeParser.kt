package com.easyzt.android.core

import org.json.JSONObject

object EasyTierRuntimeParser {
    /**
     * Parses JSON produced by EasyTierJNI.collectNetworkInfos(maxLength) into peer cards.
     */
    fun parsePeers(rawJson: String?): List<PeerRuntimeInfo> {
        if (rawJson.isNullOrBlank()) return emptyList()
        val result = mutableListOf<PeerRuntimeInfo>()
        try {
            val root = JSONObject(rawJson)
            val map = root.optJSONObject("map") ?: root
            val keys = map.keys()
            while (keys.hasNext()) {
                val instName = keys.next()
                val info = map.optJSONObject(instName) ?: continue
                val routes = info.optJSONArray("routes") ?: continue
                val peerMap = mutableMapOf<String, JSONObject>()
                val peers = info.optJSONArray("peers")
                if (peers != null) {
                    for (i in 0 until peers.length()) {
                        val p = peers.optJSONObject(i) ?: continue
                        val pid = p.optString("peer_id")
                        if (pid.isNotBlank()) peerMap[pid] = p
                    }
                }
                for (i in 0 until routes.length()) {
                    val r = routes.optJSONObject(i) ?: continue
                    val peerId = r.optString("peer_id")
                    val peerObj = peerMap[peerId]
                    val cost = r.optInt("cost", 1)
                    val conns = peerObj?.optJSONArray("conns")
                    var rxBytes = 0L
                    var txBytes = 0L
                    var latencyUs = 0.0
                    if (conns != null && conns.length() > 0) {
                        val c0 = conns.optJSONObject(0)
                        val stats = c0?.optJSONObject("stats")
                        rxBytes = stats?.optLong("rx_bytes", 0) ?: 0
                        txBytes = stats?.optLong("tx_bytes", 0) ?: 0
                        latencyUs = stats?.optDouble("latency_us", 0.0) ?: 0.0
                    }
                    result.add(
                        PeerRuntimeInfo(
                            instanceName = instName,
                            virtualIp = r.optString("ipv4_addr", "—"),
                            hostname = r.optString("hostname", peerId.ifBlank { "peer" }),
                            connectionType = if (cost <= 1) "DIRECT" else "RELAY ($cost hops)",
                            latencyMs = if (latencyUs > 0) latencyUs / 1000.0 else 0.0,
                            natType = r.optString("stun_info", "Unknown"),
                            rxBytes = rxBytes,
                            txBytes = txBytes
                        )
                    )
                }
            }
        } catch (_: Exception) {
            return emptyList()
        }
        return result
    }
}
