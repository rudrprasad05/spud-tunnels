package com.spudshell.mobile

import org.json.JSONArray
import org.json.JSONObject

private fun JSONObject.dbl(k: String): Double? = if (has(k) && !isNull(k)) optDouble(k).takeIf { !it.isNaN() } else null
private fun JSONObject.int(k: String): Int? = if (has(k) && !isNull(k)) optInt(k) else null
private fun JSONObject.bool(k: String): Boolean? = if (has(k) && !isNull(k)) optBoolean(k) else null

/** One entry of GET /api/v1/devices. [raw] is kept for the cache. */
data class Device(
    val id: String,
    val name: String,
    val reachability: String,
    val isHub: Boolean,
    val os: String?,
    val cpu: Double?,
    val memory: Double?,
    val disk: Double?,
    val tempMax: Double?,
    val incidents: Int,
    val incidentsCritical: Int,
    val failedUnits: Int?,
    val failingChecks: Int?,
    val containersDown: Int?,
    val pendingUpdates: Int?,
    val rebootRequired: Boolean?,
    val wol: Boolean,
    val dnsName: String?,
    val lastSeenAt: Long,
    val uptimeSeconds: Long?,
    val maintenanceUntil: Long,
    val raw: JSONObject,
) {
    val online get() = reachability == "online"

    /** Short "what's wrong" list, worst first. Empty when all is well. */
    fun problems(): List<String> = buildList {
        if (incidents > 0) add(if (incidentsCritical > 0) "$incidents alerts ($incidentsCritical critical)" else plural(incidents, "alert"))
        failedUnits?.takeIf { it > 0 }?.let { add(plural(it, "failed unit")) }
        failingChecks?.takeIf { it > 0 }?.let { add(plural(it, "failing check")) }
        containersDown?.takeIf { it > 0 }?.let { add(plural(it, "container") + " down") }
        if (rebootRequired == true) add("reboot required")
        pendingUpdates?.takeIf { it > 0 }?.let { add(plural(it, "update")) }
    }

    /** How serious [problems] are, for colour: 0 fine, 1 warning, 2 critical. */
    val severity: Int
        get() = when {
            !online -> 2
            incidentsCritical > 0 -> 2
            incidents > 0 || (failedUnits ?: 0) > 0 || (failingChecks ?: 0) > 0 || (containersDown ?: 0) > 0 -> 1
            else -> 0
        }

    companion object {
        fun from(j: JSONObject): Device {
            val c = j.optJSONObject("counts") ?: JSONObject()
            val t = j.optJSONObject("transport")
            return Device(
                id = j.getString("id"),
                name = j.optString("name"),
                reachability = j.optString("reachability", "unknown"),
                isHub = j.optBoolean("isHub"),
                os = j.optString("os").ifEmpty { null },
                cpu = j.dbl("cpuUsagePercent"),
                memory = j.dbl("memoryUsagePercent"),
                disk = j.dbl("storageUsagePercent"),
                tempMax = j.dbl("temperatureMaxCelsius"),
                incidents = c.optInt("incidentsFiring"),
                incidentsCritical = c.optInt("incidentsCritical"),
                failedUnits = c.int("failedUnits"),
                failingChecks = c.int("failingChecks"),
                containersDown = c.int("containersDown"),
                pendingUpdates = c.int("pendingUpdates"),
                rebootRequired = c.bool("rebootRequired"),
                wol = j.optBoolean("wol"),
                dnsName = t?.optString("dnsName")?.trimEnd('.')?.ifEmpty { null },
                lastSeenAt = j.optLong("lastSeenAt"),
                uptimeSeconds = j.optLong("uptimeSeconds", -1).takeIf { it >= 0 },
                maintenanceUntil = j.optLong("maintenanceUntil"),
                raw = j,
            )
        }

        fun listFrom(a: JSONArray): List<Device> = (0 until a.length()).map { from(a.getJSONObject(it)) }
    }
}

data class Incident(val rule: String, val subject: String?, val severity: String, val message: String, val since: Long) {
    companion object {
        fun from(j: JSONObject) = Incident(
            rule = j.optString("rule"),
            subject = j.optString("subject").ifEmpty { null },
            severity = j.optString("severity"),
            message = j.optString("message"),
            since = j.optLong("since"),
        )
    }
}

data class LogLine(val ts: Long, val level: String?, val source: String, val message: String) {
    companion object {
        fun from(j: JSONObject) = LogLine(
            ts = j.optLong("ts"),
            level = j.optString("level").ifEmpty { null },
            source = j.optString("unit").ifEmpty { j.optString("source") },
            message = j.optString("message"),
        )
    }
}

fun plural(n: Int, word: String) = if (n == 1) "1 $word" else "$n ${word}s"

fun ago(unixSeconds: Long, now: Long = System.currentTimeMillis() / 1000): String {
    if (unixSeconds <= 0) return "never"
    val d = (now - unixSeconds).coerceAtLeast(0)
    return when {
        d < 60 -> "just now"
        d < 3600 -> "${d / 60}m ago"
        d < 86400 -> "${d / 3600}h ago"
        else -> "${d / 86400}d ago"
    }
}
