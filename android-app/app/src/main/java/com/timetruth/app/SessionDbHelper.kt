package com.timetruth.app

import android.content.ContentValues
import android.content.Context
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper
import java.util.Calendar

data class LocalSession(
    val id: String,
    val target: String,
    val label: String,
    val app: String,
    val domain: String,
    val title: String,
    val startMs: Long,
    val endMs: Long,
    val durationSec: Long,
    val source: String,
    val isBurn: Boolean,
    val syncedEndMs: Long = 0L
)

data class TodayMobileSummary(
    val totalBurnSec: Long,
    val totalTrackedSec: Long,
    val topBurnTargets: List<Pair<String, Long>>,
    val pendingSyncCount: Int
)

class SessionDbHelper(context: Context) : SQLiteOpenHelper(context, "timetruth.db", null, 1) {

    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL(
            """
            CREATE TABLE sessions (
                id TEXT PRIMARY KEY,
                target TEXT NOT NULL,
                label TEXT NOT NULL,
                app TEXT NOT NULL,
                domain TEXT NOT NULL,
                title TEXT NOT NULL,
                start_ms INTEGER NOT NULL,
                end_ms INTEGER NOT NULL,
                duration_sec INTEGER NOT NULL,
                source TEXT NOT NULL,
                is_burn INTEGER NOT NULL,
                synced_end_ms INTEGER NOT NULL DEFAULT 0
            )
            """.trimIndent()
        )
        db.execSQL("CREATE INDEX idx_sessions_end_ms ON sessions(end_ms)")
        db.execSQL("CREATE INDEX idx_sessions_sync ON sessions(synced_end_ms, end_ms)")
    }

    override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) {
        // Schema v1
    }

    @Synchronized
    fun upsertSession(session: LocalSession) {
        val db = writableDatabase
        var existingSyncedEnd = 0L
        db.rawQuery("SELECT synced_end_ms FROM sessions WHERE id = ?", arrayOf(session.id)).use { c ->
            if (c.moveToFirst()) {
                existingSyncedEnd = c.getLong(0)
            }
        }
        val cv = ContentValues().apply {
            put("id", session.id)
            put("target", session.target)
            put("label", session.label)
            put("app", session.app)
            put("domain", session.domain)
            put("title", session.title)
            put("start_ms", session.startMs)
            put("end_ms", session.endMs)
            put("duration_sec", session.durationSec)
            put("source", session.source)
            put("is_burn", if (session.isBurn) 1 else 0)
            put("synced_end_ms", existingSyncedEnd)
        }
        db.insertWithOnConflict("sessions", null, cv, SQLiteDatabase.CONFLICT_REPLACE)
    }

    @Synchronized
    fun getUnsyncedSessions(limit: Int = 100): List<LocalSession> {
        val db = readableDatabase
        val out = mutableListOf<LocalSession>()
        db.rawQuery(
            """
            SELECT id, target, label, app, domain, title, start_ms, end_ms, duration_sec, source, is_burn, synced_end_ms
            FROM sessions
            WHERE end_ms > synced_end_ms
            ORDER BY start_ms ASC
            LIMIT ?
            """.trimIndent(),
            arrayOf(limit.toString())
        ).use { c ->
            while (c.moveToNext()) {
                out.add(
                    LocalSession(
                        id = c.getString(0),
                        target = c.getString(1),
                        label = c.getString(2),
                        app = c.getString(3),
                        domain = c.getString(4),
                        title = c.getString(5),
                        startMs = c.getLong(6),
                        endMs = c.getLong(7),
                        durationSec = c.getLong(8),
                        source = c.getString(9),
                        isBurn = c.getInt(10) == 1,
                        syncedEndMs = c.getLong(11)
                    )
                )
            }
        }
        return out
    }

    @Synchronized
    fun markSynced(items: List<Pair<String, Long>>) {
        if (items.isEmpty()) return
        val db = writableDatabase
        db.beginTransaction()
        try {
            val stmt = db.compileStatement("UPDATE sessions SET synced_end_ms = MAX(synced_end_ms, ?) WHERE id = ?")
            for ((id, endMs) in items) {
                stmt.clearBindings()
                stmt.bindLong(1, endMs)
                stmt.bindString(2, id)
                stmt.executeUpdateDelete()
            }
            db.setTransactionSuccessful()
        } finally {
            db.endTransaction()
        }
    }

    @Synchronized
    fun getTodayMobileSummary(): TodayMobileSummary {
        val cal = Calendar.getInstance().apply {
            set(Calendar.HOUR_OF_DAY, 0)
            set(Calendar.MINUTE, 0)
            set(Calendar.SECOND, 0)
            set(Calendar.MILLISECOND, 0)
        }
        val dayStart = cal.timeInMillis
        val dayEnd = dayStart + 24L * 3600L * 1000L
        val db = readableDatabase

        var totalBurnSec = 0L
        var totalTrackedSec = 0L
        val burnByLabel = linkedMapOf<String, Long>()

        db.rawQuery(
            """
            SELECT label, start_ms, end_ms, is_burn
            FROM sessions
            WHERE end_ms > ? AND start_ms < ?
            """.trimIndent(),
            arrayOf(dayStart.toString(), dayEnd.toString())
        ).use { c ->
            while (c.moveToNext()) {
                val label = c.getString(0)
                val s = maxOf(c.getLong(1), dayStart)
                val e = minOf(c.getLong(2), dayEnd)
                if (e <= s) continue
                val sec = maxOf(1L, (e - s) / 1000L)
                totalTrackedSec += sec
                if (c.getInt(3) == 1) {
                    totalBurnSec += sec
                    burnByLabel[label] = (burnByLabel[label] ?: 0L) + sec
                }
            }
        }

        var pending = 0
        db.rawQuery("SELECT COUNT(*) FROM sessions WHERE end_ms > synced_end_ms", null).use { c ->
            if (c.moveToFirst()) pending = c.getInt(0)
        }

        val sorted = burnByLabel.entries
            .sortedByDescending { it.value }
            .take(6)
            .map { Pair(it.key, it.value) }

        return TodayMobileSummary(
            totalBurnSec = totalBurnSec,
            totalTrackedSec = totalTrackedSec,
            topBurnTargets = sorted,
            pendingSyncCount = pending
        )
    }

    @Synchronized
    fun pruneOldSynced(keepDays: Int = 45) {
        val cutoff = System.currentTimeMillis() - keepDays.toLong() * 24L * 3600L * 1000L
        writableDatabase.delete("sessions", "end_ms < ? AND synced_end_ms >= end_ms", arrayOf(cutoff.toString()))
    }
}
