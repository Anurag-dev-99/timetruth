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
    val error: String = ""
)

data class SyncHeartbeatPayload(
    val active: Boolean,
    val target: String,
    val label: String,
    val app: String,
    val domain: String,
    val title: String,
    val source: String
)

data class PcSyncResponse(
    val ok: Boolean,
    val accepted: Int = 0,
    val burnLabel: String = "Time Burned",
    val todayDate: String = "",
    val totalBurnSec: Long = 0L,
    val pcBurnSec: Long = 0L,
    val mobileBurnSec: Long = 0L,
    val overlapBurnSec: Long = 0L,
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
                    burnLabel = j.optString("burn_label", "Time Burned")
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
                        put("title", s.title)
                        put("start_ms", s.startMs)
                        put("end_ms", s.endMs)
                        put("duration_sec", s.durationSec)
                        put("source", s.source)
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
                val j = JSONObject(body)
                PcSyncResponse(
                    ok = j.optBoolean("ok", true),
                    accepted = j.optInt("accepted", 0),
                    burnLabel = j.optString("burn_label", "Time Burned"),
                    todayDate = j.optString("today_date", ""),
                    totalBurnSec = j.optLong("total_burn_sec", 0L),
                    pcBurnSec = j.optLong("pc_burn_sec", 0L),
                    mobileBurnSec = j.optLong("mobile_burn_sec", 0L),
                    overlapBurnSec = j.optLong("overlap_burn_sec", 0L)
                )
            } else {
                PcSyncResponse(ok = false, error = "HTTP $code")
            }
        } catch (e: Exception) {
            PcSyncResponse(ok = false, error = e.message ?: "Offline")
        } finally {
            conn?.disconnect()
        }
    }

    private fun readBody(conn: HttpURLConnection, code: Int): String {
        val stream = if (code in 200..299) conn.inputStream else conn.errorStream ?: return ""
        return BufferedReader(InputStreamReader(stream, Charsets.UTF_8)).use { it.readText() }
    }
}
