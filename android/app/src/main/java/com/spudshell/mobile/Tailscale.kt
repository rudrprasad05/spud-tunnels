package com.spudshell.mobile

import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import androidx.core.net.toUri

/**
 * Tailscale on the phone. Android only says whether some VPN is up, not
 * which one: the app treats "a VPN is up" as Tailscale being on, and a failed
 * request then tells the rest.
 */
object Tailscale {
    private const val PACKAGE = "com.tailscale.ipn"

    fun installed(ctx: Context) = ctx.packageManager.getLaunchIntentForPackage(PACKAGE) != null

    @Suppress("DEPRECATION") // allNetworks: the VPN is rarely the default network
    fun vpnUp(ctx: Context): Boolean {
        val cm = ctx.getSystemService(ConnectivityManager::class.java) ?: return false
        return cm.allNetworks.any { cm.getNetworkCapabilities(it)?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) == true }
    }

    /** Opens Tailscale, or its store page when it isn't installed. */
    fun open(ctx: Context) {
        val launch = ctx.packageManager.getLaunchIntentForPackage(PACKAGE)
        val intent = launch ?: Intent(Intent.ACTION_VIEW, "market://details?id=$PACKAGE".toUri()).takeIf {
            it.resolveActivity(ctx.packageManager) != null
        } ?: Intent(Intent.ACTION_VIEW, "https://play.google.com/store/apps/details?id=$PACKAGE".toUri())
        ctx.startActivity(intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    }
}
