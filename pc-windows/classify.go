package main

import (
	"net/url"
	"strings"
)

// ClassifiedActivity holds the normalized tracking identity of an active screen state.
type ClassifiedActivity struct {
	Target    string
	Label     string
	App       string
	Domain    string
	SubDetail string // e.g. "r/india", "Home Feed", or Short video ID
	ShortID   string // non-empty when viewing a specific YouTube Short (/shorts/<id>)
	Title     string
}

var defaultBurnTargets = map[string]bool{
	"youtube_shorts": true,
	"youtube":        true,
	"reddit":         true,
	"instagram":      true,
	"twitter":        true,
	"tiktok":         true,
	"facebook":       true,
	"snapchat":       true,
	"threads":        true,
	"twitch":         true,
	"9gag":           true,
	"netflix":        true,
	"hotstar":        true,
	"primevideo":     true,
}

var defaultProductiveTargets = map[string]bool{
	"app:code.exe":               true,
	"app:cursor.exe":             true,
	"app:windsurf.exe":           true,
	"app:idea64.exe":             true,
	"app:pycharm64.exe":          true,
	"app:goland64.exe":           true,
	"app:webstorm64.exe":         true,
	"app:studio64.exe":           true,
	"app:devenv.exe":             true,
	"app:windowsterminal.exe":    true,
	"app:wt.exe":                 true,
	"app:powershell.exe":         true,
	"app:pwsh.exe":               true,
	"app:cmd.exe":                true,
	"app:obsidian.exe":           true,
	"app:notion.exe":             true,
	"app:anki.exe":               true,
	"app:winword.exe":            true,
	"app:excel.exe":              true,
	"app:powerpnt.exe":           true,
	"app:figma.exe":              true,
	"app:postman.exe":            true,
	"app:sublime_text.exe":       true,
	"app:notepad++.exe":          true,
	"site:github.com":            true,
	"site:gitlab.com":            true,
	"site:stackoverflow.com":     true,
	"site:developer.mozilla.org": true,
	"site:chatgpt.com":           true,
	"site:claude.ai":             true,
	"site:gemini.google.com":     true,
	"site:docs.google.com":       true,
	"site:leetcode.com":          true,
	"site:kaggle.com":            true,
	"site:notion.so":             true,
	"site:linear.app":            true,
}

// EffectiveCategory resolves the category for a target, honoring user overrides first.
func EffectiveCategory(target string, overrides map[string]Category) Category {
	t := strings.ToLower(strings.TrimSpace(target))
	if t == "" {
		return CategoryNeutral
	}
	if overrides != nil {
		if cat, ok := overrides[t]; ok && isValidCategory(cat) {
			return cat
		}
	}
	if defaultBurnTargets[t] {
		return CategoryBurn
	}
	if defaultProductiveTargets[t] {
		return CategoryProductive
	}
	if strings.HasPrefix(t, "site:docs.") || strings.HasPrefix(t, "site:developer.") || strings.HasPrefix(t, "site:learn.") {
		return CategoryProductive
	}
	return CategoryNeutral
}

func isValidCategory(c Category) bool {
	return c == CategoryBurn || c == CategoryProductive || c == CategoryNeutral
}

// baseExeName extracts the filename cleanly across both Windows (\) and POSIX (/) paths.
func baseExeName(p string) string {
	s := strings.TrimSpace(p)
	if idx := strings.LastIndexAny(s, `\/`); idx >= 0 {
		s = s[idx+1:]
	}
	return strings.ToLower(s)
}

// IsBrowserProcess returns true and a friendly browser name if exe is a known desktop browser.
func IsBrowserProcess(exe string) (bool, string) {
	base := baseExeName(exe)
	switch base {
	case "msedge.exe":
		return true, "Edge"
	case "chrome.exe":
		return true, "Chrome"
	case "brave.exe":
		return true, "Brave"
	case "firefox.exe":
		return true, "Firefox"
	case "opera.exe", "opera_gx.exe":
		return true, "Opera"
	case "vivaldi.exe":
		return true, "Vivaldi"
	case "arc.exe":
		return true, "Arc"
	default:
		return false, ""
	}
}

// ExtractShortID extracts the unique video ID from a YouTube Shorts path like /shorts/dQw4w9WgXcQ.
func ExtractShortID(urlPath string) string {
	parts := strings.Split(strings.Trim(urlPath, "/"), "/")
	if len(parts) >= 2 && strings.EqualFold(parts[0], "shorts") {
		id := strings.TrimSpace(parts[1])
		if id != "" && len(id) <= 32 {
			return id
		}
	}
	return ""
}

// ExtractSubreddit extracts "r/<name>" from a Reddit path, or "Home Feed" if browsing Reddit front page.
func ExtractSubreddit(urlPath string) string {
	parts := strings.Split(strings.Trim(urlPath, "/"), "/")
	if len(parts) >= 2 && strings.EqualFold(parts[0], "r") {
		sub := strings.TrimSpace(parts[1])
		if sub != "" && len(sub) <= 48 {
			return "r/" + sub
		}
	}
	if len(parts) >= 1 {
		first := strings.ToLower(parts[0])
		switch first {
		case "popular":
			return "r/popular"
		case "all":
			return "r/all"
		}
	}
	return "Home Feed"
}

// ClassifyURL turns a browser URL + browser display name into a clean ClassifiedActivity.
func ClassifyURL(rawURL, title, browserName string) ClassifiedActivity {
	if browserName == "" {
		browserName = "Browser"
	}
	cleanTitle := truncateTitle(title, 120)

	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ClassifyBrowserTitle(title, browserName)
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}

	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return ClassifyBrowserTitle(title, browserName)
	}

	scheme := strings.ToLower(u.Scheme)
	host := normalizeHost(u.Hostname())
	pathLower := strings.ToLower(u.Path)

	if scheme == "edge" || scheme == "chrome" || scheme == "about" || scheme == "chrome-extension" || scheme == "extension" {
		return ClassifiedActivity{
			Target: strings.ToLower(browserName) + "_other",
			Label:  browserName + " (New Tab / Internal)",
			App:    browserName,
			Title:  cleanTitle,
		}
	}

	if (host == "127.0.0.1" || host == "localhost") && strings.Contains(strings.ToLower(title), "timetruth") {
		return ClassifiedActivity{
			Target: "timetruth_dashboard",
			Label:  "TimeTruth Dashboard",
			App:    browserName,
			Domain: host,
			Title:  cleanTitle,
		}
	}

	// YouTube & YouTube Shorts (exact path + unique Short video ID!)
	if host == "youtube.com" || host == "youtu.be" || strings.HasSuffix(host, ".youtube.com") {
		if strings.HasPrefix(pathLower, "/shorts") {
			sid := ExtractShortID(u.Path)
			return ClassifiedActivity{
				Target:    "youtube_shorts",
				Label:     "YouTube Shorts (" + browserName + ")",
				App:       browserName,
				Domain:    "youtube.com",
				SubDetail: sid,
				ShortID:   sid,
				Title:     cleanTitle,
			}
		}
		return ClassifiedActivity{
			Target: "youtube",
			Label:  "YouTube (" + browserName + ")",
			App:    browserName,
			Domain: "youtube.com",
			Title:  cleanTitle,
		}
	}

	// Reddit (with subreddit extraction!)
	if host == "reddit.com" || host == "redd.it" || strings.HasSuffix(host, ".reddit.com") {
		sub := ExtractSubreddit(u.Path)
		return ClassifiedActivity{
			Target:    "reddit",
			Label:     "Reddit (" + browserName + ")",
			App:       browserName,
			Domain:    "reddit.com",
			SubDetail: sub,
			Title:     cleanTitle,
		}
	}

	switch {
	case host == "instagram.com" || strings.HasSuffix(host, ".instagram.com"):
		return ClassifiedActivity{Target: "instagram", Label: "Instagram (" + browserName + ")", App: browserName, Domain: "instagram.com", Title: cleanTitle}
	case host == "x.com" || host == "twitter.com" || strings.HasSuffix(host, ".twitter.com"):
		return ClassifiedActivity{Target: "twitter", Label: "X / Twitter (" + browserName + ")", App: browserName, Domain: host, Title: cleanTitle}
	case host == "tiktok.com" || strings.HasSuffix(host, ".tiktok.com"):
		return ClassifiedActivity{Target: "tiktok", Label: "TikTok (" + browserName + ")", App: browserName, Domain: "tiktok.com", Title: cleanTitle}
	case host == "facebook.com" || host == "fb.com" || strings.HasSuffix(host, ".facebook.com"):
		return ClassifiedActivity{Target: "facebook", Label: "Facebook (" + browserName + ")", App: browserName, Domain: "facebook.com", Title: cleanTitle}
	case host == "threads.net":
		return ClassifiedActivity{Target: "threads", Label: "Threads (" + browserName + ")", App: browserName, Domain: "threads.net", Title: cleanTitle}
	case host == "twitch.tv" || strings.HasSuffix(host, ".twitch.tv"):
		return ClassifiedActivity{Target: "twitch", Label: "Twitch (" + browserName + ")", App: browserName, Domain: "twitch.tv", Title: cleanTitle}
	case host == "netflix.com":
		return ClassifiedActivity{Target: "netflix", Label: "Netflix (" + browserName + ")", App: browserName, Domain: "netflix.com", Title: cleanTitle}
	case host == "hotstar.com" || host == "jiocinema.com":
		return ClassifiedActivity{Target: "hotstar", Label: "JioHotstar (" + browserName + ")", App: browserName, Domain: host, Title: cleanTitle}
	case host == "primevideo.com":
		return ClassifiedActivity{Target: "primevideo", Label: "Prime Video (" + browserName + ")", App: browserName, Domain: "primevideo.com", Title: cleanTitle}
	}

	if host == "" {
		return ClassifiedActivity{
			Target: strings.ToLower(browserName) + "_other",
			Label:  browserName + " (Other)",
			App:    browserName,
			Title:  cleanTitle,
		}
	}

	return ClassifiedActivity{
		Target: "site:" + host,
		Label:  host + " (" + browserName + ")",
		App:    browserName,
		Domain: host,
		Title:  cleanTitle,
	}
}

// ClassifyBrowserTitle is the fallback classifier when the browser extension is not loaded.
func ClassifyBrowserTitle(title, browserName string) ClassifiedActivity {
	if browserName == "" {
		browserName = "Browser"
	}
	cleanTitle := truncateTitle(title, 120)
	lower := strings.ToLower(cleanTitle)

	if strings.Contains(lower, "timetruth") {
		return ClassifiedActivity{
			Target: "timetruth_dashboard",
			Label:  "TimeTruth Dashboard",
			App:    browserName,
			Title:  cleanTitle,
		}
	}

	if strings.Contains(lower, "youtube") {
		if strings.Contains(lower, "#shorts") || strings.Contains(lower, "youtube shorts") || strings.HasPrefix(lower, "shorts - youtube") {
			return ClassifiedActivity{
				Target: "youtube_shorts",
				Label:  "YouTube Shorts (" + browserName + ")",
				App:    browserName,
				Domain: "youtube.com",
				Title:  cleanTitle,
			}
		}
		return ClassifiedActivity{
			Target: "youtube",
			Label:  "YouTube (" + browserName + ")",
			App:    browserName,
			Domain: "youtube.com",
			Title:  cleanTitle,
		}
	}

	if strings.Contains(lower, "reddit") || strings.Contains(lower, " : r/") || strings.HasPrefix(lower, "r/") {
		sub := extractSubredditFromTitle(cleanTitle)
		return ClassifiedActivity{
			Target:    "reddit",
			Label:     "Reddit (" + browserName + ")",
			App:       browserName,
			Domain:    "reddit.com",
			SubDetail: sub,
			Title:     cleanTitle,
		}
	}
	if strings.Contains(lower, "instagram") {
		return ClassifiedActivity{Target: "instagram", Label: "Instagram (" + browserName + ")", App: browserName, Domain: "instagram.com", Title: cleanTitle}
	}
	if strings.Contains(lower, " / x") || strings.Contains(lower, "twitter") {
		return ClassifiedActivity{Target: "twitter", Label: "X / Twitter (" + browserName + ")", App: browserName, Domain: "x.com", Title: cleanTitle}
	}
	if strings.Contains(lower, "twitch") {
		return ClassifiedActivity{Target: "twitch", Label: "Twitch (" + browserName + ")", App: browserName, Domain: "twitch.tv", Title: cleanTitle}
	}
	if strings.Contains(lower, "netflix") {
		return ClassifiedActivity{Target: "netflix", Label: "Netflix (" + browserName + ")", App: browserName, Domain: "netflix.com", Title: cleanTitle}
	}
	if strings.Contains(lower, "github") {
		return ClassifiedActivity{Target: "site:github.com", Label: "github.com (" + browserName + ")", App: browserName, Domain: "github.com", Title: cleanTitle}
	}

	return ClassifiedActivity{
		Target: strings.ToLower(browserName) + "_other",
		Label:  browserName + " (Other)",
		App:    browserName,
		Title:  cleanTitle,
	}
}

func extractSubredditFromTitle(title string) string {
	idx := strings.Index(strings.ToLower(title), "r/")
	if idx < 0 {
		return "Home Feed"
	}
	rest := title[idx+2:]
	end := strings.IndexAny(rest, " :/|-–—·\t")
	if end >= 0 {
		rest = rest[:end]
	}
	rest = strings.TrimSpace(rest)
	if rest == "" || len(rest) > 48 {
		return "Home Feed"
	}
	return "r/" + rest
}

// ClassifyDesktopApp turns a non-browser Windows process + title into a ClassifiedActivity.
func ClassifyDesktopApp(exePath, title string) ClassifiedActivity {
	base := baseExeName(exePath)
	if base == "" {
		base = "unknown"
	}
	friendly := friendlyDesktopAppName(base)
	return ClassifiedActivity{
		Target: "app:" + base,
		Label:  friendly,
		App:    friendly,
		Title:  truncateTitle(title, 120),
	}
}

func friendlyDesktopAppName(exeLower string) string {
	known := map[string]string{
		"code.exe":            "VS Code",
		"cursor.exe":          "Cursor",
		"windsurf.exe":        "Windsurf",
		"windowsterminal.exe": "Windows Terminal",
		"wt.exe":              "Windows Terminal",
		"powershell.exe":      "PowerShell",
		"pwsh.exe":            "PowerShell",
		"cmd.exe":             "Command Prompt",
		"explorer.exe":        "File Explorer",
		"notepad.exe":         "Notepad",
		"notepad++.exe":       "Notepad++",
		"obsidian.exe":        "Obsidian",
		"notion.exe":          "Notion",
		"discord.exe":         "Discord",
		"whatsapp.exe":        "WhatsApp",
		"telegram.exe":        "Telegram",
		"spotify.exe":         "Spotify",
		"vlc.exe":             "VLC",
		"winword.exe":         "Microsoft Word",
		"excel.exe":           "Microsoft Excel",
		"powerpnt.exe":        "PowerPoint",
		"figma.exe":           "Figma",
		"studio64.exe":        "Android Studio",
		"idea64.exe":          "IntelliJ IDEA",
		"pycharm64.exe":       "PyCharm",
		"goland64.exe":        "GoLand",
		"timetruth.exe":       "TimeTruth",
		"focusedge.exe":       "FocusEdge",
	}
	if name, ok := known[exeLower]; ok {
		return name
	}
	trimmed := strings.TrimSuffix(exeLower, ".exe")
	if trimmed == "" {
		return "Desktop App"
	}
	return strings.ToUpper(trimmed[:1]) + trimmed[1:]
}

func normalizeHost(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.TrimPrefix(h, "www.")
	h = strings.TrimPrefix(h, "m.")
	h = strings.TrimPrefix(h, "mobile.")
	h = strings.TrimPrefix(h, "old.")
	return h
}

func truncateTitle(s string, max int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "…"
}
