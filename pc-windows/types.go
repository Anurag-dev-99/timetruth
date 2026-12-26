package main

// Category represents how an app or website is classified.
type Category string

const (
	CategoryBurn       Category = "burn"
	CategoryProductive Category = "productive"
	CategoryNeutral    Category = "neutral"
)

// Session represents a contiguous period of active usage on PC or Mobile.
// Upserted deterministically by ID so live incremental sync never double-counts.
type Session struct {
	ID          string   `json:"id"`
	Device      string   `json:"device"`                 // "pc" or "mobile"
	Target      string   `json:"target"`                 // normalized key, e.g. "youtube_shorts", "reddit", "youtube", "app:code.exe"
	Label       string   `json:"label"`                  // display name, e.g. "YouTube Shorts (Edge)"
	App         string   `json:"app"`                    // app/browser name, e.g. "Microsoft Edge", "Brave", "Reddit"
	Domain      string   `json:"domain"`                 // optional normalized domain, e.g. "youtube.com", "reddit.com"
	SubDetail   string   `json:"sub_detail,omitempty"`   // e.g. "r/india", "Home Feed", or latest short id
	Title       string   `json:"title"`                  // optional sanitized title/detail
	StartMS     int64    `json:"start_ms"`               // Unix epoch milliseconds
	EndMS       int64    `json:"end_ms"`                 // Unix epoch milliseconds
	DurationSec int64    `json:"duration_sec"`           // computed/stored seconds
	Source      string   `json:"source"`                 // "extension", "win32", "accessibility", "usage_stats"
	ShortIDs    []string `json:"short_ids,omitempty"`    // unique YouTube Shorts video IDs scrolled in this session
	ShortsCount int      `json:"shorts_count,omitempty"` // explicit count fallback when IDs unavailable
}

// BrowserEvent is posted by the lightweight Edge/Chromium extension on localhost.
type BrowserEvent struct {
	Browser string `json:"browser"` // "edge", "chrome", "brave"
	URL     string `json:"url"`
	Title   string `json:"title"`
	Focused bool   `json:"focused"`
	Audible bool   `json:"audible"`
	TS      int64  `json:"ts"`
}

// MobileHeartbeat is sent by Android to show real-time status on the PC dashboard.
type MobileHeartbeat struct {
	DeviceName string `json:"device_name"`
	Active     bool   `json:"active"` // true if screen is unlocked and on
	Target     string `json:"target"`
	Label      string `json:"label"`
	App        string `json:"app"`
	Domain     string `json:"domain"`
	SubDetail  string `json:"sub_detail,omitempty"`
	Title      string `json:"title"`
	Source     string `json:"source"`
	TS         int64  `json:"ts"`
}

// MobileSyncRequest pushes one or more sessions (active or buffered offline) from Android.
type MobileSyncRequest struct {
	DeviceName string           `json:"device_name"`
	Heartbeat  *MobileHeartbeat `json:"heartbeat,omitempty"`
	Sessions   []Session        `json:"sessions"`
}

// SubredditRow aggregates time spent per subreddit across PC & Mobile.
type SubredditRow struct {
	Subreddit   string `json:"subreddit"`
	Device      string `json:"device"` // "pc", "mobile", or "both"
	DurationSec int64  `json:"duration_sec"`
	Visits      int    `json:"visits"`
}

// MobileTodayResponse is returned to Android so its UI and notification show combined PC + Mobile totals.
type MobileTodayResponse struct {
	OK                 bool                 `json:"ok"`
	Accepted           int                  `json:"accepted"`
	BurnLabel          string               `json:"burn_label"`
	DailyBudgetMin     int                  `json:"daily_budget_min"`
	TodayDate          string               `json:"today_date"`
	TotalBurnSec       int64                `json:"total_burn_sec"`
	PCBurnSec          int64                `json:"pc_burn_sec"`
	MobileBurnSec      int64                `json:"mobile_burn_sec"`
	OverlapBurnSec     int64                `json:"overlap_burn_sec"`
	ProductiveSec      int64                `json:"productive_sec"`
	PrevTotalBurnSec   int64                `json:"prev_total_burn_sec"`
	DeltaBurnSec       int64                `json:"delta_burn_sec"`
	ShortsCount        int                  `json:"shorts_count"`
	BurnPickups        int                  `json:"burn_pickups"`
	LongestBingeSec    int64                `json:"longest_binge_sec"`
	LongestBingeLabel  string               `json:"longest_binge_label"`
	PeakBurnHour       int                  `json:"peak_burn_hour"`
	PeakBurnHourSec    int64                `json:"peak_burn_hour_sec"`
	TopMobileTargets   []TargetBreakdownRow `json:"top_mobile_targets"`
	TopAllTargets      []TargetBreakdownRow `json:"top_all_targets"`
	Subreddits         []SubredditRow       `json:"subreddits"`
	RecentBurnSessions []Session            `json:"recent_burn_sessions"`
	PCNow              LiveDeviceState      `json:"pc_now"`
	ServerTS           int64                `json:"server_ts"`
}

// LiveDeviceState summarizes what PC or Mobile is doing right now.
type LiveDeviceState struct {
	Online      bool     `json:"online"`
	Active      bool     `json:"active"`
	Idle        bool     `json:"idle"`
	Paused      bool     `json:"paused"`
	DeviceName  string   `json:"device_name"`
	Target      string   `json:"target"`
	Label       string   `json:"label"`
	App         string   `json:"app"`
	Domain      string   `json:"domain"`
	SubDetail   string   `json:"sub_detail,omitempty"`
	Title       string   `json:"title"`
	Category    Category `json:"category"`
	Source      string   `json:"source"`
	LastSeenMS  int64    `json:"last_seen_ms"`
	SessionSecs int64    `json:"session_secs"`
	SessionShorts int    `json:"session_shorts,omitempty"`
}

// LiveStatusPayload is streamed over SSE and served at /api/live.
type LiveStatusPayload struct {
	ServerTS           int64           `json:"server_ts"`
	BurnLabel          string          `json:"burn_label"`
	DailyBudgetMin     int             `json:"daily_budget_min"`
	Paused             bool            `json:"paused"`
	ExtensionConnected bool            `json:"extension_connected"`
	ExtensionLastMS    int64           `json:"extension_last_ms"`
	PC                 LiveDeviceState `json:"pc"`
	Mobile             LiveDeviceState `json:"mobile"`
	TodayTotalBurnSec  int64           `json:"today_total_burn_sec"`
	TodayPCBurnSec     int64           `json:"today_pc_burn_sec"`
	TodayMobileBurnSec int64           `json:"today_mobile_burn_sec"`
	TodayOverlapSec    int64           `json:"today_overlap_sec"`
	TodayProductiveSec int64           `json:"today_productive_sec"`
	TodayShortsCount   int             `json:"today_shorts_count"`
	TodayPickups       int             `json:"today_pickups"`
	YesterdayBurnSec   int64           `json:"yesterday_burn_sec"`
	DeltaBurnSec       int64           `json:"delta_burn_sec"`
}

// TargetBreakdownRow aggregates time for a specific (device, target, label).
type TargetBreakdownRow struct {
	Device      string   `json:"device"`
	Target      string   `json:"target"`
	Label       string   `json:"label"`
	App         string   `json:"app"`
	Category    Category `json:"category"`
	DurationSec int64    `json:"duration_sec"`
	SessionCnt  int      `json:"session_count"`
}

// HourlyBucket aggregates seconds per hour of day (0-23).
type HourlyBucket struct {
	Hour          int   `json:"hour"`
	PCBurnSec     int64 `json:"pc_burn_sec"`
	MobileBurnSec int64 `json:"mobile_burn_sec"`
	TotalBurnSec  int64 `json:"total_burn_sec"`
	ProductiveSec int64 `json:"productive_sec"`
	NeutralSec    int64 `json:"neutral_sec"`
}

// DailyTrendRow summarizes a single day for 7d/30d trend charts.
type DailyTrendRow struct {
	Date          string `json:"date"`
	TotalBurnSec  int64  `json:"total_burn_sec"`
	PCBurnSec     int64  `json:"pc_burn_sec"`
	MobileBurnSec int64  `json:"mobile_burn_sec"`
	ProductiveSec int64  `json:"productive_sec"`
	ShortsCount   int    `json:"shorts_count"`
}

// RuleEntry describes a known target and its effective category.
type RuleEntry struct {
	Target      string   `json:"target"`
	SampleLabel string   `json:"sample_label"`
	Category    Category `json:"category"`
	IsCustom    bool     `json:"is_custom"`
}

// StatsResponse is returned by /api/stats.
type StatsResponse struct {
	Range              string               `json:"range"` // "today", "yesterday", "7d", "30d", or YYYY-MM-DD
	StartDate          string               `json:"start_date"`
	EndDate            string               `json:"end_date"`
	DayCount           int                  `json:"day_count"`
	BurnLabel          string               `json:"burn_label"`
	DailyBudgetMin     int                  `json:"daily_budget_min"`
	TotalBurnSec       int64                `json:"total_burn_sec"`
	PCBurnSec          int64                `json:"pc_burn_sec"`
	MobileBurnSec      int64                `json:"mobile_burn_sec"`
	OverlapBurnSec     int64                `json:"overlap_burn_sec"`
	ProductiveSec      int64                `json:"productive_sec"`
	NeutralSec         int64                `json:"neutral_sec"`
	TotalTrackedSec    int64                `json:"total_tracked_sec"`
	PrevTotalBurnSec   int64                `json:"prev_total_burn_sec"`
	DeltaBurnSec       int64                `json:"delta_burn_sec"`
	ShortsCount        int                  `json:"shorts_count"`
	ShortsTotalSec     int64                `json:"shorts_total_sec"`
	PCShortsCount      int                  `json:"pc_shorts_count"`
	MobileShortsCount  int                  `json:"mobile_shorts_count"`
	BurnPickups        int                  `json:"burn_pickups"`
	LongestBingeSec    int64                `json:"longest_binge_sec"`
	LongestBingeLabel  string               `json:"longest_binge_label"`
	LongestBingeDevice string               `json:"longest_binge_device"`
	LongestBingeStart  int64                `json:"longest_binge_start_ms"`
	AvgDailyBurnSec    int64                `json:"avg_daily_burn_sec"`
	MonthlyPaceHours   float64              `json:"monthly_pace_hours"`
	YearlyPaceDays     float64              `json:"yearly_pace_days"`
	PeakBurnHour       int                  `json:"peak_burn_hour"` // -1 if none
	PeakBurnHourSec    int64                `json:"peak_burn_hour_sec"`
	Breakdown          []TargetBreakdownRow `json:"breakdown"`
	Subreddits         []SubredditRow       `json:"subreddits"`
	Hourly             []HourlyBucket       `json:"hourly"`
	DailyTrend         []DailyTrendRow      `json:"daily_trend"`
	RecentSessions     []Session            `json:"recent_sessions"`
	Rules              []RuleEntry          `json:"rules"`
}

// SettingsPayload exposes safe configurable preferences to the local dashboard.
type SettingsPayload struct {
	BurnLabel          string              `json:"burn_label"`
	BurnPresets        []string            `json:"burn_presets"`
	CategoryRules      map[string]Category `json:"category_rules"`
	IdleTimeoutSec     int                 `json:"idle_timeout_sec"`
	DailyBudgetMin     int                 `json:"daily_budget_min"`
	FloatingPill       bool                `json:"floating_pill"`
	MilestoneAlerts    bool                `json:"milestone_alerts"`
	AutoStartEnabled   bool                `json:"autostart_enabled"`
	Paused             bool                `json:"paused"`
	Port               int                 `json:"port"`
	DiscoveryPort      int                 `json:"discovery_port"`
	Pin                string              `json:"pin"`
	LanIPs             []string            `json:"lan_ips"`
	Hostname           string              `json:"hostname"`
	DataDir            string              `json:"data_dir"`
}
