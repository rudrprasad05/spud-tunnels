package com.spudshell.mobile

import android.hardware.biometrics.BiometricManager
import android.hardware.biometrics.BiometricManager.Authenticators.BIOMETRIC_STRONG
import android.hardware.biometrics.BiometricManager.Authenticators.DEVICE_CREDENTIAL
import android.hardware.biometrics.BiometricPrompt
import android.os.Bundle
import android.os.CancellationSignal
import android.os.SystemClock
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.lifecycleScope
import androidx.lifecycle.repeatOnLifecycle
import com.spudshell.mobile.ui.AppRoot
import com.spudshell.mobile.ui.AppViewModel
import com.spudshell.mobile.ui.LockScreen
import com.spudshell.mobile.ui.Screen
import com.spudshell.mobile.ui.SpudTheme
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * Asks for fingerprint, face or the screen lock every time the app comes to
 * the foreground (the 90-day sign-in itself needs no typing).
 */
class MainActivity : ComponentActivity() {
    private val vm: AppViewModel by viewModels()
    private var locked by mutableStateOf(true)
    private var noScreenLock by mutableStateOf(false)
    private var authing = false
    private var lastAuth = 0L

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            SpudTheme {
                if (vm.fleet.store.paired && locked && vm.screen != Screen.Pair) {
                    LockScreen(onUnlock = ::authenticate)
                } else {
                    AppRoot(vm, noScreenLock = noScreenLock, onPaired = { unlocked() })
                }
            }
        }
        // Live status while the app is open.
        lifecycleScope.launch {
            repeatOnLifecycle(Lifecycle.State.STARTED) {
                while (true) {
                    if (!locked && vm.screen == Screen.Home) vm.refresh()
                    delay(10_000)
                }
            }
        }
    }

    override fun onStart() {
        super.onStart()
        vm.checkTailscale()
        // The prompt itself can bounce the activity; don't ask twice in a row.
        if (vm.fleet.store.paired && SystemClock.elapsedRealtime() - lastAuth > 3_000) {
            locked = true
            authenticate()
        } else if (!vm.fleet.store.paired) {
            locked = false
        }
    }

    private fun unlocked() {
        locked = false
        lastAuth = SystemClock.elapsedRealtime()
        vm.refresh()
    }

    private fun authenticate() {
        val allowed = BIOMETRIC_STRONG or DEVICE_CREDENTIAL
        if (getSystemService(BiometricManager::class.java).canAuthenticate(allowed) != BiometricManager.BIOMETRIC_SUCCESS) {
            // No screen lock set: nothing to check against. Say so in the app.
            noScreenLock = true
            unlocked()
            return
        }
        if (authing) return
        authing = true
        BiometricPrompt.Builder(this)
            .setTitle("Unlock Spudshell")
            .setAllowedAuthenticators(allowed)
            .build()
            .authenticate(CancellationSignal(), mainExecutor, object : BiometricPrompt.AuthenticationCallback() {
                override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                    authing = false
                    unlocked()
                }

                override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                    authing = false
                }
            })
    }
}
