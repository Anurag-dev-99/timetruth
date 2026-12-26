# TimeTruth v2.0 — Real-Time Windows PC + Android Time-Burn Tracker

100% local, ultra-lightweight, zero-cloud real-time tracker that unifies **Windows PC** (Microsoft Edge YouTube Shorts, YouTube, Reddit, and every desktop app) + **Android** (Brave browser URLs, Reddit, YouTube Shorts, YouTube) over your home Wi-Fi.

---

## Built Deliverables (`dist/`)

- **`dist/TimeTruth.exe`** — Native Windows 10/11 **System Tray** app (no console window, ~10–18 MB RAM, ~0.1% CPU, single-instance guard, Start with Windows, auto-hiding floating burn pill, live web dashboard)
- **`dist/TimeTruth.apk`** — Native Android 8.0–15 app (always-visible expandable live notification, visual PC+Mobile breakdown bars, zero-poll screen-off battery mode)
- **`edge-extension/`** (and **`dist/TimeTruth-Edge-Extension.zip`**) — Lightweight Edge Manifest V3 extension for exact **YouTube Shorts video counts** & **Subreddit** breakdowns

---

## What's New in v2.0

### Windows PC (System Tray + Floating Pill)
- **No console window:** Lives quietly in your Windows System Tray with a live hover tooltip (`TimeTruth · 24m burned today (PC 14m · Mobile 10m)`).
- **Right-click Tray Menu:** Open Live Dashboard, Copy Pairing PIN, Open Data Folder, toggle **Floating Pill on Burn Sites**, toggle **Budget Milestone Alerts**, Pause/Resume PC Tracking, **Start Automatically with Windows**, and Exit.
- **Auto-Hiding Floating Burn Pill:** Appears quietly in the top-right corner *only* while actively on a Burn site (e.g., `Shorts · 12m (19 shorts) | Today: 38m / 30m`) and disappears immediately when you switch back to productive work.
- **Single-Instance:** Double-clicking `TimeTruth.exe` while already running opens your dashboard in the browser instead of starting a duplicate instance.

### Android App (Always-Visible Notification + Visual Bars + Ultra-Light Battery)
- **Always-Visible Expandable Silent Notification:** Shows live combined `Time Burned Today` in your status bar & main shade (zero sound/vibration), expands to show PC + Mobile breakdown + Shorts/pickups, and includes a 1-tap **Sync Now** button.
- **Zero-Poll Screen-Off Battery Mode:** Completely stops background polling the moment your phone locks and resumes only when unlocked.
- **Unified Mobile Home Screen:** Auto-collapses Permissions & Pairing cards once set up, putting your **combined PC + Mobile visual breakdown bars**, **Today vs. Yesterday delta**, **Daily Soft Target bar**, **Shorts / Pickups / Max Binge tiles**, **Subreddits**, and **Recent Sessions** front and center.
- **Optional 9:30 PM Nightly Reality Recap & Budget Milestone Alerts.**

### Deeper Insights (PC Dashboard + Mobile)
- **YouTube Shorts Video Counter:** Tracks exact number of individual Shorts scrolled (PC Edge + Mobile Brave) plus average seconds per Short.
- **Subreddit Breakdown:** Breaks down Reddit time by subreddit (`r/india`, `r/developersIndia`, `Home Feed`, etc.) across both PC and Mobile.
- **Distraction Pickups & Longest Nonstop Binge:** Exposes compulsive checking and longest continuous scroll sessions.
- **True Wall-Clock Union & Overlap:** Never double-counts when you watch PC Shorts and browse Phone Reddit simultaneously — instead shows real wall-clock time lost plus exact dual-screen overlap.
- **Daily Soft Target & Pace Reality Check:** Visual Green → Amber → Crimson target bar (pure tracking, no blocking) plus monthly/yearly hours projected at today's pace.

---

## Quick Start (3 Minutes)

1. **Windows PC:** Copy `dist/TimeTruth.exe` anywhere and double-click it (allow Windows Defender Firewall on **Private networks**). It runs silently in your System Tray and opens `http://127.0.0.1:9867`. Right-click the tray icon to copy the 6-digit PIN or enable **Start Automatically with Windows**.
2. **Edge Extension (10 seconds):** Unzip `dist/TimeTruth-Edge-Extension.zip`, open `edge://extensions`, turn on **Developer mode**, click **Load unpacked**, and select the `edge-extension` folder.
3. **Android:** Install `dist/TimeTruth.apk`, grant **Usage Access** + **Accessibility** (*Android 13+: Settings → Apps → TimeTruth → ⋮ → Allow restricted settings* first if greyed out) + **Notifications** + **Allow Background**, tap **Scan Wi-Fi**, enter the 6-digit PIN, tap **Test & Sync**, and hit **Start Tracking**.

---

## Building From Source

### Windows PC (`pc-windows/`)
```bash
cd pc-windows
go test -v ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-H=windowsgui -s -w" -o ../dist/TimeTruth.exe .
```

### Android App (`android-app/`)
```bash
cd android-app
gradle testDebugUnitTest assembleDebug
cp app/build/outputs/apk/debug/app-debug.apk ../dist/TimeTruth.apk
```
