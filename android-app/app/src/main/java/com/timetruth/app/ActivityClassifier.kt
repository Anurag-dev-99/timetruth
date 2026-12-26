package com.timetruth.app

import java.net.URI
import java.util.Locale

data class ClassifiedMobileActivity(
    val target: String,
    val label: String,
    val app: String,
    val domain: String,
    val subDetail: String = "",
    val shortId: String = "",
    val title: String = "",
    val isBurnDefault: Boolean,
    val source: String
)

object ActivityClassifier {

    private val browserPackages = mapOf(
        "com.brave.browser" to "Brave",
        "com.brave.browser_beta" to "Brave",
        "com.brave.browser_nightly" to "Brave",
        "com.android.chrome" to "Chrome",
        "com.chrome.beta" to "Chrome",
        "com.microsoft.emmx" to "Edge",
        "org.mozilla.firefox" to "Firefox",
        "org.mozilla.fenix" to "Firefox",
        "com.sec.android.app.sbrowser" to "Samsung Internet",
        "com.opera.browser" to "Opera",
        "com.kiwibrowser.browser" to "Kiwi"
    )

    private val youtubePackages = setOf(
        "com.google.android.youtube",
        "app.revanced.android.youtube",
        "app.rvx.android.youtube"
    )

    private val redditPackages = setOf(
        "com.reddit.frontpage",
        "com.rubenmayayo.reddit",
        "ml.docilealligator.infinityforreddit",
        "com.laurencedawson.reddit_sync",
        "com.andrewshu.android.reddit"
    )

    private val ignoredPackages = setOf(
        "com.timetruth.app",
        "com.android.systemui",
        "android",
        "com.android.launcher",
        "com.android.launcher3",
        "com.google.android.apps.nexuslauncher",
        "com.miui.home",
        "com.sec.android.app.launcher",
        "com.oneplus.launcher",
        "com.oppo.launcher",
        "com.bbk.launcher2",
        "com.vivo.launcher",
        "com.teslacoilsw.launcher",
        "com.microsoft.launcher",
        "com.android.permissioncontroller",
        "com.google.android.permissioncontroller",
        "com.android.settings"
    )

    fun isBrowserPackage(packageName: String): Boolean = browserPackages.containsKey(packageName)

    fun isYouTubePackage(packageName: String): Boolean = youtubePackages.contains(packageName)

    fun isIgnoredPackage(packageName: String): Boolean {
        val pkg = packageName.trim().lowercase(Locale.US)
        if (pkg.isEmpty()) return true
        if (ignoredPackages.contains(pkg)) return true
        if (pkg.contains("launcher") || pkg.contains("inputmethod") || pkg.contains("keyboard")) {
            return true
        }
        return false
    }

    fun extractShortId(urlPath: String): String {
        val parts = urlPath.trim('/').split('/').filter { it.isNotBlank() }
        if (parts.size >= 2 && parts[0].equals("shorts", ignoreCase = true)) {
            val id = parts[1].trim()
            if (id.isNotEmpty() && id.length <= 32) return id
        }
        return ""
    }

    fun extractSubreddit(urlPath: String): String {
        val parts = urlPath.trim('/').split('/').filter { it.isNotBlank() }
        if (parts.size >= 2 && parts[0].equals("r", ignoreCase = true)) {
            val sub = parts[1].trim()
            if (sub.isNotEmpty() && sub.length <= 48) return "r/$sub"
        }
        if (parts.isNotEmpty()) {
            when (parts[0].lowercase(Locale.US)) {
                "popular" -> return "r/popular"
                "all" -> return "r/all"
            }
        }
        return "Home Feed"
    }

    fun classify(
        packageName: String,
        browserUrl: String? = null,
        youtubeIsShorts: Boolean = false,
        title: String? = null,
        appDisplayName: String? = null,
        fromAccessibility: Boolean = false
    ): ClassifiedMobileActivity? {
        val pkg = packageName.trim()
        if (isIgnoredPackage(pkg)) return null
        val src = if (fromAccessibility) "accessibility" else "usage_stats"
        val cleanTitle = (title ?: "").trim().take(120)

        val browserName = browserPackages[pkg]
        if (browserName != null) {
            return classifyBrowser(browserName, browserUrl, cleanTitle, fromAccessibility)
        }

        if (redditPackages.contains(pkg)) {
            return ClassifiedMobileActivity(
                target = "reddit",
                label = "Reddit (App)",
                app = "Reddit",
                domain = "reddit.com",
                subDetail = "Reddit App",
                title = cleanTitle,
                isBurnDefault = true,
                source = src
            )
        }

        if (youtubePackages.contains(pkg)) {
            return if (youtubeIsShorts) {
                ClassifiedMobileActivity(
                    target = "youtube_shorts",
                    label = "YouTube Shorts (App)",
                    app = "YouTube",
                    domain = "youtube.com",
                    title = cleanTitle,
                    isBurnDefault = true,
                    source = "accessibility"
                )
            } else {
                ClassifiedMobileActivity(
                    target = "youtube",
                    label = "YouTube (App)",
                    app = "YouTube",
                    domain = "youtube.com",
                    title = cleanTitle,
                    isBurnDefault = true,
                    source = src
                )
            }
        }

        when (pkg) {
            "com.instagram.android" -> return ClassifiedMobileActivity("instagram", "Instagram (App)", "Instagram", "instagram.com", title = cleanTitle, isBurnDefault = true, source = src)
            "com.twitter.android" -> return ClassifiedMobileActivity("twitter", "X / Twitter (App)", "X", "x.com", title = cleanTitle, isBurnDefault = true, source = src)
            "com.zhiliaoapp.musically", "com.ss.android.ugc.trill" -> return ClassifiedMobileActivity("tiktok", "TikTok (App)", "TikTok", "tiktok.com", title = cleanTitle, isBurnDefault = true, source = src)
            "com.facebook.katana", "com.facebook.lite" -> return ClassifiedMobileActivity("facebook", "Facebook (App)", "Facebook", "facebook.com", title = cleanTitle, isBurnDefault = true, source = src)
            "com.snapchat.android" -> return ClassifiedMobileActivity("snapchat", "Snapchat (App)", "Snapchat", "snapchat.com", title = cleanTitle, isBurnDefault = true, source = src)
            "com.instagram.barcelona" -> return ClassifiedMobileActivity("threads", "Threads (App)", "Threads", "threads.net", title = cleanTitle, isBurnDefault = true, source = src)
            "tv.twitch.android.app" -> return ClassifiedMobileActivity("twitch", "Twitch (App)", "Twitch", "twitch.tv", title = cleanTitle, isBurnDefault = true, source = src)
            "com.netflix.mediaclient" -> return ClassifiedMobileActivity("netflix", "Netflix (App)", "Netflix", "netflix.com", title = cleanTitle, isBurnDefault = true, source = src)
            "in.startv.hotstar", "com.jio.media.ondemand" -> return ClassifiedMobileActivity("hotstar", "JioHotstar (App)", "JioHotstar", "hotstar.com", title = cleanTitle, isBurnDefault = true, source = src)
            "com.amazon.avod.thirdpartyclient" -> return ClassifiedMobileActivity("primevideo", "Prime Video (App)", "Prime Video", "primevideo.com", title = cleanTitle, isBurnDefault = true, source = src)
        }

        val friendly = appDisplayName?.takeIf { it.isNotBlank() } ?: pkg.substringAfterLast('.').replaceFirstChar { it.uppercase() }
        return ClassifiedMobileActivity(
            target = "mobile_app:${pkg.lowercase(Locale.US)}",
            label = "$friendly (Phone)",
            app = friendly,
            domain = "",
            title = cleanTitle,
            isBurnDefault = false,
            source = src
        )
    }

    fun classifyBrowser(
        browserName: String,
        rawUrl: String?,
        title: String = "",
        fromAccessibility: Boolean = true
    ): ClassifiedMobileActivity {
        val urlText = (rawUrl ?: "").trim()
        val parsed = parseHostAndPath(urlText)
        val src = if (fromAccessibility && parsed != null) "accessibility" else "usage_stats"

        if (parsed != null) {
            val host = parsed.first
            val rawPath = parsed.second
            val pathLower = rawPath.lowercase(Locale.US)

            if (host == "youtube.com" || host == "youtu.be" || host.endsWith(".youtube.com")) {
                return if (pathLower.startsWith("/shorts")) {
                    val sid = extractShortId(rawPath)
                    ClassifiedMobileActivity(
                        target = "youtube_shorts",
                        label = "YouTube Shorts ($browserName)",
                        app = browserName,
                        domain = "youtube.com",
                        subDetail = sid,
                        shortId = sid,
                        title = title,
                        isBurnDefault = true,
                        source = src
                    )
                } else {
                    ClassifiedMobileActivity(
                        target = "youtube",
                        label = "YouTube ($browserName)",
                        app = browserName,
                        domain = "youtube.com",
                        title = title,
                        isBurnDefault = true,
                        source = src
                    )
                }
            }

            if (host == "reddit.com" || host == "redd.it" || host.endsWith(".reddit.com")) {
                val sub = extractSubreddit(rawPath)
                return ClassifiedMobileActivity(
                    target = "reddit",
                    label = "Reddit ($browserName)",
                    app = browserName,
                    domain = "reddit.com",
                    subDetail = sub,
                    title = title,
                    isBurnDefault = true,
                    source = src
                )
            }

            if (host == "instagram.com" || host.endsWith(".instagram.com")) {
                return ClassifiedMobileActivity("instagram", "Instagram ($browserName)", browserName, "instagram.com", title = title, isBurnDefault = true, source = src)
            }
            if (host == "x.com" || host == "twitter.com" || host.endsWith(".twitter.com")) {
                return ClassifiedMobileActivity("twitter", "X / Twitter ($browserName)", browserName, host, title = title, isBurnDefault = true, source = src)
            }
            if (host == "facebook.com" || host == "fb.com" || host.endsWith(".facebook.com")) {
                return ClassifiedMobileActivity("facebook", "Facebook ($browserName)", browserName, "facebook.com", title = title, isBurnDefault = true, source = src)
            }
            if (host == "threads.net") {
                return ClassifiedMobileActivity("threads", "Threads ($browserName)", browserName, "threads.net", title = title, isBurnDefault = true, source = src)
            }
            if (host == "twitch.tv" || host.endsWith(".twitch.tv")) {
                return ClassifiedMobileActivity("twitch", "Twitch ($browserName)", browserName, "twitch.tv", title = title, isBurnDefault = true, source = src)
            }
            if (host == "netflix.com") {
                return ClassifiedMobileActivity("netflix", "Netflix ($browserName)", browserName, "netflix.com", title = title, isBurnDefault = true, source = src)
            }
            if (host == "hotstar.com" || host == "jiocinema.com") {
                return ClassifiedMobileActivity("hotstar", "JioHotstar ($browserName)", browserName, host, title = title, isBurnDefault = true, source = src)
            }

            return ClassifiedMobileActivity(
                target = "site:$host",
                label = "$host ($browserName)",
                app = browserName,
                domain = host,
                title = title,
                isBurnDefault = false,
                source = src
            )
        }

        val key = "${browserName.lowercase(Locale.US)}_other"
        return ClassifiedMobileActivity(
            target = key,
            label = "$browserName (Other / No URL)",
            app = browserName,
            domain = "",
            title = title,
            isBurnDefault = false,
            source = "usage_stats"
        )
    }

    fun parseHostAndPath(raw: String): Pair<String, String>? {
        val cleaned = raw.trim()
        if (cleaned.isEmpty() || cleaned.contains(' ')) return null
        if (!cleaned.contains('.')) return null

        val lower = cleaned.lowercase(Locale.US)
        if (lower.startsWith("chrome://") || lower.startsWith("brave://") || lower.startsWith("about:")) {
            return null
        }

        val withScheme = if (cleaned.contains("://")) cleaned else "https://$cleaned"
        return try {
            val uri = URI(withScheme)
            val rawHost = uri.host ?: return null
            val host = normalizeHost(rawHost)
            if (host.isEmpty() || !host.contains('.')) return null
            val path = uri.rawPath ?: ""
            Pair(host, path)
        } catch (_: Exception) {
            val stripped = cleaned.substringAfter("://")
            val hostPart = stripped.substringBefore('/').substringBefore('?').substringBefore(':')
            val host = normalizeHost(hostPart)
            if (host.isEmpty() || !host.contains('.')) return null
            val path = if (stripped.contains('/')) "/" + stripped.substringAfter('/').substringBefore('?') else ""
            Pair(host, path)
        }
    }

    private fun normalizeHost(host: String): String {
        var h = host.trim().lowercase(Locale.US)
        if (h.startsWith("www.")) h = h.removePrefix("www.")
        if (h.startsWith("m.")) h = h.removePrefix("m.")
        if (h.startsWith("mobile.")) h = h.removePrefix("mobile.")
        if (h.startsWith("old.")) h = h.removePrefix("old.")
        return h
    }
}
