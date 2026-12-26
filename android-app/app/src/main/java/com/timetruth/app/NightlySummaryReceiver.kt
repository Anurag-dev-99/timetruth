package com.timetruth.app

import android.app.AlarmManager
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Build
import androidx.core.app.NotificationCompat
import java.text.SimpleDateFormat
import java.util.Calendar
import java.util.Date
import java.util.Locale

class NightlySummaryReceiver : BroadcastReceiver() {

    companion object {
        const val ALERTS_CHANNEL_ID = "timetruth_alerts_v2"
        const val NIGHTLY_NOTIF_ID = 4202
        const val MILESTONE_NOTIF_ID = 4203
        private const val REQUEST_CODE_NIGHTLY = 9867

        fun ensureAlertsChannel(context: Context) {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                val nm = context.getSystemService(NotificationManager::class.java)
                val ch = NotificationChannel(
                    ALERTS_CHANNEL_ID,
                    "TimeTruth Milestones & Nightly Recap",
                    NotificationManager.IMPORTANCE_DEFAULT
                ).apply {
                    description = "Quiet budget milestone notifications and 9:30 PM daily summary."
                    setSound(null, null)
                    enableVibration(false)
                }
                nm.createNotificationChannel(ch)
            }
        }

        fun scheduleOrCancel(context: Context, enabled: Boolean) {
            val am = context.getSystemService(Context.ALARM_SERVICE) as? AlarmManager ?: return
            val pi = PendingIntent.getBroadcast(
                context,
                REQUEST_CODE_NIGHTLY,
                Intent(context, NightlySummaryReceiver::class.java),
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            if (!enabled) {
                am.cancel(pi)
                return
            }
            val cal = Calendar.getInstance().apply {
                set(Calendar.HOUR_OF_DAY, 21)
                set(Calendar.MINUTE, 30)
                set(Calendar.SECOND, 0)
                set(Calendar.MILLISECOND, 0)
                if (timeInMillis <= System.currentTimeMillis()) {
                    add(Calendar.DAY_OF_YEAR, 1)
                }
            }
            am.setInexactRepeating(
                AlarmManager.RTC_WAKEUP,
                cal.timeInMillis,
                AlarmManager.INTERVAL_DAY,
                pi
            )
        }

        fun postMilestoneNotification(context: Context, title: String, body: String) {
            ensureAlertsChannel(context)
            val launchIntent = Intent(context, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
            }
            val pi = PendingIntent.getActivity(
                context, 1, launchIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            val notif = NotificationCompat.Builder(context, ALERTS_CHANNEL_ID)
                .setSmallIcon(R.drawable.ic_stat_timetruth)
                .setContentTitle(title)
                .setContentText(body)
                .setStyle(NotificationCompat.BigTextStyle().bigText(body))
                .setAutoCancel(true)
                .setSilent(true)
                .setVisibility(NotificationCompat.VISIBILITY_PUBLIC)
                .setContentIntent(pi)
                .build()
            context.getSystemService(NotificationManager::class.java).notify(MILESTONE_NOTIF_ID, notif)
        }
    }

    override fun onReceive(context: Context, intent: Intent?) {
        val prefs = PrefsStore(context)
        if (!prefs.nightlyRecapEnabled) return

        val db = SessionDbHelper(context)
        val mobSummary = db.getTodayMobileSummary()
        db.close()

        val todayStr = SimpleDateFormat("yyyy-MM-dd", Locale.US).format(Date())
        val cachedPc = if (prefs.lastSyncDate == todayStr && prefs.lastPcSyncJson.isNotBlank()) {
            SyncClient.parseSyncJson(prefs.lastPcSyncJson)
        } else {
            null
        }

        val totalSec = if (cachedPc != null && cachedPc.ok) maxOf(cachedPc.totalBurnSec, mobSummary.totalBurnSec) else mobSummary.totalBurnSec
        if (totalSec < 60L) return

        val burnLabel = prefs.burnLabel
        val pcSec = cachedPc?.pcBurnSec ?: 0L
        val shorts = cachedPc?.shortsCount ?: mobSummary.shortsCount
        val topName = cachedPc?.topAllTargets?.firstOrNull()?.let { "${it.label} (${TrackerForegroundService.formatDurationShort(it.durationSec)})" }
            ?: mobSummary.topBurnTargets.firstOrNull()?.let { "${it.first} (${TrackerForegroundService.formatDurationShort(it.second)})" }
            ?: "Distractions"

        val title = "Daily Reality Check · ${TrackerForegroundService.formatDurationShort(totalSec)} $burnLabel"
        val body = buildString {
            append("Mobile: ${TrackerForegroundService.formatDurationShort(mobSummary.totalBurnSec)}")
            if (pcSec > 0L) append(" · PC: ${TrackerForegroundService.formatDurationShort(pcSec)}")
            if (shorts > 0) append(" · $shorts Shorts")
            append("\nBiggest drain: $topName")
        }

        ensureAlertsChannel(context)
        val launchIntent = Intent(context, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val pi = PendingIntent.getActivity(
            context, 2, launchIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        val notif = NotificationCompat.Builder(context, ALERTS_CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_stat_timetruth)
            .setContentTitle(title)
            .setContentText(body.replace("\n", " — "))
            .setStyle(NotificationCompat.BigTextStyle().bigText(body))
            .setAutoCancel(true)
            .setSilent(true)
            .setVisibility(NotificationCompat.VISIBILITY_PUBLIC)
            .setContentIntent(pi)
            .build()

        context.getSystemService(NotificationManager::class.java).notify(NIGHTLY_NOTIF_ID, notif)
    }
}
