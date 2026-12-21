package com.spudshell.mobile

import android.app.Application
import android.app.NotificationChannel
import android.app.NotificationManager

class App : Application() {
    override fun onCreate() {
        super.onCreate()
        getSystemService(NotificationManager::class.java).apply {
            createNotificationChannel(NotificationChannel(CH_ALERTS, "Alerts", NotificationManager.IMPORTANCE_HIGH).apply {
                description = "A device went offline or has new alerts"
            })
            createNotificationChannel(NotificationChannel(CH_ACCOUNT, "Sign-in", NotificationManager.IMPORTANCE_DEFAULT).apply {
                description = "This phone needs you to sign in again"
            })
        }
        StatusWorker.schedule(this)
    }

    companion object {
        const val CH_ALERTS = "alerts"
        const val CH_ACCOUNT = "account"
    }
}
