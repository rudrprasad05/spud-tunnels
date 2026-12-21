package com.spudshell.mobile

import android.app.AlertDialog
import android.app.PendingIntent
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.graphics.drawable.Icon
import android.os.Build
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import android.widget.Toast
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch

/**
 * A Quick Settings tile bound to one device (chosen in the app's settings).
 * Online: tap to shut it down, after a confirmation. Offline: tap to wake it.
 * Both need the phone unlocked first.
 */
abstract class SlotTile(private val slot: Int) : TileService() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private val fleet get() = Fleet.get(this)

    private fun device(): Device? = fleet.store.tileDevice(slot)?.let { id -> fleet.store.cachedDevices.firstOrNull { it.id == id } }

    override fun onStartListening() {
        super.onStartListening()
        render(device(), null)
        // The snapshot may be minutes old: refresh while the shade is open.
        if (fleet.store.tileDevice(slot) != null) scope.launch {
            runCatching { fleet.devices() }
            render(device(), null)
        }
    }

    private fun render(d: Device?, busy: String?) {
        val t = qsTile ?: return
        t.icon = Icon.createWithResource(this, R.drawable.ic_tile)
        when {
            fleet.store.tileDevice(slot) == null || !fleet.store.paired -> {
                t.label = "Spudshell $slot"
                t.subtitle = "Tap to choose a device"
                t.state = Tile.STATE_INACTIVE
            }
            d == null -> {
                t.label = "Spudshell $slot"
                t.subtitle = "Unknown device"
                t.state = Tile.STATE_UNAVAILABLE
            }
            else -> {
                t.label = d.name
                t.subtitle = busy ?: when {
                    d.online -> d.tempMax?.let { "On · ${it.toInt()}°C" } ?: "On"
                    d.wol -> "Off · tap to wake"
                    else -> d.reachability.replaceFirstChar { it.uppercase() }
                }
                t.state = if (d.online) Tile.STATE_ACTIVE else if (d.wol) Tile.STATE_INACTIVE else Tile.STATE_UNAVAILABLE
            }
        }
        t.updateTile()
    }

    override fun onClick() {
        super.onClick()
        val d = device()
        if (d == null || !fleet.store.paired) {
            openApp()
            return
        }
        unlockAndRun {
            if (d.online) {
                showDialog(
                    AlertDialog.Builder(this, android.R.style.Theme_DeviceDefault_Dialog_Alert)
                        .setTitle("Shut down ${d.name}?")
                        .setMessage(if (d.wol) "Wake it again from this tile." else "Wake-on-LAN is off for this device: you'll need its power button to turn it on.")
                        .setPositiveButton("Shut down") { _, _ -> act(d, "Shutting down…") { fleet.power(d, "shutdown") } }
                        .setNegativeButton("Cancel", null)
                        .create()
                )
            } else if (d.wol) {
                act(d, "Waking…") { fleet.wake(d) }
            } else {
                Toast.makeText(this, "Wake-on-LAN is off for ${d.name}", Toast.LENGTH_SHORT).show()
            }
        }
    }

    private fun act(d: Device, busy: String, block: suspend () -> String) {
        render(d, busy)
        scope.launch {
            val msg = runCatching { block() }.fold({ it }, { it.message ?: "Failed" })
            Toast.makeText(this@SlotTile, msg, Toast.LENGTH_LONG).show()
            runCatching { fleet.devices() }
            render(device(), null)
        }
    }

    private fun openApp() {
        val i = Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        if (Build.VERSION.SDK_INT >= 34) {
            startActivityAndCollapse(PendingIntent.getActivity(this, slot, i, PendingIntent.FLAG_IMMUTABLE))
        } else {
            @Suppress("DEPRECATION", "StartActivityAndCollapseDeprecated")
            startActivityAndCollapse(i)
        }
    }

    override fun onDestroy() {
        scope.cancel()
        super.onDestroy()
    }

    companion object {
        fun requestAll(ctx: Context) {
            for (c in listOf(Tile1::class.java, Tile2::class.java, Tile3::class.java)) {
                runCatching { requestListeningState(ctx, ComponentName(ctx, c)) }
            }
        }
    }
}

class Tile1 : SlotTile(1)
class Tile2 : SlotTile(2)
class Tile3 : SlotTile(3)
