package com.easyzt.android.core

import android.os.Build
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedReader
import java.io.InputStreamReader
import java.net.HttpURLConnection
import java.net.URL

class ControllerApiClient(private val timeoutMs: Int = 10_000) {

    fun getControllerInfo(baseUrl: String): ControllerInfo {
        val raw = request("GET", "${baseUrl.trimEnd('/')}/api/v1/controller/info", null)
        val obj = JSONObject(raw)
        return ControllerInfo(
            version = obj.optString("version"),
            controllerId = obj.optString("controller_id"),
            name = obj.optString("name"),
            publicUrl = obj.optString("public_url"),
            relayCount = obj.optInt("relay_count", 0)
        )
    }

    fun fetchProfileJson(profileUrl: String): String {
        return request("GET", profileUrl.trim(), null)
    }

    fun sync(
        baseUrl: String,
        identity: NodeIdentity,
        desired: List<JoinedNetworkEntry>,
        peerCountByNetwork: Map<String, Int> = emptyMap(),
        vpnRunning: Boolean = false
    ): SyncResponse {
        val desiredArr = JSONArray()
        for (n in desired.filter { it.enabled }) {
            val runtime = JSONObject()
                .put("status", if (vpnRunning && n.status == "authorized") "running" else "idle")
                .put("peer_count", peerCountByNetwork[n.networkId] ?: 0)
            desiredArr.put(
                JSONObject()
                    .put("network_id", n.networkId)
                    .put("revision", n.revision)
                    .put("runtime", runtime)
            )
        }

        val payload = JSONObject()
            .put("node_id", identity.nodeId)
            .put("device_secret", identity.deviceSecret)
            .put("hostname", identity.hostname)
            .put("os", "android")
            .put("arch", Build.SUPPORTED_ABIS.firstOrNull() ?: "arm64-v8a")
            .put("app_version", "1.0.0")
            .put("desired_networks", desiredArr)

        val raw = request("POST", "${baseUrl.trimEnd('/')}/api/v1/client/sync", payload.toString())
        val obj = JSONObject(raw)
        val netArr = obj.optJSONArray("networks") ?: JSONArray()
        val parsedNets = mutableListOf<SyncedNetwork>()
        for (i in 0 until netArr.length()) {
            val n = netArr.optJSONObject(i) ?: continue
            val routes = mutableListOf<ManagedRoute>()
            val rArr = n.optJSONArray("routes") ?: JSONArray()
            for (j in 0 until rArr.length()) {
                val r = rArr.optJSONObject(j) ?: continue
                routes.add(
                    ManagedRoute(
                        target = r.optString("target"),
                        mappedCidr = r.optString("mapped_cidr"),
                        viaNodeId = r.optString("via_node_id"),
                        comment = r.optString("comment")
                    )
                )
            }
            val relays = mutableListOf<String>()
            val relArr = n.optJSONArray("relays") ?: JSONArray()
            for (j in 0 until relArr.length()) {
                relays.add(relArr.optString(j))
            }
            parsedNets.add(
                SyncedNetwork(
                    networkId = n.optString("network_id"),
                    name = n.optString("name"),
                    status = n.optString("status"),
                    revision = n.optLong("revision", 0),
                    cidr = n.optString("cidr"),
                    assignedIp = n.optString("assigned_ip"),
                    routes = routes,
                    relays = relays,
                    easyTierToml = n.optString("easytier_toml"),
                    message = n.optString("message")
                )
            )
        }
        return SyncResponse(
            controllerId = obj.optString("controller_id"),
            serverTime = obj.optString("server_time"),
            syncInterval = obj.optLong("sync_interval", 10),
            networks = parsedNets
        )
    }

    fun leave(baseUrl: String, identity: NodeIdentity, networkId: String) {
        val payload = JSONObject()
            .put("node_id", identity.nodeId)
            .put("device_secret", identity.deviceSecret)
            .put("network_id", networkId)
        request("POST", "${baseUrl.trimEnd('/')}/api/v1/client/leave", payload.toString())
    }

    private fun request(method: String, urlStr: String, body: String?): String {
        val conn = (URL(urlStr).openConnection() as HttpURLConnection).apply {
            requestMethod = method
            connectTimeout = timeoutMs
            readTimeout = timeoutMs
            setRequestProperty("Accept", "application/json")
            if (body != null) {
                doOutput = true
                setRequestProperty("Content-Type", "application/json")
            }
        }
        try {
            if (body != null) {
                conn.outputStream.use { it.write(body.toByteArray(Charsets.UTF_8)) }
            }
            val code = conn.responseCode
            val stream = if (code in 200..299) conn.inputStream else conn.errorStream
            val text = stream?.let { BufferedReader(InputStreamReader(it)).use { r -> r.readText() } } ?: ""
            if (code !in 200..299) {
                throw IllegalStateException("HTTP $code: $text")
            }
            return text
        } finally {
            conn.disconnect()
        }
    }
}
