package com.spudshell.mobile

import android.content.ContentValues
import android.content.Context
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper

data class Event(val ts: Long, val kind: String, val device: String, val text: String)

/**
 * A short local history: actions taken from this phone and alerts it noticed.
 * Capped at [KEEP] rows, so it stays a few tens of kilobytes. Detailed logs
 * stay on the devices and are fetched on demand, never stored here.
 */
class EventLog(ctx: Context) : SQLiteOpenHelper(ctx, "events.db", null, 1) {
    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL("CREATE TABLE events (id INTEGER PRIMARY KEY AUTOINCREMENT, ts INTEGER NOT NULL, kind TEXT NOT NULL, device TEXT NOT NULL, text TEXT NOT NULL)")
    }

    override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) {}

    fun add(kind: String, device: String, text: String) {
        writableDatabase.apply {
            insert("events", null, ContentValues().apply {
                put("ts", System.currentTimeMillis() / 1000)
                put("kind", kind)
                put("device", device)
                put("text", text)
            })
            execSQL("DELETE FROM events WHERE id NOT IN (SELECT id FROM events ORDER BY id DESC LIMIT $KEEP)")
        }
    }

    fun recent(limit: Int = 100): List<Event> =
        readableDatabase.rawQuery("SELECT ts, kind, device, text FROM events ORDER BY id DESC LIMIT ?", arrayOf(limit.toString())).use { c ->
            buildList { while (c.moveToNext()) add(Event(c.getLong(0), c.getString(1), c.getString(2), c.getString(3))) }
        }

    fun clear() = writableDatabase.execSQL("DELETE FROM events")

    companion object {
        const val KEEP = 300
    }
}
