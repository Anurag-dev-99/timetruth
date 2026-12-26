package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	DefaultHTTPPort       = 9867
	DefaultDiscoveryPort  = 9868
	DefaultIdleTimeoutSec = 120
	DefaultDailyBudgetMin = 30
	DefaultBurnLabel      = "Time Burned"
)

var DefaultBurnPresets = []string{
	"Time Burned",
	"Time Wasted",
	"Scroll Drain",
	"Life Lost",
}

// Config holds persisted user preferences and pairing security parameters.
type Config struct {
	Pin             string              `json:"pin"`
	Port            int                 `json:"port"`
	DiscoveryPort   int                 `json:"discovery_port"`
	BurnLabel       string              `json:"burn_label"`
	IdleTimeoutSec  int                 `json:"idle_timeout_sec"`
	DailyBudgetMin  int                 `json:"daily_budget_min"` // 0 = off
	FloatingPill    bool                `json:"floating_pill"`
	MilestoneAlerts bool                `json:"milestone_alerts"`
	ConfigVersion   int                 `json:"config_version"`
	CategoryRules   map[string]Category `json:"category_rules"`
}

// ConfigManager handles thread-safe loading & saving of config.json.
type ConfigManager struct {
	mu   sync.RWMutex
	path string
	cfg  Config
}

func DefaultDataDir() string {
	if appData := os.Getenv("APPDATA"); appData != "" {
		return filepath.Join(appData, "TimeTruth")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".timetruth"
	}
	return filepath.Join(home, ".timetruth")
}

func NewConfigManager(dataDir string, portOverride int, pinOverride string) (*ConfigManager, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	cfgPath := filepath.Join(dataDir, "config.json")
	cm := &ConfigManager{
		path: cfgPath,
		cfg: Config{
			Port:            DefaultHTTPPort,
			DiscoveryPort:   DefaultDiscoveryPort,
			BurnLabel:       DefaultBurnLabel,
			IdleTimeoutSec:  DefaultIdleTimeoutSec,
			DailyBudgetMin:  DefaultDailyBudgetMin,
			FloatingPill:    true,
			MilestoneAlerts: true,
			ConfigVersion:   2,
			CategoryRules:   map[string]Category{},
		},
	}

	if raw, err := os.ReadFile(cfgPath); err == nil {
		_ = json.Unmarshal(raw, &cm.cfg)
	}

	changed := false
	// Migrate v1 configs cleanly so v2 defaults (budget=30m, floating pill, milestone alerts) turn on automatically once.
	if cm.cfg.ConfigVersion < 2 {
		cm.cfg.DailyBudgetMin = DefaultDailyBudgetMin
		cm.cfg.FloatingPill = true
		cm.cfg.MilestoneAlerts = true
		cm.cfg.ConfigVersion = 2
		changed = true
	}
	if cm.cfg.Port <= 0 {
		cm.cfg.Port = DefaultHTTPPort
		changed = true
	}
	if cm.cfg.DiscoveryPort <= 0 {
		cm.cfg.DiscoveryPort = DefaultDiscoveryPort
		changed = true
	}
	if strings.TrimSpace(cm.cfg.BurnLabel) == "" {
		cm.cfg.BurnLabel = DefaultBurnLabel
		changed = true
	}
	if cm.cfg.IdleTimeoutSec < 30 {
		cm.cfg.IdleTimeoutSec = DefaultIdleTimeoutSec
		changed = true
	}
	if cm.cfg.DailyBudgetMin < 0 {
		cm.cfg.DailyBudgetMin = 0
		changed = true
	}
	if cm.cfg.CategoryRules == nil {
		cm.cfg.CategoryRules = map[string]Category{}
	}
	if cm.cfg.Pin == "" {
		cm.cfg.Pin = generateSixDigitPIN()
		changed = true
	}
	if portOverride > 0 {
		cm.cfg.Port = portOverride
	}
	if pinOverride != "" {
		cm.cfg.Pin = pinOverride
	}

	if changed {
		if err := cm.saveLocked(); err != nil {
			return nil, err
		}
	}
	return cm, nil
}

func (cm *ConfigManager) Get() Config {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	cp := cm.cfg
	cp.CategoryRules = make(map[string]Category, len(cm.cfg.CategoryRules))
	for k, v := range cm.cfg.CategoryRules {
		cp.CategoryRules[k] = v
	}
	return cp
}

func (cm *ConfigManager) UpdateBurnLabel(label string) error {
	label = strings.TrimSpace(label)
	if label == "" {
		label = DefaultBurnLabel
	}
	if len([]rune(label)) > 32 {
		label = string([]rune(label)[:32])
	}
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.cfg.BurnLabel = label
	return cm.saveLocked()
}

func (cm *ConfigManager) UpdateDailyBudgetMin(minutes int) error {
	if minutes < 0 {
		minutes = 0
	}
	if minutes > 720 {
		minutes = 720
	}
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.cfg.DailyBudgetMin = minutes
	return cm.saveLocked()
}

func (cm *ConfigManager) SetFloatingPill(enabled bool) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.cfg.FloatingPill = enabled
	return cm.saveLocked()
}

func (cm *ConfigManager) SetMilestoneAlerts(enabled bool) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.cfg.MilestoneAlerts = enabled
	return cm.saveLocked()
}

func (cm *ConfigManager) SetCategoryRule(target string, cat Category) error {
	t := strings.ToLower(strings.TrimSpace(target))
	if t == "" {
		return fmt.Errorf("empty target")
	}
	if !isValidCategory(cat) {
		return fmt.Errorf("invalid category: %s", cat)
	}
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if cm.cfg.CategoryRules == nil {
		cm.cfg.CategoryRules = map[string]Category{}
	}
	cm.cfg.CategoryRules[t] = cat
	return cm.saveLocked()
}

func (cm *ConfigManager) ResetCategoryRule(target string) error {
	t := strings.ToLower(strings.TrimSpace(target))
	cm.mu.Lock()
	defer cm.mu.Unlock()
	delete(cm.cfg.CategoryRules, t)
	return cm.saveLocked()
}

func (cm *ConfigManager) UpdateIdleTimeout(seconds int) error {
	if seconds < 30 {
		seconds = 30
	}
	if seconds > 1800 {
		seconds = 1800
	}
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.cfg.IdleTimeoutSec = seconds
	return cm.saveLocked()
}

func (cm *ConfigManager) saveLocked() error {
	data, err := json.MarshalIndent(cm.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := cm.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, cm.path)
}

func generateSixDigitPIN() string {
	n, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		return "482917"
	}
	return fmt.Sprintf("%06d", n.Int64()+100000)
}
