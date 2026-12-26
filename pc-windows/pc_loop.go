package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// TrackerCoordinator runs the 1-second PC activity loop, merges Edge extension signals,
// tracks live Mobile heartbeats, and notifies SSE listeners on changes.
type TrackerCoordinator struct {
	store *Store
	cfg   *ConfigManager

	mu                 sync.RWMutex
	hostname           string
	lastBrowserEvt     BrowserEvent
	lastBrowserRecvMS  int64
	activePCSession    *Session
	pcState            LiveDeviceState
	mobileState        LiveDeviceState
	subscribers        map[chan struct{}]struct{}
	sampleFunc         func() (ForegroundSample, error)
}

func NewTrackerCoordinator(store *Store, cfg *ConfigManager) *TrackerCoordinator {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "Windows-PC"
	}
	return &TrackerCoordinator{
		store:       store,
		cfg:         cfg,
		hostname:    host,
		subscribers: make(map[chan struct{}]struct{}),
		sampleFunc:  SampleForegroundWindow,
		pcState: LiveDeviceState{
			Online:     true,
			DeviceName: host,
		},
		mobileState: LiveDeviceState{
			Online:     false,
			DeviceName: "Android Phone",
		},
	}
}

func (tc *TrackerCoordinator) Subscribe() chan struct{} {
	ch := make(chan struct{}, 1)
	tc.mu.Lock()
	tc.subscribers[ch] = struct{}{}
	tc.mu.Unlock()
	return ch
}

func (tc *TrackerCoordinator) Unsubscribe(ch chan struct{}) {
	tc.mu.Lock()
	delete(tc.subscribers, ch)
	tc.mu.Unlock()
}

func (tc *TrackerCoordinator) Notify() {
	tc.mu.RLock()
	for ch := range tc.subscribers {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	tc.mu.RUnlock()
}

// RecordBrowserEvent stores the latest active-tab telemetry from the Edge/Chromium extension.
func (tc *TrackerCoordinator) RecordBrowserEvent(evt BrowserEvent) {
	nowMS := time.Now().UnixMilli()
	if evt.TS <= 0 {
		evt.TS = nowMS
	}
	evt.Browser = strings.ToLower(strings.TrimSpace(evt.Browser))
	if evt.Browser == "" {
		evt.Browser = "edge"
	}
	tc.mu.Lock()
	tc.lastBrowserEvt = evt
	tc.lastBrowserRecvMS = nowMS
	tc.mu.Unlock()
	tc.Notify()
}

// RecordMobileHeartbeat updates real-time Mobile status shown on the PC dashboard.
func (tc *TrackerCoordinator) RecordMobileHeartbeat(hb MobileHeartbeat) {
	nowMS := time.Now().UnixMilli()
	cfg := tc.cfg.Get()

	name := strings.TrimSpace(hb.DeviceName)
	if name == "" {
		name = "Android Phone"
	}
	target := strings.ToLower(strings.TrimSpace(hb.Target))
	label := strings.TrimSpace(hb.Label)
	if label == "" {
		label = target
	}

	tc.mu.Lock()
	prev := tc.mobileState
	sessionSecs := prev.SessionSecs
	if hb.Active && target != "" && target == prev.Target && prev.Active {
		if prev.LastSeenMS > 0 && nowMS > prev.LastSeenMS {
			delta := (nowMS - prev.LastSeenMS) / 1000
			if delta > 0 && delta < 30 {
				sessionSecs += delta
			}
		}
	} else {
		sessionSecs = 0
	}

	tc.mobileState = LiveDeviceState{
		Online:      true,
		Active:      hb.Active,
		Idle:        !hb.Active,
		DeviceName:  name,
		Target:      target,
		Label:       label,
		App:         strings.TrimSpace(hb.App),
		Domain:      strings.ToLower(strings.TrimSpace(hb.Domain)),
		Title:       truncateTitle(hb.Title, 120),
		Category:    EffectiveCategory(target, cfg.CategoryRules),
		Source:      strings.TrimSpace(hb.Source),
		LastSeenMS:  nowMS,
		SessionSecs: sessionSecs,
	}
	tc.mu.Unlock()
	tc.Notify()
}

// StartPCLoop runs the 1-second foreground polling and periodic disk flush loop.
func (tc *TrackerCoordinator) StartPCLoop(ctx context.Context) {
	sampleTicker := time.NewTicker(1 * time.Second)
	flushTicker := time.NewTicker(10 * time.Second)
	defer sampleTicker.Stop()
	defer flushTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			tc.finalizeActivePC(time.Now().UnixMilli())
			_ = tc.store.Flush()
			return
		case now := <-sampleTicker.C:
			tc.stepPCSample(now)
		case <-flushTicker.C:
			_ = tc.store.Flush()
		}
	}
}

func (tc *TrackerCoordinator) stepPCSample(now time.Time) {
	sample, err := tc.sampleFunc()
	if err != nil {
		return
	}
	nowMS := now.UnixMilli()
	cfg := tc.cfg.Get()

	// If no foreground window (e.g. lock screen or Linux test stub), mark idle.
	if strings.TrimSpace(sample.ProcessPath) == "" && strings.TrimSpace(sample.WindowTitle) == "" {
		tc.finalizeActivePC(nowMS)
		tc.mu.Lock()
		tc.pcState = LiveDeviceState{
			Online:     true,
			Active:     false,
			Idle:       true,
			DeviceName: tc.hostname,
			Label:      "Idle / Lock Screen",
			Category:   CategoryNeutral,
			LastSeenMS: nowMS,
		}
		tc.mu.Unlock()
		return
	}

	isBrowser, browserName := IsBrowserProcess(sample.ProcessPath)

	tc.mu.RLock()
	extEvt := tc.lastBrowserEvt
	extRecvMS := tc.lastBrowserRecvMS
	tc.mu.RUnlock()

	extFresh := extRecvMS > 0 && (nowMS-extRecvMS) <= 12000 && extEvt.URL != ""
	browserMatches := extFresh && (extEvt.Browser == strings.ToLower(browserName) || extEvt.Browser == "edge" && browserName == "Edge" || extEvt.Browser == "chrome" && browserName == "Chrome" || extEvt.Browser == "brave" && browserName == "Brave")

	// Smart idle detection: if watching an audible YouTube/video tab in focused browser,
	// allow up to 15 minutes without mouse/keyboard input before pausing.
	idleLimitMS := uint64(cfg.IdleTimeoutSec) * 1000
	if isBrowser && browserMatches && extEvt.Audible {
		idleLimitMS = 15 * 60 * 1000
	} else if isBrowser && strings.Contains(strings.ToLower(sample.WindowTitle), "youtube") {
		if idleLimitMS < 5*60*1000 {
			idleLimitMS = 5 * 60 * 1000
		}
	}

	if sample.IdleMS > idleLimitMS {
		tc.finalizeActivePC(nowMS)
		tc.mu.Lock()
		tc.pcState = LiveDeviceState{
			Online:     true,
			Active:     false,
			Idle:       true,
			DeviceName: tc.hostname,
			Label:      "Idle (AFK)",
			Category:   CategoryNeutral,
			LastSeenMS: nowMS,
		}
		tc.mu.Unlock()
		tc.Notify()
		return
	}

	var act ClassifiedActivity
	source := "win32"
	if isBrowser {
		if browserMatches {
			act = ClassifyURL(extEvt.URL, pickTitle(extEvt.Title, sample.WindowTitle), browserName)
			source = "extension"
		} else {
			act = ClassifyBrowserTitle(sample.WindowTitle, browserName)
			source = "win32"
		}
	} else {
		act = ClassifyDesktopApp(sample.ProcessPath, sample.WindowTitle)
	}

	cat := EffectiveCategory(act.Target, cfg.CategoryRules)

	tc.mu.Lock()
	cur := tc.activePCSession
	sameSession := cur != nil &&
		cur.Target == act.Target &&
		cur.Label == act.Label &&
		(nowMS-cur.EndMS) <= 5000 &&
		sameLocalDate(cur.StartMS, nowMS)

	if sameSession {
		cur.EndMS = nowMS
		cur.DurationSec = maxInt64(1, (cur.EndMS-cur.StartMS)/1000)
		if act.Title != "" {
			cur.Title = act.Title
		}
		if source == "extension" {
			cur.Source = "extension"
		}
		sessCopy := *cur
		tc.pcState = LiveDeviceState{
			Online:      true,
			Active:      true,
			Idle:        false,
			DeviceName:  tc.hostname,
			Target:      act.Target,
			Label:       act.Label,
			App:         act.App,
			Domain:      act.Domain,
			Title:       act.Title,
			Category:    cat,
			Source:      cur.Source,
			LastSeenMS:  nowMS,
			SessionSecs: cur.DurationSec,
		}
		tc.mu.Unlock()
		tc.store.UpsertSession(sessCopy)
		tc.Notify()
		return
	}

	// Start a brand-new PC session.
	newSess := &Session{
		ID:          fmt.Sprintf("pc-%d", nowMS),
		Device:      "pc",
		Target:      act.Target,
		Label:       act.Label,
		App:         act.App,
		Domain:      act.Domain,
		Title:       act.Title,
		StartMS:     nowMS - 1000,
		EndMS:       nowMS,
		DurationSec: 1,
		Source:      source,
	}
	tc.activePCSession = newSess
	sessCopy := *newSess
	tc.pcState = LiveDeviceState{
		Online:      true,
		Active:      true,
		Idle:        false,
		DeviceName:  tc.hostname,
		Target:      act.Target,
		Label:       act.Label,
		App:         act.App,
		Domain:      act.Domain,
		Title:       act.Title,
		Category:    cat,
		Source:      source,
		LastSeenMS:  nowMS,
		SessionSecs: 1,
	}
	tc.mu.Unlock()
	tc.store.UpsertSession(sessCopy)
	tc.Notify()
}

func (tc *TrackerCoordinator) finalizeActivePC(nowMS int64) {
	tc.mu.Lock()
	cur := tc.activePCSession
	tc.activePCSession = nil
	tc.mu.Unlock()
	if cur != nil {
		if nowMS > cur.EndMS && (nowMS-cur.EndMS) <= 3000 {
			cur.EndMS = nowMS
			cur.DurationSec = maxInt64(1, (cur.EndMS-cur.StartMS)/1000)
		}
		tc.store.UpsertSession(*cur)
	}
}

// GetLiveStatus returns real-time PC + Mobile state and today's key totals.
func (tc *TrackerCoordinator) GetLiveStatus() LiveStatusPayload {
	now := time.Now()
	nowMS := now.UnixMilli()
	cfg := tc.cfg.Get()
	todayStats := tc.store.ComputeStats("today", cfg, now)

	tc.mu.RLock()
	pc := tc.pcState
	mob := tc.mobileState
	extLast := tc.lastBrowserRecvMS
	tc.mu.RUnlock()

	// Consider mobile offline if no heartbeat in 35 seconds.
	if mob.LastSeenMS == 0 || (nowMS-mob.LastSeenMS) > 35000 {
		mob.Online = false
		mob.Active = false
	}
	// Re-evaluate live categories in case user just toggled a rule.
	if pc.Target != "" {
		pc.Category = EffectiveCategory(pc.Target, cfg.CategoryRules)
	}
	if mob.Target != "" {
		mob.Category = EffectiveCategory(mob.Target, cfg.CategoryRules)
	}

	return LiveStatusPayload{
		ServerTS:           nowMS,
		BurnLabel:          cfg.BurnLabel,
		ExtensionConnected: extLast > 0 && (nowMS-extLast) <= 60000,
		ExtensionLastMS:    extLast,
		PC:                 pc,
		Mobile:             mob,
		TodayTotalBurnSec:  todayStats.TotalBurnSec,
		TodayPCBurnSec:     todayStats.PCBurnSec,
		TodayMobileBurnSec: todayStats.MobileBurnSec,
		TodayOverlapSec:    todayStats.OverlapBurnSec,
		TodayProductiveSec: todayStats.ProductiveSec,
	}
}

func pickTitle(primary, fallback string) string {
	if strings.TrimSpace(primary) != "" {
		return primary
	}
	return fallback
}

func sameLocalDate(aMS, bMS int64) bool {
	ta := time.UnixMilli(aMS).In(time.Local)
	tb := time.UnixMilli(bMS).In(time.Local)
	return ta.Year() == tb.Year() && ta.Month() == tb.Month() && ta.Day() == tb.Day()
}
