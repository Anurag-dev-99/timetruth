package com.timetruth.app

import android.Manifest
import android.app.AppOpsManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.content.res.ColorStateList
import android.graphics.Typeface
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.os.Process
import android.provider.Settings
import android.view.Gravity
import android.view.View
import android.widget.LinearLayout
import android.widget.ProgressBar
import android.widget.TextView
import android.widget.Toast
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import com.timetruth.app.databinding.ActivityMainBinding
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlin.math.abs
import kotlin.math.roundToInt

class MainActivity : AppCompatActivity() {

    private lateinit var binding: ActivityMainBinding
    private lateinit var prefs: PrefsStore
    private lateinit var db: SessionDbHelper
    private val uiScope = CoroutineScope(SupervisorJob() + Dispatchers.Main)

    private var breakdownFilter: String = "all" // "all", "mobile", "pc"
    private var permExpandedOverride: Boolean? = null
    private var pairExpandedOverride: Boolean? = null

    private val notifPermLauncher = registerForActivityResult(
        ActivityResultContracts.RequestPermission()
    ) {
        refreshPermissionBadges()
    }

    private val stateReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) {
            refreshStatsAndStatus()
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        binding = ActivityMainBinding.inflate(layoutInflater)
        setContentView(binding.root)

        // Fix Android 15 edge-to-edge overlap with status bar clock and navigation bar
        val basePad = dp(16)
        ViewCompat.setOnApplyWindowInsetsListener(binding.rootScroll) { _, insets ->
            val sys = insets.getInsets(WindowInsetsCompat.Type.systemBars())
            binding.rootContainer.setPadding(
                basePad + sys.left,
                basePad + sys.top,
                basePad + sys.right,
                basePad + sys.bottom
            )
            insets
        }

        prefs = PrefsStore(this)
        db = SessionDbHelper(this)

        binding.etHost.setText(prefs.pcHost)
        binding.etPort.setText(prefs.pcPort.toString())
        binding.etPin.setText(prefs.pin)
        binding.swMilestones.isChecked = prefs.milestoneAlertsEnabled
        binding.swNightlyRecap.isChecked = prefs.nightlyRecapEnabled

        NightlySummaryReceiver.scheduleOrCancel(this, prefs.nightlyRecapEnabled)

        wireButtons()
        refreshAll()
    }

    override fun onResume() {
        super.onResume()
        ContextCompat.registerReceiver(
            this,
            stateReceiver,
            IntentFilter(TrackerForegroundService.ACTION_STATE_UPDATED),
            ContextCompat.RECEIVER_NOT_EXPORTED
        )
        refreshAll()
    }

    override fun onPause() {
        try { unregisterReceiver(stateReceiver) } catch (_: Exception) {}
        super.onPause()
    }

    override fun onDestroy() {
        uiScope.cancel()
        db.close()
        super.onDestroy()
    }

    private fun wireButtons() {
        binding.btnToggleTracking.setOnClickListener {
            if (TrackerForegroundService.isServiceRunning) {
                prefs.trackingEnabled = false
                TrackerForegroundService.stop(this)
                Toast.makeText(this, "Tracking paused", Toast.LENGTH_SHORT).show()
            } else {
                if (!hasUsageAccessPermission()) {
                    Toast.makeText(this, "Grant Usage Access first so TimeTruth can track apps.", Toast.LENGTH_LONG).show()
                    startActivity(Intent(Settings.ACTION_USAGE_ACCESS_SETTINGS))
                    return@setOnClickListener
                }
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU && !hasNotificationPermission()) {
                    notifPermLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
                }
                prefs.trackingEnabled = true
                TrackerForegroundService.start(this)
                Toast.makeText(this, "TimeTruth tracking started", Toast.LENGTH_SHORT).show()
            }
            binding.root.postDelayed({ refreshAll() }, 350)
        }

        binding.tvSyncNowLink.setOnClickListener {
            if (TrackerForegroundService.isServiceRunning) {
                TrackerForegroundService.requestSyncNow(this)
                Toast.makeText(this, "Syncing with PC…", Toast.LENGTH_SHORT).show()
            }
        }

        binding.tabAll.setOnClickListener { setBreakdownFilter("all") }
        binding.tabPhone.setOnClickListener { setBreakdownFilter("mobile") }
        binding.tabPc.setOnClickListener { setBreakdownFilter("pc") }

        binding.permHeaderRow.setOnClickListener {
            val currentlyVisible = binding.permBody.visibility == View.VISIBLE
            permExpandedOverride = !currentlyVisible
            applyCollapseStates()
        }

        binding.pairHeaderRow.setOnClickListener {
            val currentlyVisible = binding.pairBody.visibility == View.VISIBLE
            pairExpandedOverride = !currentlyVisible
            applyCollapseStates()
        }

        binding.btnGrantUsage.setOnClickListener {
            startActivity(Intent(Settings.ACTION_USAGE_ACCESS_SETTINGS))
        }

        binding.btnGrantAccess.setOnClickListener {
            startActivity(Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS))
        }

        binding.btnGrantNotif.setOnClickListener {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                notifPermLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
            } else {
                Toast.makeText(this, "Notifications are already enabled on this Android version.", Toast.LENGTH_SHORT).show()
            }
        }

        binding.btnBattery.setOnClickListener {
            try {
                val intent = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS).apply {
                    data = Uri.parse("package:$packageName")
                }
                startActivity(intent)
            } catch (_: Exception) {
                startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
            }
        }

        binding.btnScanWifi.setOnClickListener {
            binding.btnScanWifi.isEnabled = false
            binding.tvPairStatus.text = "Scanning Wi-Fi for TimeTruth PC…"
            uiScope.launch {
                val found = withContext(Dispatchers.IO) { LanDiscovery.discover(2000) }
                binding.btnScanWifi.isEnabled = true
                if (found.isEmpty()) {
                    binding.tvPairStatus.text = "No PC found. Make sure TimeTruth.exe is running in your Windows tray on the same Wi-Fi."
                } else {
                    val pc = found.first()
                    binding.etHost.setText(pc.host)
                    binding.etPort.setText(pc.port.toString())
                    prefs.pcHost = pc.host
                    prefs.pcPort = pc.port
                    prefs.lastPcHostname = pc.name
                    binding.tvPairStatus.text = "Found ${pc.name} (${pc.host}:${pc.port}). Enter the 6-digit PIN and tap Test & Sync."
                }
            }
        }

        binding.btnPairSave.setOnClickListener {
            val host = binding.etHost.text.toString().trim()
            val port = binding.etPort.text.toString().trim().toIntOrNull() ?: 9867
            val pin = binding.etPin.text.toString().trim()

            if (host.isEmpty()) {
                binding.tvPairStatus.text = "Enter your PC's Wi-Fi IP or tap Scan Wi-Fi."
                return@setOnClickListener
            }
            if (pin.length != 6) {
                binding.tvPairStatus.text = "Enter the exact 6-digit PIN from PC tray menu."
                return@setOnClickListener
            }

            binding.btnPairSave.isEnabled = false
            binding.tvPairStatus.text = "Testing connection to $host:$port…"
            uiScope.launch {
                val result = withContext(Dispatchers.IO) { SyncClient.verifyPair(host, port, pin) }
                binding.btnPairSave.isEnabled = true
                if (result.ok) {
                    prefs.pcHost = host
                    prefs.pcPort = port
                    prefs.pin = pin
                    prefs.lastPcHostname = result.hostname
                    if (result.burnLabel.isNotBlank()) prefs.burnLabel = result.burnLabel
                    prefs.dailyBudgetMin = result.dailyBudgetMin
                    pairExpandedOverride = false
                    binding.tvPairStatus.text = "Paired with ${result.hostname} ($host:$port). Syncing…"
                    if (TrackerForegroundService.isServiceRunning) {
                        TrackerForegroundService.requestSyncNow(this@MainActivity)
                    } else {
                        withContext(Dispatchers.IO) {
                            val unsynced = db.getUnsyncedSessions(100)
                            val resp = SyncClient.syncSessions(host, port, pin, null, unsynced)
                            if (resp.ok) {
                                db.markSynced(unsynced.map { Pair(it.id, it.endMs) })
                                prefs.lastPcBurnSec = resp.pcBurnSec
                                prefs.lastCombinedBurnSec = resp.totalBurnSec
                                prefs.lastSyncDate = resp.todayDate
                                prefs.lastSyncMs = System.currentTimeMillis()
                                prefs.lastPcSyncJson = resp.rawJson
                            }
                        }
                    }
                    refreshAll()
                } else {
                    binding.tvPairStatus.text = "Pairing failed: ${result.error}"
                }
            }
        }

        binding.btnWordBurned.setOnClickListener { setBurnWording("Time Burned") }
        binding.btnWordWasted.setOnClickListener { setBurnWording("Time Wasted") }
        binding.btnWordScroll.setOnClickListener { setBurnWording("Scroll Drain") }
        binding.btnWordLife.setOnClickListener { setBurnWording("Life Lost") }

        binding.swMilestones.setOnCheckedChangeListener { _, isChecked ->
            prefs.milestoneAlertsEnabled = isChecked
        }
        binding.swNightlyRecap.setOnCheckedChangeListener { _, isChecked ->
            prefs.nightlyRecapEnabled = isChecked
            NightlySummaryReceiver.scheduleOrCancel(this, isChecked)
        }
    }

    private fun setBreakdownFilter(f: String) {
        breakdownFilter = f
        val activeColor = ContextCompat.getColor(this, R.color.accent_burn)
        val dimColor = ContextCompat.getColor(this, R.color.text_dim)
        binding.tabAll.setTextColor(if (f == "all") activeColor else dimColor)
        binding.tabPhone.setTextColor(if (f == "mobile") activeColor else dimColor)
        binding.tabPc.setTextColor(if (f == "pc") activeColor else dimColor)
        refreshStatsAndStatus()
    }

    private fun setBurnWording(wording: String) {
        prefs.burnLabel = wording
        TrackerForegroundService.requestRefreshNotif(this)
        refreshStatsAndStatus()
        Toast.makeText(this, "Live notification wording: $wording", Toast.LENGTH_SHORT).show()
    }

    private fun refreshAll() {
        refreshPermissionBadges()
        applyCollapseStates()
        refreshStatsAndStatus()
    }

    private fun applyCollapseStates() {
        val allPermsReady = hasUsageAccessPermission() && TimeTruthAccessibilityService.isRunning && hasNotificationPermission()
        val showPerms = permExpandedOverride ?: !allPermsReady
        binding.permBody.visibility = if (showPerms) View.VISIBLE else View.GONE
        binding.tvPermChevron.text = if (showPerms) "▴" else "▾"
        binding.tvPermHeaderTitle.text = if (allPermsReady) "✓ Permissions Active (Tap to manage)" else "1. Tracking Permissions"
        binding.tvPermHeaderTitle.setTextColor(
            ContextCompat.getColor(this, if (allPermsReady) R.color.accent_green else R.color.text_primary)
        )

        val paired = prefs.isPaired()
        val showPair = pairExpandedOverride ?: !paired
        binding.pairBody.visibility = if (showPair) View.VISIBLE else View.GONE
        binding.tvPairChevron.text = if (showPair) "▴" else "▾"
        binding.tvPairHeaderTitle.text = if (paired) {
            "✓ Paired · ${prefs.lastPcHostname.ifBlank { prefs.pcHost }} (Tap to edit)"
        } else {
            "2. Sync With Windows PC (Wi-Fi)"
        }
        binding.tvPairHeaderTitle.setTextColor(
            ContextCompat.getColor(this, if (paired) R.color.accent_green else R.color.text_primary)
        )
    }

    private fun refreshPermissionBadges() {
        val hasUsage = hasUsageAccessPermission()
        binding.tvUsageStatus.text = if (hasUsage) "Granted ✓" else "Not granted — required"
        binding.tvUsageStatus.setTextColor(
            ContextCompat.getColor(this, if (hasUsage) R.color.accent_green else R.color.accent_mobile)
        )
        binding.btnGrantUsage.text = if (hasUsage) "Done ✓" else "Grant"

        val hasAccess = TimeTruthAccessibilityService.isRunning
        binding.tvAccessStatus.text = if (hasAccess) {
            "Active ✓ — detecting Reddit & Shorts inside Brave"
        } else {
            "Off — tap Enable for exact Brave URL & Shorts split"
        }
        binding.tvAccessStatus.setTextColor(
            ContextCompat.getColor(this, if (hasAccess) R.color.accent_green else R.color.accent_mobile)
        )
        binding.btnGrantAccess.text = if (hasAccess) "Active ✓" else "Enable"

        val pm = getSystemService(Context.POWER_SERVICE) as? PowerManager
        val ignoringBattery = pm?.isIgnoringBatteryOptimizations(packageName) == true
        binding.btnBattery.text = if (ignoringBattery) "Background OK ✓" else "Allow Background"
        binding.btnGrantNotif.text = if (hasNotificationPermission()) "Notif OK ✓" else "Live Notification"
    }

    private fun refreshStatsAndStatus() {
        val running = TrackerForegroundService.isServiceRunning
        binding.btnToggleTracking.text = if (running) "Stop Tracking" else "Start Tracking"
        binding.btnToggleTracking.setBackgroundColor(
            ContextCompat.getColor(this, if (running) R.color.bg_card_elev else R.color.accent_burn)
        )

        uiScope.launch {
            val summary = withContext(Dispatchers.IO) { db.getTodayMobileSummary() }
            val burnLabel = prefs.burnLabel
            val todayStr = SimpleDateFormat("yyyy-MM-dd", Locale.US).format(Date())
            val cachedPc = if (prefs.lastSyncDate == todayStr && prefs.lastPcSyncJson.isNotBlank()) {
                SyncClient.parseSyncJson(prefs.lastPcSyncJson).takeIf { it.ok }
            } else {
                null
            }

            val combinedSec = if (cachedPc != null) maxOf(cachedPc.totalBurnSec, summary.totalBurnSec) else summary.totalBurnSec
            val pcSec = cachedPc?.pcBurnSec ?: 0L
            val shortsTotal = cachedPc?.shortsCount ?: summary.shortsCount
            val pickupsTotal = cachedPc?.burnPickups ?: summary.burnPickups
            val maxBingeSec = cachedPc?.longestBingeSec ?: summary.longestBingeSec
            val deltaSec = if (cachedPc != null) cachedPc.deltaBurnSec else (summary.totalBurnSec - summary.yesterdayBurnSec)
            val prevSec = if (cachedPc != null) cachedPc.prevTotalBurnSec else summary.yesterdayBurnSec

            binding.tvBurnLabelHeader.text = "${burnLabel.uppercase(Locale.US)} · TODAY"
            binding.tvHeroTotal.text = TrackerForegroundService.formatDurationShort(combinedSec)
            binding.tvMobileSplit.text = "Mobile: ${TrackerForegroundService.formatDurationShort(summary.totalBurnSec)}"
            binding.tvPcSplit.text = if (cachedPc != null) {
                val ov = if (cachedPc.overlapBurnSec > 0) " (⚡${TrackerForegroundService.formatDurationShort(cachedPc.overlapBurnSec)} overlap)" else ""
                "PC: ${TrackerForegroundService.formatDurationShort(pcSec)}$ov"
            } else {
                "PC: Waiting for Wi-Fi"
            }

            // Yesterday Delta Badge
            if (prevSec > 0L || abs(deltaSec) > 30L) {
                binding.tvDeltaBadge.visibility = View.VISIBLE
                when {
                    deltaSec < -30L -> {
                        binding.tvDeltaBadge.text = "▼ ${TrackerForegroundService.formatDurationShort(abs(deltaSec))} vs yest."
                        binding.tvDeltaBadge.setTextColor(ContextCompat.getColor(this@MainActivity, R.color.accent_green))
                    }
                    deltaSec > 30L -> {
                        binding.tvDeltaBadge.text = "▲ +${TrackerForegroundService.formatDurationShort(deltaSec)} vs yest."
                        binding.tvDeltaBadge.setTextColor(ContextCompat.getColor(this@MainActivity, R.color.accent_burn))
                    }
                    else -> {
                        binding.tvDeltaBadge.text = "≈ Same as yest."
                        binding.tvDeltaBadge.setTextColor(ContextCompat.getColor(this@MainActivity, R.color.text_dim))
                    }
                }
            } else {
                binding.tvDeltaBadge.visibility = View.GONE
            }

            // Daily Soft Budget bar
            val budgetMin = prefs.dailyBudgetMin
            if (budgetMin > 0) {
                binding.budgetContainer.visibility = View.VISIBLE
                val pct = ((combinedSec.toDouble() / (budgetMin * 60.0)) * 100.0).roundToInt()
                binding.tvBudgetLabel.text = "Daily Soft Target: ${TrackerForegroundService.formatDurationShort(combinedSec)} / ${budgetMin}m"
                binding.tvBudgetPct.text = "$pct%"
                binding.pbBudget.progress = pct.coerceIn(0, 100)
                val barColor = ContextCompat.getColor(
                    this@MainActivity,
                    when {
                        pct >= 100 -> R.color.accent_burn
                        pct >= 75 -> R.color.accent_mobile
                        else -> R.color.accent_green
                    }
                )
                binding.pbBudget.progressTintList = ColorStateList.valueOf(barColor)
            } else {
                binding.budgetContainer.visibility = View.GONE
            }

            // Telemetry tiles
            binding.tvShortsCount.text = shortsTotal.toString()
            binding.tvPickupsCount.text = pickupsTotal.toString()
            binding.tvMaxBinge.text = if (maxBingeSec > 0L) TrackerForegroundService.formatDurationShort(maxBingeSec) else "—"

            val monthlyHrs = ((combinedSec * 30.0) / 3600.0 * 10.0).roundToInt() / 10.0
            binding.tvPaceReality.text = if (combinedSec >= 60L) {
                "At today's pace: ~$monthlyHrs hrs/month gone to Shorts, Reddit & distractions."
            } else {
                "Clean slate so far today — stay intentional."
            }

            // PC Live strip
            if (cachedPc != null && TrackerForegroundService.lastPcOnline) {
                binding.pcLiveCard.visibility = View.VISIBLE
                val pcNowTxt = if (cachedPc.pcNowActive && cachedPc.pcNowLabel.isNotBlank()) {
                    "💻 PC Right Now: ${cachedPc.pcNowLabel}"
                } else {
                    "💻 PC Right Now: Idle"
                }
                binding.tvPcLiveNow.text = pcNowTxt
            } else if (prefs.isPaired()) {
                binding.pcLiveCard.visibility = View.VISIBLE
                binding.tvPcLiveNow.text = "💻 PC Offline — tap Sync when on Wi-Fi"
            } else {
                binding.pcLiveCard.visibility = View.GONE
            }

            // Visual Breakdown Bars (PC + Mobile combined!)
            renderVisualBreakdownBars(cachedPc, summary)

            // Subreddits block
            val subLines = when {
                cachedPc != null && cachedPc.subreddits.isNotEmpty() -> cachedPc.subreddits.take(6).map {
                    val dTag = when (it.device) {
                        "pc" -> "[PC]"
                        "both" -> "[PC+Mob]"
                        else -> "[Mob]"
                    }
                    "• %-18s %-8s %s".format(it.subreddit.take(18), dTag, TrackerForegroundService.formatDurationShort(it.durationSec))
                }
                summary.topSubreddits.isNotEmpty() -> summary.topSubreddits.map { (sub, sec) ->
                    "• %-22s %s".format(sub.take(22), TrackerForegroundService.formatDurationShort(sec))
                }
                else -> emptyList()
            }
            binding.tvSubredditsBlock.text = if (subLines.isEmpty()) {
                "No Reddit subreddits logged yet today."
            } else {
                subLines.joinToString("\n")
            }

            // Recent Sessions Timeline
            val timeFmt = SimpleDateFormat("hh:mm a", Locale.US)
            val sessLines = when {
                cachedPc != null && cachedPc.recentBurnSessions.isNotEmpty() -> cachedPc.recentBurnSessions.take(8).map { s ->
                    val tag = if (s.device == "pc") "PC " else "MOB"
                    val extra = when {
                        s.target == "youtube_shorts" && s.shortsCount > 0 -> " (${s.shortsCount} shorts)"
                        s.target == "reddit" && s.subDetail.isNotBlank() -> " · ${s.subDetail}"
                        else -> ""
                    }
                    "${timeFmt.format(Date(s.startMs))} [$tag] ${s.label.substringBefore(" (")}$extra — ${TrackerForegroundService.formatDurationShort(s.durationSec)}"
                }
                summary.recentBurnSessions.isNotEmpty() -> summary.recentBurnSessions.take(8).map { s ->
                    val extra = if (s.target == "reddit" && s.subDetail.isNotBlank()) " · ${s.subDetail}" else ""
                    "${timeFmt.format(Date(s.startMs))} [MOB] ${s.label}$extra — ${TrackerForegroundService.formatDurationShort(s.durationSec)}"
                }
                else -> emptyList()
            }
            binding.tvRecentSessionsBlock.text = if (sessLines.isEmpty()) {
                "No distraction sessions logged yet today."
            } else {
                sessLines.joinToString("\n")
            }

            val syncText = when {
                !running -> "Tracking paused · ${summary.pendingSyncCount} unsynced"
                !prefs.isPaired() -> "Tracking locally (not paired with PC)"
                TrackerForegroundService.lastPcOnline -> "Live · Synced with ${prefs.lastPcHostname.ifBlank { prefs.pcHost }}"
                else -> "Offline · ${summary.pendingSyncCount} queued (${TrackerForegroundService.lastSyncError.ifBlank { "waiting for Wi-Fi" }})"
            }
            binding.tvSyncSubtitle.text = syncText
        }
    }

    private fun renderVisualBreakdownBars(cachedPc: PcSyncResponse?, summary: TodayMobileSummary) {
        val container = binding.breakdownBarsContainer
        container.removeAllViews()

        val allItems: List<Triple<String, String, Long>> = if (cachedPc != null && cachedPc.topAllTargets.isNotEmpty()) {
            cachedPc.topAllTargets.map { Triple(it.device, it.label, it.durationSec) }
        } else {
            summary.topBurnTargets.map { Triple("mobile", it.first, it.second) }
        }

        val filtered = allItems.filter { (dev, _, _) ->
            when (breakdownFilter) {
                "pc" -> dev == "pc"
                "mobile" -> dev == "mobile"
                else -> true
            }
        }

        if (filtered.isEmpty()) {
            val emptyTv = TextView(this).apply {
                text = "No activity tracked for this filter yet today."
                setTextColor(ContextCompat.getColor(this@MainActivity, R.color.text_muted))
                textSize = 12.5f
                setPadding(0, dp(8), 0, dp(8))
            }
            container.addView(emptyTv)
            return
        }

        val maxSec = maxOf(1L, filtered.maxOf { it.third })
        val sumSec = maxOf(1L, filtered.sumOf { it.third })

        for ((dev, label, sec) in filtered.take(10)) {
            val row = LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                setPadding(0, dp(6), 0, dp(6))
            }

            val topRow = LinearLayout(this).apply {
                orientation = LinearLayout.HORIZONTAL
                gravity = Gravity.CENTER_VERTICAL
            }

            val tagTv = TextView(this).apply {
                text = if (dev == "pc") "PC" else "MOB"
                textSize = 10f
                setTypeface(null, Typeface.BOLD)
                setTextColor(ContextCompat.getColor(this@MainActivity, if (dev == "pc") R.color.accent_blue else R.color.accent_mobile))
                setPadding(0, 0, dp(8), 0)
            }

            val lblTv = TextView(this).apply {
                text = label
                textSize = 13f
                setTypeface(null, Typeface.BOLD)
                setTextColor(ContextCompat.getColor(this@MainActivity, R.color.text_primary))
                layoutParams = LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f)
            }

            val share = ((sec.toDouble() / sumSec.toDouble()) * 100.0).roundToInt()
            val durTv = TextView(this).apply {
                text = "${TrackerForegroundService.formatDurationShort(sec)} ($share%)"
                textSize = 12.5f
                typeface = Typeface.MONOSPACE
                setTextColor(ContextCompat.getColor(this@MainActivity, R.color.text_dim))
            }

            topRow.addView(tagTv)
            topRow.addView(lblTv)
            topRow.addView(durTv)

            val bar = ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal).apply {
                max = 100
                progress = ((sec.toDouble() / maxSec.toDouble()) * 100.0).roundToInt().coerceIn(4, 100)
                progressTintList = ColorStateList.valueOf(
                    ContextCompat.getColor(this@MainActivity, if (dev == "pc") R.color.accent_burn else R.color.accent_mobile)
                )
                layoutParams = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, dp(6)).apply {
                    topMargin = dp(4)
                }
            }

            row.addView(topRow)
            row.addView(bar)
            container.addView(row)
        }
    }

    private fun dp(v: Int): Int = (v * resources.displayMetrics.density).roundToInt()

    private fun hasUsageAccessPermission(): Boolean {
        val appOps = getSystemService(Context.APP_OPS_SERVICE) as? AppOpsManager ?: return false
        val mode = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            appOps.unsafeCheckOpNoThrow(AppOpsManager.OPSTR_GET_USAGE_STATS, Process.myUid(), packageName)
        } else {
            @Suppress("DEPRECATION")
            appOps.checkOpNoThrow(AppOpsManager.OPSTR_GET_USAGE_STATS, Process.myUid(), packageName)
        }
        return mode == AppOpsManager.MODE_ALLOWED
    }

    private fun hasNotificationPermission(): Boolean {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) ==
                PackageManager.PERMISSION_GRANTED
        } else {
            true
        }
    }
}
