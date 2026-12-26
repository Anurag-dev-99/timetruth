package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type dayFile struct {
	Date     string             `json:"date"`
	Sessions map[string]Session `json:"sessions"`
}

type interval struct {
	start int64
	end   int64
}

// Store persists PC and Mobile sessions in atomic per-day JSON files and computes unified stats.
type Store struct {
	mu      sync.RWMutex
	dataDir string
	days    map[string]*dayFile
	idIndex map[string]string // session ID -> YYYY-MM-DD file key
	dirty   map[string]bool
	loc     *time.Location
}

func NewStore(baseDir string) (*Store, error) {
	sessionsDir := filepath.Join(baseDir, "data")
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		dataDir: sessionsDir,
		days:    make(map[string]*dayFile),
		idIndex: make(map[string]string),
		dirty:   make(map[string]bool),
		loc:     time.Local,
	}
	if err := s.loadRecentLocked(60); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) loadRecentLocked(maxDays int) error {
	entries, err := os.ReadDir(s.dataDir)
	if err != nil {
		return err
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".json") && len(name) == len("2006-01-02.json") {
			files = append(files, name)
		}
	}
	sort.Strings(files)
	if maxDays > 0 && len(files) > maxDays {
		files = files[len(files)-maxDays:]
	}
	for _, name := range files {
		dateKey := strings.TrimSuffix(name, ".json")
		raw, err := os.ReadFile(filepath.Join(s.dataDir, name))
		if err != nil {
			continue
		}
		var df dayFile
		if err := json.Unmarshal(raw, &df); err != nil {
			continue
		}
		if df.Date == "" {
			df.Date = dateKey
		}
		if df.Sessions == nil {
			df.Sessions = make(map[string]Session)
		}
		s.days[dateKey] = &df
		for id := range df.Sessions {
			s.idIndex[id] = dateKey
		}
	}
	return nil
}

func (s *Store) ensureDayLoadedLocked(dateKey string) *dayFile {
	if df, ok := s.days[dateKey]; ok {
		return df
	}
	path := filepath.Join(s.dataDir, dateKey+".json")
	if raw, err := os.ReadFile(path); err == nil {
		var df dayFile
		if err := json.Unmarshal(raw, &df); err == nil {
			if df.Date == "" {
				df.Date = dateKey
			}
			if df.Sessions == nil {
				df.Sessions = make(map[string]Session)
			}
			s.days[dateKey] = &df
			for id := range df.Sessions {
				s.idIndex[id] = dateKey
			}
			return &df
		}
	}
	df := &dayFile{
		Date:     dateKey,
		Sessions: make(map[string]Session),
	}
	s.days[dateKey] = df
	return df
}

// UpsertSession inserts or updates a session idempotently by ID.
func (s *Store) UpsertSession(sess Session) bool {
	sess = normalizeSession(sess)
	if sess.ID == "" || sess.StartMS <= 0 || sess.EndMS <= sess.StartMS {
		return false
	}
	dateKey := time.UnixMilli(sess.StartMS).In(s.loc).Format("2006-01-02")

	s.mu.Lock()
	defer s.mu.Unlock()

	// If ID previously lived under another date key, remove it there first.
	if prevDate, ok := s.idIndex[sess.ID]; ok && prevDate != dateKey {
		if prevDf, ok := s.days[prevDate]; ok {
			delete(prevDf.Sessions, sess.ID)
			s.dirty[prevDate] = true
		}
	}

	df := s.ensureDayLoadedLocked(dateKey)
	if existing, ok := df.Sessions[sess.ID]; ok {
		// Never regress an already-longer synced session due to out-of-order packets.
		if existing.EndMS > sess.EndMS {
			sess.EndMS = existing.EndMS
			sess.DurationSec = (sess.EndMS - sess.StartMS) / 1000
		}
		if sess.StartMS > existing.StartMS {
			sess.StartMS = existing.StartMS
			sess.DurationSec = (sess.EndMS - sess.StartMS) / 1000
		}
		if sess.Title == "" && existing.Title != "" {
			sess.Title = existing.Title
		}
	}

	df.Sessions[sess.ID] = sess
	s.idIndex[sess.ID] = dateKey
	s.dirty[dateKey] = true
	return true
}

// UpsertBatch upserts multiple sessions and returns the count accepted.
func (s *Store) UpsertBatch(sessions []Session) int {
	accepted := 0
	for _, sess := range sessions {
		if s.UpsertSession(sess) {
			accepted++
		}
	}
	return accepted
}

// Flush persists all dirty day files atomically to disk.
func (s *Store) Flush() error {
	s.mu.Lock()
	if len(s.dirty) == 0 {
		s.mu.Unlock()
		return nil
	}
	snapshots := make(map[string][]byte, len(s.dirty))
	dirtyKeys := make([]string, 0, len(s.dirty))
	for dateKey := range s.dirty {
		df, ok := s.days[dateKey]
		if !ok {
			continue
		}
		raw, err := json.Marshal(df)
		if err != nil {
			s.mu.Unlock()
			return err
		}
		snapshots[dateKey] = raw
		dirtyKeys = append(dirtyKeys, dateKey)
	}
	for _, k := range dirtyKeys {
		delete(s.dirty, k)
	}
	s.mu.Unlock()

	var firstErr error
	for dateKey, raw := range snapshots {
		targetPath := filepath.Join(s.dataDir, dateKey+".json")
		tmpPath := targetPath + ".tmp"
		if err := os.WriteFile(tmpPath, raw, 0o644); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := os.Rename(tmpPath, targetPath); err != nil {
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func normalizeSession(sess Session) Session {
	sess.ID = strings.TrimSpace(sess.ID)
	sess.Device = strings.ToLower(strings.TrimSpace(sess.Device))
	if sess.Device != "pc" && sess.Device != "mobile" {
		sess.Device = "mobile"
	}
	sess.Target = strings.ToLower(strings.TrimSpace(sess.Target))
	if sess.Target == "" {
		sess.Target = "unknown"
	}
	sess.Label = strings.TrimSpace(sess.Label)
	if sess.Label == "" {
		sess.Label = sess.Target
	}
	sess.App = strings.TrimSpace(sess.App)
	sess.Domain = strings.ToLower(strings.TrimSpace(sess.Domain))
	sess.Title = truncateTitle(sess.Title, 140)
	sess.Source = strings.TrimSpace(sess.Source)

	nowMS := time.Now().UnixMilli()
	// Clamp absurd future timestamps slightly (>5 min in future) caused by clock drift.
	if sess.EndMS > nowMS+5*60*1000 {
		sess.EndMS = nowMS
	}
	if sess.EndMS < sess.StartMS {
		sess.EndMS = sess.StartMS
	}
	// Cap any single session at 16 hours to guard against device sleep timestamp bugs.
	const maxSessionMS = 16 * 3600 * 1000
	if sess.EndMS-sess.StartMS > maxSessionMS {
		sess.EndMS = sess.StartMS + maxSessionMS
	}
	dur := (sess.EndMS - sess.StartMS) / 1000
	if dur <= 0 && sess.EndMS > sess.StartMS {
		dur = 1
	}
	sess.DurationSec = dur
	return sess
}

// ComputeStats calculates comprehensive statistics for a date range ("today", "yesterday", "7d", "30d", or "YYYY-MM-DD").
func (s *Store) ComputeStats(rangeParam string, cfg Config, now time.Time) StatsResponse {
	nowLocal := now.In(s.loc)
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, s.loc)

	var startDay, endDay time.Time
	normalizedRange := strings.ToLower(strings.TrimSpace(rangeParam))
	switch normalizedRange {
	case "", "today":
		normalizedRange = "today"
		startDay = todayStart
		endDay = todayStart
	case "yesterday":
		startDay = todayStart.AddDate(0, 0, -1)
		endDay = startDay
	case "7d":
		startDay = todayStart.AddDate(0, 0, -6)
		endDay = todayStart
	case "30d":
		startDay = todayStart.AddDate(0, 0, -29)
		endDay = todayStart
	default:
		if parsed, err := time.ParseInLocation("2006-01-02", normalizedRange, s.loc); err == nil {
			startDay = parsed
			endDay = parsed
		} else {
			normalizedRange = "today"
			startDay = todayStart
			endDay = todayStart
		}
	}

	winStartMS := startDay.UnixMilli()
	winEndMS := endDay.AddDate(0, 0, 1).UnixMilli()
	dayCount := int(endDay.Sub(startDay)/(24*time.Hour)) + 1
	if dayCount < 1 {
		dayCount = 1
	}

	// Collect relevant sessions (include startDay - 1 day to capture midnight-crossing sessions).
	sessions := s.collectSessionsForRange(startDay.AddDate(0, 0, -1), endDay)

	// Per-range interval accumulators
	var pcBurnIv, mobileBurnIv, allBurnIv, prodIv, neutIv []interval
	type bKey struct {
		device string
		target string
		label  string
	}
	breakdownMap := make(map[bKey]*TargetBreakdownRow)
	ruleSamples := make(map[string]string)

	hourlyPCBurn := make([][]interval, 24)
	hourlyMobBurn := make([][]interval, 24)
	hourlyAllBurn := make([][]interval, 24)
	hourlyProd := make([][]interval, 24)
	hourlyNeut := make([][]interval, 24)

	var filteredSessions []Session

	for _, sess := range sessions {
		if _, ok := ruleSamples[sess.Target]; !ok {
			ruleSamples[sess.Target] = sess.Label
		}
		if sess.EndMS <= winStartMS || sess.StartMS >= winEndMS {
			continue
		}
		cs := maxInt64(sess.StartMS, winStartMS)
		ce := minInt64(sess.EndMS, winEndMS)
		if ce <= cs {
			continue
		}
		durSec := (ce - cs) / 1000
		if durSec <= 0 {
			durSec = 1
		}

		cat := EffectiveCategory(sess.Target, cfg.CategoryRules)
		iv := interval{start: cs, end: ce}

		switch cat {
		case CategoryBurn:
			allBurnIv = append(allBurnIv, iv)
			if sess.Device == "pc" {
				pcBurnIv = append(pcBurnIv, iv)
			} else {
				mobileBurnIv = append(mobileBurnIv, iv)
			}
		case CategoryProductive:
			prodIv = append(prodIv, iv)
		default:
			neutIv = append(neutIv, iv)
		}

		// Breakdown row
		bk := bKey{device: sess.Device, target: sess.Target, label: sess.Label}
		row, ok := breakdownMap[bk]
		if !ok {
			row = &TargetBreakdownRow{
				Device:   sess.Device,
				Target:   sess.Target,
				Label:    sess.Label,
				App:      sess.App,
				Category: cat,
			}
			breakdownMap[bk] = row
		}
		row.DurationSec += durSec
		row.SessionCnt++

		// Split across local hours for the 24-hour heatmap
		splitIntoHours(cs, ce, s.loc, func(hour int, hs, he int64) {
			hiv := interval{start: hs, end: he}
			switch cat {
			case CategoryBurn:
				hourlyAllBurn[hour] = append(hourlyAllBurn[hour], hiv)
				if sess.Device == "pc" {
					hourlyPCBurn[hour] = append(hourlyPCBurn[hour], hiv)
				} else {
					hourlyMobBurn[hour] = append(hourlyMobBurn[hour], hiv)
				}
			case CategoryProductive:
				hourlyProd[hour] = append(hourlyProd[hour], hiv)
			default:
				hourlyNeut[hour] = append(hourlyNeut[hour], hiv)
			}
		})

		clipped := sess
		clipped.StartMS = cs
		clipped.EndMS = ce
		clipped.DurationSec = durSec
		filteredSessions = append(filteredSessions, clipped)
	}

	pcBurnSec := mergeIntervalSec(pcBurnIv)
	mobileBurnSec := mergeIntervalSec(mobileBurnIv)
	totalBurnSec := mergeIntervalSec(allBurnIv)
	overlapSec := (pcBurnSec + mobileBurnSec) - totalBurnSec
	if overlapSec < 0 {
		overlapSec = 0
	}
	prodSec := mergeIntervalSec(prodIv)
	neutSec := mergeIntervalSec(neutIv)

	// Hourly buckets + Peak burn hour
	hourly := make([]HourlyBucket, 24)
	peakHour := -1
	var peakHourSec int64
	for h := 0; h < 24; h++ {
		tb := mergeIntervalSec(hourlyAllBurn[h])
		hourly[h] = HourlyBucket{
			Hour:          h,
			PCBurnSec:     mergeIntervalSec(hourlyPCBurn[h]),
			MobileBurnSec: mergeIntervalSec(hourlyMobBurn[h]),
			TotalBurnSec:  tb,
			ProductiveSec: mergeIntervalSec(hourlyProd[h]),
			NeutralSec:    mergeIntervalSec(hourlyNeut[h]),
		}
		if tb > peakHourSec {
			peakHourSec = tb
			peakHour = h
		}
	}

	// Breakdown sorted by duration desc
	breakdown := make([]TargetBreakdownRow, 0, len(breakdownMap))
	for _, r := range breakdownMap {
		breakdown = append(breakdown, *r)
	}
	sort.Slice(breakdown, func(i, j int) bool {
		if breakdown[i].DurationSec != breakdown[j].DurationSec {
			return breakdown[i].DurationSec > breakdown[j].DurationSec
		}
		return breakdown[i].Label < breakdown[j].Label
	})

	// Recent sessions sorted newest first (capped to 200)
	sort.Slice(filteredSessions, func(i, j int) bool {
		return filteredSessions[i].EndMS > filteredSessions[j].EndMS
	})
	if len(filteredSessions) > 200 {
		filteredSessions = filteredSessions[:200]
	}

	// Always compute 7-day trend ending on endDay (or 30d if range is 30d)
	trendDays := 7
	if normalizedRange == "30d" {
		trendDays = 30
	}
	trendStart := endDay.AddDate(0, 0, -(trendDays - 1))
	dailyTrend := s.computeDailyTrend(trendStart, endDay, cfg)

	// Known targets for the Rules panel (defaults + everything ever seen)
	rules := s.buildRuleEntries(ruleSamples, cfg)

	avgDailyBurn := totalBurnSec / int64(dayCount)
	monthlyPaceHours := math.Round(((float64(avgDailyBurn)*30.0)/3600.0)*10.0) / 10.0
	yearlyPaceDays := math.Round(((float64(avgDailyBurn)*365.0)/86400.0)*10.0) / 10.0

	return StatsResponse{
		Range:            normalizedRange,
		StartDate:        startDay.Format("2006-01-02"),
		EndDate:          endDay.Format("2006-01-02"),
		DayCount:         dayCount,
		BurnLabel:        cfg.BurnLabel,
		TotalBurnSec:     totalBurnSec,
		PCBurnSec:        pcBurnSec,
		MobileBurnSec:    mobileBurnSec,
		OverlapBurnSec:   overlapSec,
		ProductiveSec:    prodSec,
		NeutralSec:       neutSec,
		TotalTrackedSec:  totalBurnSec + prodSec + neutSec,
		AvgDailyBurnSec:  avgDailyBurn,
		MonthlyPaceHours: monthlyPaceHours,
		YearlyPaceDays:   yearlyPaceDays,
		PeakBurnHour:     peakHour,
		PeakBurnHourSec:  peakHourSec,
		Breakdown:        breakdown,
		Hourly:           hourly,
		DailyTrend:       dailyTrend,
		RecentSessions:   filteredSessions,
		Rules:            rules,
	}
}

func (s *Store) computeDailyTrend(startDay, endDay time.Time, cfg Config) []DailyTrendRow {
	sessions := s.collectSessionsForRange(startDay.AddDate(0, 0, -1), endDay)
	var rows []DailyTrendRow
	for d := startDay; !d.After(endDay); d = d.AddDate(0, 0, 1) {
		ws := d.UnixMilli()
		we := d.AddDate(0, 0, 1).UnixMilli()
		var pcIv, mobIv, allIv, prodIv []interval
		for _, sess := range sessions {
			if sess.EndMS <= ws || sess.StartMS >= we {
				continue
			}
			cs := maxInt64(sess.StartMS, ws)
			ce := minInt64(sess.EndMS, we)
			if ce <= cs {
				continue
			}
			cat := EffectiveCategory(sess.Target, cfg.CategoryRules)
			iv := interval{start: cs, end: ce}
			switch cat {
			case CategoryBurn:
				allIv = append(allIv, iv)
				if sess.Device == "pc" {
					pcIv = append(pcIv, iv)
				} else {
					mobIv = append(mobIv, iv)
				}
			case CategoryProductive:
				prodIv = append(prodIv, iv)
			}
		}
		rows = append(rows, DailyTrendRow{
			Date:          d.Format("2006-01-02"),
			TotalBurnSec:  mergeIntervalSec(allIv),
			PCBurnSec:     mergeIntervalSec(pcIv),
			MobileBurnSec: mergeIntervalSec(mobIv),
			ProductiveSec: mergeIntervalSec(prodIv),
		})
	}
	return rows
}

func (s *Store) buildRuleEntries(seen map[string]string, cfg Config) []RuleEntry {
	coreDefaults := []struct {
		target string
		label  string
	}{
		{"youtube_shorts", "YouTube Shorts"},
		{"reddit", "Reddit"},
		{"youtube", "YouTube (Regular Videos)"},
		{"instagram", "Instagram"},
		{"twitter", "X / Twitter"},
		{"brave_other", "Brave (Other Sites)"},
		{"edge_other", "Edge (Other Sites)"},
	}

	merged := make(map[string]string)
	for _, cd := range coreDefaults {
		merged[cd.target] = cd.label
	}
	for t, lbl := range seen {
		if t == "timetruth_dashboard" {
			continue
		}
		if _, exists := merged[t]; !exists {
			merged[t] = lbl
		}
	}
	for t := range cfg.CategoryRules {
		if _, exists := merged[t]; !exists {
			merged[t] = t
		}
	}

	entries := make([]RuleEntry, 0, len(merged))
	for t, lbl := range merged {
		_, isCustom := cfg.CategoryRules[t]
		entries = append(entries, RuleEntry{
			Target:      t,
			SampleLabel: lbl,
			Category:    EffectiveCategory(t, cfg.CategoryRules),
			IsCustom:    isCustom,
		})
	}

	priority := map[string]int{
		"youtube_shorts": 1,
		"reddit":         2,
		"youtube":        3,
		"instagram":      4,
		"twitter":        5,
	}
	sort.Slice(entries, func(i, j int) bool {
		pi := priority[entries[i].Target]
		pj := priority[entries[j].Target]
		if pi == 0 {
			pi = 100
		}
		if pj == 0 {
			pj = 100
		}
		if pi != pj {
			return pi < pj
		}
		if entries[i].Category != entries[j].Category {
			return categoryRank(entries[i].Category) < categoryRank(entries[j].Category)
		}
		return entries[i].Target < entries[j].Target
	})
	return entries
}

func categoryRank(c Category) int {
	switch c {
	case CategoryBurn:
		return 1
	case CategoryProductive:
		return 2
	default:
		return 3
	}
}

func (s *Store) collectSessionsForRange(startDay, endDay time.Time) []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Session
	for d := startDay; !d.After(endDay); d = d.AddDate(0, 0, 1) {
		key := d.Format("2006-01-02")
		df := s.ensureDayLoadedLocked(key)
		for _, sess := range df.Sessions {
			out = append(out, sess)
		}
	}
	return out
}

// ExportCSV renders sessions for a range into CSV bytes.
func (s *Store) ExportCSV(rangeParam string, cfg Config, now time.Time) ([]byte, error) {
	stats := s.ComputeStats(rangeParam, cfg, now)
	// Load all sessions for the full date window (not capped at 200)
	startDay, _ := time.ParseInLocation("2006-01-02", stats.StartDate, s.loc)
	endDay, _ := time.ParseInLocation("2006-01-02", stats.EndDate, s.loc)
	ws := startDay.UnixMilli()
	we := endDay.AddDate(0, 0, 1).UnixMilli()
	rawSessions := s.collectSessionsForRange(startDay.AddDate(0, 0, -1), endDay)

	var filtered []Session
	for _, sess := range rawSessions {
		if sess.EndMS <= ws || sess.StartMS >= we {
			continue
		}
		cs := maxInt64(sess.StartMS, ws)
		ce := minInt64(sess.EndMS, we)
		if ce <= cs {
			continue
		}
		sess.StartMS = cs
		sess.EndMS = ce
		sess.DurationSec = maxInt64(1, (ce-cs)/1000)
		filtered = append(filtered, sess)
	}
	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].StartMS < filtered[j].StartMS
	})

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{
		"session_id", "date", "start_time", "end_time", "duration_sec",
		"device", "category", "target", "label", "app", "domain", "title", "source",
	})
	for _, sess := range filtered {
		st := time.UnixMilli(sess.StartMS).In(s.loc)
		et := time.UnixMilli(sess.EndMS).In(s.loc)
		cat := string(EffectiveCategory(sess.Target, cfg.CategoryRules))
		_ = w.Write([]string{
			sess.ID,
			st.Format("2006-01-02"),
			st.Format(time.RFC3339),
			et.Format(time.RFC3339),
			strconv.FormatInt(sess.DurationSec, 10),
			sess.Device,
			cat,
			sess.Target,
			sess.Label,
			sess.App,
			sess.Domain,
			sess.Title,
			sess.Source,
		})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// mergeIntervalSec returns total wall-clock seconds covered by the union of intervals.
func mergeIntervalSec(ivs []interval) int64 {
	if len(ivs) == 0 {
		return 0
	}
	cp := make([]interval, len(ivs))
	copy(cp, ivs)
	sort.Slice(cp, func(i, j int) bool {
		if cp[i].start != cp[j].start {
			return cp[i].start < cp[j].start
		}
		return cp[i].end < cp[j].end
	})
	var totalMS int64
	curStart := cp[0].start
	curEnd := cp[0].end
	for _, iv := range cp[1:] {
		if iv.start <= curEnd {
			if iv.end > curEnd {
				curEnd = iv.end
			}
		} else {
			totalMS += curEnd - curStart
			curStart = iv.start
			curEnd = iv.end
		}
	}
	totalMS += curEnd - curStart
	if totalMS <= 0 {
		return 0
	}
	sec := totalMS / 1000
	if sec == 0 && totalMS >= 500 {
		return 1
	}
	return sec
}

func splitIntoHours(startMS, endMS int64, loc *time.Location, fn func(hour int, hs, he int64)) {
	cur := startMS
	for cur < endMS {
		t := time.UnixMilli(cur).In(loc)
		nextHour := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, loc).Add(time.Hour)
		segEnd := minInt64(endMS, nextHour.UnixMilli())
		if segEnd > cur {
			fn(t.Hour(), cur, segEnd)
		}
		if segEnd <= cur {
			break
		}
		cur = segEnd
	}
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func formatDurationShort(sec int64) string {
	if sec < 60 {
		return fmt.Sprintf("%ds", sec)
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	if h > 0 {
		return fmt.Sprintf("%dh %dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}
