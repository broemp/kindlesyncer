"use strict";
// Dependency-free Chromium smoke test. Serves ONLY synthetic state + public UI assets.
// Every page request is intercepted; non-fixture origins are blocked, never forwarded.
const assert = require("node:assert/strict");
const fs = require("node:fs"), path = require("node:path"), http = require("node:http");
const { spawn } = require("node:child_process");
const executable = process.env.KS_UI_TEST_CHROMIUM || ["/usr/sbin/chromium", "/usr/bin/chromium", "/usr/bin/chromium-browser"].find(p => fs.existsSync(p));
if (!executable) { console.log("SKIP browser smoke: no local Chromium. No visual or hardware verification claimed."); process.exit(0); }
const dir = fs.mkdtempSync("/tmp/ks-ui-browser-"); fs.chmodSync(dir, 0o700);
let fixture = "disconnected", requests = [], catalog = "long", delay = 0, registered = false, kosyncState = null, kosyncCheck = "connected";
const id = "AbCdEfGhIjKlMnOpQrStUvWxYz234567";
const longTitle = "A deliberately long synthetic document title to check narrow screens — " + "Reading beside the quiet sea ".repeat(12);
const connectionStatus = () => ({ amazon: { state: "not_configured" }, registration: { available: true, experimental: true, state: fixture === "disconnected" && !registered ? "not_registered" : "registered_unverified", marketplace: "de" }, kosync: { state: kosyncState || (fixture === "disconnected" ? "not_configured" : "configured") } });
const server = http.createServer(async (req, res) => {
  let body = ""; for await (const chunk of req) body += chunk;
  requests.push({ path: req.url, method: req.method, body });
  res.setHeader("Cache-Control", "no-store");
  res.setHeader("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'");
  const staticFile = { "/": ["index.html", "text/html"], "/assets/app.js": ["assets/app.js", "text/javascript"], "/assets/app.css": ["assets/app.css", "text/css"] }[req.url];
  if (staticFile) { res.setHeader("Content-Type", staticFile[1]); res.end(fs.readFileSync(path.join(__dirname, staticFile[0]))); return; }
  res.setHeader("Content-Type", "application/json");
  let data, status = 200;
  if (req.url === "/api/auth") data = { mode: "oidc", login_path: "/auth/oidc/login", mapping_management: true };
  else if (req.url === "/api/session") { if (fixture === "login" || req.method === "DELETE") { status = req.method === "DELETE" ? 200 : 401; data = {}; } else data = { csrf_token: "synthetic-csrf", mode: "oidc", identity: { issuer: "https://synthetic-issuer.invalid", subject: "synthetic-subject" } }; }
  else if (req.url === "/api/connections") data = connectionStatus();
  else if (req.url === "/api/status") data = { poller_alive: true, polling: false };
  else if (req.url === "/api/books" || req.url === "/api/mappings") data = { books: [] };
  else if (req.url === "/api/amazon/registration/start") data = { transaction_id: "synthetic-registration", marketplace: "de", login_url: "https://www.amazon.de/ap/signin?synthetic=1", expires_in: 600 };
  else if (req.url === "/api/amazon/registration/complete") { registered = true; data = { state: "registered_unverified" }; }
  else if (req.url === "/api/connections/registration/library") {
    if (delay) await new Promise(resolve => setTimeout(resolve, delay));
    if (catalog === "error") { status = 502; data = { error: "Library read failed.", code: "native_library_unsupported_response", diagnostic_stage: "catalog_schema", diagnostic_reason: "missing_items" }; }
    else data = { source: "amazon_website", experimental: true, complete: false, books: catalog === "empty" ? [] : [{ asin: id, title: longTitle }, { asin: "unsupported-" + "x".repeat(60), title: "Synthetic unsupported ID" }], observed_at: "2026-01-02T03:04:05Z" };
  } else if (req.url === "/api/connections/registration/progress") data = { experimental: true, read_only: true, content_type: "PDOC", record_type: "kindle.lpr", location_kind: "integer", location: "90071992547409931234567890", observed_at: "2026-01-02T03:04:05Z" };
  else if (req.url === "/api/sync/manual/prepare") data = {plan_token:"synthetic-token", expires_at:new Date(Date.now()+120000).toISOString(), source_kind:"USER_CONFIRMED_LOCAL_POSITION", document:"Synthetic_1", progress:"/body/p[1]", percentage:0.42, target_state:"not_found", before:null, requires_initialize:true, warnings:["Synthetic warning"]};
  else if (req.url === "/api/sync/manual/commit") data = {state:"outcome_unknown",source_kind:"USER_CONFIRMED_LOCAL_POSITION",write_attempted:true,readback_verified:false,acknowledgement:"none",uncertain_write_ack:true,warnings:["Review target before another write; do not retry blindly."]};
  else if (req.url === "/api/sync/preview") data = { mode: "manual", direction: "kindle_to_kosync", eligible: false, writes_enabled: false, blocked_reasons: [{code:"native_location_unmapped"}, {code:"pairing_unverified"}], source: {location:"123",location_kind:"integer",record_type:"kindle.lpr",observed_at:"2026-01-02T03:04:05Z"}, target: {progress:"synthetic-position",percentage:0.2}, observed_at:"2026-01-02T03:04:05Z" };
  else if (req.url === "/api/connections/kosync" || req.url === "/api/connections/kosync/test") { kosyncState = req.url.endsWith("/test") ? kosyncCheck : "configured"; data = connectionStatus(); data.kosync.message = kosyncState === "connected" ? "Connection verified." : "Read verification failed. Credentials remain configured. PRIVATE-PROVIDER-ERROR"; }
  else { status = 404; data = { error: "Unknown fixture route" }; }
  res.writeHead(status); res.end(JSON.stringify(data));
});
let chrome, socket;
(async () => {
  await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
  const origin = "http://127.0.0.1:" + server.address().port;
  chrome = spawn(executable, ["--headless=new", "--no-sandbox", "--remote-debugging-port=0", "--user-data-dir=" + path.join(dir, "profile"), "--disable-background-networking", "--disable-component-update", "--disable-sync", "--disable-default-apps", "--no-first-run", "--no-proxy-server", "--disable-extensions", "--metrics-recording-only", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1", "about:blank"], { stdio: ["ignore", "ignore", "pipe"] });
  const wsURL = await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("Chromium startup timed out")), 15000);
    chrome.on("error", reject); chrome.on("exit", code => reject(new Error("Chromium exited " + code)));
    chrome.stderr.on("data", chunk => { const match = String(chunk).match(/DevTools listening on (ws:\/\/[^\s]+)/); if (match) { clearTimeout(timer); resolve(match[1]); } });
  });
  socket = new WebSocket(wsURL); await new Promise((resolve, reject) => { socket.onopen = resolve; socket.onerror = reject; });
  let sequence = 0; const pending = new Map(), errors = [], blocked = [];
  const send = (method, params = {}, sessionId) => new Promise((resolve, reject) => {
    const n = ++sequence; pending.set(n, { resolve, reject }); socket.send(JSON.stringify({ id: n, method, params, ...(sessionId ? { sessionId } : {}) }));
  });
  socket.onmessage = event => {
    const msg = JSON.parse(event.data);
    if (msg.id) { const call = pending.get(msg.id); pending.delete(msg.id); if (msg.error) call.reject(new Error(JSON.stringify(msg.error))); else call.resolve(msg.result); }
    else if (msg.method === "Fetch.requestPaused") {
      const p = msg.params, allowed = p.request.url.startsWith(origin + "/");
      if (!allowed) blocked.push(p.request.url);
      send(allowed ? "Fetch.continueRequest" : "Fetch.failRequest", { requestId: p.requestId, ...(!allowed ? { errorReason: "BlockedByClient" } : {}) }, msg.sessionId).catch(error => errors.push(error.message));
    } else if (msg.method === "Runtime.exceptionThrown") errors.push(msg.params.exceptionDetails.text + ": " + (msg.params.exceptionDetails.exception?.description || ""));
  };
  const { targetId } = await send("Target.createTarget", { url: "about:blank" });
  const { sessionId } = await send("Target.attachToTarget", { targetId, flatten: true });
  const cdp = (method, params = {}) => send(method, params, sessionId);
  await cdp("Page.enable"); await cdp("Runtime.enable"); await cdp("Fetch.enable", { patterns: [{ urlPattern: "*" }] });
  const evaluate = async expression => {
    const result = await cdp("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
    if (result.exceptionDetails) throw new Error(result.exceptionDetails.exception?.description || result.exceptionDetails.text);
    return result.result.value;
  };
  const wait = expression => evaluate(`new Promise((resolve,reject)=>{let n=0;const t=setInterval(()=>{if(${expression}){clearInterval(t);resolve(true)}else if(++n>500){clearInterval(t);reject(new Error('Fixture condition timed out'))}},10)})`);
  const click = selector => evaluate(`document.querySelector(${JSON.stringify(selector)}).click()`);
  const viewport = async (width, height = 900, dark = false) => {
    await cdp("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: width < 768 });
    await cdp("Emulation.setTouchEmulationEnabled", { enabled: width < 768 });
    await cdp("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: dark ? "dark" : "light" }, { name: "prefers-reduced-motion", value: "reduce" }] });
  };
  const screenshot = async name => {
    await evaluate("document.fonts.ready");
    const metrics = await cdp("Page.getLayoutMetrics"), size = metrics.cssContentSize;
    const result = await cdp("Page.captureScreenshot", { format: "png", captureBeyondViewport: true, clip: { x: 0, y: 0, width: Math.ceil(size.width), height: Math.ceil(size.height), scale: 1 } });
    fs.writeFileSync(path.join(dir, name + ".png"), Buffer.from(result.data, "base64"), { mode: 0o600 });
  };
  const layout = async () => {
    const info = await evaluate(`({width:innerWidth, scroll:document.documentElement.scrollWidth, tiny:[...document.querySelectorAll('input,select,textarea')].filter(n=>n.getClientRects().length&&parseFloat(getComputedStyle(n).fontSize)<16).map(n=>n.id), controls:[...document.querySelectorAll('button')].filter(n=>n.getClientRects().length&&n.getBoundingClientRect().height<44).map(n=>n.id)})`);
    assert.ok(info.scroll <= info.width + 1, JSON.stringify(info)); assert.deepEqual(info.tiny, []); assert.deepEqual(info.controls, []); return info;
  };
  const load = async mode => {
    fixture = mode; registered = false; kosyncState = null; kosyncCheck = "connected"; requests = []; await cdp("Page.navigate", { url: origin + "/" });
    await wait(mode === "login" ? "document.getElementById('login')&&!document.getElementById('login').hidden" : "document.getElementById('kindle-state')&&document.getElementById('kindle-state').textContent!=='Loading…'&&!document.getElementById('desk').hidden");
  };
  const proof = [], kosyncProof = [];
  for (const width of [375, 1440]) { await viewport(width); await load("login"); await layout(); await screenshot("login-" + width); assert.equal(requests.filter(r => r.method !== "GET").length, 0); }
  for (const width of [320, 768, 1440]) {
    await viewport(width); await load("disconnected"); await layout(); await screenshot("connections-" + width);
    const n = requests.length; await click("#nav-settings"); await click("#advanced-tools > summary"); await click("#connection-management > summary"); await layout();
    assert.equal(requests.length, n, "opening Settings/details has no network side effects");
    assert.equal(await evaluate("document.activeElement.id"), "settings-title");
    if (width === 1440) {
      await click("#nav-connections"); await evaluate("document.getElementById('registration-consent').checked=true;document.getElementById('registration-start').requestSubmit()");
      await wait("!document.getElementById('registration-step').hidden");
      assert.equal(await evaluate("document.getElementById('registration-link').href"), "https://www.amazon.de/ap/signin?synthetic=1");
      assert.equal(await evaluate("document.getElementById('registration-link').rel"), "noopener noreferrer");
      await screenshot("registration-step-1440");
      await evaluate("document.getElementById('landing-url').value='https://www.amazon.de/ap/maplanding?openid.oa2.authorization_code=synthetic';document.getElementById('registration-complete').requestSubmit()");
      await wait("document.getElementById('kindle-state').textContent==='Saved · experimental'");
      assert.equal(await evaluate("document.getElementById('landing-url').value"), "");
      await evaluate("document.getElementById('url').value='https://synthetic-kosync.invalid';document.getElementById('username').value='synthetic-user';document.getElementById('credential').value='synthetic-password';document.getElementById('kosync-form').requestSubmit()");
      await wait("document.getElementById('kosync-state').textContent==='Saved · not verified'");
      assert.equal(await evaluate("document.getElementById('credential').value"), "");
      assert.equal(requests.filter(r=>r.path==='/api/connections/kosync/test').length, 0, "browser save never auto-tests");
      await click("#kosync-test"); await wait("document.getElementById('kosync-state').textContent==='Verified'");
      assert.equal(requests.filter(r=>r.path==='/api/connections/kosync/test').length, 1);
    }
  }
  for (const width of [320, 375, 768, 1440]) {
    await viewport(width); await load("connected"); await screenshot("connected-" + width); await click("#nav-documents");
    const initial = requests.length; assert.equal(await evaluate("document.activeElement.id"), "documents-title");
    await evaluate("document.getElementById('native-asin').focus()"); await cdp("Input.insertText", { text: id + "X" });
    assert.equal(await evaluate("document.getElementById('native-asin').value"), id + "X", "real browser insertion is not clipped");
    assert.equal(await evaluate("document.getElementById('native-asin').checkValidity()"), false); await click("#native-probe-button"); assert.equal(requests.length, initial);
    await evaluate("document.getElementById('sync-document').value='synthetic_hash'"); await click('#sync-preview-button'); assert.equal(requests.length, initial, '33-character insertion cannot trigger preview');
    await evaluate("document.getElementById('native-asin').value=''"); await click("#native-library-load"); await wait("document.getElementById('native-book').options.length===3");
    const n = requests.length; await evaluate("let select=document.getElementById('native-book');select.value='0';select.dispatchEvent(new Event('change',{bubbles:true}))");
    assert.equal(requests.length, n, "selection never reads"); assert.equal(await evaluate("document.getElementById('native-asin').value"), id);
    assert.equal(await evaluate("document.getElementById('native-selection-details').open"), false);
    assert.equal(await evaluate("document.getElementById('native-selection').checkVisibility()"), false);
    assert.equal(await evaluate(`document.getElementById('native-selection').textContent.includes(${JSON.stringify(longTitle)})`), true);
    assert.ok(await evaluate("document.getElementById('native-asin').getBoundingClientRect().top-document.getElementById('native-book').getBoundingClientRect().bottom<250"), "manual ID remains close to chooser with long titles");
    await layout(); await screenshot("documents-long-" + width);
    await click("#native-selection-details > summary"); assert.equal(requests.length, n, "opening full selection metadata never reads");
    assert.equal(await evaluate("document.getElementById('native-selection').checkVisibility()"), true);
    if (width === 320) await screenshot("documents-selection-expanded-320");
    await click("#native-selection-details > summary"); await click("#native-probe-button"); await wait("!document.getElementById('native-result').hidden");
    assert.equal(await evaluate("document.getElementById('native-location').textContent"), "90071992547409931234567890"); await layout();
    const guidance = await evaluate("document.getElementById('native-reading-note').textContent");
    assert.match(guidance, /Native reading remains experimental and document-specific/); assert.match(guidance, /manual and read-only/);
    assert.match(guidance, /no established display units or KOReader conversion/); assert.match(guidance, /Native writes and automatic native sync are not available/);
    assert.doesNotMatch(guidance, /not yet verified/);
    if (width === 320 || width === 1440) await screenshot("documents-read32-success-" + width);
    assert.equal(requests.filter(r => r.path === '/api/sync/preview').length, 0);
    await evaluate("document.getElementById('sync-document').value='synthetic_hash'"); await click('#sync-preview-button'); await wait("!document.getElementById('sync-result').hidden");
    assert.equal(requests.filter(r => r.path === '/api/sync/preview').length, 1); assert.match(await evaluate("document.getElementById('sync-feedback').textContent"), /No progress was written/); await layout(); if (width === 320) await screenshot('manual-preview-320');
    await evaluate("document.getElementById('manual-document').value='Synthetic_1'; document.getElementById('manual-progress').value='/body/p[1]'; document.getElementById('manual-percentage').value='0.42'");
    await click('#manual-prepare'); await wait("!document.getElementById('manual-plan').hidden"); await layout();
    await click('#manual-ack'); assert.equal(await evaluate("document.getElementById('manual-commit').disabled"), true); await click('#manual-init'); await layout(); if (width === 320) await screenshot('manual-write-review-320'); await click('#manual-commit'); await wait("document.getElementById('manual-feedback').textContent.includes('Outcome unknown')"); await layout();
    proof.push({ width, fullIdPreserved: true, noSelectionRead: true, exactLocation: true, qualified32ReadGuidance: true, collapsedFullSelection: true });
    await click("#nav-settings"); await click("#advanced-tools > summary");
    const report = await evaluate("document.getElementById('diagnostics').textContent"); assert.ok(!report.includes(id)); assert.ok(!report.includes("synthetic-subject"));
    if (width === 1440) await screenshot("settings-1440");
    await click("#logout"); await wait("!document.getElementById('login').hidden");
    assert.equal(await evaluate("document.getElementById('native-location').textContent"), ""); assert.equal(await evaluate("document.getElementById('identity-subject').textContent"), "");
  }
  for (const width of [320, 1440]) {
    await viewport(width); await load("connected"); kosyncCheck = "configured";
    const n = requests.length; await click("#kosync-test"); await wait("document.getElementById('kosync-feedback').textContent.includes('did not succeed')");
    assert.equal(requests.length, n + 1, "HTTP 200 failed check makes no follow-up request");
    assert.equal(await evaluate("document.getElementById('kosync-state').textContent"), "Saved · not verified");
    assert.equal(await evaluate("document.getElementById('desk').hidden"), false);
    assert.doesNotMatch(await evaluate("document.getElementById('kosync-message').textContent+document.getElementById('kosync-feedback').textContent"), /not tested|Test completed|PRIVATE-PROVIDER-ERROR|Read verification failed/);
    await layout(); await screenshot("kosync-failed-check-" + width);
    kosyncCheck = "connected"; await click("#kosync-test"); await wait("document.getElementById('kosync-feedback').textContent.includes('connection verified')");
    assert.equal(requests.length, n + 2); assert.equal(await evaluate("document.getElementById('kosync-state').textContent"), "Verified");
    kosyncProof.push({ width, http200ConfiguredIsUnsuccessful: true, connectedPositiveControl: true, noAdditionalRequests: true, noLogout: true, noRawProviderMessage: true });
  }
  await viewport(375, 812, true); await load("connected"); await screenshot("connected-dark-375");
  await click("#nav-documents"); catalog = "empty"; await click("#native-library-load"); await wait("document.getElementById('native-library-feedback').textContent.includes('No documents were returned')"); await layout(); await screenshot("documents-empty-375");
  catalog = "error"; await click("#native-library-load"); await wait("document.getElementById('native-library-feedback').textContent.includes('could not be loaded')"); await layout(); await screenshot("documents-error-375");
  delay = 1000; await click("#native-library-load"); await wait("document.getElementById('native-library-controls').getAttribute('aria-busy')==='true'"); assert.equal(await evaluate("document.getElementById('native-probe-button').disabled"), true); await screenshot("documents-loading-375"); await wait("document.getElementById('native-library-controls').getAttribute('aria-busy')==='false'"); delay = 0;
  await viewport(667, 320); await load("disconnected"); await evaluate("document.getElementById('url').focus()");
  await cdp("Input.dispatchKeyEvent", { type: "keyDown", key: "Tab", code: "Tab", windowsVirtualKeyCode: 9 });
  await cdp("Input.dispatchKeyEvent", { type: "keyUp", key: "Tab", code: "Tab", windowsVirtualKeyCode: 9 });
  assert.equal(await evaluate("document.activeElement.id"), "username", "keyboard Tab follows native form order");
  assert.equal(await evaluate("document.activeElement.matches(':focus-visible')"), true);
  await layout(); await screenshot("landscape-focus-667");
  assert.deepEqual(errors, [], "no runtime exceptions"); assert.deepEqual(blocked, [], "page made no outbound requests");
  fs.writeFileSync(path.join(dir, "proof.json"), JSON.stringify({ fixtureOnly: true, proof, kosyncProof, runtimeErrors: errors, blockedOutbound: blocked, hardwareVerified: false }, null, 2), { mode: 0o600 });
  console.log("Chromium fixture smoke passed: P2 failed/verified KOSync checks, P3 qualified 32-character reads, compact long-title disclosures, 320/375/768/1440 layouts, dark/landscape/focus, catalog states, logout and no automatic provider requests. Artifacts: " + dir);
})().catch(error => { console.error(error); process.exitCode = 1; }).finally(async () => {
  if (socket) socket.close();
  if (chrome) { chrome.kill("SIGTERM"); await new Promise(resolve => { if (chrome.exitCode !== null) resolve(); else { chrome.once("exit", resolve); setTimeout(resolve, 3000).unref(); } }); }
  server.close();
});
