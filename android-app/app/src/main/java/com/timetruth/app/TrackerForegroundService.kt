package com.timetruth.app

import android.app.KeyguardManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.app.usage.UsageEvents
import android.app.usage.UsageStatsManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.atomic.AtomicInteger

class TrackerForegroundService : Service() {

    companion object {
        // v2 channel uses IMPORTANCE_DEFAULT with null sound & no vibration so the live counter icon
        // stays visible in the status bar and main notification shade instead of getting hidden under Silent.
        const val CHANNEL_ID = "timetruth_live_v2"
        const val NOTIF_ID = 4201
        const val ACTION_STATE_UPDATED = "com.timetruth.app.STATE_UPDATED"
        const val ACTION_SYNC_NOW = "com.timetruth.app.SYNC_NOW"
        const val ACTION_REFRESH_NOTIF = "com.timetruth.app.REFRESH_NOTIF"

        @Volatile
        var isServiceRunning: Boolean = false
            private set

        @Volatile
        var lastSyncError: String = ""
            private set

        @Volatile
        var lastPcOnline: Boolean = false
            private set

        @Volatile
        var currentActivityLabel: String = "Idle"
            private set

        fun start(context: Context) {
            val intent = Intent(context, TrackerForegroundService::class.java)
            ContextCompat.startForegroundService(context, intent)
        }

        fun stop(context: Context) {
            context.stopService(Intent(context, TrackerForegroundService::class.java))
        }

        fun requestSyncNow(context: Context) {
            val intent = Intent(context, TrackerForegroundService::class.java).apply {
                action = ACTION_SYNC_NOW
            }
            ContextCompat.startForegroundService(context, intent)
        }

        fun requestRefreshNotif(context: Context) {
            if (!isServiceRunning) return
            val intent = Intent(context, TrackerForegroundService::class.java).apply {
                action = ACTION_REFRESH_NOTIF
            }
            context.startService(intent)
        }

        fun formatDurationShort(sec: Long): String {
            val s = maxOf(0L, sec)
            if (s < 60L) return "${s}s"
            val h = s / 3600L
            val m = (s % 3600L) / 60L
            return if (h > 0L) "${h}h ${m}m" else "${m}m"
        }
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var pollJob: Job? = null
    private lateinit var prefs: PrefsStore
    private lateinit var db: SessionDbHelper

    private val sessionSeq = AtomicInteger(1)
    private var activeSession: LocalSession? = null
    private var activeClassified: ClassifiedMobileActivity? = null
    private var lastUsagePackage: String = ""
    private var lastUsageQueryMs: Long = 0L
    private var lastSyncAttemptMs: Long = 0L
    private var consecutiveSyncFailures: Int = 0
    private var lastNotifUpdateMs: Long = 0L
    private var screenReceiverRegistered = false
    private var networkCallbackRegistered = false

    // Ultra-light battery mode: stop polling completely on SCREEN_OFF and resume instantly on unlock/SCREEN_ON!
    private val screenReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) {
            when (intent?.action) {
                Intent.ACTION_SCREEN_OFF -> {
                    stopPollingLoop()
                    scope.launch {
                        finalizeActiveSession(System.currentTimeMillis())
                        currentActivityLabel = "Screen off"
                        syncWithPc(force = true, screenActive = false)
                        updateNotification(force = true)
                        notifyUi()
                    }
                }
                Intent.ACTION_USER_PRESENT, Intent.ACTION_SCREEN_ON -> {
                    lastUsageQueryMs = 0L
                    if (isScreenUnlocked()) {
                        startPollingLoop()
                    }
                }
            }
        }
    }

    private val wifiCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            consecutiveSyncFailures = 0
            scope.launch {
                delay(1200)
                syncWithPc(force = true, screenActive = isScreenUnlocked())
                updateNotification(force = true)
                notifyUi()
            }
        }
    }

    override fun onCreate() {
        super.onCreate()
        prefs = PrefsStore(this)
        db = SessionDbHelper(this)
        ensureNotificationChannel()
        NightlySummaryReceiver.scheduleOrCancel(this, prefs.nightlyRecapEnabled)
        isServiceRunning = true

        val notif = buildNotification()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            startForeground(NOTIF_ID, notif, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
        } else {
            startForeground(NOTIF_ID, notif)
        }

        registerScreenReceiver()
        registerWifiCallback()

        scope.launch { db.pruneOldSynced(45) }
        if (isScreenUnlocked()) {
            startPollingLoop()
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_SYNC_NOW -> {
                consecutiveSyncFailures = 0
                scope.launch {
                    syncWithPc(force = true, screenActive = isScreenUnlocked())
                    updateNotification(force = true)
                    notifyUi()
                }
            }
            ACTION_REFRESH_NOTIF -> {
                scope.launch {
                    updateNotification(force = true)
                }
            }
        }
        return START_STICKY
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onDestroy() {
        isServiceRunning = false
        unregisterScreenReceiver()
        unregisterWifiCallback()
        stopPollingLoop()
        try {
            finalizeActiveSession(System.currentTimeMillis())
        } catch (_: Exception) {
        }
        scope.cancel()
        db.close()
        notifyUi()
        super.onDestroy()
    }

    @Synchronized
    private fun startPollingLoop() {
        if (pollJob?.isActive == true) return
        pollJob = scope.launch {
            while (isActive) {
                if (!isScreenUnlocked()) {
                    finalizeActiveSession(System.currentTimeMillis())
                    currentActivityLabel = "Screen locked"
                    updateNotification(force = true)
                    notifyUi()
                    break // Exit loop cleanly; screenReceiver will restart on unlock!
                }
                try {
                    tickOnce()
                } catch (_: Exception) {
                }
                delay(2500L)
            }
        }
    }

    @Synchronized
    private fun stopPollingLoop() {
        pollJob?.cancel()
        pollJob = null
    }

    private fun tickOnce() {
        val now = System.currentTimeMillis()
        val pkg = detectForegroundPackage(now)
        if (pkg.isNullOrBlank() || ActivityClassifier.isIgnoredPackage(pkg)) {
            finalizeActiveSession(now)
            currentActivityLabel = "Home / Idle"
            maybePeriodicSyncAndNotif(now, screenActive = true)
            return
        }

        val useAccessibility = TimeTruthAccessibilityService.isRunning
        val browserUrl = if (useAccessibility &&
            ActivityClassifier.isBrowserPackage(pkg) &&
            TimeTruthAccessibilityService.lastBrowserPackage == pkg
        ) {
            TimeTruthAccessibilityService.lastBrowserUrl
        } else {
            null
        }

        val ytShorts = useAccessibility &&
            ActivityClassifier.isYouTubePackage(pkg) &&
            TimeTruthAccessibilityService.lastYouTubeIsShorts &&
            (now - TimeTruthAccessibilityService.lastYouTubeCheckedMs) < 30_000L

        val appLabel = resolveAppDisplayName(pkg)
        val classified = ActivityClassifier.classify(
            packageName = pkg,
            browserUrl = browserUrl,
            youtubeIsShorts = ytShorts,
            title = if (ActivityClassifier.isBrowserPackage(pkg)) TimeTruthAccessibilityService.lastBrowserTitle else "",
            appDisplayName = appLabel,
            fromAccessibility = useAccessibility && (browserUrl != null || ytShorts || TimeTruthAccessibilityService.currentPackage == pkg)
        )

        if (classified == null) {
            finalizeActiveSession(now)
            currentActivityLabel = "Idle"
            maybePeriodicSyncAndNotif(now, screenActive = true)
            return
        }

        currentActivityLabel = if (classified.target == "reddit" && classified.subDetail.startsWith("r/")) {
            "${classified.label} · ${classified.subDetail}"
        } else {
            classified.label
        }
        recordActiveSample(classified, now)
        maybePeriodicSyncAndNotif(now, screenActive = true)
    }

    private fun recordActiveSample(classified: ClassifiedMobileActivity, now: Long) {
        val cur = activeSession
        val sameSub = !(classified.target == "reddit" && cur != null && cur.subDetail != classified.subDetail)

        val sameSession = cur != null &&
            cur.target == classified.target &&
            cur.label == classified.label &&
            sameSub &&
            (now - cur.endMs) <= 12_000L &&
            sameLocalDay(cur.startMs, now)

        if (sameSession && cur != null) {
            val nextIds = if (classified.shortId.isNotBlank() && !cur.shortIds.contains(classified.shortId)) {
                (cur.shortIds + classified.shortId).take(300)
            } else {
                cur.shortIds
            }
            val nextShortsCnt = maxOf(cur.shortsCount, nextIds.size)
            val updated = cur.copy(
                endMs = now,
                durationSec = maxOf(1L, (now - cur.startMs) / 1000L),
                subDetail = classified.subDetail.ifBlank { cur.subDetail },
                title = classified.title.ifBlank { cur.title },
                source = if (classified.source == "accessibility") "accessibility" else cur.source,
                shortIds = nextIds,
                shortsCount = nextShortsCnt
            )
            activeSession = updated
            activeClassified = classified
            db.upsertSession(updated)
        } else {
            finalizeActiveSession(now)
            val id = "mob-$now-${sessionSeq.getAndIncrement()}"
            val initialIds = if (classified.shortId.isNotBlank()) listOf(classified.shortId) else emptyList()
            val fresh = LocalSession(
                id = id,
                target = classified.target,
                label = classified.label,
                app = classified.app,
                domain = classified.domain,
                subDetail = classified.subDetail,
                title = classified.title,
                startMs = now - 2500L,
                endMs = now,
                durationSec = 2L,
                source = classified.source,
                isBurn = classified.isBurnDefault,
                shortIds = initialIds,
                shortsCount = initialIds.size
            )
            activeSession = fresh
            activeClassified = classified
            db.upsertSession(fresh)
            syncWithPc(force = true, screenActive = true)
            checkLocalMilestones()
            updateNotification(force = true)
            notifyUi()
        }
    }

    private fun finalizeActiveSession(now: Long) {
        val cur = activeSession ?: return
        activeSession = null
        activeClassified = null
        val endMs = if (now > cur.endMs && (now - cur.endMs) <= 4500L) now else cur.endMs
        val finalSess = cur.copy(
            endMs = endMs,
            durationSec = maxOf(1L, (endMs - cur.startMs) / 1000L)
        )
        db.upsertSession(finalSess)
    }

    private fun maybePeriodicSyncAndNotif(now: Long, screenActive: Boolean) {
        val backoffMs = when {
            consecutiveSyncFailures == 0 -> 10_000L
            consecutiveSyncFailures == 1 -> 20_000L
            consecutiveSyncFailures == 2 -> 40_000L
            else -> 75_000L
        }
        if (now - lastSyncAttemptMs >= backoffMs) {
            syncWithPc(force = false, screenActive = screenActive)
        }
        if (now - lastNotifUpdateMs >= 8_000L) {
            checkLocalMilestones()
            updateNotification(force = false)
            notifyUi()
        }
    }

    private fun checkLocalMilestones() {
        if (!prefs.milestoneAlertsEnabled) return
        val budgetMin = prefs.dailyBudgetMin
        if (budgetMin <= 0) return

        val todayStr = todayDateStr()
        if (prefs.lastMilestoneDate != todayStr) {
            prefs.lastMilestoneDate = todayStr
            prefs.lastMilestoneLevel = 0
        }
        val summary = db.getTodayMobileSummary()
        val combinedSec = if (prefs.lastSyncDate == todayStr) maxOf(prefs.lastCombinedBurnSec, summary.totalBurnSec) else summary.totalBurnSec
        val budgetSec = budgetMin.toLong() * 60L

        if (combinedSec >= budgetSec * 2L && prefs.lastMilestoneLevel < 2) {
            prefs.lastMilestoneLevel = 2
            NightlySummaryReceiver.postMilestoneNotification(
                this,
                "${prefs.burnLabel}: 2× Daily Target Crossed",
                "${formatDurationShort(combinedSec)} today (daily soft target: ${budgetMin}m)."
            )
        } else if (combinedSec >= budgetSec && prefs.lastMilestoneLevel < 1) {
            prefs.lastMilestoneLevel = 1
            NightlySummaryReceiver.postMilestoneNotification(
                this,
                "${prefs.burnLabel}: Daily Target Reached (${budgetMin}m)",
                "You've reached ${formatDurationShort(combinedSec)} today across PC & Mobile."
            )
        }
    }

    private fun syncWithPc(force: Boolean, screenActive: Boolean) {
        if (!prefs.isPaired()) return
        val now = System.currentTimeMillis()
        if (!force && (now - lastSyncAttemptMs) < 4_000L) return
        lastSyncAttemptMs = now

        if (!isWifiConnected()) {
            lastPcOnline = false
            lastSyncError = "Waiting for Wi-Fi"
            return
        }

        val unsynced = db.getUnsyncedSessions(100)
        val cur = activeClassified
        val hb = if (screenActive && cur != null) {
            SyncHeartbeatPayload(
                active = true,
                target = cur.target,
                label = cur.label,
                app = cur.app,
                domain = cur.domain,
                subDetail = cur.subDetail,
                title = cur.title,
                source = cur.source
            )
        } else {
            SyncHeartbeatPayload(
                active = false,
                target = "",
                label = if (screenActive) "Home / Idle" else "Screen off",
                app = "",
                domain = "",
                subDetail = "",
                title = "",
                source = "usage_stats"
            )
        }

        val resp = SyncClient.syncSessions(prefs.pcHost, prefs.pcPort, prefs.pin, hb, unsynced)
        if (resp.ok) {
            consecutiveSyncFailures = 0
            lastPcOnline = true
            lastSyncError = ""
            if (unsynced.isNotEmpty()) {
                db.markSynced(unsynced.map { Pair(it.id, it.endMs) })
            }
            if (resp.burnLabel.isNotBlank()) prefs.burnLabel = resp.burnLabel
            prefs.dailyBudgetMin = resp.dailyBudgetMin
            prefs.lastPcBurnSec = resp.pcBurnSec
            prefs.lastCombinedBurnSec = resp.totalBurnSec
            prefs.lastSyncDate = resp.todayDate.ifBlank { todayDateStr() }
            prefs.lastSyncMs = now
            if (resp.rawJson.isNotBlank()) {
                prefs.lastPcSyncJson = resp.rawJson
            }
            checkLocalMilestones()
        } else {
            consecutiveSyncFailures++
            lastPcOnline = false
            lastSyncError = resp.error
            if (consecutiveSyncFailures == 3) {
                tryRediscoverPc()
            }
        }
    }

    private fun tryRediscoverPc() {
        try {
            val found = LanDiscovery.discover(1400)
            for (pc in found) {
                val verify = SyncClient.verifyPair(pc.host, pc.port, prefs.pin)
                if (verify.ok) {
                    prefs.pcHost = pc.host
                    prefs.pcPort = pc.port
                    prefs.lastPcHostname = verify.hostname
                    consecutiveSyncFailures = 0
                    break
                }
            }
        } catch (_: Exception) {
        }
    }

    @Suppress("DEPRECATION")
    private fun detectForegroundPackage(now: Long): String? {
        if (TimeTruthAccessibilityService.isRunning &&
            TimeTruthAccessibilityService.currentPackage.isNotBlank() &&
            (now - TimeTruthAccessibilityService.currentPackageUpdatedMs) < 3 * 3600_000L
        ) {
            return TimeTruthAccessibilityService.currentPackage
        }

        val usm = getSystemService(Context.USAGE_STATS_SERVICE) as? UsageStatsManager ?: return null
        val start = if (lastUsageQueryMs == 0L) now - 2L * 3600_000L else maxOf(lastUsageQueryMs - 2500L, now - 60_000L)
        lastUsageQueryMs = now

        val events = usm.queryEvents(start, now) ?: return lastUsagePackage.ifBlank { null }
        val event = UsageEvents.Event()
        var latestResumedPkg: String? = null
        while (events.hasNextEvent()) {
            events.getNextEvent(event)
            val isResumed = event.eventType == UsageEvents.Event.MOVE_TO_FOREGROUND ||
                (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q && event.eventType == UsageEvents.Event.ACTIVITY_RESUMED)
            if (isResumed && !event.packageName.isNullOrBlank()) {
                latestResumedPkg = event.packageName
            }
        }
        if (latestResumedPkg != null) {
            lastUsagePackage = latestResumedPkg
        }
        return lastUsagePackage.ifBlank { null }
    }

    private fun isScreenUnlocked(): Boolean {
        val pm = getSystemService(Context.POWER_SERVICE) as? PowerManager
        val km = getSystemService(Context.KEYGUARD_SERVICE) as? KeyguardManager
        val interactive = pm?.isInteractive ?: true
        val locked = km?.isKeyguardLocked ?: false
        return interactive && !locked
    }

    private fun isWifiConnected(): Boolean {
        val cm = getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager ?: return false
        val net = cm.activeNetwork ?: return false
        val caps = cm.getNetworkCapabilities(net) ?: return false
        return caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) ||
            caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)
    }

    private fun resolveAppDisplayName(pkg: String): String {
        return try {
            val ai = packageManager.getApplicationInfo(pkg, 0)
            packageManager.getApplicationLabel(ai).toString()
        } catch (_: Exception) {
            pkg.substringAfterLast('.')
        }
    }

    private fun ensureNotificationChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val nm = getSystemService(NotificationManager::class.java)
            val ch = NotificationChannel(
                CHANNEL_ID,
                "TimeTruth Live Counter",
                NotificationManager.IMPORTANCE_DEFAULT
            ).apply {
                description = "Always-visible silent live counter of today's Time Burned across PC & Mobile."
                setSound(null, null)
                enableVibration(false)
                setShowBadge(false)
            }
            nm.createNotificationChannel(ch)
        }
    }

    private fun buildNotification(): Notification {
        val summary = db.getTodayMobileSummary()
        val burnLabel = prefs.burnLabel
        val todayStr = todayDateStr()
        val cachedPc = if (prefs.lastSyncDate == todayStr && prefs.lastPcSyncJson.isNotBlank()) {
            SyncClient.parseSyncJson(prefs.lastPcSyncJson).takeIf { it.ok }
        } else {
            null
        }

        val displayTotal = if (cachedPc != null) maxOf(cachedPc.totalBurnSec, summary.totalBurnSec) else summary.totalBurnSec
        val budgetMin = prefs.dailyBudgetMin
        val title = if (budgetMin > 0) {
            "$burnLabel Today: ${formatDurationShort(displayTotal)} / ${budgetMin}m"
        } else {
            "$burnLabel Today: ${formatDurationShort(displayTotal)}"
        }

        val mobilePart = "Mobile ${formatDurationShort(summary.totalBurnSec)}"
        val pcPart = when {
            !prefs.isPaired() -> "Local only"
            cachedPc != null && lastPcOnline -> "PC ${formatDurationShort(cachedPc.pcBurnSec)}"
            cachedPc != null -> "PC ${formatDurationShort(cachedPc.pcBurnSec)} (Offline)"
            else -> "Waiting for Wi-Fi"
        }
        val shortsTotal = cachedPc?.shortsCount ?: summary.shortsCount
        val collapsedLine = buildString {
            append("$mobilePart · $pcPart")
            if (shortsTotal > 0) append(" · $shortsTotal Shorts")
        }

        // Rich expandable BigText breakdown
        val bigLines = mutableListOf<String>()
        bigLines.add("📱 $mobilePart  |  💻 $pcPart")
        val topItems = cachedPc?.topAllTargets?.take(3)?.map {
            val tag = if (it.device == "pc") "PC" else "Mob"
            "$tag ${it.label.substringBefore(" (")} ${formatDurationShort(it.durationSec)}"
        } ?: summary.topBurnTargets.take(3).map {
            "${it.first.substringBefore(" (")} ${formatDurationShort(it.second)}"
        }
        if (topItems.isNotEmpty()) {
            bigLines.add("Top: ${topItems.joinToString(" · ")}")
        }
        val extraParts = mutableListOf<String>()
        if (shortsTotal > 0) extraParts.add("$shortsTotal Shorts")
        val pickups = cachedPc?.burnPickups ?: summary.burnPickups
        if (pickups > 0) extraParts.add("$pickups pickups")
        if (cachedPc != null && cachedPc.pcNowActive && cachedPc.pcNowLabel.isNotBlank()) {
            extraParts.add("PC now: ${cachedPc.pcNowLabel}")
        }
        if (extraParts.isNotEmpty()) {
            bigLines.add(extraParts.joinToString(" · "))
        }

        val launchIntent = Intent(this, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val openPi = PendingIntent.getActivity(
            this, 0, launchIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

        val syncIntent = Intent(this, TrackerForegroundService::class.java).apply {
            action = ACTION_SYNC_NOW
        }
        val syncPi = PendingIntent.getService(
            this, 10, syncIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_stat_timetruth)
            .setContentTitle(title)
            .setContentText(collapsedLine)
            .setStyle(NotificationCompat.BigTextStyle().bigText(bigLines.joinToString("\n")))
            .setOngoing(true)
            .setSilent(true)
            .setOnlyAlertOnce(true)
            .setShowWhen(false)
            .setVisibility(NotificationCompat.VISIBILITY_PUBLIC)
            .setPriority(NotificationCompat.PRIORITY_DEFAULT)
            .setCategory(NotificationCompat.CATEGORY_STATUS)
            .addAction(0, "Sync Now", syncPi)
            .setContentIntent(openPi)
            .build()
    }

    private fun updateNotification(force: Boolean) {
        val now = System.currentTimeMillis()
        if (!force && (now - lastNotifUpdateMs) < 7_000L) return
        lastNotifUpdateMs = now
        val nm = getSystemService(NotificationManager::class.java)
        nm.notify(NOTIF_ID, buildNotification())
    }

    private fun notifyUi() {
        val intent = Intent(ACTION_STATE_UPDATED).setPackage(packageName)
        sendBroadcast(intent)
    }

    private fun registerScreenReceiver() {
        if (screenReceiverRegistered) return
        val filter = IntentFilter().apply {
            addAction(Intent.ACTION_SCREEN_OFF)
            addAction(Intent.ACTION_SCREEN_ON)
            addAction(Intent.ACTION_USER_PRESENT)
        }
        ContextCompat.registerReceiver(this, screenReceiver, filter, ContextCompat.RECEIVER_NOT_EXPORTED)
        screenReceiverRegistered = true
    }

    private fun unregisterScreenReceiver() {
        if (!screenReceiverRegistered) return
        try { unregisterReceiver(screenReceiver) } catch (_: Exception) {}
        screenReceiverRegistered = false
    }

    private fun registerWifiCallback() {
        if (networkCallbackRegistered) return
        try {
            val cm = getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager ?: return
            val req = NetworkRequest.Builder()
                .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
                .build()
            cm.registerNetworkCallback(req, wifiCallback)
            networkCallbackRegistered = true
        } catch (_: Exception) {}
    }

    private fun unregisterWifiCallback() {
        if (!networkCallbackRegistered) return
        try {
            val cm = getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager ?: return
            cm.unregisterNetworkCallback(wifiCallback)
        } catch (_: Exception) {}
        networkCallbackRegistered = false
    }

    private fun sameLocalDay(aMs: Long, bMs: Long): Boolean {
        val fmt = SimpleDateFormat("yyyy-MM-dd", Locale.US)
        return fmt.format(Date(aMs)) == fmt.format(Date(bMs))
    }

    private fun todayDateStr(): String = SimpleDateFormat("yyyy-MM-dd", Locale.US).format(Date())
}
