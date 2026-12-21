package com.spudshell.mobile

import android.Manifest
import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import org.json.JSONObject
import java.util.concurrent.TimeUnit

/**
 * Background check, about every 15 minutes (Android's floor). Refreshes the
 * widget and tiles, and notifies when a device goes offline or gains alerts.
 * Without a hosted server there is no push, so this is how alerts arrive.
 */
class StatusWorker(ctx: Context, params: WorkerParameters) : CoroutineWorker(ctx, params) {
    override suspend fun doWork(): Result {
        val fleet = Fleet.get(applicationContext)
        if (!fleet.store.paired) return Result.success()
        val devices = try {
            fleet.devices()
        } catch (e: ApiError) {
            if (e.renew || e.revoked) notifyAccount(e.message ?: "Sign in again")
            return Result.success()
        } catch (e: Exception) {
            return Result.success() // off the tailnet: try again next period
        }
        FleetWidget.refreshAll(applicationContext)
        SlotTile.requestAll(applicationContext)
        if (fleet.store.notify) diffAndNotify(fleet, devices)
        return Result.success()
    }

    private fun diffAndNotify(fleet: Fleet, devices: List<Device>) {
        val before = fleet.store.lastSeenState
        val after = JSONObject()
        for (d in devices) {
            after.put(d.id, JSONObject().put("online", d.online).put("alerts", d.incidents))
            val prev = before.optJSONObject(d.id) ?: continue // new device: no baseline yet
            val inMaintenance = d.maintenanceUntil * 1000 > System.currentTimeMillis()
            when {
                prev.optBoolean("online") && !d.online && !inMaintenance ->
                    notify(d, "${d.name} is ${d.reachability}", "Last seen ${ago(d.lastSeenAt)}")
                d.online && d.incidents > prev.optInt("alerts") ->
                    notify(d, "${d.name}: ${plural(d.incidents, "alert")} firing", d.problems().joinToString(" · "))
            }
        }
        fleet.store.lastSeenState = after
    }

    private fun canNotify() = Build.VERSION.SDK_INT < 33 ||
        applicationContext.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED

    private fun notify(d: Device, title: String, text: String) {
        Fleet.get(applicationContext).log.add("alert", d.name, title)
        if (!canNotify()) return
        post(d.id.hashCode(), Notification.Builder(applicationContext, App.CH_ALERTS)
            .setContentTitle(title)
            .setContentText(text)
            .setCategory(Notification.CATEGORY_STATUS))
    }

    private fun notifyAccount(text: String) {
        if (!canNotify()) return
        post(ACCOUNT_ID, Notification.Builder(applicationContext, App.CH_ACCOUNT)
            .setContentTitle("Spudshell needs you to sign in")
            .setContentText(text))
    }

    private fun post(id: Int, b: Notification.Builder) {
        val open = PendingIntent.getActivity(
            applicationContext, 0,
            Intent(applicationContext, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            PendingIntent.FLAG_IMMUTABLE,
        )
        applicationContext.getSystemService(NotificationManager::class.java)
            .notify(id, b.setSmallIcon(R.drawable.ic_tile).setContentIntent(open).setAutoCancel(true).build())
    }

    companion object {
        private const val ACCOUNT_ID = 1
        private val net = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()

        fun schedule(ctx: Context) {
            WorkManager.getInstance(ctx).enqueueUniquePeriodicWork(
                "status",
                ExistingPeriodicWorkPolicy.KEEP,
                PeriodicWorkRequestBuilder<StatusWorker>(15, TimeUnit.MINUTES).setConstraints(net).build(),
            )
        }

        /** Refresh now, e.g. from the widget. */
        fun runOnce(ctx: Context) {
            WorkManager.getInstance(ctx).enqueueUniqueWork(
                "status-now",
                ExistingWorkPolicy.REPLACE,
                OneTimeWorkRequestBuilder<StatusWorker>().setConstraints(net).build(),
            )
        }
    }
}
