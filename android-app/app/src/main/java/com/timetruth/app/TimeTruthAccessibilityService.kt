package com.timetruth.app

import android.accessibilityservice.AccessibilityService
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo

/**
 * Lightweight AccessibilityService that reads:
 *  1) Active URL bar inside Brave, Chrome, Edge, Firefox, Samsung Internet
 *     (retaining the last URL while Brave auto-hides its toolbar during scrolling)
 *  2) Whether the native YouTube app is currently playing YouTube Shorts
 *  3) Instant foreground package changes
 */
class TimeTruthAccessibilityService : AccessibilityService() {

    companion object {
        @Volatile
        var isRunning: Boolean = false
            private set

        @Volatile
        var currentPackage: String = ""
            private set

        @Volatile
        var currentPackageUpdatedMs: Long = 0L
            private set

        @Volatile
        var lastBrowserPackage: String = ""
            private set

        @Volatile
        var lastBrowserUrl: String = ""
            private set

        @Volatile
        var lastBrowserTitle: String = ""
            private set

        @Volatile
        var lastBrowserUrlMs: Long = 0L
            private set

        @Volatile
        var lastYouTubeIsShorts: Boolean = false
            private set

        @Volatile
        var lastYouTubeCheckedMs: Long = 0L
            private set

        private val urlBarIds = mapOf(
            "com.brave.browser" to listOf("com.brave.browser:id/url_bar"),
            "com.brave.browser_beta" to listOf("com.brave.browser_beta:id/url_bar"),
            "com.brave.browser_nightly" to listOf("com.brave.browser_nightly:id/url_bar"),
            "com.android.chrome" to listOf("com.android.chrome:id/url_bar"),
            "com.chrome.beta" to listOf("com.chrome.beta:id/url_bar"),
            "com.microsoft.emmx" to listOf("com.microsoft.emmx:id/url_bar"),
            "org.mozilla.firefox" to listOf(
                "org.mozilla.firefox:id/mozac_browser_toolbar_url_view",
                "org.mozilla.firefox:id/url_bar_title"
            ),
            "com.sec.android.app.sbrowser" to listOf("com.sec.android.app.sbrowser:id/location_bar_edit_text"),
            "com.opera.browser" to listOf("com.opera.browser:id/url_field"),
            "com.kiwibrowser.browser" to listOf("com.kiwibrowser.browser:id/url_bar")
        )

        private val youtubeShortsIds = listOf(
            "reel_recycler",
            "reel_player_page_container",
            "reel_watch_fragment_root",
            "reel_watch_player",
            "shorts_player"
        )
    }

    private var lastInspectMs: Long = 0L

    override fun onServiceConnected() {
        super.onServiceConnected()
        isRunning = true
    }

    override fun onDestroy() {
        isRunning = false
        super.onDestroy()
    }

    override fun onInterrupt() {
        // Nothing blocking to interrupt
    }

    override fun onAccessibilityEvent(event: AccessibilityEvent?) {
        if (event == null) return
        val pkg = event.packageName?.toString()?.trim().orEmpty()
        if (pkg.isEmpty()) return

        val now = System.currentTimeMillis()
        val isWindowChange = event.eventType == AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED

        if (isWindowChange && !ActivityClassifier.isIgnoredPackage(pkg)) {
            if (pkg != currentPackage) {
                // User switched apps — clear stale browser URL if leaving that browser
                if (pkg != lastBrowserPackage) {
                    lastBrowserUrl = ""
                    lastBrowserTitle = ""
                }
                if (!ActivityClassifier.isYouTubePackage(pkg)) {
                    lastYouTubeIsShorts = false
                }
            }
            currentPackage = pkg
            currentPackageUpdatedMs = now
        }

        // Only inspect accessibility tree for browsers and YouTube (throttled to ~650ms)
        val isBrowser = ActivityClassifier.isBrowserPackage(pkg)
        val isYouTube = ActivityClassifier.isYouTubePackage(pkg)
        if (!isBrowser && !isYouTube) return

        if (!isWindowChange && (now - lastInspectMs) < 650L) {
            return
        }
        lastInspectMs = now

        val root = rootInActiveWindow ?: return
        try {
            if (isBrowser) {
                inspectBrowserRoot(pkg, root, now)
            } else if (isYouTube) {
                inspectYouTubeRoot(pkg, root, now)
            }
        } catch (_: Exception) {
        }
    }

    private fun inspectBrowserRoot(pkg: String, root: AccessibilityNodeInfo, now: Long) {
        val ids = urlBarIds[pkg].orEmpty()
        var detectedUrl: String? = null

        for (viewId in ids) {
            val nodes = root.findAccessibilityNodeInfosByViewId(viewId)
            if (!nodes.isNullOrEmpty()) {
                for (node in nodes) {
                    val text = node.text?.toString()?.trim().orEmpty()
                    if (text.isNotEmpty() && ActivityClassifier.parseHostAndPath(text) != null) {
                        detectedUrl = text
                        break
                    }
                }
                if (detectedUrl != null) break
            }
        }

        // Fallback: scan shallow toolbar nodes for a URL-like EditText if OEM/browser changed resource ID
        if (detectedUrl == null) {
            detectedUrl = findUrlLikeNode(root, depth = 0, maxDepth = 5)
        }

        // Only update when we actually read a valid URL (preserves last URL when Brave hides address bar while scrolling!)
        if (!detectedUrl.isNullOrBlank()) {
            lastBrowserPackage = pkg
            lastBrowserUrl = detectedUrl
            lastBrowserUrlMs = now
        } else if (lastBrowserPackage != pkg) {
            lastBrowserPackage = pkg
            lastBrowserUrl = ""
        }
    }

    private fun findUrlLikeNode(node: AccessibilityNodeInfo?, depth: Int, maxDepth: Int): String? {
        if (node == null || depth > maxDepth) return null
        val cls = node.className?.toString().orEmpty()
        if (cls.endsWith("EditText") || cls.endsWith("TextView")) {
            val txt = node.text?.toString()?.trim().orEmpty()
            if (txt.length in 4..260 && !txt.contains(' ') && txt.contains('.')) {
                val resId = node.viewIdResourceName.orEmpty().lowercase()
                if (resId.contains("url") || resId.contains("location") || resId.contains("omnibox") || resId.contains("address")) {
                    if (ActivityClassifier.parseHostAndPath(txt) != null) {
                        return txt
                    }
                }
            }
        }
        val count = minOf(node.childCount, 24)
        for (i in 0 until count) {
            val found = findUrlLikeNode(node.getChild(i), depth + 1, maxDepth)
            if (found != null) return found
        }
        return null
    }

    private fun inspectYouTubeRoot(pkg: String, root: AccessibilityNodeInfo, now: Long) {
        var inShorts = false
        for (suffix in youtubeShortsIds) {
            val fullId = "$pkg:id/$suffix"
            val nodes = root.findAccessibilityNodeInfosByViewId(fullId)
            if (!nodes.isNullOrEmpty()) {
                for (n in nodes) {
                    if (n.isVisibleToUser) {
                        inShorts = true
                        break
                    }
                }
                if (inShorts) break
            }
        }

        // Secondary check: selected "Shorts" tab / Shorts remix/subscribe overlay
        if (!inShorts) {
            val shortsTabNodes = root.findAccessibilityNodeInfosByText("Shorts")
            if (!shortsTabNodes.isNullOrEmpty()) {
                for (n in shortsTabNodes) {
                    if (n.isSelected && n.isVisibleToUser) {
                        inShorts = true
                        break
                    }
                }
            }
        }

        lastYouTubeIsShorts = inShorts
        lastYouTubeCheckedMs = now
    }
}
