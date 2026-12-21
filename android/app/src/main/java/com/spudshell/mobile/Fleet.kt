package com.spudshell.mobile

import android.content.Context
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.net.URLEncoder
import java.security.SecureRandom
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

/**
 * Everything the app asks of the fleet. Any agent can answer: requests go to
 * the agent that answered last and fall over to the others when it can't be
 * reached. An agent that answers with an error is believed, not retried.
 */
class Fleet private constructor(ctx: Context) {
    val store = Store(ctx)
    val log = EventLog(ctx)
    val api = Api(store)

    private suspend fun <T> anyHost(block: suspend (String) -> T): T {
        val hosts = store.hostsOrdered()
        if (hosts.isEmpty()) throw IOException("No devices known. Pair this phone first.")
        var last: IOException? = null
        for (h in hosts) {
            try {
                val r = block(h)
                if (store.lastHost != h) store.lastHost = h
                return r
            } catch (e: UntrustedCertificate) {
                throw e
            } catch (e: IOException) {
                last = e
            }
        }
        throw IOException("Can't reach any device. Is Tailscale on?", last)
    }

    // ---- pairing ---------------------------------------------------------

    data class PairStart(val host: String, val code: String, val nonceA: String, val nonceB: String, val hubKey: String, val hubName: String)

    /** Step 1: proves nothing yet, only checks the code exists and learns the hub's key. */
    suspend fun pairBegin(address: String, code: String, phoneName: String): PairStart {
        val host = normaliseAddress(address)
        val norm = normaliseCode(code)
        require(norm.length == 16) { "A pairing code has 8 groups of 2 characters." }
        PhoneKey.ensure()
        val nonceB = nonce()
        val r = JSONObject(api.post(host, "/api/v1/clients/pair/begin", JSONObject()
            .put("codeId", norm.substring(0, 2)).put("name", phoneName).put("nonceB", nonceB)))
        if (r.optString("keyId") != PhoneKey.keyId()) throw IOException("The device saw a different phone key. Something is intercepting the connection.")
        return PairStart(host, norm, r.getString("nonceA"), nonceB, r.getString("hubKey"), r.optString("hubName"))
    }

    /** Step 2: code proof plus the owner's password and authenticator code. */
    suspend fun pairFinish(s: PairStart, password: String, totp: String, phoneName: String) {
        val keyId = PhoneKey.keyId()
        val r = JSONObject(api.post(s.host, "/api/v1/clients/pair/finish", JSONObject()
            .put("nonceA", s.nonceA)
            .put("proof", proof(s.code, "phone", s.nonceA, s.nonceB, s.hubKey, keyId))
            .put("password", password)
            .put("code", totp.trim())))
        // The hub must prove it knows the code too, bound to the keys both sides saw.
        if (r.optString("proof") != proof(s.code, "hub", s.nonceB, s.nonceA, keyId, s.hubKey)) {
            throw IOException("The device didn't prove it knows the pairing code. Not paired (possible interception).")
        }
        val c = r.getJSONObject("client")
        store.clientId = c.getString("id")
        store.expiresAt = c.getLong("expiresAt")
        store.phoneName = phoneName
        store.hubName = s.hubName
        store.hosts = listOf(s.host)
        store.lastHost = s.host
        log.add("pair", s.hubName, "Paired as $phoneName")
        runCatching { devices() } // learn the other agents now
    }

    suspend fun renew(password: String, totp: String) {
        val r = JSONObject(anyHost { api.post(it, "/api/v1/clients/renew", JSONObject().put("password", password).put("code", totp.trim())) })
        store.expiresAt = r.getJSONObject("client").getLong("expiresAt")
        log.add("renew", "", "Signed in again")
    }

    /** Revokes this phone fleet-wide (best effort) and deletes its key. */
    suspend fun unpair() {
        store.clientId?.let { id -> runCatching { anyHost { api.delete(it, "/api/v1/clients/${enc(id)}") } } }
        PhoneKey.delete()
        api.reset()
        store.forget()
        log.add("unpair", "", "Removed this phone from the fleet")
    }

    // ---- status ----------------------------------------------------------

    suspend fun devices(): List<Device> {
        val j = JSONObject(anyHost { api.get(it, "/api/v1/devices") })
        val list = Device.listFrom(j.getJSONArray("devices"))
        store.cachedDevices = list
        // Every device is an agent the phone can fall back to.
        val known = list.mapNotNull { d -> d.dnsName?.let { "$it:$PORT" } }
        if (known.isNotEmpty()) store.hosts = store.hostsOrdered() + known
        return list
    }

    suspend fun incidents(id: String): List<Incident> {
        val a = JSONObject(anyHost { api.get(it, "/api/v1/devices/${enc(id)}/incidents") }).optJSONArray("firing") ?: JSONArray()
        return (0 until a.length()).map { Incident.from(a.getJSONObject(it)) }
    }

    /** Recent warnings and errors, fetched on demand and never stored. */
    suspend fun recentLogs(id: String): List<LogLine> {
        val a = JSONObject(anyHost { api.get(it, "/api/v1/devices/${enc(id)}/logs?level=warning,error,critical&range=24h&limit=50") })
            .optJSONArray("entries") ?: JSONArray()
        return (0 until a.length()).map { LogLine.from(a.getJSONObject(it)) }
    }

    // ---- actions ---------------------------------------------------------

    /** Wakes [d] through a relay on its LAN. Returns the agent's message. */
    suspend fun wake(d: Device): String {
        val body = JSONObject().put("target", d.id).put("relay", store.relay ?: "")
        val r = runCatching { JSONObject(anyHost { api.post(it, "/api/v1/wol/wake", body) }) }
            .onFailure { log.add("wake", d.name, "Failed: ${it.message}") }
            .getOrThrow()
        val relay = r.optString("relay")
        val msg = if (relay.isNotEmpty()) "Wake sent to ${d.name} via $relay" else "Wake sent to ${d.name}"
        log.add("wake", d.name, msg)
        return msg
    }

    /** Shuts down or reboots [d]. Agents require the name as confirmation. */
    suspend fun power(d: Device, action: String): String {
        val body = JSONObject().put("action", action).put("deviceId", d.id).put("confirm", d.name)
        val r = runCatching { JSONObject(anyHost { api.post(it, "/api/v1/devices/${enc(d.id)}/actions/$action", body) }) }
            .onFailure { log.add(action, d.name, "Failed: ${it.message}") }
            .getOrThrow()
        val msg = r.optString("message").ifEmpty { "${d.name}: $action accepted" }
        log.add(action, d.name, msg)
        return msg
    }

    companion object {
        const val PORT = 7443
        private const val ALPHABET = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

        @Volatile private var instance: Fleet? = null
        fun get(ctx: Context): Fleet = instance ?: synchronized(this) {
            instance ?: Fleet(ctx.applicationContext).also { instance = it }
        }

        fun normaliseCode(c: String) = c.uppercase().filter { it in ALPHABET }

        fun normaliseAddress(a: String): String {
            val h = a.trim().removePrefix("https://").removePrefix("http://").substringBefore('/').trimEnd('.')
            require(h.isNotEmpty()) { "Enter the device's address." }
            return if (':' in h) h else "$h:$PORT"
        }

        private fun nonce(): String = ByteArray(18).also { SecureRandom().nextBytes(it) }.let(::b64url)

        private fun enc(s: String) = URLEncoder.encode(s, "UTF-8")

        /** Same HMAC as internal/fleet/pairing.go proof(). */
        fun proof(code: String, role: String, n1: String, n2: String, pubA: String, pubB: String): String {
            val mac = Mac.getInstance("HmacSHA256").apply { init(SecretKeySpec(code.toByteArray(), "HmacSHA256")) }
            return b64url(mac.doFinal("spudshell-pair-v1\u0000$role\u0000$n1\u0000$n2\u0000$pubA\u0000$pubB".toByteArray()))
        }
    }
}
