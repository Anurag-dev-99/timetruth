# TimeTruth — Real-Time Windows PC + Android Time-Burn Tracker

100% local, zero-cloud real-time tracker that combines **Windows PC** (Microsoft Edge YouTube Shorts, YouTube, Reddit, and every desktop app) + **Android** (Brave browser URLs, Reddit, YouTube Shorts, YouTube) over your home Wi-Fi into one honest live dashboard and Android notification.

---

## Built Deliverables (`dist/`)

- **`dist/TimeTruth.exe`** — Standalone Windows 10/11 tracker & live dashboard (single binary, no runtime required)
- **`dist/TimeTruth.apk`** — Native Android app (Android 8.0 – Android 15)
- **`edge-extension/`** (and **`dist/TimeTruth-Edge-Extension.zip`**) — Lightweight Edge Manifest V3 extension for exact **YouTube Shorts** vs regular **YouTube** separation

---

## Quick Start (3 Minutes)

### 1. Start on Windows PC
1. Copy `dist/TimeTruth.exe` to your PC and double-click it.
2. When Windows Defender Firewall prompts, click **Allow access** on **Private networks**.
3. Your live dashboard opens automatically at **`http://127.0.0.1:9867`**.
4. Note the **Wi-Fi Address** and **6-digit Pairing PIN** printed in the console (or click **Phone & Edge Setup** inside the dashboard).

#### Optional PC Flags
```powershell
# Custom port or fixed 6-digit PIN
.\TimeTruth.exe -port 9867 -pin 123456

# Run silently without auto-opening browser (great for Windows Startup)
.\TimeTruth.exe -no-browser
```

---

### 2. Load the Edge Extension (10 Seconds — Exact YouTube Shorts Split)
> **Why?** Windows window titles alone say `"Video title - YouTube - Microsoft Edge"`, which cannot reliably separate **YouTube Shorts** (`youtube.com/shorts/...`) from normal YouTube videos. `TimeTruth.exe` works even without this extension, and upgrades automatically to exact Shorts tracking the moment you load it.

1. Open **`edge://extensions`** in Microsoft Edge.
2. Turn on **Developer mode** (left sidebar).
3. Click **Load unpacked** and select the **`edge-extension`** folder.
4. Done! The dashboard badge turns green: **`Edge Ext: Exact Shorts ON`**.

---

### 3. Install & Pair on Android
1. Copy `dist/TimeTruth.apk` to your Android phone and install it.
2. Open **TimeTruth** and grant permissions:
   - **Usage Access** *(Required)* — tracks which app is active.
   - **Brave URL & Shorts Detection (Accessibility)** *(Recommended)* — reads Brave's address bar so `reddit.com`, `youtube.com/shorts`, and regular YouTube inside Brave are tracked separately from useful browsing, and detects YouTube Shorts inside the YouTube app.
     - *Android 13+ note:* If Android blocks enabling Accessibility for a sideloaded APK, open **Settings → Apps → TimeTruth → ⋮ (top right) → Allow restricted settings**, then return and enable Accessibility.
   - **Live Notification** + **Allow Background** — keeps the live `"Time Burned Today"` notification updating reliably.
3. Connect phone & PC to the **same Wi-Fi**, tap **Scan Wi-Fi**, enter the **6-digit PIN** shown on PC, tap **Test & Sync**, and tap **Start Tracking**.

> **Offline-safe:** If you leave Wi-Fi or turn off your PC, your phone keeps tracking locally in SQLite and automatically syncs the backlog the moment both are back on Wi-Fi.

---

## Key Features
- **True Wall-Clock Math (No Double-Counting):** If you scroll YouTube Shorts on PC and Reddit on your phone *at the exact same time*, TimeTruth computes the interval union so your hero total is real wall-clock time lost — plus an **"Overlap (both screens at once)"** pill!
- **Psychological Wording Presets:** Switch anytime between **`Time Burned`** (default), **`Time Wasted`**, **`Scroll Drain`**, **`Life Lost`**, or your own custom phrase — synced to both PC dashboard and Android live notification.
- **Pace Reality Check & Hourly Danger Zones:** Shows monthly/yearly hours lost at today's pace, your worst hour of the day, 7-day/30-day trends, and exact session timestamps.
- **Editable Category Rules & CSV/JSON Export:** Re-tag any app or site (`Burn` / `Neutral` / `Productive`) anytime (e.g., treat regular YouTube videos as `Neutral` while keeping `YouTube Shorts` as `Burn`) and export raw CSV/JSON data.
- **100% Local & Private:** Data stays in `%APPDATA%\TimeTruth\data\` on your PC. The local dashboard rejects non-loopback connections (`403 Forbidden`), and Android LAN sync requires your 6-digit PIN.

---

## OEM Background Tips (Xiaomi / OnePlus / Samsung / Vivo / Realme)
- **Xiaomi / Redmi / POCO (MIUI / HyperOS):** App Info → Battery saver → **No restrictions** + enable **Autostart**.
- **OnePlus / Oppo / Realme:** App Info → Battery usage → **Allow background activity**.
- **Samsung:** App Info → Battery → **Unrestricted**.
- **Vivo / iQOO:** App Info → Battery → **Unrestricted** + allow high background power usage.

---

## Building From Source

### Windows PC (`pc-windows/`)
```bash
cd pc-windows
go test -v ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../dist/TimeTruth.exe .
```

### Android App (`android-app/`)
```bash
cd android-app
gradle testDebugUnitTest assembleDebug
cp app/build/outputs/apk/debug/app-debug.apk ../dist/TimeTruth.apk
```
