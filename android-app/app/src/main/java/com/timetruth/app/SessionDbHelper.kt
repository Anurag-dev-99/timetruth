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
    val subDetail: String = "",
    val title: String = "",
    val startMs: Long,
    val endMs: Long,
    val durationSec: Long,
    val source: String,
    val isBurn: Boolean,
    val shortIds: List<String> = emptyList(),
    val shortsCount: Int = 0,
    val syncedEndMs: Long = 0L
)

data class TodayMobileSummary(
    val totalBurnSec: Long,
    val yesterdayBurnSec: Long,
    val totalTrackedSec: Long,
    val shortsCount: Int,
    val burnPickups: Int,
    val longestBingeSec: Long,
    val longestBingeLabel: String,
    val topBurnTargets: List<Pair<String, Long>>,
    val topSubreddits: List<Pair<String, Long>>,
    val recentBurnSessions: List<LocalSession>,
    val pendingSyncCount: Int
)

class SessionDbHelper(context: Context) : SQLiteOpenHelper(context, "timetruth.db", null, 2) {

    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL(
            """
            CREATE TABLE sessions (
                id TEXT PRIMARY KEY,
                target TEXT NOT NULL,
                label TEXT NOT NULL,
                app TEXT NOT NULL,
                domain TEXT NOT NULL,
                sub_detail TEXT NOT NULL DEFAULT '',
                title TEXT NOT NULL,
                start_ms INTEGER NOT NULL,
                end_ms INTEGER NOT NULL,
                duration_sec INTEGER NOT NULL,
                source TEXT NOT NULL,
                is_burn INTEGER NOT NULL,
                short_ids TEXT NOT NULL DEFAULT '',
                shorts_count INTEGER NOT NULL DEFAULT 0,
                synced_end_ms INTEGER NOT NULL DEFAULT 0
            )
            """.trimIndent()
        )
        db.execSQL("CREATE INDEX idx_sessions_end_ms ON sessions(end_ms)")
        db.execSQL("CREATE INDEX idx_sessions_sync ON sessions(synced_end_ms, end_ms)")
    }

    override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) {
        if (oldVersion < 2) {
            try { db.execSQL("ALTER TABLE sessions ADD COLUMN sub_detail TEXT NOT NULL DEFAULT ''") } catch (_: Exception) {}
            try { db.execSQL("ALTER TABLE sessions ADD COLUMN short_ids TEXT NOT NULL DEFAULT ''") } catch (_: Exception) {}
            try { db.execSQL("ALTER TABLE sessions ADD COLUMN shorts_count INTEGER NOT NULL DEFAULT 0") } catch (_: Exception) {}
        }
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
        val joinedShorts = session.shortIds.distinct().take(300).joinToString(",")
        val effShortsCount = maxOf(session.shortsCount, session.shortIds.distinct().size)

        val cv = ContentValues().apply {
            put("id", session.id)
            put("target", session.target)
            put("label", session.label)
            put("app", session.app)
            put("domain", session.domain)
            put("sub_detail", session.subDetail)
            put("title", session.title)
            put("start_ms", session.startMs)
            put("end_ms", session.endMs)
            put("duration_sec", session.durationSec)
            put("source", session.source)
            put("is_burn", if (session.isBurn) 1 else 0)
            put("short_ids", joinedShorts)
            put("shorts_count", effShortsCount)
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
            SELECT id, target, label, app, domain, sub_detail, title, start_ms, end_ms, duration_sec, source, is_burn, short_ids, shorts_count, synced_end_ms
            FROM sessions
            WHERE end_ms > synced_end_ms
            ORDER BY start_ms ASC
            LIMIT ?
            """.trimIndent(),
            arrayOf(limit.toString())
        ).use { c ->
            while (c.moveToNext()) {
                val idsStr = c.getString(12).orEmpty()
                val ids = if (idsStr.isBlank()) emptyList() else idsStr.split(',').filter { it.isNotBlank() }
                out.add(
                    LocalSession(
                        id = c.getString(0),
                        target = c.getString(1),
                        label = c.getString(2),
                        app = c.getString(3),
                        domain = c.getString(4),
                        subDetail = c.getString(5).orEmpty(),
                        title = c.getString(6).orEmpty(),
                        startMs = c.getLong(7),
                        endMs = c.getLong(8),
                        durationSec = c.getLong(9),
                        source = c.getString(10),
                        isBurn = c.getInt(11) == 1,
                        shortIds = ids,
                        shortsCount = c.getInt(13),
                        syncedEndMs = c.getLong(14)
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
        val yestStart = dayStart - 24L * 3600L * 1000L
        val db = readableDatabase

        var totalBurnSec = 0L
        var totalTrackedSec = 0L
        val burnByLabel = linkedMapOf<String, Long>()
        val subByName = linkedMapOf<String, Long>()
        val shortIdSet = linkedSetOf<String>()
        var extraShorts = 0
        val burnSessions = mutableListOf<LocalSession>()

        db.rawQuery(
            """
            SELECT id, target, label, app, domain, sub_detail, title, start_ms, end_ms, source, is_burn, short_ids, shorts_count
            FROM sessions
            WHERE end_ms > ? AND start_ms < ?
            ORDER BY start_ms ASC
            """.trimIndent(),
            arrayOf(dayStart.toString(), dayEnd.toString())
        ).use { c ->
            while (c.moveToNext()) {
                val id = c.getString(0)
                val target = c.getString(1)
                val label = c.getString(2)
                val app = c.getString(3)
                val domain = c.getString(4)
                val subDetail = c.getString(5).orEmpty()
                val title = c.getString(6).orEmpty()
                val s = maxOf(c.getLong(7), dayStart)
                val e = minOf(c.getLong(8), dayEnd)
                val source = c.getString(9)
                val isBurn = c.getInt(10) == 1
                val idsStr = c.getString(11).orEmpty()
                val sCnt = c.getInt(12)
                if (e <= s) continue
                val sec = maxOf(1L, (e - s) / 1000L)
                totalTrackedSec += sec

                val ids = if (idsStr.isBlank()) emptyList() else idsStr.split(',').filter { it.isNotBlank() }
                if (target == "youtube_shorts") {
                    if (ids.isNotEmpty()) shortIdSet.addAll(ids) else extraShorts += sCnt
                }
                if (target == "reddit") {
                    val sub = subDetail.ifBlank { "Home Feed" }
                    subByName[sub] = (subByName[sub] ?: 0L) + sec
                }
                if (isBurn) {
                    totalBurnSec += sec
                    burnByLabel[label] = (burnByLabel[label] ?: 0L) + sec
                    burnSessions.add(
                        LocalSession(
                            id = id, target = target, label = label, app = app, domain = domain,
                            subDetail = subDetail, title = title, startMs = s, endMs = e,
                            durationSec = sec, source = source, isBurn = true, shortIds = ids, shortsCount = maxOf(sCnt, ids.size)
                        )
                    )
                }
            }
        }

        // Yesterday mobile burn for offline delta
        var yestBurnSec = 0L
        db.rawQuery(
            "SELECT start_ms, end_ms FROM sessions WHERE is_burn = 1 AND end_ms > ? AND start_ms < ?",
            arrayOf(yestStart.toString(), dayStart.toString())
        ).use { c ->
            while (c.moveToNext()) {
                val s = maxOf(c.getLong(0), yestStart)
                val e = minOf(c.getLong(1), dayStart)
                if (e > s) yestBurnSec += maxOf(1L, (e - s) / 1000L)
            }
        }

        // Pickups & longest binge
        var pickups = 0
        var lastEnd = -1L
        var curStart = 0L
        var curEnd = 0L
        var longestSec = 0L
        var longestLbl = ""
        val bingeLabelDur = mutableMapOf<String, Long>()
        for (sess in burnSessions) {
            if (lastEnd < 0L || (sess.startMs - lastEnd) > 30_000L) pickups++
            if (sess.endMs > lastEnd) lastEnd = sess.endMs

            if (curStart == 0L) {
                curStart = sess.startMs
                curEnd = sess.endMs
                bingeLabelDur[sess.label] = sess.durationSec
            } else if (sess.startMs <= curEnd + 45_000L) {
                curEnd = maxOf(curEnd, sess.endMs)
                bingeLabelDur[sess.label] = (bingeLabelDur[sess.label] ?: 0L) + sess.durationSec
            } else {
                val bSec = maxOf(1L, (curEnd - curStart) / 1000L)
                if (bSec > longestSec) {
                    longestSec = bSec
                    longestLbl = bingeLabelDur.maxByOrNull { it.value }?.key ?: ""
                }
                curStart = sess.startMs
                curEnd = sess.endMs
                bingeLabelDur.clear()
                bingeLabelDur[sess.label] = sess.durationSec
            }
        }
        if (curStart > 0L) {
            val bSec = maxOf(1L, (curEnd - curStart) / 1000L)
            if (bSec > longestSec) {
                longestSec = bSec
                longestLbl = bingeLabelDur.maxByOrNull { it.value }?.key ?: ""
            }
        }

        var pending = 0
        db.rawQuery("SELECT COUNT(*) FROM sessions WHERE end_ms > synced_end_ms", null).use { c ->
            if (c.moveToFirst()) pending = c.getInt(0)
        }

        return TodayMobileSummary(
            totalBurnSec = totalBurnSec,
            yesterdayBurnSec = yestBurnSec,
            totalTrackedSec = totalTrackedSec,
            shortsCount = shortIdSet.size + extraShorts,
            burnPickups = pickups,
            longestBingeSec = longestSec,
            longestBingeLabel = longestLbl,
            topBurnTargets = burnByLabel.entries.sortedByDescending { it.value }.take(8).map { Pair(it.key, it.value) },
            topSubreddits = subByName.entries.sortedByDescending { it.value }.take(6).map { Pair(it.key, it.value) },
            recentBurnSessions = burnSessions.sortedByDescending { it.endMs }.take(15),
            pendingSyncCount = pending
        )
    }

    @Synchronized
    fun pruneOldSynced(keepDays: Int = 45) {
        val cutoff = System.currentTimeMillis() - keepDays.toLong() * 24L * 3600L * 1000L
        writableDatabase.delete("sessions", "end_ms < ? AND synced_end_ms >= end_ms", arrayOf(cutoff.toString()))
    }
}
