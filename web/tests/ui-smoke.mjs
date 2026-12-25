import { createServer } from "node:http";
import { existsSync, readFileSync, mkdirSync, statSync } from "node:fs";
import { extname, join, resolve } from "node:path";
import { chromium } from "playwright-core";

const root = resolve(new URL("../dist/", import.meta.url).pathname);
const screenshotDir = process.env.UI_SCREENSHOT_DIR || "";
const mimeTypes = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".svg": "image/svg+xml",
  ".ttf": "font/ttf",
};

function findChromium() {
  const candidates = [
    process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE,
    join(process.env.HOME || "", ".cache/ms-playwright/chromium-1234/chrome-linux/chrome"),
    "/usr/bin/chromium",
    "/usr/bin/chromium-browser",
    "/usr/bin/google-chrome",
  ].filter(Boolean);
  candidates.push(chromium.executablePath());
  return candidates.find((path) => existsSync(path));
}

function startServer() {
  const server = createServer((req, res) => {
    const pathname = decodeURIComponent(new URL(req.url, "http://127.0.0.1").pathname);
    const filePath = join(root, pathname === "/" ? "index.html" : pathname);
    if (!filePath.startsWith(root) || !existsSync(filePath) || !statSync(filePath).isFile()) {
      res.writeHead(404);
      res.end("not found");
      return;
    }
    res.writeHead(200, { "Content-Type": mimeTypes[extname(filePath)] || "application/octet-stream" });
    res.end(readFileSync(filePath));
  });
  return new Promise((resolveServer) => {
    server.listen(0, "127.0.0.1", () => resolveServer(server));
  });
}

const status = {
  vpn: {
    status: "connected",
    status_text: "已连接",
    active_node_id: "jp-1",
    active_node: {
      id: "jp-1",
      ip: "203.0.113.42",
      port: 1194,
      country_short: "JP",
      ip_type: "residential",
      isp: "Example Fiber",
    },
    uptime_seconds: 4820,
    last_message: "主隧道运行正常",
  },
  traffic: {
    download_speed_bps: 8320000,
    upload_speed_bps: 1240000,
    total_download_bytes: 5823000000,
    total_upload_bytes: 822000000,
    active_connections: 37,
  },
  proxy_addr: "127.0.0.1:7928",
  node_count: 3,
  total_node_count: 4,
  stored_available_count: 4,
  hot_pool_limit: 250,
  min_per_country: 3,
  major_country_cap: 40,
  node_source: "Fastly",
  blacklist_count: 0,
  version: "2.6.8",
  tunnels: [
    {
      id: "t-1",
      dev_name: "sstp1",
      dev_index: 1,
      status: "connected",
      is_userland: true,
      latency_ms: 65,
      node: { id: "vn-1", ip: "198.51.100.10", port: 443, country_short: "VN", latency_ms: 65 }
    }
  ],
  port_rules: [
    { port: 7928, enabled: true, auth_mode: "random", policy: "round_robin" },
    { port: 7929, enabled: true, bound_group_ids: ["dg-1"], auth_mode: "none", policy: "round_robin" }
  ],
  dynamic_groups: [],
};

const nodes = [{
  id: "jp-1",
  ip: "203.0.113.42",
  port: 1194,
  country_short: "JP",
  country_long: "日本",
  region: "Tokyo",
  city: "Tokyo",
  hostname: "jp.example.test",
  proto: "udp",
  score: 87420,
  speed: 48300000,
  latency_ms: 42,
  ping: 18,
  reputation_score: 91,
  is_favorite: true,
  ip_type: "residential",
  isp: "Example Fiber",
  latitude: 35.6762,
  longitude: 139.6503,
  risk_score: 0.12,
  risk_level: "pure",
  risk_label: "极度纯净",
  fraud_flags: ["vpn"],
  unlock: { openai: "unlocked", claude: "unlocked", netflix: "unlocked", google: "unlocked" },
}, {
  id: "vn-1",
  ip: "198.51.100.10",
  port: 443,
  country_short: "VN",
  country_long: "越南",
  region: "Hanoi",
  city: "Hanoi",
  hostname: "vn.example.test",
  proto: "tcp",
  score: 64000,
  speed: 25000000,
  latency_ms: 65,
  ping: 30,
  reputation_score: 85,
  is_favorite: false,
  ip_type: "residential",
  isp: "VNPT",
  latitude: 21.0285,
  longitude: 105.8542,
  risk_score: 0.10,
  risk_level: "pure",
  risk_label: "极度纯净",
  fraud_flags: [],
  unlock: { openai: "unlocked", google: "unlocked" },
}, {
  id: "ru-1",
  ip: "198.51.100.20",
  port: 443,
  country_short: "RU",
  country_long: "俄罗斯",
  region: "Moscow",
  city: "Moscow",
  hostname: "ru.example.test",
  proto: "tcp",
  score: 52000,
  speed: 20000000,
  latency_ms: 120,
  ping: 60,
  reputation_score: 75,
  is_favorite: false,
  ip_type: "hosting",
  isp: "RU DC",
  latitude: 55.7558,
  longitude: 37.6173,
  risk_score: 0.30,
  risk_level: "clean",
  risk_label: "低风险",
  fraud_flags: [],
  unlock: { google: "unlocked" },
  in_active_pool: true,
}];

const coldNodes = [{
  id: "ch-1",
  ip: "198.51.100.30",
  port: 443,
  country_short: "CH",
  country_long: "瑞士",
  region: "Zurich",
  city: "Zurich",
  hostname: "ch.example.test",
  proto: "tcp",
  score: 12000,
  speed: 15000000,
  latency_ms: 0,
  ping: 95,
  reputation_score: 60,
  is_favorite: false,
  ip_type: "residential",
  isp: "Swisscom",
  latitude: 47.3769,
  longitude: 8.5417,
  risk_score: 0.15,
  risk_level: "pure",
  risk_label: "极度纯净",
  fraud_flags: [],
  unlock: {},
  in_active_pool: false,
}];

let lastOutboundPost = null;
let lastSettingsPost=null;
let lastPortRulesPost = null;
let lastFavoritePost = null;
let lastBlacklistPost = null;
let lastDeepProbePost = null;
let mockDeepProbeJob = null;

async function mockAPI(route) {
  const reqUrl = new URL(route.request().url());
  const path = reqUrl.pathname;
  if (path.endsWith("/api/events")) {
    await route.fulfill({ status: 200, contentType: "text/event-stream", body: ": connected\n\n" });
    return;
  }
  let body = { ok: true };
  if (path.endsWith("/api/status")) body = status;
  else if (path.endsWith("/api/nodes")) body = reqUrl.searchParams.get("scope") === "all" ? [...nodes, ...coldNodes] : nodes;
  else if (path.endsWith("/api/unlock")) body = {};
  else if (path.endsWith("/api/singbox/subscription/detect-host")) {
    body = {
      ok: true,
      sub_host: lastSettingsPost?.sub_host ?? "",
      detected_host: "203.0.113.10",
      detected_source: "auto_public",
      effective_sub_host: (lastSettingsPost?.sub_host || "").trim() || "203.0.113.10",
      sub_host_source: (lastSettingsPost?.sub_host || "").trim() ? "custom" : "auto_public"
    };
  } else if (path.endsWith("/api/singbox/overview")) {
    body = {
      ok: true,
      installed: true,
      subscription: {
        ok: true,
        enabled: true,
        sub_url: "http://203.0.113.10:8787/tok/api/singbox/subscription",
        clash_sub_url: "http://203.0.113.10:8787/tok/api/singbox/subscription/clash",
        sub_host: lastSettingsPost?.sub_host ?? "",
        effective_sub_host: (lastSettingsPost?.sub_host || "").trim() || "203.0.113.10",
        sub_host_source: (lastSettingsPost?.sub_host || "").trim() ? "custom" : "auto_public"
      },
      nodes: [{ name: "Hysteria2-62799.json", protocol: "Hysteria2", port: 62799, outbound: "direct" }],
      available_outbounds: [
        { addr: "direct", label: "直连", is_default: false },
        { addr: "socks5://127.0.0.1:7928", label: "默认出口 7928", is_default: true },
        { port: 7929, addr: "socks5://127.0.0.1:7929", label: "多端口出口 (PORT 7929 - SOCKS5 TCP+UDP 免密 - 1 隧道, 2 动态组)", is_default: false, auth_enabled: false, tunnel_count: 1, group_count: 2 }
      ]
    };
  } else if (path.endsWith("/api/singbox/nodes/outbound")) {
    try {
      lastOutboundPost = JSON.parse(route.request().postData() || "{}");
    } catch {}
    body = { ok: true };
  } else if (path.endsWith("/api/proxy/ports")) {
    if (route.request().method() === "POST") {
      try {
        lastPortRulesPost = JSON.parse(route.request().postData() || "{}");
      } catch {}
      body = { ok: true, rules: Array.isArray(lastPortRulesPost?.rules) ? lastPortRulesPost.rules : [] };
    } else {
      body = status.port_rules;
    }
  } else if (path.endsWith("/api/tunnel-groups")) {
    body = [
      {
        id: "system-primary",
        name: "系统主出口网关组 (tun0)",
        enabled: true,
        is_system: true,
        country: "",
        ip_type: "all",
        sort_by: "score",
        unlock_filter: "ai",
        target_count: 1,
        interval_minutes: 30,
        active_tunnel_ids: ["tun-1"],
        status_text: "主网关正常运行"
      },
      {
        id: "dg-1",
        name: "日本Top3住宅组",
        enabled: true,
        country: "JP",
        ip_type: "residential",
        sort_by: "latency",
        unlock_filter: "ai",
        target_count: 3,
        interval_minutes: 15,
        active_tunnel_ids: ["t-1"],
        status_text: "部分就绪 (在网出口: 1/3)",
        diagnostics: {
          total_pool: 120,
          after_blacklist: 95,
          after_country: 18,
          after_ip_type: 9,
          after_unlock: 2,
          after_busy: 1,
          attempted: 2,
          dial_failed: 1,
          bottleneck: "dial_failed"
        }
      }
    ];
  } else if (path.endsWith("/api/settings")) {
    if(route.request().method()==="POST") lastSettingsPost=JSON.parse(route.request().postData()||"{}");
    body = {
      ui_port: 8787,
      ui_path: "nxgate",
      ui_username: "admin",
      proxy_port: 7928,
      proxy_global_max_connections: 777,
      node_hot_pool_size: 250,
      node_store_max_size: 600,
      node_min_per_country: 3,
      node_major_country_cap: 40,
      telegram_bot_token: "123456:ABC-DEF",
      telegram_chat_id: "987654321",
      sub_host: lastSettingsPost?.sub_host ?? "",
    };
  } else if (path.endsWith("/api/blacklist/add")) {
    try {
      lastBlacklistPost = JSON.parse(route.request().postData() || "{}");
    } catch {}
    body = { ok: true, node_id: lastBlacklistPost?.node_id || "", evicted_tunnels: ["t-1"], re_evaluated_groups: ["dg-1"] };
  } else if (path.endsWith("/api/blacklist")) {
    body = [];
  } else if (path.endsWith("/api/nodes/favorite")) {
    try {
      lastFavoritePost = JSON.parse(route.request().postData() || "{}");
    } catch {}
    const nid = lastFavoritePost?.node_id || "";
    const target = [...nodes, ...coldNodes].find(n => n.id === nid);
    const nextFav = target ? !target.is_favorite : true;
    if (target) target.is_favorite = nextFav;
    body = { node_id: nid, is_favorite: nextFav };
  } else if (path.endsWith("/api/nodes/probe/deep/cancel")) {
    if (mockDeepProbeJob) mockDeepProbeJob.status = "cancelled";
    body = mockDeepProbeJob || { ok: true };
  } else if (path.endsWith("/api/nodes/probe/deep")) {
    if (route.request().method() === "POST") {
      try {
        lastDeepProbePost = JSON.parse(route.request().postData() || "{}");
      } catch {}
      const ids = Array.isArray(lastDeepProbePost?.node_ids) ? lastDeepProbePost.node_ids : [];
      mockDeepProbeJob = {
        job_id: "probe-smoke-1",
        status: "completed",
        total: ids.length,
        completed: ids.length,
        results: ids.map(id => {
          const matched = [...nodes, ...coldNodes].find(n => n.id === id);
          return {
            node_id: id,
            ip: matched?.ip || id,
            port: matched?.port || 443,
            proto: matched?.proto || "tcp",
            country_short: matched?.country_short || "JP",
            status: "ok",
            driver: "sstp",
            tcp_reachable: true,
            tcp_latency_ms: 42,
            tunnel_connected: true,
            egress_reachable: true,
            egress_latency_ms: 138,
            unlock: { ip: matched?.ip || "", openai: "unlocked", claude: "unlocked", gemini: "unlocked", google: "unlocked", cloudflare: "unlocked", netflix: "unlocked", is_probed: true, throughput_passed: true, throughput_bytes_per_sec: 1250000 }
          };
        })
      };
      body = mockDeepProbeJob;
    } else {
      body = mockDeepProbeJob || { job_id: "probe-smoke-1", status: "completed", total: 0, completed: 0, results: [] };
    }
  } else if (path.endsWith("/api/app/profile")) {
    body = {
      ok: true,
      profile: {
        type: "nxgate_server",
        version: 1,
        name: "NXGate (127.0.0.1)",
        host: "127.0.0.1",
        port: 8787,
        path: "enter",
        username: "admin",
        password: "password",
        tls: false
      },
      connect_uri: "nxgate://server?host=127.0.0.1&port=8787&path=enter&user=admin&pass=password&name=NXGate&tls=0"
    };
  } else if (path.endsWith("/api/app/info")) {
    body = {
      ok: true,
      app: "nxgate",
      version: "2.6.8",
      status: "connected",
      tunnels_count: 1
    };
  }
  await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(body) });
}

const server = await startServer();
const address = server.address();
const baseURL = `http://127.0.0.1:${address.port}`;
const executablePath = findChromium();
if (!executablePath) {
  throw new Error("Chromium executable not found; set PLAYWRIGHT_CHROMIUM_EXECUTABLE");
}
if (screenshotDir) mkdirSync(screenshotDir, { recursive: true });

const browser = await chromium.launch({ executablePath, headless: true, args: ["--no-sandbox"] });
const failures = [];
try {
  for (const viewport of [390, 768, 1024, 1440]) {
    lastSettingsPost = null;
    const page = await browser.newPage({ viewport: { width: viewport, height: 900 } });
    const errors = [];
    page.on("console", (message) => {
      if (message.type() === "error") errors.push(message.text());
    });
    page.on("pageerror", (error) => errors.push(error.message));
    let statusRequests = 0;
    await page.route("**/api/**", route => {
      if (new URL(route.request().url()).pathname.endsWith('/api/status')) statusRequests++;
      return mockAPI(route);
    });
    await page.addInitScript(() => {
      window.__statusSources = [];
      window.EventSource = class {
        constructor() { this.handlers = {}; window.__statusSources.push(this); setTimeout(() => this.onopen?.(), 0); }
        addEventListener(name, callback) { this.handlers[name] = callback; }
        close() {}
      };
    });
    await page.route("**/create-qr-code/**", (route) => {
      failures.push(`unexpected external QR request: ${route.request().url()}`);
      return route.abort();
    });
    await page.goto(`${baseURL}/#matrix`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(500);
    if (viewport === 390) {
      const connectedCount = statusRequests;
      await page.evaluate(data => window.__statusSources[0].handlers.status({data:JSON.stringify(data)}), status);
      const hiddenByDefault = await page.locator('#public-unauth-banner').isHidden();
      if (!hiddenByDefault) failures.push('public-unauth-banner should stay hidden when ui_public_exposure is false');
      await page.evaluate(data => window.__statusSources[0].handlers.status({data:JSON.stringify(data)}), { ...status, ui_public_exposure: true });
      const visibleWhenExposed = await page.locator('#public-unauth-banner').isVisible();
      if (!visibleWhenExposed) failures.push('public-unauth-banner did not show when ui_public_exposure is true');
      await page.evaluate(data => window.__statusSources[0].handlers.status({data:JSON.stringify(data)}), status);
      await page.waitForTimeout(2200);
      if (statusRequests !== connectedCount) throw new Error('SSE triggered redundant status HTTP requests');
      await page.evaluate(() => { window.__statusSources[0].onerror(); window.__statusSources[0].onerror(); });
      await page.waitForTimeout(2200);
      if (statusRequests !== connectedCount + 1) throw new Error('fallback polling missing or duplicated');
      await page.evaluate(() => window.__statusSources[0].onopen());
      const recoveredCount = statusRequests;
      await page.waitForTimeout(2200);
      if (statusRequests !== recoveredCount) throw new Error('polling persisted after SSE recovery');
      if (await page.evaluate(() => window.__statusSources.length) !== 1) throw new Error('duplicate EventSource');
    }
    await page.locator('[data-action="showAddPortForm"]').click();
    await page.waitForTimeout(250);
    const drawerOpen = await page.locator("#port-edit-card").evaluate((element) => element.classList.contains("open"));
    await page.locator("#port-edit-card [data-drawer-close]").click();
    await page.waitForTimeout(260);
    lastPortRulesPost = null;
    await page.locator('[data-action="showAddPortForm"]').click();
    await page.waitForTimeout(250);
    await page.locator('#port-edit-card [data-action="savePortRule"]').click();
    await page.waitForTimeout(150);
    const drawerClosedAfterSave = await page.locator("#port-edit-card").evaluate((element) => !element.classList.contains("open"));
    if (!drawerClosedAfterSave || !Array.isArray(lastPortRulesPost?.rules) || lastPortRulesPost.rules.length === 0) {
      failures.push(`${viewport}px: savePortRule failed to post rules or close drawer`);
    }

    const topoVisible = await page.locator("#matrix-topology-card").isVisible();
    if (!topoVisible) failures.push(`${viewport}px: matrix topology card is not visible`);
    for (const view of ["dashboard", "singbox", "matrix", "settings", "nodes"]) {
      await page.evaluate((target) => {
        document.querySelector(`[data-view="${target}"]`).click();
      }, view);
      await page.waitForTimeout(80);
      const active = await page.locator(`#view-${view}`).evaluate((element) => element.classList.contains("active"));
      if (!active) failures.push(`${viewport}px: view ${view} did not activate`);
      const viewOverflow = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth + 1);
      if (viewOverflow) failures.push(`${viewport}px: view ${view} overflows viewport horizontally`);
    }
    // Test Settings tabs visibility
    await page.evaluate(() => document.querySelector('[data-view="settings"]').click());
    await page.waitForTimeout(100);
    const baseVisible = await page.locator("#tab-content-base").isVisible();
    if (!baseVisible) failures.push(`${viewport}px: settings base tab is not visible`);
    if(await page.locator('#cfg-proxy-global-max').inputValue()!=="777") failures.push(`${viewport}px: global budget not loaded`);
    await page.locator('#cfg-proxy-global-max').fill('888');
    await page.locator('#cfg-web-port').fill(new URL(baseURL).port);
    await page.evaluate(() => history.replaceState(null, '', '/nxgate#settings'));
    await page.locator('#cfg-web-path').fill('nxgate');
    lastSettingsPost=null;
    await page.evaluate(()=>document.querySelector('#cfg-proxy-global-max').closest('form').requestSubmit());
    await page.waitForTimeout(120);
    if(lastSettingsPost?.proxy_global_max_connections!==888) failures.push(`${viewport}px: global budget not saved`);
    await page.evaluate(() => document.querySelector('[data-view="settings"]').click());


    await page.locator('[data-action="switchSettingsTab"][data-args*="tg"]').click();
    await page.waitForTimeout(60);
    const tgVisible = await page.locator("#tab-content-tg").isVisible();
    if (!tgVisible) failures.push(`${viewport}px: settings tg tab is not visible`);

    await page.locator('[data-action="switchSettingsTab"][data-args*="app"]').click();
    await page.waitForTimeout(60);
    const appTabVisible = await page.locator("#tab-content-app").isVisible();
    if (!appTabVisible) failures.push(`${viewport}px: settings app tab is not visible`);

    await page.locator('[data-action="switchSettingsTab"][data-args*="backup"]').click();
    await page.waitForTimeout(60);
    const backupTabVisible = await page.locator("#tab-content-backup").isVisible();
    if (!backupTabVisible) failures.push(`${viewport}px: settings backup tab is not visible`);

    // Test Mobile App QR Modal
    await page.locator("#btn-open-mobile-app").click();
    await page.waitForTimeout(100);
    const appModalOpen = await page.locator("#mobile-app-modal").evaluate((el) => el.classList.contains("open"));
    if (!appModalOpen) failures.push(`${viewport}px: mobile app modal did not open`);
    const appQrSrc = await page.locator("#app-qr-img").getAttribute("src");
    if (!appQrSrc || !appQrSrc.startsWith("data:image/svg+xml")) {
      failures.push(`${viewport}px: expected local SVG data URL QR code, got ${String(appQrSrc).slice(0, 60)}`);
    }
    await page.locator('[data-action="closeMobileAppModal"]').first().click();
    await page.waitForTimeout(80);

    // Test Blacklist modal and double tabs
    await page.evaluate(() => document.querySelector('[data-view="dashboard"]').click());
    await page.waitForTimeout(60);
    await page.locator('[data-action="openBlacklistModal"]').first().click();
    await page.waitForTimeout(100);
    const blOpen = await page.locator("#blacklist-modal").isVisible();
    if (!blOpen) failures.push(`${viewport}px: blacklist modal did not open`);
    await page.locator('[data-action="switchBlacklistTab"][data-args*="perm"]').click();
    await page.waitForTimeout(60);
    const blPermVisible = await page.locator("#bl-content-perm").isVisible();
    if (!blPermVisible) failures.push(`${viewport}px: blacklist perm content not visible`);
    await page.locator('[data-action="switchBlacklistTab"][data-args*="temp"]').click();
    await page.waitForTimeout(60);
    await page.locator('[data-action="clearTempBlacklist"]').click();
    await page.waitForTimeout(60);
    const dialogVisible = await page.locator('#app-dialog-modal').isVisible();
    if (!dialogVisible) failures.push(`${viewport}px: custom confirm dialog did not open`);
    await page.locator('#app-dialog-cancel').click();
    await page.waitForTimeout(60);
    const dialogHidden = await page.locator('#app-dialog-modal').isHidden();
    if (!dialogHidden) failures.push(`${viewport}px: custom confirm dialog did not close on cancel`);
    await page.locator('[data-action="closeBlacklistModal"]').first().click();
    await page.waitForTimeout(80);

    // Test Matrix & Dynamic Groups visibility
    await page.evaluate(() => document.querySelector('[data-view="matrix"]').click());
    await page.waitForTimeout(100);
    await page.locator('[data-action="switchMatrixTab"][data-args*="ports"]').click();
    await page.waitForTimeout(60);
    const portsVisible = await page.locator("#matrix-content-ports").isVisible();
    if (!portsVisible) failures.push(`${viewport}px: matrix ports content is not visible`);

    await page.locator('[data-action="switchMatrixTab"][data-args*="groups"]').click();
    await page.waitForTimeout(60);
    const groupsVisible = await page.locator("#matrix-content-groups").isVisible();
    if (!groupsVisible) failures.push(`${viewport}px: matrix dynamic groups content is not visible`);
    const groupCardVisible = await page.locator(".dynamic-group-card").first().isVisible();
    if (!groupCardVisible) failures.push(`${viewport}px: dynamic group card is not visible in matrix tab`);
    const groupNodeRows = await page.locator("#dynamic-groups-container .group-node-row").count();
    if (groupNodeRows < 1) failures.push(`${viewport}px: dynamic group card missing active exit node rows`);
    lastFavoritePost = null;
    await page.locator('#dynamic-groups-container .group-node-row [data-action="toggleFavorite"]').first().click();
    await page.waitForTimeout(80);
    if (!lastFavoritePost || !lastFavoritePost.node_id) {
      failures.push(`${viewport}px: group node favorite button did not post /api/nodes/favorite`);
    }
    const groupBlacklistBtns = await page.locator('#dynamic-groups-container .group-node-row [data-action="blacklistGroupNode"]').count();
    if (groupBlacklistBtns < 1) failures.push(`${viewport}px: group node blacklist button missing`);
    const groupsOverflow = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth + 1);
    if (groupsOverflow) failures.push(`${viewport}px: matrix groups tab overflows horizontally`);

    // Verify dynamic group country dropdown includes discovered countries like VN and RU
    await page.locator('[data-action="showAddDynamicGroupForm"]').click();
    await page.waitForTimeout(260);
    const dgCountryTextZh = await page.locator("#dg-country").innerText();
    if (!dgCountryTextZh.includes("VN") || !dgCountryTextZh.includes("越南") || !dgCountryTextZh.includes("RU") || !dgCountryTextZh.includes("俄罗斯")) {
      failures.push(`${viewport}px: #dg-country missing VN/RU in Chinese: ${dgCountryTextZh}`);
    }
    await page.locator("#dynamic-group-edit-card [data-drawer-close]").click();
    await page.waitForTimeout(260);

    // Test sing-box outbound select switching and add modal
    lastOutboundPost = null;
    await page.evaluate(() => document.querySelector('[data-view="singbox"]').click());
    await page.waitForTimeout(100);

    const btnText = await page.locator("#btn-add-sb-node").innerText();
    if (btnText.trim().startsWith("+")) {
      failures.push(`${viewport}px: singbox add button still has duplicate plus sign: "${btnText}"`);
    }

    await page.locator("#btn-add-sb-node").click();
    await page.waitForTimeout(100);
    const modalOpen = await page.locator("#singbox-add-modal").isVisible();
    if (!modalOpen) failures.push(`${viewport}px: singbox add modal did not open`);

    const sbModalTitle = await page.locator("#singbox-add-modal .card-title").innerText();
    if (!sbModalTitle.includes("添加 sing-box 节点")) {
      failures.push(`${viewport}px: expected modal title '添加 sing-box 节点', got '${sbModalTitle}'`);
    }

    const totalCards = await page.locator("#singbox-add-modal .choice-card").count();
    if (totalCards !== 22) failures.push(`${viewport}px: expected 22 protocol cards, got ${totalCards}`);

    await page.locator('[data-action="filterProtoGrid"][data-args*="recommended"]').click();
    await page.waitForTimeout(60);
    const visibleRec = await page.locator("#singbox-add-modal .choice-card:visible").count();
    if (visibleRec !== 5) failures.push(`${viewport}px: expected 5 recommended cards, got ${visibleRec}`);

    await page.locator('#proto-card-rh2').click();
    const rh2Selected = await page.locator('#proto-card-rh2').evaluate(el => el.classList.contains('selected'));
    if (!rh2Selected) failures.push(`${viewport}px: rh2 protocol card was not selected`);

    await page.locator('[data-action="closeAddSingBoxModal"]').first().click();
    await page.waitForTimeout(100);

    // Test Customized Subscription Filter Modal
    await page.locator('#btn-sub-filter').click();
    await page.waitForTimeout(100);
    const subModalOpen = await page.locator('#sub-filter-modal').isVisible();
    if (!subModalOpen) failures.push(`${viewport}px: sub filter modal did not open`);
    const subFilterTitle = await page.locator('#sub-filter-modal .card-title').innerText();
    if (!subFilterTitle.includes("定制订阅导出中心")) {
      failures.push(`${viewport}px: expected modal title '定制订阅导出中心', got '${subFilterTitle}'`);
    }
    const subHostStatusText = await page.locator('#sub-filter-host-status').innerText();
    if (!subHostStatusText.includes("203.0.113.10")) {
      failures.push(`${viewport}px: expected sub filter modal to show active detected IP 203.0.113.10, got '${subHostStatusText}'`);
    }
    const subModalOverflow = await page.locator('#sub-filter-modal .modal-card').evaluate(el => el.scrollWidth > el.clientWidth + 1);
    if (subModalOverflow) failures.push(`${viewport}px: sub filter modal overflows horizontally`);
    await page.locator('[data-action="closeSubFilterModal"]').first().click();
    await page.waitForTimeout(100);

    const select = page.locator('.sb-chain-select');
    if (await select.count() > 0) {
      await select.selectOption("socks5://127.0.0.1:7928");
      await page.waitForTimeout(100);
      if (!lastOutboundPost || lastOutboundPost.outbound !== "socks5://127.0.0.1:7928" || lastOutboundPost.target !== "Hysteria2-62799.json") {
        failures.push(`${viewport}px: singbox outbound select did not trigger POST /api/singbox/nodes/outbound with expected payload, got: ${JSON.stringify(lastOutboundPost)}`);
      }
    } else {
      failures.push(`${viewport}px: singbox chain select element not found`);
    }

    await page.locator('[data-view="nodes"]:visible').click();
    await page.waitForTimeout(80);
    await page.locator("#scope-all").click();
    await page.waitForTimeout(100);
    const allNodesText = await page.locator("#nodes-tbody").innerText();
    if (!allNodesText.includes("198.51.100.30") || !allNodesText.includes("冷库")) {
      failures.push(`${viewport}px: #scope-all did not display cold node with badge: ${allNodesText}`);
    }
    const nodesScopeOverflow = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth + 1);
    if (nodesScopeOverflow) failures.push(`${viewport}px: nodes view with pool scope bar overflows horizontally`);
    await page.locator("#scope-active").click();
    await page.waitForTimeout(100);
    // Test multi-select checkboxes and deep probe UI
    const checkboxes = page.locator("#nodes-tbody .node-select-checkbox");
    if (await checkboxes.count() < 2) {
      failures.push(`${viewport}px: expected at least 2 node selection checkboxes`);
    } else {
      await checkboxes.nth(0).check();
      await checkboxes.nth(1).check();
      await page.waitForTimeout(80);
      const selBarVisible = await page.locator("#nodes-selection-bar").isVisible();
      if (!selBarVisible) failures.push(`${viewport}px: #nodes-selection-bar did not become visible after selecting 2 nodes`);
      lastDeepProbePost = null;
      await page.locator("#btn-probe-selected").click();
      await page.waitForTimeout(150);
      if (!lastDeepProbePost || !Array.isArray(lastDeepProbePost.node_ids) || lastDeepProbePost.node_ids.length !== 2) {
        failures.push(`${viewport}px: probeSelectedNodes did not post 2 node_ids: ${JSON.stringify(lastDeepProbePost)}`);
      }
      const probePanelVisible = await page.locator("#nodes-probe-results-panel").isVisible();
      if (!probePanelVisible) failures.push(`${viewport}px: #nodes-probe-results-panel not visible after probe`);
      const probeRowsCount = await page.locator("#deep-probe-results-body .probe-result-row").count();
      if (probeRowsCount !== 2) failures.push(`${viewport}px: expected 2 deep probe result rows, got ${probeRowsCount}`);
      const probeOverflow = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth + 1);
      if (probeOverflow) failures.push(`${viewport}px: nodes view with deep probe results panel overflows horizontally`);
      await page.locator("#btn-clear-selected").click();
      await page.locator("#nodes-probe-results-panel [data-action='toggleDeepProbePanel']").click();
      await page.waitForTimeout(60);
    }
    await page.locator("#chip-fav").click();

    // Test Language Toggle (zh <-> en)
    await page.locator("#btn-toggle-lang").click();
    await page.waitForTimeout(60);
    const langEn = await page.evaluate(() => document.documentElement.lang);
    if (langEn !== "en") failures.push(`${viewport}px: expected lang to be 'en', got '${langEn}'`);
    const sbModalTitleEn = await page.locator("#singbox-add-modal .card-title").innerText();
    if (!sbModalTitleEn.includes("Add sing-box Node")) {
      failures.push(`${viewport}px: expected English modal title 'Add sing-box Node', got '${sbModalTitleEn}'`);
    }
    const countryOptions = await page.locator('#country-filter').innerText();
    if (!countryOptions.includes('All countries / regions') || !countryOptions.includes('Japan')) {
      failures.push(`${viewport}px: country filter did not re-render in English: ${countryOptions}`);
    }
    if ((await page.locator('#sb-sni-label').innerText()).match(/[\u3400-\u9fff]/)) {
      failures.push(`${viewport}px: protocol help remained Chinese after switching languages`);
    }
    await page.evaluate(() => document.querySelector('[data-view="singbox"]').click());
    await page.locator('#btn-add-sb-node').click();
    await page.waitForTimeout(80);
    const sbOutboundOpts = await page.locator('#sb-add-outbound').innerText();
    if (!sbOutboundOpts.includes('1 tunnel, 2 groups')) {
      failures.push(`${viewport}px: outbound singular/plural metadata failed: ${sbOutboundOpts}`);
    }
    await page.locator('[data-action="closeAddSingBoxModal"]').first().click();
    await page.waitForTimeout(80);
    await page.evaluate(() => document.querySelector('[data-view="settings"]').click());
    await page.waitForTimeout(80);
    await page.locator('#cfg-disable-auth').check();
    const userDisabled = await page.locator('#cfg-username').isDisabled();
    const passDisabled = await page.locator('#cfg-password').isDisabled();
    if (!userDisabled || !passDisabled) {
      failures.push(`${viewport}px: disable-auth checkbox did not disable credential inputs`);
    }
    await page.locator('#cfg-disable-auth').uncheck();
    await page.selectOption('#cfg-node-hot-pool-size', '-1');
    await page.selectOption('#cfg-node-store-max-size', '1200');
    await page.selectOption('#cfg-node-min-per-country', '5');
    await page.selectOption('#cfg-node-major-country-cap', '15');
    await page.fill('#cfg-sub-host', 'vpn.example.com');
    const settingsOverflow = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth + 1);
    if (settingsOverflow) failures.push(`${viewport}px: settings view overflows horizontally`);
    lastSettingsPost = null;
    await page.locator('#settings-form button[type="submit"]').click();
    await page.waitForTimeout(100);
    if (await page.locator('#app-dialog-ok').isVisible()) {
      await page.locator('#app-dialog-ok').click();
      await page.waitForTimeout(60);
    }
    if (!lastSettingsPost || lastSettingsPost.node_hot_pool_size !== -1 || lastSettingsPost.node_store_max_size !== 1200 ||
        lastSettingsPost.node_min_per_country !== 5 || lastSettingsPost.node_major_country_cap !== 15 ||
        lastSettingsPost.sub_host !== 'vpn.example.com') {
      failures.push(`${viewport}px: settings POST missing node pool policy or sub_host fields: ${JSON.stringify(lastSettingsPost)}`);
    }
    await page.evaluate(() => document.querySelector('[data-view="settings"]').click());
    await page.waitForTimeout(80);
    await page.locator('[data-action="resetSubHostAuto"]').click();
    if (await page.locator('#cfg-sub-host').inputValue() !== '') {
      failures.push(`${viewport}px: resetSubHostAuto did not clear #cfg-sub-host`);
    }
    await page.locator('#settings-form button[type="submit"]').click();
    await page.waitForTimeout(100);
    if (await page.locator('#app-dialog-ok').isVisible()) {
      await page.locator('#app-dialog-ok').click();
      await page.waitForTimeout(60);
    }
    if (!lastSettingsPost || lastSettingsPost.sub_host !== '') {
      failures.push(`${viewport}px: clearing sub_host did not POST empty string: ${JSON.stringify(lastSettingsPost)}`);
    }
    await page.evaluate(data => window.__statusSources[0].handlers.status({data:JSON.stringify(data)}), {
      ...status,
      node_source: "多源聚合 (Fastly 全球加速 CDN 等 3 个在线数据源)",
    });
    const multiSourceText = await page.locator('#stat-node-source').innerText();
    if (multiSourceText !== 'Source: Multi-Source (Fastly Global CDN + 3 online sources)') {
      failures.push(`${viewport}px: unexpected English multi-source label: ${multiSourceText}`);
    }
    await page.evaluate(data => window.__statusSources[0].handlers.status({data:JSON.stringify(data)}), {
      ...status,
      node_source: "本地快照 (VPNGate 官方 HTTPS API)",
    });
    const snapshotSourceText = await page.locator('#stat-node-source').innerText();
    if (snapshotSourceText !== 'Source: Local Snapshot (VPNGate Official HTTPS API)') {
      failures.push(`${viewport}px: unexpected English snapshot source label: ${snapshotSourceText}`);
    }
    await page.evaluate(data => window.__statusSources[0].handlers.status({data:JSON.stringify(data)}), status);
    await page.evaluate(() => document.querySelector('[data-view="matrix"]').click());
    await page.locator('[data-action="switchMatrixTab"][data-args*="ports"]').click();
    await page.locator('[data-action="showAddPortForm"]').click();
    const englishPortEditor = await page.locator('#port-edit-card').innerText();
    if (englishPortEditor.includes('+1 建议')) failures.push(`${viewport}px: port suggestion remained Chinese`);
    if ((await page.locator('#port-matrix-modal > .card-header .card-title').innerText()).includes('端口分流')) failures.push(`${viewport}px: matrix heading remained Chinese`);
    if (!englishPortEditor.includes('Add proxy port and egress binding') || !englishPortEditor.includes('All healthy tunnels')) {
      failures.push(`${viewport}px: dynamic port editor has untranslated copy: ${englishPortEditor}`);
    }
    // Wait for the 240ms drawer transition before checking or capturing its layout.
    await page.waitForTimeout(260);
    const englishEditorOverflow = await page.locator('#port-edit-card').evaluate(el => el.scrollWidth > el.clientWidth + 1);
    if (englishEditorOverflow) failures.push(`${viewport}px: English port editor overflows horizontally`);
    if (screenshotDir) await page.screenshot({ path: join(screenshotDir, `english-port-editor-${viewport}.png`), fullPage: true });
    await page.locator('#port-edit-card [data-drawer-close]').click();
    await page.waitForTimeout(260);
    await page.locator('[data-action="switchMatrixTab"][data-args*="groups"]').click();
    await page.waitForTimeout(60);
    await page.locator('[data-action="showAddDynamicGroupForm"]').click();
    await page.waitForTimeout(260);
    const dgCountryTextEn = await page.locator("#dg-country").innerText();
    if (!dgCountryTextEn.includes("Vietnam (VN)") || !dgCountryTextEn.includes("Russia (RU)")) {
      failures.push(`${viewport}px: #dg-country missing Vietnam/Russia in English: ${dgCountryTextEn}`);
    }
    await page.locator("#dynamic-group-edit-card [data-drawer-close]").click();
    await page.waitForTimeout(260);
    await page.locator('[data-view="nodes"]:visible').click();
    await page.locator("#btn-toggle-lang").click();
    await page.waitForTimeout(60);
    const langZh = await page.evaluate(() => document.documentElement.lang);
    if (langZh !== "zh-CN") failures.push(`${viewport}px: expected lang to be 'zh-CN', got '${langZh}'`);

    const metrics = await page.evaluate(() => ({
      overflow: document.documentElement.scrollWidth > document.documentElement.clientWidth + 1,
      inlineHandlers: [...document.querySelectorAll("*")].filter((element) =>
        [...element.attributes].some((attribute) => attribute.name.startsWith("on"))
      ).length,
      favoriteFilter: document.querySelector("#chip-fav")?.classList.contains("active"),
      hasNodesMap: !!document.querySelector("#global-nodes-map"),
      hasMapBadge: !!document.querySelector("#map-active-badge"),
      fontReady: document.fonts.check("14px Geist"),
    }));
    if (!drawerOpen) failures.push(`${viewport}px: editor drawer did not open`);
    if (metrics.overflow) failures.push(`${viewport}px: horizontal overflow`);
    if (metrics.inlineHandlers !== 0) failures.push(`${viewport}px: inline handlers remain`);
    if (!metrics.favoriteFilter) failures.push(`${viewport}px: filter action failed`);
    if (!metrics.hasNodesMap) failures.push(`${viewport}px: global-nodes-map element not found`);
    if (!metrics.hasMapBadge) failures.push(`${viewport}px: map-active-badge element not found`);
    if (!metrics.fontReady) failures.push(`${viewport}px: Geist font did not load`);
    if (errors.length) failures.push(`${viewport}px console: ${errors.join("; ")}`);
    if (screenshotDir) {
      await page.screenshot({ path: join(screenshotDir, `webui-${viewport}.png`), fullPage: true });
    }
    await page.close();
  }
} finally {
  await browser.close();
  await new Promise((resolveClose) => server.close(resolveClose));
}

if (failures.length) {
  console.error(failures.join("\n"));
  process.exit(1);
}
console.log("WebUI smoke test passed for 390, 768, 1024 and 1440px viewports.");
