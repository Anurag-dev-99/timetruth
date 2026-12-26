package com.timetruth.app

import android.Manifest
import android.app.AppOpsManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.os.Process
import android.provider.Settings
import android.widget.Toast
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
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
import kotlin.math.roundToInt

class MainActivity : AppCompatActivity() {

    private lateinit var binding: ActivityMainBinding
    private lateinit var prefs: PrefsStore
    private lateinit var db: SessionDbHelper
    private val uiScope = CoroutineScope(SupervisorJob() + Dispatchers.Main)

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

        prefs = PrefsStore(this)
        db = SessionDbHelper(this)

        binding.etHost.setText(prefs.pcHost)
        binding.etPort.setText(prefs.pcPort.toString())
        binding.etPin.setText(prefs.pin)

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
        try {
            unregisterReceiver(stateReceiver)
        } catch (_: Exception) {
        }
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
            binding.tvPairStatus.text = "Scanning computer-room Wi-Fi for TimeTruth PC…"
            uiScope.launch {
                val found = withContext(Dispatchers.IO) { LanDiscovery.discover(2000) }
                binding.btnScanWifi.isEnabled = true
                if (found.isEmpty()) {
                    binding.tvPairStatus.text = "No PC found. Make sure TimeTruth.exe is running on the same Wi-Fi and allowed through Windows Firewall."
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
                binding.tvPairStatus.text = "Enter the exact 6-digit PIN shown on your PC."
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
                    if (result.burnLabel.isNotBlank()) {
                        prefs.burnLabel = result.burnLabel
                    }
                    binding.tvPairStatus.text = "Paired with ${result.hostname} ($host:$port). Syncing now…"
                    if (TrackerForegroundService.isServiceRunning) {
                        TrackerForegroundService.requestSyncNow(this@MainActivity)
                    } else {
                        // Do an immediate one-shot sync even if service wasn't started yet
                        withContext(Dispatchers.IO) {
                            val unsynced = db.getUnsyncedSessions(100)
                            val resp = SyncClient.syncSessions(host, port, pin, null, unsynced)
                            if (resp.ok) {
                                db.markSynced(unsynced.map { Pair(it.id, it.endMs) })
                                prefs.lastPcBurnSec = resp.pcBurnSec
                                prefs.lastCombinedBurnSec = resp.totalBurnSec
                                prefs.lastSyncDate = resp.todayDate
                                prefs.lastSyncMs = System.currentTimeMillis()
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
    }

    private fun setBurnWording(wording: String) {
        prefs.burnLabel = wording
        TrackerForegroundService.requestRefreshNotif(this)
        refreshStatsAndStatus()
        Toast.makeText(this, "Notification wording: $wording", Toast.LENGTH_SHORT).show()
    }

    private fun refreshAll() {
        refreshPermissionBadges()
        refreshStatsAndStatus()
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
            val hasFreshPcSync = prefs.lastSyncDate == todayStr && prefs.lastSyncMs > 0L

            val combinedSec = if (hasFreshPcSync) {
                maxOf(prefs.lastCombinedBurnSec, summary.totalBurnSec)
            } else {
                summary.totalBurnSec
            }

            binding.tvBurnLabelHeader.text = "${burnLabel.uppercase(Locale.US)} · TODAY"
            binding.tvHeroTotal.text = TrackerForegroundService.formatDurationShort(combinedSec)
            binding.tvMobileSplit.text = "Mobile: ${TrackerForegroundService.formatDurationShort(summary.totalBurnSec)}"
            binding.tvPcSplit.text = if (hasFreshPcSync) {
                "PC: ${TrackerForegroundService.formatDurationShort(prefs.lastPcBurnSec)}"
            } else {
                "PC: Not synced yet"
            }

            val monthlyHrs = ((combinedSec * 30.0) / 3600.0 * 10.0).roundToInt() / 10.0
            binding.tvPaceReality.text = if (combinedSec >= 60L) {
                "At today's pace: ~$monthlyHrs hrs/month gone to Shorts, Reddit & distractions."
            } else {
                "Clean slate so far today — stay intentional."
            }

            binding.tvBreakdownList.text = if (summary.topBurnTargets.isEmpty()) {
                "No mobile distraction sessions logged yet today."
            } else {
                summary.topBurnTargets.joinToString("\n") { (lbl, sec) ->
                    "• %-26s %s".format(lbl.take(26), TrackerForegroundService.formatDurationShort(sec))
                }
            }

            val syncText = when {
                !running -> "Tracking paused · ${summary.pendingSyncCount} unsynced"
                !prefs.isPaired() -> "Tracking locally (not paired with PC)"
                TrackerForegroundService.lastPcOnline -> "Live · Synced with ${prefs.lastPcHostname.ifBlank { prefs.pcHost }}"
                else -> "Tracking offline · ${summary.pendingSyncCount} pending (${TrackerForegroundService.lastSyncError.ifBlank { "waiting for Wi-Fi" }})"
            }
            binding.tvSyncSubtitle.text = syncText

            if (prefs.isPaired() && binding.tvPairStatus.text.startsWith("Not paired")) {
                binding.tvPairStatus.text = "Paired with ${prefs.lastPcHostname.ifBlank { prefs.pcHost }} (${prefs.pcHost}:${prefs.pcPort})"
            }
        }
    }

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
