package com.timetruth.app

import android.content.Context

class PrefsStore(context: Context) {
    private val prefs = context.getSharedPreferences("timetruth_prefs", Context.MODE_PRIVATE)

    var pcHost: String
        get() = prefs.getString("pc_host", "") ?: ""
        set(value) = prefs.edit().putString("pc_host", value.trim()).apply()

    var pcPort: Int
        get() = prefs.getInt("pc_port", 9867)
        set(value) = prefs.edit().putInt("pc_port", value).apply()

    var pin: String
        get() = prefs.getString("pin", "") ?: ""
        set(value) = prefs.edit().putString("pin", value.trim()).apply()

    var trackingEnabled: Boolean
        get() = prefs.getBoolean("tracking_enabled", false)
        set(value) = prefs.edit().putBoolean("tracking_enabled", value).apply()

    var burnLabel: String
        get() = prefs.getString("burn_label", "Time Burned") ?: "Time Burned"
        set(value) = prefs.edit().putString("burn_label", value.ifBlank { "Time Burned" }).apply()

    var dailyBudgetMin: Int
        get() = prefs.getInt("daily_budget_min", 30)
        set(value) = prefs.edit().putInt("daily_budget_min", value).apply()

    var milestoneAlertsEnabled: Boolean
        get() = prefs.getBoolean("milestone_alerts", true)
        set(value) = prefs.edit().putBoolean("milestone_alerts", value).apply()

    var nightlyRecapEnabled: Boolean
        get() = prefs.getBoolean("nightly_recap", true)
        set(value) = prefs.edit().putBoolean("nightly_recap", value).apply()

    var lastMilestoneDate: String
        get() = prefs.getString("last_milestone_date", "") ?: ""
        set(value) = prefs.edit().putString("last_milestone_date", value).apply()

    var lastMilestoneLevel: Int
        get() = prefs.getInt("last_milestone_level", 0)
        set(value) = prefs.edit().putInt("last_milestone_level", value).apply()

    var lastPcHostname: String
        get() = prefs.getString("last_pc_hostname", "") ?: ""
        set(value) = prefs.edit().putString("last_pc_hostname", value).apply()

    var lastPcBurnSec: Long
        get() = prefs.getLong("last_pc_burn_sec", 0L)
        set(value) = prefs.edit().putLong("last_pc_burn_sec", value).apply()

    var lastCombinedBurnSec: Long
        get() = prefs.getLong("last_combined_burn_sec", 0L)
        set(value) = prefs.edit().putLong("last_combined_burn_sec", value).apply()

    var lastSyncDate: String
        get() = prefs.getString("last_sync_date", "") ?: ""
        set(value) = prefs.edit().putString("last_sync_date", value).apply()

    var lastSyncMs: Long
        get() = prefs.getLong("last_sync_ms", 0L)
        set(value) = prefs.edit().putLong("last_sync_ms", value).apply()

    var lastPcSyncJson: String
        get() = prefs.getString("last_pc_sync_json", "") ?: ""
        set(value) = prefs.edit().putString("last_pc_sync_json", value).apply()

    fun isPaired(): Boolean = pcHost.isNotBlank() && pin.length == 6
}
