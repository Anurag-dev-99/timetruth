const API_BASE = "http://127.0.0.1:9867";

function fmtDur(sec) {
  sec = Math.max(0, Math.floor(sec || 0));
  if (sec < 60) return `${sec}s`;
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  return h > 0 ? `${h}h ${m}m` : `${m}m`;
}

async function refresh() {
  const conn = document.getElementById("connStatus");
  const burnLabel = document.getElementById("burnLabel");
  const totalBurn = document.getElementById("totalBurn");
  const pcBurn = document.getElementById("pcBurn");
  const mobBurn = document.getElementById("mobBurn");
  const shortsCnt = document.getElementById("shortsCnt");
  const pickupsCnt = document.getElementById("pickupsCnt");
  const budgTrack = document.getElementById("budgTrack");
  const budgFill = document.getElementById("budgFill");
  const tabNow = document.getElementById("tabNow");

  try {
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    if (tab && tab.url) {
      const evRes = await fetch(`${API_BASE}/api/browser/event`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          browser: "edge",
          url: tab.url,
          title: tab.title || "",
          focused: true,
          audible: Boolean(tab.audible),
          ts: Date.now()
        })
      });
      if (evRes.ok) {
        const d = await evRes.json();
        const extra = d.sub_detail && d.target === "reddit" ? ` · ${d.sub_detail}` : "";
        tabNow.textContent = `${d.label}${extra} (${d.category})`;
      }
    }

    const res = await fetch(`${API_BASE}/api/live`);
    if (!res.ok) throw new Error("offline");
    const live = await res.json();
    conn.textContent = live.paused ? "Paused" : "Connected";
    conn.className = "status " + (live.paused ? "off" : "ok");
    burnLabel.textContent = `${(live.burn_label || "Time Burned").toUpperCase()} TODAY`;
    totalBurn.textContent = fmtDur(live.today_total_burn_sec);
    pcBurn.textContent = fmtDur(live.today_pc_burn_sec);
    mobBurn.textContent = fmtDur(live.today_mobile_burn_sec);
    shortsCnt.textContent = String(live.today_shorts_count || 0);
    pickupsCnt.textContent = String(live.today_pickups || 0);

    if (live.daily_budget_min > 0) {
      budgTrack.style.display = "block";
      const pct = Math.min(100, Math.round((live.today_total_burn_sec / (live.daily_budget_min * 60)) * 100));
      budgFill.style.width = `${pct}%`;
      budgFill.style.background = pct >= 100 ? "#ff4d5a" : pct >= 75 ? "#f59e0b" : "#22c55e";
    }
  } catch (_) {
    conn.textContent = "PC App Off";
    conn.className = "status off";
    totalBurn.textContent = "--";
    pcBurn.textContent = "--";
    mobBurn.textContent = "--";
    tabNow.textContent = "Start TimeTruth.exe on Windows";
  }
}

document.getElementById("openDash").addEventListener("click", () => {
  chrome.tabs.create({ url: API_BASE });
});

refresh();
