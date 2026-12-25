package com.easyzt.android.core

import android.content.Context
import android.os.Build
import com.easyzt.android.BuildConfig
import org.json.JSONArray
import org.json.JSONObject
import java.security.SecureRandom

class NodeIdentityStore(context: Context) {
    private val prefs = context.getSharedPreferences("easyzt_prefs", Context.MODE_PRIVATE)

    fun loadOrCreateIdentity(): NodeIdentity {
        var nodeId = prefs.getString(KEY_NODE_ID, null)
        var secret = prefs.getString(KEY_DEVICE_SECRET, null)
        if (nodeId.isNullOrBlank() || secret.isNullOrBlank()) {
            val rng = SecureRandom()
            nodeId = randomHex(rng, 5) // 10-hex Node ID
            secret = randomHex(rng, 32) // 64-hex Device Secret
            prefs.edit()
                .putString(KEY_NODE_ID, nodeId)
                .putString(KEY_DEVICE_SECRET, secret)
                .apply()
        }
        val hostname = "${Build.MANUFACTURER}-${Build.MODEL}"
            .replace(Regex("[^a-zA-Z0-9._-]"), "-")
            .take(32)
        return NodeIdentity(nodeId, secret, hostname)
    }

    var controllerUrl: String
        get() = (prefs.getString(KEY_CONTROLLER_URL, BuildConfig.DEFAULT_CONTROLLER_URL) ?: BuildConfig.DEFAULT_CONTROLLER_URL)
            .trim()
            .trimEnd('/')
        set(value) {
            prefs.edit().putString(KEY_CONTROLLER_URL, value.trim().trimEnd('/')).apply()
        }

    var controllerId: String
        get() = prefs.getString(KEY_CONTROLLER_ID, "") ?: ""
        set(value) {
            prefs.edit().putString(KEY_CONTROLLER_ID, value).apply()
        }

    var controllerName: String
        get() = prefs.getString(KEY_CONTROLLER_NAME, "") ?: ""
        set(value) {
            prefs.edit().putString(KEY_CONTROLLER_NAME, value).apply()
        }

    fun loadNetworks(): List<JoinedNetworkEntry> {
        val raw = prefs.getString(KEY_NETWORKS, "[]") ?: "[]"
        val arr = try {
            JSONArray(raw)
        } catch (_: Exception) {
            JSONArray()
        }
        val out = mutableListOf<JoinedNetworkEntry>()
        for (i in 0 until arr.length()) {
            val obj = arr.optJSONObject(i) ?: continue
            val routes = mutableListOf<ManagedRoute>()
            val rArr = obj.optJSONArray("routes") ?: JSONArray()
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
            val relArr = obj.optJSONArray("relays") ?: JSONArray()
            for (j in 0 until relArr.length()) {
                val s = relArr.optString(j)
                if (s.isNotBlank()) relays.add(s)
            }
            out.add(
                JoinedNetworkEntry(
                    networkId = obj.optString("network_id"),
                    enabled = obj.optBoolean("enabled", true),
                    name = obj.optString("name"),
                    status = obj.optString("status", "pending_sync"),
                    revision = obj.optLong("revision", 0),
                    cidr = obj.optString("cidr"),
                    assignedIp = obj.optString("assigned_ip"),
                    routes = routes,
                    relays = relays,
                    message = obj.optString("message")
                )
            )
        }
        return out
    }

    fun saveNetworks(networks: List<JoinedNetworkEntry>) {
        val arr = JSONArray()
        for (n in networks) {
            val rArr = JSONArray()
            for (r in n.routes) {
                rArr.put(
                    JSONObject()
                        .put("target", r.target)
                        .put("mapped_cidr", r.mappedCidr)
                        .put("via_node_id", r.viaNodeId)
                        .put("comment", r.comment)
                )
            }
            val relArr = JSONArray()
            n.relays.forEach { relArr.put(it) }
            arr.put(
                JSONObject()
                    .put("network_id", n.networkId)
                    .put("enabled", n.enabled)
                    .put("name", n.name)
                    .put("status", n.status)
                    .put("revision", n.revision)
                    .put("cidr", n.cidr)
                    .put("assigned_ip", n.assignedIp)
                    .put("routes", rArr)
                    .put("relays", relArr)
                    .put("message", n.message)
                // Intentionally never persist easyTierToml/network_secret in SharedPreferences.
            )
        }
        prefs.edit().putString(KEY_NETWORKS, arr.toString()).apply()
    }

    fun importProfileJson(rawJson: String): ControllerProfile {
        val obj = JSONObject(rawJson)
        val url = obj.getString("controller_url").trim().trimEnd('/')
        require(url.startsWith("http://") || url.startsWith("https://")) {
            "controller_url must start with http:// or https://"
        }
        val relays = mutableListOf<String>()
        val relArr = obj.optJSONArray("default_relays") ?: JSONArray()
        for (i in 0 until relArr.length()) {
            relays.add(relArr.optString(i))
        }
        val profile = ControllerProfile(
            version = obj.optString("version", "1"),
            controllerId = obj.optString("controller_id"),
            controllerUrl = url,
            name = obj.optString("name", "EasyZT Controller"),
            defaultRelays = relays
        )
        controllerUrl = profile.controllerUrl
        controllerId = profile.controllerId
        controllerName = profile.name
        return profile
    }

    private fun randomHex(rng: SecureRandom, numBytes: Int): String {
        val bytes = ByteArray(numBytes)
        rng.nextBytes(bytes)
        val sb = StringBuilder(numBytes * 2)
        for (b in bytes) {
            sb.append(String.format("%02x", b))
        }
        return sb.toString()
    }

    companion object {
        private const val KEY_NODE_ID = "node_id"
        private const val KEY_DEVICE_SECRET = "device_secret"
        private const val KEY_CONTROLLER_URL = "controller_url"
        private const val KEY_CONTROLLER_ID = "controller_id"
        private const val KEY_CONTROLLER_NAME = "controller_name"
        private const val KEY_NETWORKS = "networks"
    }
}
