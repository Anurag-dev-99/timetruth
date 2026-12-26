package com.timetruth.app

import android.os.Build
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedReader
import java.io.InputStreamReader
import java.net.HttpURLConnection
import java.net.URL

data class PairVerifyResult(
    val ok: Boolean,
    val hostname: String = "",
    val burnLabel: String = "Time Burned",
    val dailyBudgetMin: Int = 30,
    val error: String = ""
)

data class SyncHeartbeatPayload(
    val active: Boolean,
    val target: String,
    val label: String,
    val app: String,
    val domain: String,
    val subDetail: String = "",
    val title: String = "",
    val source: String = "usage_stats"
)

data class RemoteTargetRow(
    val device: String,
    val target: String,
    val label: String,
    val durationSec: Long,
    val sessionCount: Int
)

data class RemoteSubredditRow(
    val subreddit: String,
    val device: String,
    val durationSec: Long,
    val visits: Int
)

data class RemoteSessionRow(
    val device: String,
    val target: String,
    val label: String,
    val subDetail: String,
    val startMs: Long,
    val endMs: Long,
    val durationSec: Long,
    val shortsCount: Int
)

data class PcSyncResponse(
    val ok: Boolean,
    val accepted: Int = 0,
    val burnLabel: String = "Time Burned",
    val dailyBudgetMin: Int = 30,
    val todayDate: String = "",
    val totalBurnSec: Long = 0L,
    val pcBurnSec: Long = 0L,
    val mobileBurnSec: Long = 0L,
    val overlapBurnSec: Long = 0L,
    val productiveSec: Long = 0L,
    val prevTotalBurnSec: Long = 0L,
    val deltaBurnSec: Long = 0L,
    val shortsCount: Int = 0,
    val burnPickups: Int = 0,
    val longestBingeSec: Long = 0L,
    val longestBingeLabel: String = "",
    val peakBurnHour: Int = -1,
    val peakBurnHourSec: Long = 0L,
    val pcNowActive: Boolean = false,
    val pcNowLabel: String = "",
    val pcNowCategory: String = "",
    val topAllTargets: List<RemoteTargetRow> = emptyList(),
    val subreddits: List<RemoteSubredditRow> = emptyList(),
    val recentBurnSessions: List<RemoteSessionRow> = emptyList(),
    val rawJson: String = "",
    val error: String = ""
)

object SyncClient {

    fun deviceDisplayName(): String {
        val m = Build.MANUFACTURER?.trim().orEmpty()
        val model = Build.MODEL?.trim().orEmpty()
        return when {
            model.isEmpty() -> "Android Phone"
            m.isEmpty() || model.lowercase().startsWith(m.lowercase()) -> model
            else -> "$m $model"
        }
    }

    fun verifyPair(host: String, port: Int, pin: String): PairVerifyResult {
        var conn: HttpURLConnection? = null
        return try {
            val url = URL("http://$host:$port/api/pair/verify")
            conn = (url.openConnection() as HttpURLConnection).apply {
                requestMethod = "GET"
                connectTimeout = 2500
                readTimeout = 2500
                setRequestProperty("X-TimeTruth-Pin", pin)
            }
            val code = conn.responseCode
            val body = readBody(conn, code)
            if (code == 200) {
                val j = JSONObject(body)
                PairVerifyResult(
                    ok = j.optBoolean("ok", true),
                    hostname = j.optString("hostname", "Windows PC"),
                    burnLabel = j.optString("burn_label", "Time Burned"),
                    dailyBudgetMin = j.optInt("daily_budget_min", 30)
                )
            } else if (code == 401) {
                PairVerifyResult(ok = false, error = "Wrong 6-digit PIN")
            } else {
                PairVerifyResult(ok = false, error = "HTTP $code")
            }
        } catch (e: Exception) {
            PairVerifyResult(ok = false, error = e.message ?: "Unreachable")
        } finally {
            conn?.disconnect()
        }
    }

    fun syncSessions(
        host: String,
        port: Int,
        pin: String,
        heartbeat: SyncHeartbeatPayload?,
        sessions: List<LocalSession>
    ): PcSyncResponse {
        var conn: HttpURLConnection? = null
        return try {
            val devName = deviceDisplayName()
            val root = JSONObject().apply {
                put("device_name", devName)
                if (heartbeat != null) {
                    put("heartbeat", JSONObject().apply {
                        put("device_name", devName)
                        put("active", heartbeat.active)
                        put("target", heartbeat.target)
                        put("label", heartbeat.label)
                        put("app", heartbeat.app)
                        put("domain", heartbeat.domain)
                        put("sub_detail", heartbeat.subDetail)
                        put("title", heartbeat.title)
                        put("source", heartbeat.source)
                        put("ts", System.currentTimeMillis())
                    })
                }
                val arr = JSONArray()
                for (s in sessions) {
                    arr.put(JSONObject().apply {
                        put("id", s.id)
                        put("device", "mobile")
                        put("target", s.target)
                        put("label", s.label)
                        put("app", s.app)
                        put("domain", s.domain)
                        put("sub_detail", s.subDetail)
                        put("title", s.title)
                        put("start_ms", s.startMs)
                        put("end_ms", s.endMs)
                        put("duration_sec", s.durationSec)
                        put("source", s.source)
                        if (s.shortIds.isNotEmpty()) {
                            val sidArr = JSONArray()
                            s.shortIds.forEach { sidArr.put(it) }
                            put("short_ids", sidArr)
                        }
                        if (s.shortsCount > 0) {
                            put("shorts_count", s.shortsCount)
                        }
                    })
                }
                put("sessions", arr)
            }

            val bytes = root.toString().toByteArray(Charsets.UTF_8)
            val url = URL("http://$host:$port/api/mobile/sync")
            conn = (url.openConnection() as HttpURLConnection).apply {
                requestMethod = "POST"
                connectTimeout = 2500
                readTimeout = 3500
                doOutput = true
                setRequestProperty("Content-Type", "application/json; charset=utf-8")
                setRequestProperty("X-TimeTruth-Pin", pin)
                setFixedLengthStreamingMode(bytes.size)
            }
            conn.outputStream.use { it.write(bytes) }

            val code = conn.responseCode
            val body = readBody(conn, code)
            if (code == 200) {
                parseSyncJson(body)
            } else {
                PcSyncResponse(ok = false, error = "HTTP $code")
            }
        } catch (e: Exception) {
            PcSyncResponse(ok = false, error = e.message ?: "Offline")
        } finally {
            conn?.disconnect()
        }
    }

    fun parseSyncJson(body: String): PcSyncResponse {
        if (body.isBlank()) return PcSyncResponse(ok = false)
        return try {
            val j = JSONObject(body)
            val topAll = mutableListOf<RemoteTargetRow>()
            val allArr = j.optJSONArray("top_all_targets")
            if (allArr != null) {
                for (i in 0 until allArr.length()) {
                    val o = allArr.optJSONObject(i) ?: continue
                    topAll.add(
                        RemoteTargetRow(
                            device = o.optString("device", "pc"),
                            target = o.optString("target", ""),
                            label = o.optString("label", ""),
                            durationSec = o.optLong("duration_sec", 0L),
                            sessionCount = o.optInt("session_count", 1)
                        )
                    )
                }
            }

            val subs = mutableListOf<RemoteSubredditRow>()
            val subArr = j.optJSONArray("subreddits")
            if (subArr != null) {
                for (i in 0 until subArr.length()) {
                    val o = subArr.optJSONObject(i) ?: continue
                    subs.add(
                        RemoteSubredditRow(
                            subreddit = o.optString("subreddit", ""),
                            device = o.optString("device", "mobile"),
                            durationSec = o.optLong("duration_sec", 0L),
                            visits = o.optInt("visits", 1)
                        )
                    )
                }
            }

            val recents = mutableListOf<RemoteSessionRow>()
            val recArr = j.optJSONArray("recent_burn_sessions")
            if (recArr != null) {
                for (i in 0 until recArr.length()) {
                    val o = recArr.optJSONObject(i) ?: continue
                    recents.add(
                        RemoteSessionRow(
                            device = o.optString("device", "pc"),
                            target = o.optString("target", ""),
                            label = o.optString("label", ""),
                            subDetail = o.optString("sub_detail", ""),
                            startMs = o.optLong("start_ms", 0L),
                            endMs = o.optLong("end_ms", 0L),
                            durationSec = o.optLong("duration_sec", 0L),
                            shortsCount = o.optInt("shorts_count", 0)
                        )
                    )
                }
            }

            val pcNow = j.optJSONObject("pc_now")
            PcSyncResponse(
                ok = j.optBoolean("ok", true),
                accepted = j.optInt("accepted", 0),
                burnLabel = j.optString("burn_label", "Time Burned"),
                dailyBudgetMin = j.optInt("daily_budget_min", 30),
                todayDate = j.optString("today_date", ""),
                totalBurnSec = j.optLong("total_burn_sec", 0L),
                pcBurnSec = j.optLong("pc_burn_sec", 0L),
                mobileBurnSec = j.optLong("mobile_burn_sec", 0L),
                overlapBurnSec = j.optLong("overlap_burn_sec", 0L),
                productiveSec = j.optLong("productive_sec", 0L),
                prevTotalBurnSec = j.optLong("prev_total_burn_sec", 0L),
                deltaBurnSec = j.optLong("delta_burn_sec", 0L),
                shortsCount = j.optInt("shorts_count", 0),
                burnPickups = j.optInt("burn_pickups", 0),
                longestBingeSec = j.optLong("longest_binge_sec", 0L),
                longestBingeLabel = j.optString("longest_binge_label", ""),
                peakBurnHour = j.optInt("peak_burn_hour", -1),
                peakBurnHourSec = j.optLong("peak_burn_hour_sec", 0L),
                pcNowActive = pcNow?.optBoolean("active", false) ?: false,
                pcNowLabel = pcNow?.optString("label", "") ?: "",
                pcNowCategory = pcNow?.optString("category", "") ?: "",
                topAllTargets = topAll,
                subreddits = subs,
                recentBurnSessions = recents,
                rawJson = body
            )
        } catch (_: Exception) {
            PcSyncResponse(ok = false)
        }
    }

    private fun readBody(conn: HttpURLConnection, code: Int): String {
        val stream = if (code in 200..299) conn.inputStream else conn.errorStream ?: return ""
        return BufferedReader(InputStreamReader(stream, Charsets.UTF_8)).use { it.readText() }
    }
}
