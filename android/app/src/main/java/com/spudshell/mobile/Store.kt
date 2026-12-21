package com.spudshell.mobile

import android.content.Context
import android.content.SharedPreferences
import androidx.core.content.edit
import org.json.JSONArray
import org.json.JSONObject

/**
 * Small settings and the last fleet snapshot. Nothing here is secret: the
 * phone's credential is its keystore key, which never leaves the hardware.
 */
class Store(ctx: Context) {
    private val p: SharedPreferences = ctx.getSharedPreferences("spudshell", Context.MODE_PRIVATE)

    var clientId: String?
        get() = p.getString("clientId", null)
        set(v) = p.edit { putString("clientId", v) }
    var phoneName: String
        get() = p.getString("phoneName", "") ?: ""
        set(v) = p.edit { putString("phoneName", v) }
    var expiresAt: Long
        get() = p.getLong("expiresAt", 0)
        set(v) = p.edit { putLong("expiresAt", v) }
    var hubName: String
        get() = p.getString("hubName", "") ?: ""
        set(v) = p.edit { putString("hubName", v) }

    val paired get() = clientId != null

    /** Agents to talk to, as host:port. The last one that answered goes first. */
    var hosts: List<String>
        get() = p.getString("hosts", null)?.split('\n')?.filter { it.isNotBlank() } ?: emptyList()
        set(v) = p.edit { putString("hosts", v.distinct().joinToString("\n")) }
    var lastHost: String?
        get() = p.getString("lastHost", null)
        set(v) = p.edit { putString("lastHost", v) }

    fun hostsOrdered(): List<String> {
        val all = hosts
        val last = lastHost
        return if (last != null && last in all) listOf(last) + (all - last) else all
    }

    fun pin(host: String): String? = p.getString("pin.$host", null)
    fun setPin(host: String, fingerprint: String) = p.edit { putString("pin.$host", fingerprint) }

    /** The last /api/v1/devices answer, for the widget, tiles and a fast start. */
    var cachedDevices: List<Device>
        get() = p.getString("devices", null)?.let { s ->
            runCatching { Device.listFrom(JSONArray(s)) }.getOrNull()
        } ?: emptyList()
        set(v) = p.edit {
            putString("devices", JSONArray(v.map { it.raw }).toString())
            putLong("devicesAt", System.currentTimeMillis())
        }
    val cachedAt: Long get() = p.getLong("devicesAt", 0)

    var notify: Boolean
        get() = p.getBoolean("notify", true)
        set(v) = p.edit { putBoolean("notify", v) }

    /** Device for Quick Settings tile [slot] (1-3), or null. */
    fun tileDevice(slot: Int): String? = p.getString("tile.$slot", null)
    fun setTileDevice(slot: Int, id: String?) = p.edit { putString("tile.$slot", id) }

    /** Preferred Wake-on-LAN relay device; null lets the agent choose. */
    var relay: String?
        get() = p.getString("relay", null)
        set(v) = p.edit { putString("relay", v) }

    /** Per-device state at the last background check, to notify on changes. */
    var lastSeenState: JSONObject
        get() = p.getString("seenState", null)?.let { runCatching { JSONObject(it) }.getOrNull() } ?: JSONObject()
        set(v) = p.edit { putString("seenState", v.toString()) }

    /** Clears the pairing but keeps the agent list and pins. */
    fun forget() = p.edit {
        remove("clientId"); remove("expiresAt"); remove("hubName"); remove("devices"); remove("seenState")
    }
}
