package com.timetruth.app

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        if (intent?.action == Intent.ACTION_BOOT_COMPLETED) {
            val prefs = PrefsStore(context)
            if (prefs.trackingEnabled) {
                TrackerForegroundService.start(context)
            }
        }
    }
}
