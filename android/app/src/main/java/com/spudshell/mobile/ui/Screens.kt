@file:OptIn(ExperimentalMaterial3Api::class)

package com.spudshell.mobile.ui

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.History
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.PowerSettingsNew
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.spudshell.mobile.Device
import com.spudshell.mobile.Event
import com.spudshell.mobile.Tailscale
import com.spudshell.mobile.ago
import java.text.DateFormat
import java.util.Date
import kotlin.math.roundToInt

@Composable
fun AppRoot(vm: AppViewModel, noScreenLock: Boolean, onPaired: () -> Unit) {
    when (vm.screen) {
        Screen.Pair -> PairScreen(vm, onPaired)
        Screen.Renew -> RenewScreen(vm)
        Screen.Home -> HomeScreen(vm, noScreenLock)
        Screen.Settings -> SettingsScreen(vm)
        Screen.Activity -> ActivityScreen(vm)
    }
    vm.untrusted?.let { u ->
        AlertDialog(
            onDismissRequest = vm::rejectCertificate,
            title = { Text("Trust this certificate?") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("${u.host} uses a self-signed certificate. That's expected only when Tailscale HTTPS certificates are off for your tailnet.")
                    Text("Trust it only if this fingerprint matches the one in the dashboard's Diagnostics:")
                    Text(u.fingerprint, fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall)
                }
            },
            confirmButton = { TextButton(onClick = vm::trustCertificate) { Text("Trust") } },
            dismissButton = { TextButton(onClick = vm::rejectCertificate) { Text("Cancel") } },
        )
    }
}

@Composable
fun LockScreen(onUnlock: () -> Unit) {
    Box(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background), contentAlignment = Alignment.Center) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(16.dp)) {
            Icon(Icons.Default.Lock, contentDescription = null, modifier = Modifier.size(48.dp))
            Text("Spudshell is locked", style = MaterialTheme.typography.titleMedium)
            Button(onClick = onUnlock) { Text("Unlock") }
        }
    }
}

// ---- pairing and sign-in -----------------------------------------------

@Composable
private fun FormScaffold(title: String, back: (() -> Unit)? = null, content: @Composable () -> Unit) {
    Scaffold(topBar = {
        TopAppBar(
            title = { Text(title) },
            navigationIcon = {
                if (back != null) IconButton(onClick = back) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "Back") }
            },
        )
    }) { pad ->
        Column(
            Modifier.padding(pad).fillMaxSize().imePadding().verticalScroll(rememberScrollState()).padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) { content() }
    }
}

@Composable
private fun TailscaleHint(vm: AppViewModel) {
    LaunchedEffect(Unit) { vm.checkTailscale() }
    if (!vm.vpnUp) TailscaleBanner(vm)
}

@Composable
private fun TailscaleBanner(vm: AppViewModel) {
    val ctx = LocalContext.current
    Card(colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.errorContainer)) {
        Row(Modifier.padding(12.dp).fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text(
                if (vm.tailscaleInstalled) "Tailscale is off. Your devices are only reachable through it."
                else "Tailscale isn't installed. Your devices are only reachable through it.",
                Modifier.weight(1f),
                style = MaterialTheme.typography.bodyMedium,
            )
            TextButton(onClick = { Tailscale.open(ctx) }) { Text(if (vm.tailscaleInstalled) "Open" else "Install") }
        }
    }
}

@Composable
fun PairScreen(vm: AppViewModel, onPaired: () -> Unit) {
    var address by remember { mutableStateOf("") }
    var code by remember { mutableStateOf("") }
    var name by remember { mutableStateOf(Build.MODEL ?: "Phone") }
    var password by remember { mutableStateOf("") }
    var totp by remember { mutableStateOf("") }
    FormScaffold("Pair this phone") {
        TailscaleHint(vm)
        Text(
            "On any device's dashboard, open Add device and create a pairing code. Then enter its address and the code here, with your password and authenticator code.",
            style = MaterialTheme.typography.bodyMedium,
        )
        OutlinedTextField(address, { address = it }, Modifier.fillMaxWidth(), label = { Text("Device address") },
            placeholder = { Text("catalan.tailnet-name.ts.net") }, singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri))
        OutlinedTextField(code, { code = it.uppercase() }, Modifier.fillMaxWidth(), label = { Text("Pairing code") },
            placeholder = { Text("AB-CD-EF-GH-JK-LM-NP-QR") }, singleLine = true)
        OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), label = { Text("Name for this phone") }, singleLine = true)
        HorizontalDivider()
        OutlinedTextField(password, { password = it }, Modifier.fillMaxWidth(), label = { Text("Password") }, singleLine = true,
            visualTransformation = PasswordVisualTransformation(), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password))
        OutlinedTextField(totp, { totp = it.filter(Char::isLetterOrDigit) }, Modifier.fillMaxWidth(), label = { Text("Authenticator code (or recovery code)") },
            singleLine = true, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
        vm.formError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        Button(
            onClick = { vm.pair(address, code, name, password, totp, onPaired) },
            enabled = !vm.formBusy && address.isNotBlank() && code.isNotBlank() && name.isNotBlank() && password.isNotEmpty() && totp.isNotEmpty(),
            modifier = Modifier.fillMaxWidth(),
        ) { Text(if (vm.formBusy) "Pairing…" else "Pair") }
        Text("This phone stays signed in for 90 days. It holds no fleet secrets: remove it from the dashboard's Phones tab if you lose it.",
            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
fun RenewScreen(vm: AppViewModel) {
    var password by remember { mutableStateOf("") }
    var totp by remember { mutableStateOf("") }
    BackHandler { vm.screen = Screen.Home }
    FormScaffold("Sign in again", back = { vm.screen = Screen.Home }) {
        TailscaleHint(vm)
        Text(vm.formError ?: "Your sign-in on this phone expired.", style = MaterialTheme.typography.bodyMedium)
        OutlinedTextField(password, { password = it }, Modifier.fillMaxWidth(), label = { Text("Password") }, singleLine = true,
            visualTransformation = PasswordVisualTransformation(), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password))
        OutlinedTextField(totp, { totp = it.filter(Char::isLetterOrDigit) }, Modifier.fillMaxWidth(), label = { Text("Authenticator code") },
            singleLine = true, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
        Button(
            onClick = { vm.renew(password, totp) },
            enabled = !vm.formBusy && password.isNotEmpty() && totp.isNotEmpty(),
            modifier = Modifier.fillMaxWidth(),
        ) { Text(if (vm.formBusy) "Signing in…" else "Sign in for 90 days") }
    }
}

// ---- home ----------------------------------------------------------------

@Composable
private fun Dot(color: Color) = Box(Modifier.size(10.dp).background(color, CircleShape))

private fun statusColor(d: Device) = when {
    !d.online -> Bad
    d.severity == 2 -> Bad
    d.severity == 1 -> Warn
    else -> Ok
}

private fun pct(v: Double?) = v?.let { "${it.roundToInt()}%" } ?: "—"

@Composable
fun HomeScreen(vm: AppViewModel, noScreenLock: Boolean) {
    val snack = remember { SnackbarHostState() }
    LaunchedEffect(vm.message) {
        vm.message?.let { snack.showSnackbar(it); vm.message = null }
    }
    AskNotificationPermission(vm)
    var confirm by remember { mutableStateOf<Pair<Device, String>?>(null) }
    val devices = vm.devices.sortedWith(compareByDescending<Device> { it.severity }.thenBy { it.name.lowercase() })
    Scaffold(
        topBar = {
            TopAppBar(
                title = {
                    Column {
                        Text("Spudshell")
                        Text(
                            "${devices.count { it.online }} of ${devices.size} online · " + if (vm.updatedAt > 0) ago(vm.updatedAt / 1000) else "never updated",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                },
                actions = {
                    IconButton(onClick = { vm.screen = Screen.Activity }) { Icon(Icons.Default.History, "Activity") }
                    IconButton(onClick = { vm.screen = Screen.Settings }) { Icon(Icons.Default.Settings, "Settings") }
                },
            )
        },
        snackbarHost = { SnackbarHost(snack) },
    ) { pad ->
        PullToRefreshBox(isRefreshing = vm.refreshing, onRefresh = vm::refresh, modifier = Modifier.padding(pad).fillMaxSize()) {
            LazyColumn(
                Modifier.fillMaxSize(),
                contentPadding = PaddingValues(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                if (!vm.vpnUp) item { TailscaleBanner(vm) }
                if (noScreenLock) item { Notice("This phone has no screen lock, so the app can't ask for your fingerprint or PIN. Set one in Android settings.") }
                val daysLeft = (vm.expiresAt - System.currentTimeMillis() / 1000) / 86400
                if (vm.expiresAt > 0 && daysLeft < 7) item {
                    Notice("Your sign-in expires in ${plural(daysLeft)}.", action = "Renew") { vm.screen = Screen.Renew }
                }
                vm.error?.let { item { Notice(it) } }
                items(devices, key = { it.id }) { d ->
                    DeviceCard(
                        d,
                        busy = vm.busy[d.id],
                        onWake = { vm.wake(d) },
                        onShutdown = { confirm = d to "shutdown" },
                        onReboot = { confirm = d to "reboot" },
                        onDetails = { vm.openDetail(d) },
                    )
                }
            }
        }
    }
    confirm?.let { (d, action) ->
        AlertDialog(
            onDismissRequest = { confirm = null },
            title = { Text(if (action == "shutdown") "Shut down ${d.name}?" else "Reboot ${d.name}?") },
            text = {
                Text(when {
                    action == "reboot" -> "Alerts are paused for 15 minutes while it restarts."
                    d.wol -> "You can wake it again from here."
                    else -> "Wake-on-LAN is off for this device: you'll need its power button to turn it on."
                })
            },
            confirmButton = {
                TextButton(onClick = {
                    if (action == "shutdown") vm.shutdown(d) else vm.reboot(d)
                    confirm = null
                }) { Text(if (action == "shutdown") "Shut down" else "Reboot") }
            },
            dismissButton = { TextButton(onClick = { confirm = null }) { Text("Cancel") } },
        )
    }
    vm.detail?.let { DetailSheet(vm, it) }
}

private fun plural(days: Long) = when {
    days <= 0 -> "less than a day"
    days == 1L -> "1 day"
    else -> "$days days"
}

@Composable
private fun AskNotificationPermission(vm: AppViewModel) {
    if (Build.VERSION.SDK_INT < 33 || !vm.fleet.store.notify) return
    val ctx = LocalContext.current
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (!granted) vm.fleet.store.notify = false
    }
    LaunchedEffect(Unit) {
        if (ctx.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            launcher.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }
}

@Composable
private fun Notice(text: String, action: String? = null, onAction: () -> Unit = {}) {
    Card(colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.secondaryContainer)) {
        Row(Modifier.padding(12.dp).fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text(text, Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium)
            if (action != null) TextButton(onClick = onAction) { Text(action) }
        }
    }
}

@Composable
private fun DeviceCard(
    d: Device,
    busy: String?,
    onWake: () -> Unit,
    onShutdown: () -> Unit,
    onReboot: () -> Unit,
    onDetails: () -> Unit,
) {
    var menu by remember { mutableStateOf(false) }
    Card(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Dot(statusColor(d))
                Spacer(Modifier.width(10.dp))
                Text(d.name, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold,
                    maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                if (d.online && d.tempMax != null) {
                    Text("${d.tempMax.roundToInt()}°C", style = MaterialTheme.typography.titleSmall,
                        color = if (d.tempMax >= 85) Bad else if (d.tempMax >= 75) Warn else MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            if (d.online) {
                Text("CPU ${pct(d.cpu)} · Mem ${pct(d.memory)} · Disk ${pct(d.disk)}",
                    style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                val problems = d.problems()
                if (problems.isNotEmpty()) {
                    Text(problems.joinToString(" · "), style = MaterialTheme.typography.bodyMedium,
                        color = if (d.severity == 2) Bad else Warn)
                }
            } else {
                Text("${d.reachability.replaceFirstChar { it.uppercase() }} · last seen ${ago(d.lastSeenAt)}",
                    style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                when {
                    busy != null -> {
                        CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                        Text(busy, style = MaterialTheme.typography.bodyMedium)
                    }
                    d.online -> OutlinedButton(
                        onClick = onShutdown,
                        colors = ButtonDefaults.outlinedButtonColors(contentColor = Bad),
                    ) {
                        Icon(Icons.Default.PowerSettingsNew, null, Modifier.size(18.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("Shut down")
                    }
                    d.wol -> Button(onClick = onWake) {
                        Icon(Icons.Default.PowerSettingsNew, null, Modifier.size(18.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("Wake")
                    }
                    else -> Text("Wake-on-LAN is off", style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Spacer(Modifier.weight(1f))
                Box {
                    IconButton(onClick = { menu = true }) { Icon(Icons.Default.MoreVert, "${d.name} actions") }
                    DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                        DropdownMenuItem(text = { Text("View") }, onClick = { menu = false; onDetails() })
                        if (d.online) DropdownMenuItem(text = { Text("Reboot") }, onClick = { menu = false; onReboot() })
                    }
                }
            }
        }
    }
}

@Composable
private fun DetailSheet(vm: AppViewModel, d: Device) {
    ModalBottomSheet(onDismissRequest = vm::closeDetail) {
        Column(
            Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 20.dp).padding(bottom = 32.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Dot(statusColor(d))
                Spacer(Modifier.width(10.dp))
                Text(d.name, style = MaterialTheme.typography.titleLarge)
            }
            Spec("Status", if (d.online) "Online" else "${d.reachability} · last seen ${ago(d.lastSeenAt)}")
            d.os?.let { Spec("OS", it) }
            d.uptimeSeconds?.takeIf { d.online }?.let { Spec("Up", upFor(it)) }
            if (d.online) {
                Spec("CPU / memory / disk", "${pct(d.cpu)} / ${pct(d.memory)} / ${pct(d.disk)}")
                d.tempMax?.let { Spec("Hottest sensor", "${it.roundToInt()}°C") }
                d.failedUnits?.let { Spec("Failed units", "$it") }
                d.containersDown?.let { Spec("Containers down", "$it") }
                d.pendingUpdates?.let { Spec("Updates pending", "$it") }
                if (d.rebootRequired == true) Spec("Reboot", "required")
            }
            if (d.online) {
                HorizontalDivider()
                Text("Alerts firing", style = MaterialTheme.typography.titleSmall)
                when (val inc = vm.detailIncidents) {
                    null -> if (vm.detailError == null) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                    else -> if (inc.isEmpty()) Text("None", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    else inc.forEach { i ->
                        Text("${if (i.severity == "critical") "●" else "○"} ${i.message}",
                            color = if (i.severity == "critical") Bad else Warn, style = MaterialTheme.typography.bodyMedium)
                    }
                }
                HorizontalDivider()
                Text("Warnings and errors, last 24 h", style = MaterialTheme.typography.titleSmall)
                when (val logs = vm.detailLogs) {
                    null -> OutlinedButton(onClick = vm::loadLogs, enabled = !vm.detailLogsLoading) {
                        Text(if (vm.detailLogsLoading) "Loading…" else "Load recent logs")
                    }
                    else -> if (logs.isEmpty()) Text("None", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    else logs.forEach { l ->
                        Column {
                            Text("${ago(l.ts)} · ${l.source}${l.level?.let { " · $it" } ?: ""}",
                                style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            Text(l.message, style = MaterialTheme.typography.bodySmall, fontFamily = FontFamily.Monospace, maxLines = 4,
                                overflow = TextOverflow.Ellipsis)
                        }
                    }
                }
                Text("Logs are read from the device and not saved on this phone.",
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            vm.detailError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        }
    }
}

private fun upFor(s: Long) = when {
    s < 3600 -> "${s / 60} min"
    s < 86400 -> "${s / 3600} h"
    else -> "${s / 86400} days"
}

@Composable
private fun Spec(k: String, v: String) {
    Row(Modifier.fillMaxWidth()) {
        Text(k, Modifier.weight(1f), color = MaterialTheme.colorScheme.onSurfaceVariant, style = MaterialTheme.typography.bodyMedium)
        Text(v, style = MaterialTheme.typography.bodyMedium)
    }
}

// ---- settings and activity --------------------------------------------

@Composable
fun SettingsScreen(vm: AppViewModel) {
    BackHandler { vm.screen = Screen.Home }
    val store = vm.fleet.store
    var notify by remember { mutableStateOf(store.notify) }
    var confirmUnpair by remember { mutableStateOf(false) }
    val devices = vm.devices
    FormScaffold("Settings", back = { vm.screen = Screen.Home }) {
        Text("Sign-in", style = MaterialTheme.typography.titleSmall)
        Text("Signed in as ${vm.phoneName} until ${DateFormat.getDateInstance().format(Date(vm.expiresAt * 1000))}.",
            style = MaterialTheme.typography.bodyMedium)
        OutlinedButton(onClick = { vm.formError = null; vm.screen = Screen.Renew }) { Text("Renew for 90 days now") }
        HorizontalDivider()
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text("Alert notifications", style = MaterialTheme.typography.titleSmall)
                Text("Checked about every 15 minutes in the background.", style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            Switch(notify, { notify = it; store.notify = it })
        }
        HorizontalDivider()
        Text("Quick Settings tiles", style = MaterialTheme.typography.titleSmall)
        Text("Add the Spudshell tiles from your Quick Settings edit screen, then pick a device for each. Tap wakes an off device and shuts down an on one.",
            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        for (slot in 1..3) {
            DevicePicker("Tile $slot", devices, store.tileDevice(slot), noneLabel = "Not set") { store.setTileDevice(slot, it) }
        }
        HorizontalDivider()
        Text("Wake-on-LAN relay", style = MaterialTheme.typography.titleSmall)
        Text("An awake device on the same network sends the wake packet. Automatic picks one on the sleeping device's subnet.",
            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        DevicePicker("Relay", devices, store.relay, noneLabel = "Automatic") { store.relay = it }
        HorizontalDivider()
        OutlinedButton(onClick = { confirmUnpair = true }, colors = ButtonDefaults.outlinedButtonColors(contentColor = Bad)) {
            Text("Remove this phone from the fleet")
        }
    }
    if (confirmUnpair) {
        AlertDialog(
            onDismissRequest = { confirmUnpair = false },
            title = { Text("Remove this phone?") },
            text = { Text("It's signed out on every device and its key is deleted. To use it again, pair it with a new code.") },
            confirmButton = { TextButton(onClick = { confirmUnpair = false; vm.unpair() }) { Text("Remove") } },
            dismissButton = { TextButton(onClick = { confirmUnpair = false }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun DevicePicker(label: String, devices: List<Device>, selected: String?, noneLabel: String, onPick: (String?) -> Unit) {
    var open by remember { mutableStateOf(false) }
    var current by remember { mutableStateOf(selected) }
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text(label, Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium)
        Box {
            OutlinedButton(onClick = { open = true }) {
                Text(devices.firstOrNull { it.id == current }?.name ?: noneLabel)
            }
            DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
                DropdownMenuItem(text = { Text(noneLabel) }, onClick = { current = null; onPick(null); open = false })
                devices.forEach { d ->
                    DropdownMenuItem(text = { Text(d.name) }, onClick = { current = d.id; onPick(d.id); open = false })
                }
            }
        }
    }
}

@Composable
fun ActivityScreen(vm: AppViewModel) {
    BackHandler { vm.screen = Screen.Home }
    val events = remember { mutableStateOf<List<Event>>(emptyList()) }
    LaunchedEffect(Unit) { events.value = vm.fleet.log.recent() }
    Scaffold(topBar = {
        TopAppBar(
            title = { Text("Activity on this phone") },
            navigationIcon = { IconButton(onClick = { vm.screen = Screen.Home }) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "Back") } },
        )
    }) { pad ->
        LazyColumn(Modifier.padding(pad).fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            if (events.value.isEmpty()) item { Text("Nothing yet.", color = MaterialTheme.colorScheme.onSurfaceVariant) }
            items(events.value) { e ->
                Column {
                    Text("${ago(e.ts)} · ${e.kind}${if (e.device.isNotEmpty()) " · ${e.device}" else ""}",
                        style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(e.text, style = MaterialTheme.typography.bodyMedium)
                }
            }
            item {
                Spacer(Modifier.height(8.dp))
                Text("Keeps the last 300 entries.", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}
