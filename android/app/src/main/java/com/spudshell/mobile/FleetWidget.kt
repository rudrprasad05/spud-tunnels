package com.spudshell.mobile

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.widget.RemoteViews
import kotlin.math.roundToInt

/**
 * Home-screen widget: each device's status dot, alert count and hottest
 * temperature, from the last snapshot. Tapping it opens the app; tapping the
 * "updated" label refreshes.
 */
class FleetWidget : AppWidgetProvider() {
    override fun onUpdate(ctx: Context, mgr: AppWidgetManager, ids: IntArray) = render(ctx, mgr, ids)

    override fun onReceive(ctx: Context, intent: Intent) {
        super.onReceive(ctx, intent)
        if (intent.action == ACTION_REFRESH) StatusWorker.runOnce(ctx)
    }

    companion object {
        private const val ACTION_REFRESH = "com.spudshell.mobile.WIDGET_REFRESH"
        private const val MAX_ROWS = 6

        fun refreshAll(ctx: Context) {
            val mgr = AppWidgetManager.getInstance(ctx)
            render(ctx, mgr, mgr.getAppWidgetIds(ComponentName(ctx, FleetWidget::class.java)))
        }

        private fun render(ctx: Context, mgr: AppWidgetManager, ids: IntArray) {
            if (ids.isEmpty()) return
            val store = Fleet.get(ctx).store
            val devices = store.cachedDevices.sortedWith(compareByDescending<Device> { it.severity }.thenBy { it.name.lowercase() })
            val views = RemoteViews(ctx.packageName, R.layout.widget)
            val online = devices.count { it.online }
            views.setTextViewText(
                R.id.widget_title,
                if (!store.paired) "Spudshell · not paired" else "Spudshell · $online/${devices.size} online",
            )
            views.setTextViewText(R.id.widget_updated, if (store.cachedAt > 0) "↻ " + ago(store.cachedAt / 1000) else "↻")
            views.removeAllViews(R.id.widget_rows)
            for (d in devices.take(MAX_ROWS)) {
                val row = RemoteViews(ctx.packageName, R.layout.widget_row)
                row.setTextViewText(R.id.row_name, d.name)
                row.setTextColor(R.id.row_dot, ctx.getColor(
                    when {
                        !d.online -> R.color.bad
                        d.severity > 0 -> R.color.warn
                        else -> R.color.ok
                    }
                ))
                row.setTextViewText(R.id.row_alerts, if (d.incidents > 0) "⚠ ${d.incidents}" else "")
                row.setTextViewText(R.id.row_temp, when {
                    !d.online -> d.reachability
                    d.tempMax != null -> "${d.tempMax.roundToInt()}°C"
                    else -> ""
                })
                views.addView(R.id.widget_rows, row)
            }
            val open = PendingIntent.getActivity(
                ctx, 0, Intent(ctx, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), PendingIntent.FLAG_IMMUTABLE,
            )
            val refresh = PendingIntent.getBroadcast(
                ctx, 1, Intent(ctx, FleetWidget::class.java).setAction(ACTION_REFRESH), PendingIntent.FLAG_IMMUTABLE,
            )
            views.setOnClickPendingIntent(R.id.widget_root, open)
            views.setOnClickPendingIntent(R.id.widget_updated, refresh)
            mgr.updateAppWidget(ids, views)
        }
    }
}
