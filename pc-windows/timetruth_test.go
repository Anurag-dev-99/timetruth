package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClassifyURLSeparatesShortsSubredditsAndSites(t *testing.T) {
	cases := []struct {
		url       string
		title     string
		target    string
		subDetail string
		shortID   string
		cat       Category
	}{
		{"https://www.youtube.com/shorts/abc123XYZ", "Funny dog - YouTube", "youtube_shorts", "abc123XYZ", "abc123XYZ", CategoryBurn},
		{"https://m.youtube.com/shorts/999_vid", "Clip", "youtube_shorts", "999_vid", "999_vid", CategoryBurn},
		{"https://www.youtube.com/watch?v=dQw4w9WgXcQ", "Go Concurrency Tutorial - YouTube", "youtube", "", "", CategoryBurn},
		{"https://www.reddit.com/r/programming/comments/123/", "r/programming", "reddit", "r/programming", "", CategoryBurn},
		{"https://old.reddit.com/r/developersIndia", "devs", "reddit", "r/developersIndia", "", CategoryBurn},
		{"https://www.reddit.com/", "Reddit", "reddit", "Home Feed", "", CategoryBurn},
		{"https://github.com/Anurag-dev-99/timetruth", "GitHub", "site:github.com", "", "", CategoryProductive},
		{"https://docs.python.org/3/", "Python Docs", "site:docs.python.org", "", "", CategoryProductive},
	}

	for _, tc := range cases {
		act := ClassifyURL(tc.url, tc.title, "Edge")
		if act.Target != tc.target {
			t.Errorf("ClassifyURL(%q) target = %q, want %q", tc.url, act.Target, tc.target)
		}
		if act.SubDetail != tc.subDetail {
			t.Errorf("ClassifyURL(%q) subDetail = %q, want %q", tc.url, act.SubDetail, tc.subDetail)
		}
		if act.ShortID != tc.shortID {
			t.Errorf("ClassifyURL(%q) shortID = %q, want %q", tc.url, act.ShortID, tc.shortID)
		}
		gotCat := EffectiveCategory(act.Target, nil)
		if gotCat != tc.cat {
			t.Errorf("EffectiveCategory(%q) = %q, want %q", act.Target, gotCat, tc.cat)
		}
	}
}

func TestClassifyBrowserTitleFallback(t *testing.T) {
	a := ClassifyBrowserTitle("How to cook #shorts - YouTube - Microsoft Edge", "Edge")
	if a.Target != "youtube_shorts" {
		t.Fatalf("expected youtube_shorts from title fallback, got %q", a.Target)
	}
	b := ClassifyBrowserTitle("System Design Interview - YouTube - Microsoft Edge", "Edge")
	if b.Target != "youtube" {
		t.Fatalf("expected youtube from title fallback, got %q", b.Target)
	}
	c := ClassifyBrowserTitle("Best laptops : r/IndianGaming - Microsoft Edge", "Edge")
	if c.Target != "reddit" || c.SubDetail != "r/IndianGaming" {
		t.Fatalf("expected reddit r/IndianGaming, got %+v", c)
	}
}

func TestStoreV2InsightsShortsSubredditsPickupsBingeDelta(t *testing.T) {
	tmp := t.TempDir()
	store, err := NewStore(tmp)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	loc := time.Local
	yesterday := time.Date(2026, 12, 19, 15, 0, 0, 0, loc)
	day := time.Date(2026, 12, 20, 14, 0, 0, 0, loc)

	// Yesterday: 10m (600s) burn
	store.UpsertSession(Session{
		ID:      "yest-1",
		Device:  "pc",
		Target:  "youtube_shorts",
		Label:   "YouTube Shorts (Edge)",
		StartMS: yesterday.UnixMilli(),
		EndMS:   yesterday.Add(10 * time.Minute).UnixMilli(),
	})

	// Day 14:00 -> 14:30 PC Shorts (1800s, 3 unique short IDs)
	store.UpsertSession(Session{
		ID:       "pc-1",
		Device:   "pc",
		Target:   "youtube_shorts",
		Label:    "YouTube Shorts (Edge)",
		App:      "Edge",
		StartMS:  day.UnixMilli(),
		EndMS:    day.Add(30 * time.Minute).UnixMilli(),
		ShortIDs: []string{"s1", "s2", "s3"},
	})
	// Day 14:20 -> 14:50 Mobile Reddit r/india (1800s -> 10m overlap with PC!)
	store.UpsertSession(Session{
		ID:        "mob-1",
		Device:    "mobile",
		Target:    "reddit",
		Label:     "Reddit (Brave)",
		App:       "Brave",
		SubDetail: "r/india",
		StartMS:   day.Add(20 * time.Minute).UnixMilli(),
		EndMS:     day.Add(50 * time.Minute).UnixMilli(),
	})
	// Day 16:00 -> 16:05 Mobile Reddit r/developersIndia (separate pickup!)
	store.UpsertSession(Session{
		ID:        "mob-2",
		Device:    "mobile",
		Target:    "reddit",
		Label:     "Reddit (Brave)",
		App:       "Brave",
		SubDetail: "r/developersIndia",
		StartMS:   day.Add(2 * time.Hour).UnixMilli(),
		EndMS:     day.Add(2*time.Hour + 5*time.Minute).UnixMilli(),
	})

	// Re-upsert pc-1 with an additional Short ID (s4) -> must merge unique IDs to 4!
	store.UpsertSession(Session{
		ID:       "pc-1",
		Device:   "pc",
		Target:   "youtube_shorts",
		Label:    "YouTube Shorts (Edge)",
		StartMS:  day.UnixMilli(),
		EndMS:    day.Add(15 * time.Minute).UnixMilli(), // stale shorter end -> must not regress!
		ShortIDs: []string{"s3", "s4"},
	})

	cfg := Config{BurnLabel: "Time Burned", DailyBudgetMin: 30, CategoryRules: map[string]Category{}}
	stats := store.ComputeStats("2026-12-20", cfg, day)

	if stats.PCBurnSec != 1800 {
		t.Fatalf("PCBurnSec = %d, want 1800", stats.PCBurnSec)
	}
	if stats.MobileBurnSec != 2100 {
		t.Fatalf("MobileBurnSec = %d, want 2100", stats.MobileBurnSec)
	}
	if stats.TotalBurnSec != 3300 {
		t.Fatalf("TotalBurnSec (union) = %d, want 3300 (55m)", stats.TotalBurnSec)
	}
	if stats.OverlapBurnSec != 600 {
		t.Fatalf("OverlapBurnSec = %d, want 600 (10m)", stats.OverlapBurnSec)
	}
	if stats.PrevTotalBurnSec != 600 || stats.DeltaBurnSec != 2700 {
		t.Fatalf("delta mismatch: prev=%d delta=%d, want 600 and 2700", stats.PrevTotalBurnSec, stats.DeltaBurnSec)
	}
	if stats.ShortsCount != 4 || stats.PCShortsCount != 4 {
		t.Fatalf("ShortsCount = %d (pc=%d), want 4", stats.ShortsCount, stats.PCShortsCount)
	}
	if stats.BurnPickups != 3 {
		t.Fatalf("BurnPickups = %d, want 3 (pc-1, mob-1, mob-2)", stats.BurnPickups)
	}
	if stats.LongestBingeSec != 3000 {
		t.Fatalf("LongestBingeSec = %d, want 3000 (14:00->14:50 continuous)", stats.LongestBingeSec)
	}
	if len(stats.Subreddits) != 2 || stats.Subreddits[0].Subreddit != "r/india" {
		t.Fatalf("unexpected subreddits: %+v", stats.Subreddits)
	}
}

func TestStoreMidnightSplit(t *testing.T) {
	tmp := t.TempDir()
	store, err := NewStore(tmp)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	loc := time.Local
	lateNight := time.Date(2026, 12, 18, 23, 50, 0, 0, loc)
	store.UpsertSession(Session{
		ID:      "mob-midnight",
		Device:  "mobile",
		Target:  "youtube_shorts",
		Label:   "YouTube Shorts (Brave)",
		StartMS: lateNight.UnixMilli(),
		EndMS:   lateNight.Add(25 * time.Minute).UnixMilli(),
	})

	cfg := Config{BurnLabel: "Time Burned"}
	s18 := store.ComputeStats("2026-12-18", cfg, lateNight)
	s19 := store.ComputeStats("2026-12-19", cfg, lateNight.Add(2*time.Hour))

	if s18.TotalBurnSec != 600 {
		t.Fatalf("Dec 18 burn = %d, want 600", s18.TotalBurnSec)
	}
	if s19.TotalBurnSec != 900 {
		t.Fatalf("Dec 19 burn = %d, want 900", s19.TotalBurnSec)
	}
}

func TestHTTPAuthLoopbackMobileSyncAndShortsAccumulation(t *testing.T) {
	tmp := t.TempDir()
	cfgMgr, err := NewConfigManager(tmp, 9867, "654321")
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}
	store, err := NewStore(tmp)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	coord := NewTrackerCoordinator(store, cfgMgr)
	srv := NewServer(store, cfgMgr, coord, tmp)

	// 1. Non-loopback client must be blocked from local dashboard
	reqLan := httptest.NewRequest(http.MethodGet, "/", nil)
	reqLan.RemoteAddr = "192.168.1.44:50000"
	recLan := httptest.NewRecorder()
	srv.ServeHTTP(recLan, reqLan)
	if recLan.Code != http.StatusForbidden {
		t.Fatalf("LAN GET / status = %d, want 403", recLan.Code)
	}

	// 2. Mobile sync with valid PIN returns enriched v2 MobileTodayResponse
	nowMS := time.Now().UnixMilli()
	syncPayload, _ := json.Marshal(MobileSyncRequest{
		DeviceName: "Pixel",
		Heartbeat: &MobileHeartbeat{
			DeviceName: "Pixel",
			Active:     true,
			Target:     "reddit",
			Label:      "Reddit (Brave)",
			App:        "Brave",
			Domain:     "reddit.com",
			SubDetail:  "r/india",
			Source:     "accessibility",
			TS:         nowMS,
		},
		Sessions: []Session{
			{
				ID:        "mob-sync-1",
				Device:    "mobile",
				Target:    "reddit",
				Label:     "Reddit (Brave)",
				App:       "Brave",
				Domain:    "reddit.com",
				SubDetail: "r/india",
				StartMS:   nowMS - 120000,
				EndMS:     nowMS,
				Source:    "accessibility",
			},
		},
	})

	reqGood := httptest.NewRequest(http.MethodPost, "/api/mobile/sync", bytes.NewReader(syncPayload))
	reqGood.RemoteAddr = "192.168.1.55:41234"
	reqGood.Header.Set("X-TimeTruth-Pin", "654321")
	recGood := httptest.NewRecorder()
	srv.ServeHTTP(recGood, reqGood)
	if recGood.Code != http.StatusOK {
		t.Fatalf("valid PIN sync status = %d, body=%s", recGood.Code, recGood.Body.String())
	}
	var resp MobileTodayResponse
	if err := json.Unmarshal(recGood.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Accepted != 1 || resp.MobileBurnSec < 119 || len(resp.Subreddits) != 1 || resp.Subreddits[0].Subreddit != "r/india" {
		t.Fatalf("unexpected v2 sync response: %+v", resp)
	}

	// 3. Coordinator accumulates multiple unique Shorts within one continuous Edge session
	coord.sampleFunc = func() (ForegroundSample, error) {
		return ForegroundSample{
			ProcessPath: `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
			WindowTitle: "Short clip - YouTube - Microsoft Edge",
			IdleMS:      200,
		}, nil
	}
	t0 := time.Now()
	coord.RecordBrowserEvent(BrowserEvent{Browser: "edge", URL: "https://www.youtube.com/shorts/shortA", Title: "Clip A", Focused: true, Audible: true})
	coord.stepPCSample(t0)
	coord.RecordBrowserEvent(BrowserEvent{Browser: "edge", URL: "https://www.youtube.com/shorts/shortB", Title: "Clip B", Focused: true, Audible: true})
	coord.stepPCSample(t0.Add(2 * time.Second))

	live := coord.GetLiveStatus()
	if live.PC.Target != "youtube_shorts" || live.TodayShortsCount != 2 || live.PC.SessionShorts != 2 {
		t.Fatalf("expected 2 unique Shorts tracked, got %+v", live)
	}

	// 4. Pause endpoint pauses PC tracking
	pReq := httptest.NewRequest(http.MethodPost, "/api/pause", strings.NewReader(`{"paused":true}`))
	pReq.RemoteAddr = "127.0.0.1:51000"
	pRec := httptest.NewRecorder()
	srv.ServeHTTP(pRec, pReq)
	if pRec.Code != http.StatusOK || !coord.IsPaused() {
		t.Fatalf("pause failed: code=%d paused=%v", pRec.Code, coord.IsPaused())
	}
}
