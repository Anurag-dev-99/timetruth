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

func TestClassifyURLSeparatesShortsFromYouTubeAndReddit(t *testing.T) {
	cases := []struct {
		url    string
		title  string
		target string
		cat    Category
	}{
		{"https://www.youtube.com/shorts/abc123XYZ", "Funny dog - YouTube", "youtube_shorts", CategoryBurn},
		{"https://m.youtube.com/shorts/999", "Clip", "youtube_shorts", CategoryBurn},
		{"https://www.youtube.com/watch?v=dQw4w9WgXcQ", "Go Concurrency Tutorial - YouTube", "youtube", CategoryBurn},
		{"https://www.reddit.com/r/programming/comments/123/", "r/programming", "reddit", CategoryBurn},
		{"https://old.reddit.com/r/india", "india", "reddit", CategoryBurn},
		{"https://github.com/Anurag-dev-99/timetruth", "GitHub", "site:github.com", CategoryProductive},
		{"https://docs.python.org/3/", "Python Docs", "site:docs.python.org", CategoryProductive},
	}

	for _, tc := range cases {
		act := ClassifyURL(tc.url, tc.title, "Edge")
		if act.Target != tc.target {
			t.Errorf("ClassifyURL(%q) target = %q, want %q", tc.url, act.Target, tc.target)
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
	c := ClassifyBrowserTitle("Reddit - Dive into anything - Microsoft Edge", "Edge")
	if c.Target != "reddit" {
		t.Fatalf("expected reddit from title fallback, got %q", c.Target)
	}
}

func TestStoreIdempotentUpsertAndOverlapUnion(t *testing.T) {
	tmp := t.TempDir()
	store, err := NewStore(tmp)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	loc := time.Local
	day := time.Date(2026, 12, 20, 14, 0, 0, 0, loc)

	// PC YouTube Shorts: 14:00 -> 14:30 (1800s)
	pcSess := Session{
		ID:      "pc-1",
		Device:  "pc",
		Target:  "youtube_shorts",
		Label:   "YouTube Shorts (Edge)",
		App:     "Edge",
		StartMS: day.UnixMilli(),
		EndMS:   day.Add(30 * time.Minute).UnixMilli(),
	}
	// Mobile Reddit: 14:20 -> 14:50 (1800s) -> 10m (600s) overlap with PC!
	mobSess := Session{
		ID:      "mob-1",
		Device:  "mobile",
		Target:  "reddit",
		Label:   "Reddit (Brave)",
		App:     "Brave",
		StartMS: day.Add(20 * time.Minute).UnixMilli(),
		EndMS:   day.Add(50 * time.Minute).UnixMilli(),
	}

	store.UpsertSession(pcSess)
	store.UpsertSession(mobSess)
	// Re-upsert same mobile session with stale shorter end time -> must NOT regress or duplicate!
	staleMob := mobSess
	staleMob.EndMS = day.Add(35 * time.Minute).UnixMilli()
	store.UpsertSession(staleMob)

	cfg := Config{BurnLabel: "Time Burned", CategoryRules: map[string]Category{}}
	stats := store.ComputeStats("2026-12-20", cfg, day)

	if stats.PCBurnSec != 1800 {
		t.Fatalf("PCBurnSec = %d, want 1800", stats.PCBurnSec)
	}
	if stats.MobileBurnSec != 1800 {
		t.Fatalf("MobileBurnSec = %d, want 1800", stats.MobileBurnSec)
	}
	if stats.TotalBurnSec != 3000 {
		t.Fatalf("TotalBurnSec (union) = %d, want 3000 (50m)", stats.TotalBurnSec)
	}
	if stats.OverlapBurnSec != 600 {
		t.Fatalf("OverlapBurnSec = %d, want 600 (10m)", stats.OverlapBurnSec)
	}
	if stats.PeakBurnHour != 14 {
		t.Fatalf("PeakBurnHour = %d, want 14", stats.PeakBurnHour)
	}

	// Custom category override: mark reddit as neutral -> MobileBurnSec must drop to 0 dynamically!
	cfg.CategoryRules["reddit"] = CategoryNeutral
	statsAfter := store.ComputeStats("2026-12-20", cfg, day)
	if statsAfter.MobileBurnSec != 0 || statsAfter.TotalBurnSec != 1800 {
		t.Fatalf("after override: mobile=%d total=%d, want 0 and 1800", statsAfter.MobileBurnSec, statsAfter.TotalBurnSec)
	}

	// Persistence round-trip check
	if err := store.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	reloaded, err := NewStore(tmp)
	if err != nil {
		t.Fatalf("reload NewStore: %v", err)
	}
	statsReloaded := reloaded.ComputeStats("2026-12-20", Config{BurnLabel: "Time Burned"}, day)
	if statsReloaded.TotalBurnSec != 3000 {
		t.Fatalf("reloaded TotalBurnSec = %d, want 3000", statsReloaded.TotalBurnSec)
	}
}

func TestStoreMidnightSplit(t *testing.T) {
	tmp := t.TempDir()
	store, err := NewStore(tmp)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	loc := time.Local
	lateNight := time.Date(2026, 12, 25, 23, 50, 0, 0, loc)
	// Runs 23:50 Dec 25 -> 00:15 Dec 26 (10m Dec 25 + 15m Dec 26)
	store.UpsertSession(Session{
		ID:      "mob-midnight",
		Device:  "mobile",
		Target:  "youtube_shorts",
		Label:   "YouTube Shorts (Brave)",
		StartMS: lateNight.UnixMilli(),
		EndMS:   lateNight.Add(25 * time.Minute).UnixMilli(),
	})

	cfg := Config{BurnLabel: "Time Burned"}
	s25 := store.ComputeStats("2026-12-25", cfg, lateNight)
	s26 := store.ComputeStats("2026-12-26", cfg, lateNight.Add(2*time.Hour))

	if s25.TotalBurnSec != 600 {
		t.Fatalf("Dec 25 burn = %d, want 600", s25.TotalBurnSec)
	}
	if s26.TotalBurnSec != 900 {
		t.Fatalf("Dec 26 burn = %d, want 900", s26.TotalBurnSec)
	}
}

func TestHTTPAuthLoopbackAndMobileSync(t *testing.T) {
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

	// 2. Loopback client can open dashboard
	reqLocal := httptest.NewRequest(http.MethodGet, "/", nil)
	reqLocal.RemoteAddr = "127.0.0.1:50001"
	recLocal := httptest.NewRecorder()
	srv.ServeHTTP(recLocal, reqLocal)
	if recLocal.Code != http.StatusOK || !strings.Contains(recLocal.Body.String(), "TimeTruth") {
		t.Fatalf("Loopback GET / failed: code=%d", recLocal.Code)
	}

	// 3. Mobile sync with wrong PIN -> 401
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
			Source:     "accessibility",
			TS:         nowMS,
		},
		Sessions: []Session{
			{
				ID:      "mob-sync-1",
				Device:  "mobile",
				Target:  "reddit",
				Label:   "Reddit (Brave)",
				App:     "Brave",
				Domain:  "reddit.com",
				StartMS: nowMS - 120000,
				EndMS:   nowMS,
				Source:  "accessibility",
			},
		},
	})

	reqBad := httptest.NewRequest(http.MethodPost, "/api/mobile/sync", bytes.NewReader(syncPayload))
	reqBad.RemoteAddr = "192.168.1.55:41234"
	reqBad.Header.Set("X-TimeTruth-Pin", "000000")
	recBad := httptest.NewRecorder()
	srv.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("wrong PIN status = %d, want 401", recBad.Code)
	}

	// 4. Mobile sync with valid PIN -> 200 and stats updated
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
	if resp.Accepted != 1 || resp.MobileBurnSec < 119 {
		t.Fatalf("unexpected sync response: %+v", resp)
	}

	// 5. Edge extension CORS event from chrome-extension:// on loopback
	extBody, _ := json.Marshal(BrowserEvent{
		Browser: "edge",
		URL:     "https://www.youtube.com/shorts/xyz123",
		Title:   "Short clip - YouTube",
		Focused: true,
		Audible: true,
	})
	reqExt := httptest.NewRequest(http.MethodPost, "/api/browser/event", bytes.NewReader(extBody))
	reqExt.RemoteAddr = "127.0.0.1:52000"
	reqExt.Header.Set("Origin", "chrome-extension://abcdefghijklmnop")
	recExt := httptest.NewRecorder()
	srv.ServeHTTP(recExt, reqExt)
	if recExt.Code != http.StatusOK {
		t.Fatalf("extension event status = %d, body=%s", recExt.Code, recExt.Body.String())
	}
	if recExt.Header().Get("Access-Control-Allow-Origin") != "chrome-extension://abcdefghijklmnop" {
		t.Fatalf("missing extension CORS header")
	}

	// 6. Coordinator PC sampling uses fresh extension Shorts signal when msedge.exe is foreground
	coord.sampleFunc = func() (ForegroundSample, error) {
		return ForegroundSample{
			ProcessPath: `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
			WindowTitle: "Short clip - YouTube - Microsoft Edge",
			IdleMS:      500,
		}, nil
	}
	coord.stepPCSample(time.Now())
	live := coord.GetLiveStatus()
	if !live.ExtensionConnected || live.PC.Target != "youtube_shorts" {
		t.Fatalf("expected PC target youtube_shorts with extension connected, got %+v", live)
	}
}
