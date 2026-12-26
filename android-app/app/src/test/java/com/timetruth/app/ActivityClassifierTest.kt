package com.timetruth.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ActivityClassifierTest {

    @Test
    fun braveSeparatesShortsIdsSubredditsYouTubeAndUsefulSites() {
        val shorts = ActivityClassifier.classify(
            packageName = "com.brave.browser",
            browserUrl = "m.youtube.com/shorts/dQw4w9WgXcQ",
            fromAccessibility = true
        )
        assertNotNull(shorts)
        assertEquals("youtube_shorts", shorts!!.target)
        assertEquals("YouTube Shorts (Brave)", shorts.label)
        assertEquals("dQw4w9WgXcQ", shorts.shortId)
        assertTrue(shorts.isBurnDefault)

        val yt = ActivityClassifier.classify(
            packageName = "com.brave.browser",
            browserUrl = "https://m.youtube.com/watch?v=abc123",
            fromAccessibility = true
        )
        assertEquals("youtube", yt!!.target)
        assertEquals("YouTube (Brave)", yt.label)
        assertTrue(yt.isBurnDefault)

        val redditSub = ActivityClassifier.classify(
            packageName = "com.brave.browser",
            browserUrl = "www.reddit.com/r/developersIndia/comments/xyz/",
            fromAccessibility = true
        )
        assertEquals("reddit", redditSub!!.target)
        assertEquals("Reddit (Brave)", redditSub.label)
        assertEquals("r/developersIndia", redditSub.subDetail)
        assertTrue(redditSub.isBurnDefault)

        val redditHome = ActivityClassifier.classify(
            packageName = "com.brave.browser",
            browserUrl = "https://www.reddit.com/",
            fromAccessibility = true
        )
        assertEquals("Home Feed", redditHome!!.subDetail)

        val useful = ActivityClassifier.classify(
            packageName = "com.brave.browser",
            browserUrl = "https://github.com/Anurag-dev-99/timetruth",
            fromAccessibility = true
        )
        assertEquals("site:github.com", useful!!.target)
        assertFalse(useful.isBurnDefault)
    }

    @Test
    fun nativeRedditAndYouTubeShortsDetected() {
        val redditApp = ActivityClassifier.classify("com.reddit.frontpage")
        assertEquals("reddit", redditApp!!.target)
        assertEquals("Reddit (App)", redditApp.label)
        assertTrue(redditApp.isBurnDefault)

        val ytShortsApp = ActivityClassifier.classify(
            packageName = "com.google.android.youtube",
            youtubeIsShorts = true,
            fromAccessibility = true
        )
        assertEquals("youtube_shorts", ytShortsApp!!.target)
        assertEquals("YouTube Shorts (App)", ytShortsApp.label)

        val ytVideoApp = ActivityClassifier.classify(
            packageName = "com.google.android.youtube",
            youtubeIsShorts = false
        )
        assertEquals("youtube", ytVideoApp!!.target)
        assertEquals("YouTube (App)", ytVideoApp.label)
    }

    @Test
    fun launchersAndSelfAreIgnored() {
        assertNull(ActivityClassifier.classify("com.timetruth.app"))
        assertNull(ActivityClassifier.classify("com.miui.home"))
        assertNull(ActivityClassifier.classify("com.android.systemui"))
    }
}
