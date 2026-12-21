package com.spudshell.mobile

import android.annotation.SuppressLint
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.internal.tls.OkHostnameVerifier
import org.json.JSONObject
import java.io.IOException
import java.security.KeyStore
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit
import javax.net.ssl.SSLContext
import javax.net.ssl.TrustManagerFactory
import javax.net.ssl.X509TrustManager

/** The agent answered with an error. Never retried on another agent. */
class ApiError(
    val status: Int,
    message: String,
    /** The phone's sign-in expired or predates a password change. */
    val renew: Boolean = false,
    /** The phone was removed from the fleet. */
    val revoked: Boolean = false,
) : Exception(message)

/**
 * The agent's certificate isn't publicly trusted (Spudshell's self-signed
 * fallback when Tailscale HTTPS certificates are off). The owner may pin it.
 */
class UntrustedCertificate(val host: String, val fingerprint: String) :
    IOException("$host presented a certificate this phone doesn't trust")

/**
 * HTTPS to agents. Every request carries the phone's keystore certificate
 * (mTLS) and the X-Spudshell-Client header. Agents normally present their
 * Tailscale certificate, which Android trusts; a pinned self-signed
 * certificate is accepted only for the host it was pinned for.
 */
class Api(private val store: Store) {
    private val base: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(2500, TimeUnit.MILLISECONDS)
        .readTimeout(8, TimeUnit.SECONDS)
        .callTimeout(12, TimeUnit.SECONDS)
        .build()
    private val clients = ConcurrentHashMap<String, OkHttpClient>()

    private val system: X509TrustManager by lazy {
        val f = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm())
        f.init(null as KeyStore?)
        f.trustManagers.filterIsInstance<X509TrustManager>().first()
    }

    /** Drops cached connections, e.g. after pinning a certificate. */
    fun reset() = clients.clear()

    private fun client(host: String): OkHttpClient = clients.getOrPut(host) {
        // Delegates to Android's own validation; the only exception is a
        // certificate the owner pinned for exactly this host.
        @SuppressLint("CustomX509TrustManager")
        val trust = object : X509TrustManager {
            override fun checkClientTrusted(chain: Array<out X509Certificate>, authType: String) =
                throw CertificateException("not a server")

            override fun checkServerTrusted(chain: Array<out X509Certificate>, authType: String) {
                try {
                    system.checkServerTrusted(chain, authType)
                } catch (e: CertificateException) {
                    val fp = fingerprint(chain[0])
                    if (store.pin(host) != fp) throw UntrustedCertificate(host, fp)
                }
            }

            override fun getAcceptedIssuers(): Array<X509Certificate> = system.acceptedIssuers
        }
        val ssl = SSLContext.getInstance("TLS").apply { init(arrayOf(PhoneKey.keyManager), arrayOf(trust), null) }
        base.newBuilder()
            .sslSocketFactory(ssl.socketFactory, trust)
            .hostnameVerifier { name, session ->
                OkHostnameVerifier.verify(name, session) ||
                    (session.peerCertificates.firstOrNull() as? X509Certificate)
                        ?.let { store.pin(host) == fingerprint(it) } == true
            }
            .build()
    }

    suspend fun get(host: String, path: String): String = call(host, Request.Builder().url("https://$host$path").get())

    suspend fun post(host: String, path: String, body: JSONObject): String =
        call(host, Request.Builder().url("https://$host$path").post(body.toString().toRequestBody(JSON)))

    suspend fun delete(host: String, path: String): String = call(host, Request.Builder().url("https://$host$path").delete())

    private suspend fun call(host: String, rb: Request.Builder): String = withContext(Dispatchers.IO) {
        val req = rb.header("X-Spudshell-Client", "1").header("Accept", "application/json").build()
        try {
            client(host).newCall(req).execute().use { resp ->
                val text = resp.body?.string().orEmpty()
                if (!resp.isSuccessful) {
                    val j = runCatching { JSONObject(text) }.getOrNull()
                    throw ApiError(
                        resp.code,
                        j?.optString("error")?.takeIf { it.isNotEmpty() } ?: "HTTP ${resp.code}",
                        renew = j?.optBoolean("renew") == true,
                        revoked = j?.optBoolean("revoked") == true,
                    )
                }
                text
            }
        } catch (e: IOException) {
            // OkHttp wraps trust-manager failures; surface the pinning case.
            var c: Throwable? = e
            while (c != null) {
                if (c is UntrustedCertificate) throw c
                c = c.cause
            }
            throw e
        }
    }

    companion object {
        private val JSON = "application/json".toMediaType()

        fun fingerprint(c: X509Certificate): String =
            MessageDigest.getInstance("SHA-256").digest(c.publicKey.encoded)
                .joinToString(":") { "%02X".format(it) }
    }
}
