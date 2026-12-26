package main

import (
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

//go:embed dashboard.html
var dashboardHTML []byte

// Server serves the local dashboard, SSE live stream, Edge extension endpoint, and Android Wi-Fi sync API.
type Server struct {
	store       *Store
	cfg         *ConfigManager
	coordinator *TrackerCoordinator
	dataDir     string
	hostname    string
	mux         *http.ServeMux
}

func NewServer(store *Store, cfg *ConfigManager, coordinator *TrackerCoordinator, dataDir string) *Server {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "Windows-PC"
	}
	s := &Server{
		store:       store,
		cfg:         cfg,
		coordinator: coordinator,
		dataDir:     dataDir,
		hostname:    host,
		mux:         http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("/api/health", s.handleHealth)

	// Loopback-only dashboard & local APIs
	s.mux.HandleFunc("/", s.requireLoopback(s.handleDashboard))
	s.mux.HandleFunc("/api/live", s.requireLoopbackWithExtCORS(s.handleLive))
	s.mux.HandleFunc("/api/stream", s.requireLoopback(s.handleStream))
	s.mux.HandleFunc("/api/stats", s.requireLoopback(s.handleStats))
	s.mux.HandleFunc("/api/settings", s.requireLoopback(s.handleSettings))
	s.mux.HandleFunc("/api/pause", s.requireLoopback(s.handlePause))
	s.mux.HandleFunc("/api/export", s.requireLoopback(s.handleExport))
	s.mux.HandleFunc("/api/browser/event", s.requireLoopbackWithExtCORS(s.handleBrowserEvent))

	// PIN-authenticated LAN endpoints for Android
	s.mux.HandleFunc("/api/pair/verify", s.requirePIN(s.handlePairVerify))
	s.mux.HandleFunc("/api/mobile/sync", s.requirePIN(s.handleMobileSync))
	s.mux.HandleFunc("/api/mobile/heartbeat", s.requirePIN(s.handleMobileHeartbeat))
	s.mux.HandleFunc("/api/mobile/today", s.requirePIN(s.handleMobileToday))
}

func (s *Server) requireLoopback(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackAddr(r.RemoteAddr) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "local dashboard is restricted to 127.0.0.1",
			})
			return
		}
		next(w, r)
	}
}

func (s *Server) requireLoopbackWithExtCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackAddr(r.RemoteAddr) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "endpoint is restricted to localhost",
			})
			return
		}
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" {
			if isAllowedExtensionOrigin(origin) || isLoopbackOrigin(origin) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			} else {
				writeJSON(w, http.StatusForbidden, map[string]any{"error": "origin not allowed"})
				return
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next(w, r)
	}
}

func (s *Server) requirePIN(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		expected := s.cfg.Get().Pin
		provided := strings.TrimSpace(r.Header.Get("X-TimeTruth-Pin"))
		if provided == "" {
			provided = strings.TrimSpace(r.URL.Query().Get("pin"))
		}
		if len(provided) != len(expected) || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "invalid or missing pairing PIN",
			})
			return
		}
		next(w, r)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"app":     "timetruth",
		"ok":      true,
		"version": 2,
	})
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(dashboardHTML)
}

func (s *Server) handleLive(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	writeJSON(w, http.StatusOK, s.coordinator.GetLiveStatus())
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	sub := s.coordinator.Subscribe()
	defer s.coordinator.Unsubscribe(sub)

	send := func() bool {
		payload, err := json.Marshal(s.coordinator.GetLiveStatus())
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: live\ndata: %s\n\n", payload); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !send() {
		return
	}

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-sub:
			if !send() {
				return
			}
		case <-ticker.C:
			if !send() {
				return
			}
		}
	}
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	rangeParam := r.URL.Query().Get("range")
	stats := s.store.ComputeStats(rangeParam, s.cfg.Get(), time.Now())
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req struct {
		Paused bool `json:"paused"`
	}
	if err := decodeJSONLimited(r.Body, 4096, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON"})
		return
	}
	s.coordinator.SetPaused(req.Paused)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "paused": s.coordinator.IsPaused()})
}

type settingsUpdateRequest struct {
	BurnLabel        *string `json:"burn_label,omitempty"`
	IdleTimeoutSec   *int    `json:"idle_timeout_sec,omitempty"`
	DailyBudgetMin   *int    `json:"daily_budget_min,omitempty"`
	FloatingPill     *bool   `json:"floating_pill,omitempty"`
	MilestoneAlerts  *bool   `json:"milestone_alerts,omitempty"`
	AutoStartEnabled *bool   `json:"autostart_enabled,omitempty"`
	Rule             *struct {
		Target   string   `json:"target"`
		Category Category `json:"category"`
	} `json:"rule,omitempty"`
	ResetRule *string `json:"reset_rule,omitempty"`
}

func (s *Server) buildSettingsPayload() SettingsPayload {
	cfg := s.cfg.Get()
	return SettingsPayload{
		BurnLabel:        cfg.BurnLabel,
		BurnPresets:      DefaultBurnPresets,
		CategoryRules:    cfg.CategoryRules,
		IdleTimeoutSec:   cfg.IdleTimeoutSec,
		DailyBudgetMin:   cfg.DailyBudgetMin,
		FloatingPill:     cfg.FloatingPill,
		MilestoneAlerts:  cfg.MilestoneAlerts,
		AutoStartEnabled: IsAutoStartEnabled(),
		Paused:           s.coordinator.IsPaused(),
		Port:             cfg.Port,
		DiscoveryPort:    cfg.DiscoveryPort,
		Pin:              cfg.Pin,
		LanIPs:           ListLANIPs(),
		Hostname:         s.hostname,
		DataDir:          s.dataDir,
	}
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.buildSettingsPayload())
	case http.MethodPost:
		var req settingsUpdateRequest
		if err := decodeJSONLimited(r.Body, 1<<20, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON"})
			return
		}
		if req.BurnLabel != nil {
			if err := s.cfg.UpdateBurnLabel(*req.BurnLabel); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
		}
		if req.IdleTimeoutSec != nil {
			if err := s.cfg.UpdateIdleTimeout(*req.IdleTimeoutSec); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
		}
		if req.DailyBudgetMin != nil {
			if err := s.cfg.UpdateDailyBudgetMin(*req.DailyBudgetMin); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
		}
		if req.FloatingPill != nil {
			if err := s.cfg.SetFloatingPill(*req.FloatingPill); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
		}
		if req.MilestoneAlerts != nil {
			if err := s.cfg.SetMilestoneAlerts(*req.MilestoneAlerts); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
		}
		if req.AutoStartEnabled != nil {
			_ = SetAutoStart(*req.AutoStartEnabled)
		}
		if req.Rule != nil {
			if err := s.cfg.SetCategoryRule(req.Rule.Target, req.Rule.Category); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
		}
		if req.ResetRule != nil && strings.TrimSpace(*req.ResetRule) != "" {
			if err := s.cfg.ResetCategoryRule(*req.ResetRule); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
		}
		s.coordinator.Notify()
		writeJSON(w, http.StatusOK, s.buildSettingsPayload())
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	rangeParam := r.URL.Query().Get("range")
	if rangeParam == "" {
		rangeParam = "7d"
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	cfg := s.cfg.Get()
	now := time.Now()

	if format == "json" {
		stats := s.store.ComputeStats(rangeParam, cfg, now)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="timetruth-%s.json"`, rangeParam))
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(stats)
		return
	}

	csvBytes, err := s.store.ExportCSV(rangeParam, cfg, now)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="timetruth-%s.csv"`, rangeParam))
	_, _ = w.Write(csvBytes)
}

func (s *Server) handleBrowserEvent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var evt BrowserEvent
	if err := decodeJSONLimited(r.Body, 256<<10, &evt); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid browser event JSON"})
		return
	}
	s.coordinator.RecordBrowserEvent(evt)
	browserName := "Edge"
	switch strings.ToLower(evt.Browser) {
	case "chrome":
		browserName = "Chrome"
	case "brave":
		browserName = "Brave"
	case "firefox":
		browserName = "Firefox"
	}
	classified := ClassifyURL(evt.URL, evt.Title, browserName)
	cfg := s.cfg.Get()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"target":     classified.Target,
		"label":      classified.Label,
		"sub_detail": classified.SubDetail,
		"category":   EffectiveCategory(classified.Target, cfg.CategoryRules),
	})
}

func (s *Server) handlePairVerify(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.Get()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"app":              "timetruth",
		"version":          2,
		"hostname":         s.hostname,
		"burn_label":       cfg.BurnLabel,
		"daily_budget_min": cfg.DailyBudgetMin,
	})
}

func (s *Server) handleMobileSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req MobileSyncRequest
	if err := decodeJSONLimited(r.Body, 4<<20, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid sync payload"})
		return
	}
	for i := range req.Sessions {
		req.Sessions[i].Device = "mobile"
	}
	accepted := s.store.UpsertBatch(req.Sessions)
	if req.Heartbeat != nil {
		if req.Heartbeat.DeviceName == "" {
			req.Heartbeat.DeviceName = req.DeviceName
		}
		s.coordinator.RecordMobileHeartbeat(*req.Heartbeat)
	}
	if accepted > 0 {
		_ = s.store.Flush()
		s.coordinator.CheckMilestones()
		s.coordinator.Notify()
	}
	writeJSON(w, http.StatusOK, s.buildMobileTodayResponse(accepted))
}

func (s *Server) handleMobileHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var hb MobileHeartbeat
	if err := decodeJSONLimited(r.Body, 256<<10, &hb); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid heartbeat payload"})
		return
	}
	s.coordinator.RecordMobileHeartbeat(hb)
	writeJSON(w, http.StatusOK, s.buildMobileTodayResponse(0))
}

func (s *Server) handleMobileToday(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	writeJSON(w, http.StatusOK, s.buildMobileTodayResponse(0))
}

func (s *Server) buildMobileTodayResponse(accepted int) MobileTodayResponse {
	now := time.Now()
	cfg := s.cfg.Get()
	stats := s.store.ComputeStats("today", cfg, now)
	live := s.coordinator.GetLiveStatus()

	var topMobile, topAll []TargetBreakdownRow
	for _, row := range stats.Breakdown {
		if row.Category != CategoryBurn {
			continue
		}
		if len(topAll) < 10 {
			topAll = append(topAll, row)
		}
		if row.Device == "mobile" && len(topMobile) < 6 {
			topMobile = append(topMobile, row)
		}
	}

	var recentBurn []Session
	for _, sess := range stats.RecentSessions {
		if EffectiveCategory(sess.Target, cfg.CategoryRules) != CategoryBurn {
			continue
		}
		recentBurn = append(recentBurn, sess)
		if len(recentBurn) >= 20 {
			break
		}
	}

	subs := stats.Subreddits
	if len(subs) > 8 {
		subs = subs[:8]
	}

	return MobileTodayResponse{
		OK:                 true,
		Accepted:           accepted,
		BurnLabel:          cfg.BurnLabel,
		DailyBudgetMin:     cfg.DailyBudgetMin,
		TodayDate:          stats.StartDate,
		TotalBurnSec:       stats.TotalBurnSec,
		PCBurnSec:          stats.PCBurnSec,
		MobileBurnSec:      stats.MobileBurnSec,
		OverlapBurnSec:     stats.OverlapBurnSec,
		ProductiveSec:      stats.ProductiveSec,
		PrevTotalBurnSec:   stats.PrevTotalBurnSec,
		DeltaBurnSec:       stats.DeltaBurnSec,
		ShortsCount:        stats.ShortsCount,
		BurnPickups:        stats.BurnPickups,
		LongestBingeSec:    stats.LongestBingeSec,
		LongestBingeLabel:  stats.LongestBingeLabel,
		PeakBurnHour:       stats.PeakBurnHour,
		PeakBurnHourSec:    stats.PeakBurnHourSec,
		TopMobileTargets:   topMobile,
		TopAllTargets:      topAll,
		Subreddits:         subs,
		RecentBurnSessions: recentBurn,
		PCNow:              live.PC,
		ServerTS:           now.UnixMilli(),
	}
}

func isLoopbackAddr(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isAllowedExtensionOrigin(origin string) bool {
	lower := strings.ToLower(origin)
	return strings.HasPrefix(lower, "chrome-extension://") ||
		strings.HasPrefix(lower, "extension://") ||
		strings.HasPrefix(lower, "moz-extension://")
}

func isLoopbackOrigin(origin string) bool {
	lower := strings.ToLower(origin)
	return strings.HasPrefix(lower, "http://127.0.0.1") || strings.HasPrefix(lower, "http://localhost")
}

func decodeJSONLimited(body io.Reader, limit int64, dst any) error {
	dec := json.NewDecoder(io.LimitReader(body, limit))
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
