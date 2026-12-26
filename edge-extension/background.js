const API_BASE = "http://127.0.0.1:9867";
const ALARM_NAME = "timetruth_keepalive";

let lastSentKey = "";
let lastSentAt = 0;

function detectBrowserName() {
  const ua = (navigator.userAgent || "").toLowerCase();
  if (ua.includes("edg/")) return "edge";
  if (ua.includes("brave")) return "brave";
  return "chrome";
}

function setBadgeForTarget(target, category) {
  let text = "";
  let color = "#64748b";
  if (category === "burn") {
    color = "#ff4d5a";
    if (target === "youtube_shorts") text = "SHRT";
    else if (target === "reddit") text = "RDIT";
    else if (target === "youtube") text = "YT";
    else text = "BURN";
  }
  chrome.action.setBadgeText({ text }).catch(() => {});
  if (text) {
    chrome.action.setBadgeBackgroundColor({ color }).catch(() => {});
  }
}

async function reportActiveTab(force = false) {
  try {
    const win = await chrome.windows.getLastFocused({ populate: false });
    const focused = Boolean(win && win.focused);
    const tabs = await chrome.tabs.query({ active: true, lastFocusedWindow: true });
    const tab = tabs && tabs[0];
    if (!tab || !tab.url) return;

    const payload = {
      browser: detectBrowserName(),
      url: tab.url,
      title: tab.title || "",
      focused,
      audible: Boolean(tab.audible),
      ts: Date.now()
    };

    const key = `${payload.url}|${payload.focused}|${payload.audible}`;
    const now = Date.now();
    // Deduplicate bursts while still sending a heartbeat every 4 seconds.
    if (!force && key === lastSentKey && now - lastSentAt < 4000) {
      return;
    }
    lastSentKey = key;
    lastSentAt = now;

    const res = await fetch(`${API_BASE}/api/browser/event`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload)
    });
    if (res.ok) {
      const data = await res.json();
      setBadgeForTarget(data.target, data.category);
    }
  } catch (_) {
    // TimeTruth.exe is offline — fail silently without console noise.
    chrome.action.setBadgeText({ text: "" }).catch(() => {});
  }
}

chrome.runtime.onInstalled.addListener(() => {
  chrome.alarms.create(ALARM_NAME, { periodInMinutes: 0.5 });
  reportActiveTab(true);
});

chrome.runtime.onStartup.addListener(() => {
  chrome.alarms.create(ALARM_NAME, { periodInMinutes: 0.5 });
  reportActiveTab(true);
});

chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name === ALARM_NAME) {
    reportActiveTab(true);
  }
});

chrome.tabs.onActivated.addListener(() => {
  reportActiveTab(true);
});

chrome.tabs.onUpdated.addListener((_tabId, changeInfo, tab) => {
  if (!tab.active) return;
  if (changeInfo.url || changeInfo.title || typeof changeInfo.audible === "boolean" || changeInfo.status === "complete") {
    reportActiveTab(true);
  }
});

chrome.windows.onFocusChanged.addListener(() => {
  reportActiveTab(true);
});

// Keep telemetry fresh every 4s while the service worker is active.
setInterval(() => {
  reportActiveTab(false);
}, 4000);

reportActiveTab(true);
