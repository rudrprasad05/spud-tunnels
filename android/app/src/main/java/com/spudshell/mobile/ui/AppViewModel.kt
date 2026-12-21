package com.spudshell.mobile.ui

import android.app.Application
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.spudshell.mobile.ApiError
import com.spudshell.mobile.Device
import com.spudshell.mobile.Fleet
import com.spudshell.mobile.FleetWidget
import com.spudshell.mobile.Incident
import com.spudshell.mobile.LogLine
import com.spudshell.mobile.SlotTile
import com.spudshell.mobile.Tailscale
import com.spudshell.mobile.UntrustedCertificate
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

enum class Screen { Pair, Renew, Home, Settings, Activity }

class AppViewModel(app: Application) : AndroidViewModel(app) {
    val fleet = Fleet.get(app)
    private val store = fleet.store

    var screen by mutableStateOf(if (store.paired) Screen.Home else Screen.Pair)
    var devices by mutableStateOf(store.cachedDevices)
        private set
    var updatedAt by mutableLongStateOf(store.cachedAt)
        private set
    var refreshing by mutableStateOf(false)
        private set
    var error by mutableStateOf<String?>(null)
    var vpnUp by mutableStateOf(true)
        private set
    var tailscaleInstalled by mutableStateOf(true)
        private set

    /** Device id → what's in flight ("Waking…"). */
    var busy by mutableStateOf(mapOf<String, String>())
        private set
    /** One-off message for the snackbar. */
    var message by mutableStateOf<String?>(null)

    /** A certificate waiting for the owner to trust it, and what to retry. */
    var untrusted by mutableStateOf<UntrustedCertificate?>(null)
        private set
    private var retry: (() -> Unit)? = null

    var formBusy by mutableStateOf(false)
        private set
    var formError by mutableStateOf<String?>(null)

    // Details sheet: fetched on demand, never stored.
    var detail by mutableStateOf<Device?>(null)
        private set
    var detailIncidents by mutableStateOf<List<Incident>?>(null)
        private set
    var detailLogs by mutableStateOf<List<LogLine>?>(null)
        private set
    var detailLogsLoading by mutableStateOf(false)
        private set
    var detailError by mutableStateOf<String?>(null)
        private set

    private var refreshJob: Job? = null

    val expiresAt get() = store.expiresAt
    val phoneName get() = store.phoneName

    fun checkTailscale() {
        val ctx = getApplication<Application>()
        vpnUp = Tailscale.vpnUp(ctx)
        tailscaleInstalled = Tailscale.installed(ctx)
    }

    fun refresh() {
        if (!store.paired || refreshJob?.isActive == true) return
        checkTailscale()
        refreshJob = viewModelScope.launch {
            refreshing = true
            try {
                devices = fleet.devices()
                updatedAt = store.cachedAt
                error = null
                detail?.let { d -> detail = devices.firstOrNull { it.id == d.id } ?: d }
                FleetWidget.refreshAll(getApplication())
                SlotTile.requestAll(getApplication())
            } catch (e: Exception) {
                handle(e) { refresh() }
            } finally {
                refreshing = false
            }
        }
    }

    private fun handle(e: Throwable, again: () -> Unit) {
        when {
            e is ApiError && e.revoked -> {
                store.forget()
                screen = Screen.Pair
                formError = e.message
            }
            e is ApiError && e.renew -> {
                screen = Screen.Renew
                formError = e.message
            }
            e is UntrustedCertificate -> {
                untrusted = e
                retry = again
            }
            else -> error = e.message ?: e.javaClass.simpleName
        }
    }

    fun trustCertificate() {
        val u = untrusted ?: return
        store.setPin(u.host, u.fingerprint)
        fleet.api.reset()
        untrusted = null
        retry?.invoke()
        retry = null
    }

    fun rejectCertificate() {
        untrusted = null
        retry = null
        formBusy = false
    }

    fun pair(address: String, code: String, name: String, password: String, totp: String, onDone: () -> Unit) {
        formBusy = true
        formError = null
        viewModelScope.launch {
            try {
                val start = fleet.pairBegin(address, code, name.trim())
                fleet.pairFinish(start, password, totp, name.trim())
                devices = store.cachedDevices
                updatedAt = store.cachedAt
                screen = Screen.Home
                onDone()
            } catch (e: Exception) {
                if (e is UntrustedCertificate) handle(e) { pair(address, code, name, password, totp, onDone) }
                else formError = e.message ?: "Pairing failed"
            } finally {
                formBusy = false
            }
        }
    }

    fun renew(password: String, totp: String) {
        formBusy = true
        formError = null
        viewModelScope.launch {
            try {
                fleet.renew(password, totp)
                screen = Screen.Home
                refresh()
            } catch (e: ApiError) {
                if (e.revoked) handle(e) {} else formError = e.message
            } catch (e: Exception) {
                formError = e.message
            } finally {
                formBusy = false
            }
        }
    }

    private fun act(d: Device, label: String, block: suspend () -> String) {
        if (d.id in busy) return
        busy = busy + (d.id to label)
        viewModelScope.launch {
            try {
                message = block()
            } catch (e: Exception) {
                if (e is ApiError && (e.renew || e.revoked)) handle(e) {} else message = e.message ?: "Failed"
            } finally {
                busy = busy - d.id
                refresh()
            }
        }
    }

    fun wake(d: Device) = act(d, "Waking…") { fleet.wake(d) }
    fun shutdown(d: Device) = act(d, "Shutting down…") { fleet.power(d, "shutdown") }
    fun reboot(d: Device) = act(d, "Rebooting…") { fleet.power(d, "reboot") }

    fun openDetail(d: Device) {
        detail = d
        detailIncidents = null
        detailLogs = null
        detailError = null
        if (!d.online) return
        viewModelScope.launch {
            try {
                detailIncidents = fleet.incidents(d.id)
            } catch (e: Exception) {
                detailError = e.message
            }
        }
    }

    fun loadLogs() {
        val d = detail ?: return
        detailLogsLoading = true
        viewModelScope.launch {
            try {
                detailLogs = fleet.recentLogs(d.id)
            } catch (e: Exception) {
                detailError = e.message
            } finally {
                detailLogsLoading = false
            }
        }
    }

    fun closeDetail() {
        detail = null
    }

    fun unpair() {
        viewModelScope.launch {
            fleet.unpair()
            devices = emptyList()
            screen = Screen.Pair
            FleetWidget.refreshAll(getApplication())
        }
    }
}
