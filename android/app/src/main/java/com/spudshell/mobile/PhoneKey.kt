package com.spudshell.mobile

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.net.Socket
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.MessageDigest
import java.security.Principal
import java.security.PrivateKey
import java.security.cert.X509Certificate
import java.security.spec.ECGenParameterSpec
import javax.net.ssl.SSLEngine
import javax.net.ssl.X509ExtendedKeyManager
import javax.security.auth.x500.X500Principal

/**
 * The phone's identity: an ECDSA P-256 key generated inside the Android
 * Keystore. The private key never leaves the secure hardware, so the phone's
 * sign-in can't be copied off it. Agents know the phone by [keyId].
 */
object PhoneKey {
    private const val ALIAS = "spudshell-phone"

    private val keyStore: KeyStore
        get() = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    fun ensure() {
        if (keyStore.containsAlias(ALIAS)) return
        val gen = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore")
        gen.initialize(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_SIGN)
                .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
                // TLS signs pre-hashed data on some stacks and raw data on others.
                .setDigests(KeyProperties.DIGEST_NONE, KeyProperties.DIGEST_SHA256)
                .setCertificateSubject(X500Principal("CN=Spudshell phone"))
                .build()
        )
        gen.generateKeyPair()
    }

    /** Deletes the key: the phone must pair again afterwards. */
    fun delete() {
        if (keyStore.containsAlias(ALIAS)) keyStore.deleteEntry(ALIAS)
    }

    fun certificate(): X509Certificate {
        ensure()
        return keyStore.getCertificate(ALIAS) as X509Certificate
    }

    private fun privateKey(): PrivateKey {
        ensure()
        return keyStore.getKey(ALIAS, null) as PrivateKey
    }

    /** base64url SHA-256 of the SubjectPublicKeyInfo, as agents compute it. */
    fun keyId(): String = b64url(MessageDigest.getInstance("SHA-256").digest(certificate().publicKey.encoded))

    /** Presents the keystore certificate to any server that asks for one. */
    val keyManager = object : X509ExtendedKeyManager() {
        override fun chooseClientAlias(keyType: Array<out String>?, issuers: Array<out Principal>?, socket: Socket?) = ALIAS
        override fun chooseEngineClientAlias(keyType: Array<out String>?, issuers: Array<out Principal>?, engine: SSLEngine?) = ALIAS
        override fun getClientAliases(keyType: String?, issuers: Array<out Principal>?) = arrayOf(ALIAS)
        override fun getCertificateChain(alias: String?) = arrayOf(certificate())
        override fun getPrivateKey(alias: String?) = privateKey()
        override fun getServerAliases(keyType: String?, issuers: Array<out Principal>?): Array<String>? = null
        override fun chooseServerAlias(keyType: String?, issuers: Array<out Principal>?, socket: Socket?): String? = null
    }
}

fun b64url(b: ByteArray): String = Base64.encodeToString(b, Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP)
