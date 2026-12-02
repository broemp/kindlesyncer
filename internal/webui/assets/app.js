"use strict";
(() => {
  const $ = id => document.getElementById(id);
  const show = (id, visible) => { $(id).hidden = !visible; };
  const text = (id, value) => { $(id).textContent = value || ""; };
  let auth = null, csrf = null, generation = 0, transaction = null, registrationGeneration = 0;
  let refreshing = false, sessionSnapshot = null, mutation = false, mappingDraft = [], mappingsLoaded = false, mappingUncertain = false;
  // Credential generation changes only at native/auth boundaries, not when choosing or reading a book.
  let nativeGeneration = 0, nativeBusy = false, libraryBusy = false, previewBusy = false, previewGeneration = 0;
  let libraryBooks = [], confirmedNativeMappings = null, observedNativeMappings = [], nativeChoices = [];
  const registrationSavedText = "Device credentials saved; native progress access is not verified by registration. You can now explore Documents. Automatic sync, native conversion and native writes are not implemented.";
  let connectionGeneration = 0, kindleState = "unknown", kosyncState = "unknown", lastDiagnostic = null;
  let manualGeneration = 0, manualCredentialGeneration = 0, manualPlan = null, manualPreparing = false, manualCommitting = false, manualTimer = null, manualUncertain = false;
  const manualUnknown = "Outcome unknown: the write might already have applied. Review the target before another write; do not retry blindly.";
  const connectionStates = {
    not_configured: ["Not connected", "Add your existing KOSync account to get started."],
    configured: ["Saved · not verified", "Credentials saved, but the connection has not been verified."],
    connected: ["Verified", "Your last connection check succeeded."],
    needs_reauth: ["Needs attention", "The service rejected these credentials. Review your connection."],
    challenge: ["Needs attention", "The service requires an additional sign-in check."],
    cooldown: ["Please wait", "The service is temporarily limited. Try again later."],
    unknown: ["Status unknown", "Status isn't available. Use Refresh status in Connections to try again."]
  };
  const diagnosticActions = {
    "/api/connections/registration/library": "Load documents",
    "/api/connections/registration/progress": "Read native progress",
    "/api/amazon/registration/start": "Start registration",
    "/api/amazon/registration/complete": "Complete registration",
    "/api/amazon/registration": "Remove local registration",
    "/api/connections/kosync": "Save or remove KOSync connection",
    "/api/connections/kosync/test": "Test KOSync connection"
  };
  const nativeErrorCodes = new Set(["invalid_request", "invalid_asin", "session_required", "session_ended", "forbidden", "not_registered", "credentials_changed", "rate_limited", "invalid_credentials", "unauthorized", "redirect_rejected", "unavailable", "unsupported_response", "no_progress", "ambiguous_progress"].map(code => "native_" + code));
  const registrationErrorCodes = new Set(["failed", "internal", "transaction_invalid", "url_invalid", "url_wrong_host", "marketplace_unsupported", "marketplace_mismatch", "url_wrong_path", "url_missing_code", "url_duplicate_parameter", "timeout", "canceled", "network", "redirect", "upstream_rejected", "response_malformed", "response_too_large", "amazon_error", "credentials_missing", "private_key_invalid", "request_invalid", "browser_session_required", "storage_key_unavailable", "consent_required", "start_failed", "session_expired", "capacity_reached", "session_ended", "storage_failed"].map(code => "registration_" + code));
  function navigate(section, focus = true) {
    for (const name of ["connections", "documents", "settings"]) {
      show("view-" + name, name === section);
      if (name === section) $("nav-" + name).setAttribute("aria-current", "page");
      else $("nav-" + name).removeAttribute("aria-current");
    }
    if (focus) $(section + "-title").focus();
  }
  for (const name of ["connections", "documents", "settings"]) $("nav-" + name).addEventListener("click", () => navigate(name));
  $("debug-open-documents").addEventListener("click", () => navigate("documents"));
  function renderDiagnostics() {
    const lines = ["KindleSyncer · safe diagnostics", "Kindle: " + kindleState, "KOSync: " + kosyncState];
    if (lastDiagnostic) for (const [key, value] of Object.entries(lastDiagnostic)) lines.push(key + ": " + value);
    else lines.push("No manual action yet.");
    text("diagnostics", lines.join("\n"));
  }
  function updateNextAction() {
    const missingKindle = kindleState === "not_registered", readyKindle = kindleState === "registered_unverified";
    const reviewKosync = !["connected", "configured", "not_configured"].includes(kosyncState);
    text("next-action", missingKindle ? "Connect Kindle to explore your personal documents." : !readyKindle ? "Your Kindle status is unavailable. Refresh status to try again, or open Settings for details." : kosyncState === "not_configured" ? "Next, add the KOSync account you use in KOReader." : reviewKosync ? "Your KOReader connection needs attention. Review its settings, or explore the read-only Kindle preview in Documents." : kosyncState === "configured" ? "Your KOReader credentials are saved but not verified. Review the connection details, or explore Documents." : "Ready to explore? Load documents or read a known document ID.");
    text("next-button", missingKindle ? "Set up Kindle" : !readyKindle ? "Open Settings" : kosyncState === "not_configured" ? "Set up KOReader" : reviewKosync ? "Review KOReader" : "Open Documents");
    $("next-button").disabled = mutation;
    renderDiagnostics();
  }
  $("next-button").addEventListener("click", () => {
    if (kindleState === "not_registered") { $("kindle-setup").open = true; $("registration-marketplace").focus(); }
    else if (kindleState !== "registered_unverified") navigate("settings");
    else if (!["connected", "configured"].includes(kosyncState)) { $("kosync-setup").open = true; $("url").focus(); }
    else navigate("documents");
  });
  // Only these fixed endpoint codes may be shown; never reflect arbitrary response codes.
  const libraryDiagnosticStages = new Set(["cookie_exchange", "cookie_schema", "csrf_page", "catalog_request", "catalog_schema"]);
  const libraryDiagnosticReasons = new Set(["invalid_json_object", "invalid_success", "success_false", "missing_items", "ambiguous_items", "invalid_wrapper", "invalid_items", "items_limit", "invalid_item", "invalid_asin", "duplicate_asin", "invalid_title"]);
  const libraryErrorCodes = new Set([
    "native_library_invalid_request", "native_library_session_required", "native_library_session_ended",
    "native_library_forbidden", "native_library_not_registered", "native_library_missing_refresh_token",
    "native_library_credentials_changed", "native_library_rate_limited", "native_library_invalid_credentials",
    "native_library_unauthorized", "native_library_redirect_rejected", "native_library_challenge",
    "native_library_unsupported_response", "native_library_unavailable", "native_library_raw_capture_unavailable"
  ]);
  class StaleRequest extends Error {}
  function guard(g) { if (g !== generation) throw new StaleRequest(); }
  function clearRegistrationPending() {
    registrationGeneration++; transaction = null; $("landing-url").value = "";
    $("registration-link").removeAttribute("href"); show("registration-step", false);
    clearNativeProbe();
  }
  // Every authentication boundary invalidates ALL work and private UI, including failures/finally.
  function boundary() {
    if (manualCommitting) manualUncertain = true;
    clearManual(true);
    generation++; connectionGeneration++; csrf = null; refreshing = false; sessionSnapshot = null; mutation = false;
    kindleState = kosyncState = "unknown"; lastDiagnostic = null;
    navigate("connections", false);
    ["kindle-setup", "kosync-setup", "connection-management", "advanced-tools", "legacy-observer"].forEach(id => { $(id).open = false; });
    clearRegistrationPending();
    ["token", "credential", "url", "username"].forEach(id => { $(id).value = ""; });
    $("credential-type").value = "password"; $("registration-marketplace").value = "de";
    $("registration-consent").checked = false;
    ["identity-issuer", "identity-subject", "connections-message", "kindle-state", "management-feedback", "amazon-state", "amazon-message", "kosync-state", "kosync-message", "kosync-feedback", "registration", "registration-feedback", "books-message", "poll-status", "mappings-message", "mappings-current"].forEach(id => text(id, ""));
    $("identity").open = false; $("books").replaceChildren(); $("mapping-rows").replaceChildren();
    mappingDraft = []; mappingsLoaded = false; mappingUncertain = false;
    show("identity", false); show("mappings", false); show("desk", false); show("login", false); show("documents-connection", false);
    setBusy(false);
    return generation;
  }
  function signedOut(message = "") {
    boundary(); show("startup", false); show("login", !!auth); text("login-message", message + (manualUncertain ? " " + manualUnknown : ""));
  }
  async function api(path, options = {}, g = generation, token = csrf, current = () => true) {
    // Check credential-scoped work BEFORE handling a response (especially a stale 401).
    const check = () => { guard(g); if (!current()) throw new StaleRequest(); };
    check();
    const init = { credentials: "same-origin", cache: "no-store", ...options, headers: { ...options.headers } };
    if (init.method && init.method !== "GET") {
      init.headers["Content-Type"] = "application/json";
      init.headers.Origin = window.location.origin;
      if (token) init.headers["X-CSRF-Token"] = token;
      if (init.body === undefined) init.body = "{}";
    }
    const response = await fetch(path, init); check();
    let data = {}; try { data = await response.json(); } catch (_) { /* generic error below */ }
    check();
    if (!data || typeof data !== "object" || Array.isArray(data)) data = {};
    // Never retain an arbitrary response object or error message in the diagnostic report.
    if (diagnosticActions[path]) {
      const codes = path.endsWith("/library") ? libraryErrorCodes : path.includes("/registration/progress") ? nativeErrorCodes : path.includes("/amazon/registration") ? registrationErrorCodes : new Set();
      lastDiagnostic = { action: diagnosticActions[path], http_status: Number.isInteger(response.status) && response.status >= 100 && response.status <= 599 ? response.status : "unknown", checked_at: new Date().toISOString() };
      if (codes.has(data.code)) lastDiagnostic.code = data.code;
      if (path.endsWith("/library") && libraryErrorCodes.has(data.code) && libraryDiagnosticStages.has(data.diagnostic_stage)) {
        lastDiagnostic.stage = data.diagnostic_stage;
        if (data.code === "native_library_unsupported_response" && data.diagnostic_stage === "catalog_schema" && libraryDiagnosticReasons.has(data.diagnostic_reason)) lastDiagnostic.reason = data.diagnostic_reason;
      }
      if (typeof data.observed_at === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/.test(data.observed_at)) lastDiagnostic.observed_at = data.observed_at;
      renderDiagnostics();
    }
    if (!response.ok) {
      if (response.status === 401 && path !== "/api/login" && path !== "/api/auth") {
        signedOut(path === "/api/session" && !csrf ? "" : "Your session has ended. Please sign in again."); throw new StaleRequest();
      }
      const error = new Error(typeof data.error === "string" ? data.error : "Request failed. Please try again.");
      error.status = response.status;
      error.writeAttempted = data.write_attempted;
      if (nativeErrorCodes.has(data.code) || registrationErrorCodes.has(data.code)) error.safeCode = data.code;
      if (path === "/api/connections/registration/library" && libraryErrorCodes.has(data.code)) {
        error.libraryCode = data.code;
        if (libraryDiagnosticStages.has(data.diagnostic_stage)) error.libraryStage = data.diagnostic_stage;
        if (data.code === "native_library_unsupported_response" && error.libraryStage === "catalog_schema" && libraryDiagnosticReasons.has(data.diagnostic_reason)) error.libraryReason = data.diagnostic_reason;
      }
      throw error;
    }
    return data;
  }
  function setBusy(busy) {
    document.querySelectorAll("#desk button, #desk input, #desk textarea, #desk select, #login button").forEach(node => {
      if (node.id !== "logout") node.disabled = busy;
    });
    const nativeWorking = nativeBusy || libraryBusy || previewBusy;
    $("sync-preview-button").disabled = busy || nativeWorking || kindleState === "not_registered";
    $("sync-document").disabled = busy || nativeWorking;
    $("sync-preview-form").setAttribute("aria-busy", String(previewBusy));
    $("native-probe-button").disabled = busy || nativeWorking || kindleState === "not_registered";
    text("native-probe-button", nativeBusy ? "Reading progress…" : "Read native progress (experimental)");
    text("native-library-load", libraryBusy ? "Loading documents…" : "Load Amazon documents");
    $("native-library-load").disabled = busy || nativeWorking || kindleState === "not_registered";
    $("native-asin").disabled = busy || nativeWorking;
    $("native-book").disabled = busy || nativeWorking || nativeChoices.length === 0;
    $("native-probe-form").setAttribute("aria-busy", String(nativeBusy));
    $("native-library-controls").setAttribute("aria-busy", String(libraryBusy));
    $("mapping-save").disabled = busy || !mappingsLoaded || mappingUncertain;
    $("mapping-add").disabled = busy || !mappingsLoaded || mappingDraft.length >= 100;
    updateManual();
  }
  async function runMutation(feedback, action, g = generation) {
    if (mutation || (!csrf && feedback !== "login-message")) return;
    mutation = true; setBusy(true); text(feedback, "Working…");
    try { await action(g); guard(g); }
    catch (e) { if (g === generation && !(e instanceof StaleRequest)) text(feedback, (e.message || "Request failed.") + (e.safeCode ? " (" + e.safeCode + ")" : "")); }
    finally { if (g === generation) { mutation = false; setBusy(false); } }
  }
  function validateSession(data) {
    if (!data || typeof data.csrf_token !== "string" || !data.csrf_token) throw new Error("Session could not be established.");
    if (data.mode !== undefined && data.mode !== auth.mode) throw new Error("Session mode did not match authentication metadata.");
    if (auth.mode === "oidc" && (data.mode !== "oidc" || !data.identity || typeof data.identity.issuer !== "string" || !data.identity.issuer || typeof data.identity.subject !== "string" || !data.identity.subject)) throw new Error("Session identity could not be verified.");
  }
  function sessionKey(data) {
    return JSON.stringify([data.csrf_token, auth.mode, data.identity && data.identity.issuer, data.identity && data.identity.subject]);
  }
  async function enter(data, g) {
    guard(g); validateSession(data);
    csrf = data.csrf_token; sessionSnapshot = sessionKey(data);
    if (auth.mode === "oidc") {
      text("identity-issuer", data.identity.issuer); text("identity-subject", data.identity.subject); show("identity", true);
    }
    show("startup", false); show("login", false); show("desk", true);
    text("kindle-state", "Loading…"); text("kosync-state", "Loading…");
    text("connections-message", "Checking saved connections…");
    show("mappings", auth.mode === "oidc" && auth.mapping_management);
    await Promise.all([refresh(g), auth.mode === "oidc" && auth.mapping_management ? loadMappings(g) : Promise.resolve()]); guard(g);
  }
  $("login-form").addEventListener("submit", e => {
    e.preventDefault(); if (!auth || auth.mode !== "legacy" || mutation) return;
    const token = $("token").value, g = boundary(); show("login", true);
    runMutation("login-message", async g => {
      const data = await api("/api/login", { method: "POST", body: JSON.stringify({ token }) }, g); guard(g);
      try { await enter(data, g); guard(g); } catch (e) { guard(g); signedOut("Session could not be established. Please sign in again."); }
    }, g);
  });
  $("sso-login").addEventListener("click", () => {
    if (!auth || auth.mode !== "oidc") return;
    boundary(); window.location.assign(auth.login_path);
  });
  $("logout").addEventListener("click", () => {
    const token = csrf; if (!token) return;
    const g = boundary(); show("login", true);
    text("login-message", "Signing out…");
    runMutation("login-message", async g => {
      await api("/api/session", { method: "DELETE" }, g, token); guard(g);
      signedOut(auth.mode === "oidc" ? "Signed out locally. Your SSO session is still active; signing in may not ask for credentials. Use your identity provider to end SSO or change accounts." : "Signed out.");
    }, g);
  });
  function connection(name, data) {
    const state = data && Object.hasOwn(connectionStates, data.state) ? data.state : "unknown";
    text(name + "-state", connectionStates[state][0]);
    text(name + "-message", name === "amazon" ? "Existing observer connection: " + connectionStates[state][0] + ". No new setup is offered here." : connectionStates[state][1]);
    if (name === "kosync") { kosyncState = state; $("kosync-setup").open = state === "not_configured" || $("kosync-setup").open; }
  }
  function registrationStatusText(status) {
    const marketplace = status.marketplace === "de" ? " Amazon.de (Germany)." : status.marketplace === "us" ? " Amazon.com (US)." : "";
    if (status.state === "registered_unverified") return "Device connection saved." + marketplace + " Explore Documents when you're ready. Reading access is checked only when you request it.";
    return status.state === "not_registered" && status.available === true ? "Connect your Amazon account to explore personal documents. Registration is experimental." : "Kindle connection status is unavailable. Use Refresh status in Connections to try again.";
  }
  function renderConnections(data) {
    connection("amazon", data.amazon); connection("kosync", data.kosync);
    const r = data.registration || {};
    kindleState = r.state === "registered_unverified" ? r.state : r.state === "not_registered" && r.available === true ? r.state : "unknown";
    text("kindle-state", kindleState === "registered_unverified" ? "Saved · experimental" : kindleState === "not_registered" ? "Not connected" : "Status unknown");
    text("registration", registrationStatusText(r)); $("registration-start").hidden = r.available !== true;
    if (kindleState === "not_registered" && r.available === true) $("kindle-setup").open = true;
    text("connections-message", ""); show("documents-connection", kindleState === "not_registered"); updateNextAction(); setBusy(mutation);
  }
  async function loadConnections(g) {
    const c = connectionGeneration;
    try {
      const data = await api("/api/connections", {}, g, csrf, () => c === connectionGeneration); guard(g);
      renderConnections(data);
    } catch (e) { if (g === generation && c === connectionGeneration) { kindleState = kosyncState = "unknown"; text("kindle-state", "Status unknown"); connection("kosync", null); text("connections-message", "Connections unavailable: " + e.message); updateNextAction(); } }
  }
  function element(tag, className, value) {
    const node = document.createElement(tag); if (className) node.className = className; node.textContent = value; return node;
  }
  function renderBooks(books) {
    const container = $("books"); container.replaceChildren();
    if (!Array.isArray(books) || books.length === 0) { text("books-message", "No saved legacy observations. Use Documents for the manual native preview."); return; }
    text("books-message", "");
    books.forEach(book => {
      const card = element("article", "panel book", ""), header = element("div", "book-heading", "");
      header.append(element("h3", "", book.id || "Untitled book"), element("span", "book-id", book.asin ? "ASIN " + book.asin : "")); card.append(header);
      const sources = element("div", "sources", "");
      ["kindle", "kosync"].forEach(name => {
        const source = book.sources && book.sources[name], box = element("section", "source", ""); box.append(element("h4", "", name === "kindle" ? "Amazon" : name));
        if (!source) box.append(element("p", "muted", "No observation"));
        else {
          const val = source.value;
          box.append(element("p", "source-value", val == null ? "No value available" : typeof val === "object" ? JSON.stringify(val, null, 2) : String(val)));
          box.append(element("p", "muted", source.observed_at ? "Observed " + source.observed_at : "Not yet observed"));
          if (source.stale) box.append(element("p", "muted", "Stale observation"));
          if (source.error) box.append(element("p", "feedback", "Error: " + source.error));
        }
        sources.append(box);
      }); card.append(sources); container.append(card);
    });
  }
  function pollStatusText(status) {
    if (status.last_poll_error) return "Polling error: " + status.last_poll_error;
    if (!status.poller_alive) return "Poller is not running.";
    if (status.polling) return "Checking providers.";
    return "Observing on schedule.";
  }
  async function refresh(g = generation) {
    if (!csrf || refreshing || document.hidden || g !== generation) return;
    refreshing = true;
    try {
      await Promise.all([loadConnections(g), (async () => {
        try { const status = await api("/api/status", {}, g); guard(g); text("poll-status", pollStatusText(status)); }
        catch (e) { if (g === generation) text("poll-status", "Status unavailable: " + e.message); }
      })(), (async () => {
        try {
          const n = nativeGeneration, data = await api("/api/books", {}, g); guard(g); renderBooks(data.books);
          if (n === nativeGeneration) { observedNativeMappings = mappingChoices(data.books); renderNativeChoices(); }
        }
        catch (e) { if (g === generation) text("books-message", "Books unavailable: " + e.message); }
      })()]);
    } finally { if (g === generation) refreshing = false; }
  }
  // Revalidate on returning to the page/refreshing: another tab may have changed the cookie.
  // An unchanged session keeps the draft; any rotation/account switch is a full boundary.
  async function syncSession() {
    if (!csrf || document.hidden) return;
    const g = generation;
    try {
      const data = await api("/api/session", {}, g); guard(g); validateSession(data);
      if (sessionKey(data) !== sessionSnapshot) {
        const next = boundary(); await enter(data, next); guard(next); return;
      }
      await refresh(g); guard(g);
    } catch (e) { if (g === generation) signedOut("Session unavailable. Please sign in again."); }
  }
  $("refresh").addEventListener("click", syncSession);
  document.addEventListener("visibilitychange", () => { if (!document.hidden) syncSession(); });
  setInterval(() => { if (!document.hidden) syncSession(); }, 60000);
  $("kosync-form").addEventListener("submit", e => { e.preventDefault(); runMutation("kosync-feedback", async g => {
    const credential = $("credential").value; $("credential").value = "";
    const url = $("url").value, username = $("username").value;
    if (new URL(url).protocol !== "https:") throw new Error("Use an HTTPS server URL.");
    const type = $("credential-type").value;
    if (!["password", "key"].includes(type)) throw new Error("Choose password or reusable key.");
    const body = { url, username, [type]: credential }; connectionGeneration++; manualCredentialGeneration++; clearSyncPreview(); clearManual(false);
    await api("/api/connections/kosync", { method: "PUT", body: JSON.stringify(body) }, g); guard(g); text("kosync-feedback", "Credentials saved."); await loadConnections(g); guard(g);
  }); });
  $("kosync-test").addEventListener("click", () => runMutation("kosync-feedback", async g => {
    const c = ++connectionGeneration;
    let data;
    try {
      data = await api("/api/connections/kosync/test", { method: "POST" }, g, csrf, () => c === connectionGeneration); guard(g);
    } catch (e) {
      if (e instanceof StaleRequest) throw e;
      throw new Error("KOReader connection check is unavailable. Review the server URL and account details before trying again.");
    }
    renderConnections(data);
    const state = data.kosync && data.kosync.state;
    text("kosync-feedback", state === "connected" ? "KOReader connection verified. Your connection check succeeded." : state === "configured" || ["needs_reauth", "challenge", "cooldown", "not_configured"].includes(state) ? "KOReader connection check did not succeed. Review the HTTPS server URL and account details before trying again." : "KOReader connection check is unavailable. Review the server URL and account details before trying again.");
    if (state !== "connected") $("kosync-setup").open = true;
  }));
  $("kosync-disconnect").addEventListener("click", () => {
    if (!confirm("Remove local KOReader credentials? This does not delete your KOSync account or remote progress.")) return;
    runMutation("management-feedback", async g => {
      connectionGeneration++; manualCredentialGeneration++; clearSyncPreview(); clearManual(false); text("kosync-feedback", ""); ["credential", "url", "username"].forEach(id => { $(id).value = ""; });
      await api("/api/connections/kosync", { method: "DELETE" }, g); guard(g);
      text("management-feedback", "Local KOReader credentials removed. Your remote account is unchanged."); await loadConnections(g); guard(g);
    });
  });
  function registrationProfile(marketplace) {
    if (marketplace === "de") return { host: "www.amazon.de", label: "Amazon.de (Germany)" };
    if (marketplace === "us") return { host: "www.amazon.com", label: "Amazon.com (US)" };
    throw new Error("Select Amazon.de Germany or Amazon.com US.");
  }
  function registrationLoginURL(value, marketplace) {
    const profile = registrationProfile(marketplace);
    let url;
    try { url = new URL(value); } catch (_) { throw new Error("Invalid Amazon sign-in address."); }
    if (typeof value !== "string" || !value.startsWith("https://" + profile.host + "/ap/signin?") || value.includes("#") || url.protocol !== "https:" || url.hostname !== profile.host || url.pathname !== "/ap/signin" || url.username || url.password || url.port) throw new Error("Invalid sign-in address for the selected Amazon marketplace.");
    return url;
  }
  $("registration-marketplace").addEventListener("change", () => {
    clearRegistrationPending(); text("registration-feedback", "Marketplace changed. Start a new registration for the selected marketplace.");
  });
  $("registration-start").addEventListener("submit", e => { e.preventDefault(); runMutation("registration-feedback", async g => {
    clearRegistrationPending();
    const marketplace = $("registration-marketplace").value, r = registrationGeneration;
    registrationProfile(marketplace);
    if (!$("registration-consent").checked) throw new Error("Confirm device registration consent first.");
    const data = await api("/api/amazon/registration/start", { method: "POST", body: JSON.stringify({ confirm_device_registration: true, marketplace }) }, g, csrf, () => r === registrationGeneration && marketplace === $("registration-marketplace").value); guard(g);
    if (r !== registrationGeneration || marketplace !== $("registration-marketplace").value) throw new Error("Marketplace changed. Start a new registration.");
    const url = registrationLoginURL(data.login_url, marketplace);
    if (typeof data.transaction_id !== "string" || !data.transaction_id || data.marketplace !== marketplace) throw new Error("Registration could not be started for the selected marketplace.");
    transaction = Object.freeze({ id: data.transaction_id, marketplace }); $("registration-link").href = url.href; show("registration-step", true); text("registration-feedback", "Open " + registrationProfile(marketplace).label + " sign-in to continue.");
  }); });
  $("registration-complete").addEventListener("submit", e => { e.preventDefault(); runMutation("registration-feedback", async g => {
    const landing = $("landing-url").value, pending = transaction; clearRegistrationPending();
    if (!pending || pending.marketplace !== $("registration-marketplace").value) throw new Error("Start a new registration for the selected marketplace first.");
    const r = registrationGeneration;
    await api("/api/amazon/registration/complete", { method: "POST", body: JSON.stringify({ transaction_id: pending.id, landing_url: landing }) }, g, csrf, () => r === registrationGeneration); guard(g);
    if (r !== registrationGeneration) return;
    clearNativeProbe(true); connectionGeneration++; text("registration-feedback", registrationSavedText); await loadConnections(g); guard(g);
  }); });
  $("registration-delete").addEventListener("click", () => {
    if (!confirm("Remove local native credentials? This does not deregister the device on Amazon.")) return;
    runMutation("management-feedback", async g => { clearRegistrationPending(); connectionGeneration++; await api("/api/amazon/registration", { method: "DELETE" }, g); guard(g); text("management-feedback", "Local credentials removed. Use Amazon device management for remote revocation."); await loadConnections(g); guard(g); });
  });
  function clearNativeResult() {
    show("native-result", false);
    ["native-result-asin", "native-location", "native-location-kind", "native-content-type", "native-record-type", "native-creation-time", "native-observed-at", "native-feedback"].forEach(id => text(id, ""));
  }
  function clearSyncPreview() {
    previewGeneration++; previewBusy = false; $("sync-document").value = ""; clearSyncResult();
  }
  function clearSyncResult() {
    show("sync-result", false); text("sync-feedback", "No preview requested.");
    ["sync-source", "sync-target", "sync-observed"].forEach(id => text(id, "")); $("sync-blocked").replaceChildren();
  }
  function clearNativeProbe(keepDiagnostic = false) {
    clearSyncPreview(); nativeGeneration++; nativeBusy = false; libraryBusy = false;
    if (!keepDiagnostic) lastDiagnostic = null;
    renderDiagnostics();
    confirmedNativeMappings = null; observedNativeMappings = []; clearNativeLibrary();
    $("native-asin").value = ""; clearNativeResult(); setBusy(mutation);
  }
  function nativeAsinSupported(asin) { return typeof asin === "string" && (asin.length === 10 || asin.length === 32) && !/[^A-Za-z0-9]/.test(asin); }
  function mappingChoices(books) {
    return Array.isArray(books) ? books.filter(book => book && typeof book.asin === "string" && typeof book.id === "string").map(book => ({ asin: book.asin, title: book.id })) : [];
  }
  function renderNativeChoices() {
    const select = $("native-book"), placeholder = element("option", "", "Choose a document…");
    placeholder.value = ""; select.replaceChildren(placeholder); nativeChoices = [];
    const sources = [["Saved mappings (server-confirmed)", confirmedNativeMappings === null ? observedNativeMappings : confirmedNativeMappings], ["Amazon documents", libraryBooks]];
    for (const [label, books] of sources) {
      if (!books.length) continue;
      const group = document.createElement("optgroup"); group.label = label;
      books.forEach(book => {
        const supported = nativeAsinSupported(book.asin), option = element("option", "", (book.title || "Untitled document") + " — ASIN: " + book.asin + (supported ? "" : " (unsupported identifier format)"));
        option.value = String(nativeChoices.length); option.disabled = !supported;
        nativeChoices.push({ asin: book.asin, title: book.title, source: label }); group.append(option);
      });
      select.append(group);
    }
    select.value = ""; clearNativeSelection();
    text("native-mappings-note", (confirmedNativeMappings === null ? observedNativeMappings : confirmedNativeMappings).length ? "Saved choices come from server-confirmed legacy mappings, not unsaved edits. A mapping does not verify progress compatibility." : libraryBooks.length ? "Choose from the loaded batch, or enter an ID manually." : "Load a document batch above, or enter an ID manually.");
    setBusy(mutation);
  }
  function clearNativeLibrary() {
    libraryBooks = []; text("native-library-feedback", ""); text("native-library-observed", "");
    $("native-library-books").replaceChildren(); $("native-library-details").open = false; show("native-library-details", false); renderNativeChoices();
  }
  function clearNativeSelection() {
    text("native-selection", ""); text("native-choice-feedback", "");
    $("native-selection-details").open = false; show("native-selection-details", false);
  }
  $("native-book").addEventListener("change", () => {
    if (!csrf || mutation || nativeBusy || libraryBusy || previewBusy) return;
    const book = nativeChoices.find((_, index) => String(index) === $("native-book").value);
    if (!book || !nativeAsinSupported(book.asin)) return;
    $("native-asin").value = book.asin; clearNativeResult(); clearSyncResult();
    text("native-selection", book.source + ": " + (book.title || "Untitled document") + " — ASIN: " + book.asin);
    $("native-selection-details").open = false; show("native-selection-details", true);
    text("native-choice-feedback", "Document selected. Ready to read.");
  });
  $("native-asin").addEventListener("input", () => {
    if (nativeBusy || libraryBusy || previewBusy || mutation) return;
    $("native-book").value = ""; clearNativeSelection(); clearNativeResult(); clearSyncResult();
  });
  $("native-library-load").addEventListener("click", async () => {
    if (!csrf || mutation || nativeBusy || libraryBusy || previewBusy || kindleState === "not_registered") return;
    const g = generation, n = nativeGeneration; clearNativeLibrary();
    libraryBusy = true; setBusy(mutation); text("native-library-feedback", "Loading Amazon documents…");
    try {
      const data = await api("/api/connections/registration/library", { method: "POST", body: "{}" }, g, csrf, () => n === nativeGeneration);
      guard(g); if (n !== nativeGeneration) return;
      if (!data || data.source !== "amazon_website" || data.experimental !== true || data.complete !== false || !Array.isArray(data.books) || !data.books.every(book => book && typeof book.asin === "string" && typeof book.title === "string") || typeof data.observed_at !== "string" || !data.observed_at) throw new Error("Amazon document response was not supported.");
      libraryBooks = data.books.map(book => ({ asin: book.asin, title: book.title })); renderNativeChoices();
      libraryBooks.forEach(book => $("native-library-books").append(element("li", "", (book.title || "Untitled document") + " — ASIN: " + book.asin + (nativeAsinSupported(book.asin) ? "" : " — Unsupported identifier format; selection disabled."))));
      text("native-library-observed", "Observed at (server): " + data.observed_at);
      show("native-library-details", libraryBooks.length > 0);
      text("native-library-feedback", libraryBooks.length ? "Document batch loaded. Choose a document below." : "No documents were returned by this method. This is not proof your Amazon library is empty.");
    } catch (e) {
      if (g === generation && n === nativeGeneration && !(e instanceof StaleRequest)) text("native-library-feedback", "Amazon documents could not be loaded: " + (e.message || "Request failed.") + (libraryErrorCodes.has(e.libraryCode) ? " (" + e.libraryCode + (libraryDiagnosticStages.has(e.libraryStage) ? ", " + e.libraryStage : "") + (e.libraryCode === "native_library_unsupported_response" && e.libraryStage === "catalog_schema" && libraryDiagnosticReasons.has(e.libraryReason) ? ", " + e.libraryReason : "") + ")" : "") + " This is a load failure, not an empty library.");
    } finally {
      if (g === generation && n === nativeGeneration) { libraryBusy = false; setBusy(mutation); }
    }
  });
  $("sync-document").addEventListener("input", clearSyncResult);
  function updateManual() {
    const valid = manualPlan && Date.now() < manualPlan.expiry && manualPlan.g === generation && manualPlan.c === manualCredentialGeneration;
    $("manual-prepare").disabled = mutation || manualPreparing || manualCommitting || !csrf;
    $("manual-commit").disabled = mutation || manualPreparing || manualCommitting || !valid || !$("manual-ack").checked || (manualPlan && manualPlan.init && !$("manual-init").checked);
  }
  function clearManual(personal) {
    manualGeneration++; manualPlan = null; manualPreparing = false;
    if (manualTimer) clearTimeout(manualTimer); manualTimer = null;
    $("manual-ack").checked = false; $("manual-init").checked = false; show("manual-plan", false);
    ["manual-target", "manual-desired", "manual-before", "manual-expiry"].forEach(id => text(id, ""));
    $("manual-warnings").replaceChildren();
    if (personal) ["manual-document", "manual-progress", "manual-percentage"].forEach(id => { $(id).value = ""; });
    if (manualCommitting) { manualUncertain = true; text("manual-feedback", manualUnknown); }
    else text("manual-feedback", "");
    updateManual();
  }
  for (const id of ["manual-document", "manual-progress", "manual-percentage"]) $(id).addEventListener("input", () => clearManual(false));
  for (const id of ["manual-ack", "manual-init"]) $(id).addEventListener("change", updateManual);
  $("manual-form").addEventListener("submit", async e => {
    e.preventDefault(); if (!csrf || mutation || manualPreparing || manualCommitting) return;
    clearManual(false);
    const documentID = $("manual-document").value, progress = $("manual-progress").value, raw = $("manual-percentage").value, percentage = Number(raw);
    if (!/^[A-Za-z0-9_]{1,256}$/.test(documentID) || !progress.trim() || /[\u0000-\u001f\u007f-\u009f]/.test(progress) || /[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/.test(progress) || new TextEncoder().encode(progress).length > 16384 || raw === "" || !Number.isFinite(percentage) || percentage < 0 || percentage > 1) { text("manual-feedback", "Enter a valid document, local locator and fraction from 0 to 1."); return; }
    const g = generation, c = manualCredentialGeneration, m = manualGeneration;
    manualPreparing = true; updateManual(); text("manual-feedback", "Reading target for review…");
    try {
      const data = await api("/api/sync/manual/prepare", { method: "POST", body: JSON.stringify({ document: documentID, progress, percentage }) }, g, csrf, () => m === manualGeneration && c === manualCredentialGeneration);
      const expiry = Date.parse(data.expires_at);
      if (typeof data.plan_token !== "string" || !data.plan_token || data.source_kind !== "USER_CONFIRMED_LOCAL_POSITION" || data.document !== documentID || data.progress !== progress || data.percentage !== percentage || !["present", "not_found"].includes(data.target_state) || typeof data.requires_initialize !== "boolean" || !Array.isArray(data.warnings) || !Number.isFinite(expiry) || expiry <= Date.now()) throw new Error("Invalid plan");
      manualPlan = { token: data.plan_token, expiry, g, c, init: data.requires_initialize };
      text("manual-target", documentID); text("manual-desired", progress + " · fraction " + percentage);
      text("manual-before", data.before === null ? "No target progress found" : JSON.stringify(data.before)); text("manual-expiry", data.expires_at);
      for (const warning of data.warnings) { if (typeof warning === "string") { const li = document.createElement("li"); li.textContent = warning; $("manual-warnings").appendChild(li); } }
      show("manual-init-wrap", data.requires_initialize); show("manual-plan", true); text("manual-feedback", "Review the target and local position before confirming.");
      manualTimer = setTimeout(() => { if (m === manualGeneration) { clearManual(false); text("manual-feedback", "Plan expired. Prepare again."); } }, Math.max(0, expiry - Date.now()));
    } catch (error) { if (g === generation && m === manualGeneration && c === manualCredentialGeneration && !(error instanceof StaleRequest)) text("manual-feedback", "Prepare unavailable. No write was attempted. Check the inputs and target connection."); }
    finally { if (m === manualGeneration) { manualPreparing = false; updateManual(); } }
  });
  $("manual-commit").addEventListener("click", async () => {
    updateManual(); if ($("manual-commit").disabled || !manualPlan) return;
    const plan = manualPlan, m = manualGeneration, token = plan.token, allow = $("manual-init").checked;
    manualPlan = null; if (manualTimer) clearTimeout(manualTimer); manualTimer = null;
    manualCommitting = true; updateManual(); text("manual-feedback", "Writing once and checking the target…");
    try {
      const data = await api("/api/sync/manual/commit", { method: "POST", body: JSON.stringify({ plan_token: token, allow_initialize: allow }) }, plan.g, csrf, () => m === manualGeneration && plan.c === manualCredentialGeneration);
      if (data.state === "verified") text("manual-feedback", "Verified: a target GET observed the requested position. This does not verify a device pull or navigation." + (data.uncertain_write_ack ? " The write acknowledgement was uncertain." : "") + (data.acknowledgement === "grimmory_status" ? " Grimmory's acknowledgement does not supply a write time." : ""));
      else if (data.state === "already_current") text("manual-feedback", "Already current: the unchanged target matched; no write was made.");
      else { manualUncertain = true; text("manual-feedback", manualUnknown); }
    } catch (error) {
      if (plan.g === generation && m === manualGeneration && plan.c === manualCredentialGeneration && !(error instanceof StaleRequest)) {
        if (error.writeAttempted !== false) { manualUncertain = true; text("manual-feedback", manualUnknown); }
        else text("manual-feedback", "Write was not attempted or the plan is unavailable. Prepare a new plan after reviewing the target.");
      } else manualUncertain = true;
    } finally { manualCommitting = false; if (m === manualGeneration) { show("manual-plan", false); updateManual(); } else { updateManual(); if (plan.g !== generation && manualUncertain) text("login-message", manualUnknown); } }
  });
  $("sync-preview-form").addEventListener("submit", async e => {
    e.preventDefault(); if (!csrf || mutation || nativeBusy || libraryBusy || previewBusy || kindleState === "not_registered") return;
    const nativeID = $("native-asin").value, documentID = $("sync-document").value; clearSyncResult();
    if (!nativeAsinSupported(nativeID) || documentID.length < 1 || documentID.length > 512 || /[^A-Za-z0-9_]/.test(documentID)) { text("sync-feedback", "Enter a complete native ID and a valid KOReader document identifier."); return; }
    const g = generation, n = nativeGeneration, p = previewGeneration;
    previewBusy = true; setBusy(mutation); text("sync-feedback", "Reading both positions…");
    try {
      const data = await api("/api/sync/preview", { method: "POST", body: JSON.stringify({ native_document_id: nativeID, kosync_document: documentID }) }, g, csrf, () => n === nativeGeneration && p === previewGeneration);
      if (data.mode !== "manual" || data.direction !== "kindle_to_kosync" || data.eligible !== false || data.writes_enabled !== false || !data.source || typeof data.source.location !== "string" || !Array.isArray(data.blocked_reasons) || typeof data.observed_at !== "string") throw new Error("Unsupported preview response.");
      text("sync-source", data.source.location + " (" + data.source.location_kind + "; " + data.source.record_type + "; observed " + data.source.observed_at + ")");
      text("sync-target", data.target === null ? "No progress returned." : data.target && typeof data.target.progress === "string" ? data.target.progress + " (provider percentage: " + data.target.percentage + ")" : "No supported target progress.");
      text("sync-observed", data.observed_at);
      for (const reason of data.blocked_reasons) {
        if (reason.code === "native_location_unmapped") $("sync-blocked").append(element("li", "", "Native location has no verified KOReader mapping."));
        if (reason.code === "pairing_unverified") $("sync-blocked").append(element("li", "", "The identifiers have not been verified as the same book and edition."));
      }
      show("sync-result", true); text("sync-feedback", "Preview complete. No progress was written.");
    } catch (e) { if (g === generation && n === nativeGeneration && p === previewGeneration && !(e instanceof StaleRequest)) text("sync-feedback", "Preview unavailable. Check your connections and identifiers before trying again. No progress was written."); }
    finally { if (g === generation && n === nativeGeneration && p === previewGeneration) { previewBusy = false; setBusy(mutation); } }
  });
  function confirmNativeMappings(books, n) {
    if (n !== nativeGeneration) return;
    confirmedNativeMappings = mappingChoices(books); renderNativeChoices();
  }
  function renderNativeResult(data, asin) {
    // Never coerce an exact provider position through JavaScript Number or invent a locator.
    if (!data || data.experimental !== true || data.read_only !== true || data.content_type !== "PDOC" || data.record_type !== "kindle.lpr" || typeof data.location !== "string" || !data.location.length || /[^0-9]/.test(data.location) || !["integer", "numeric_string"].includes(data.location_kind) || typeof data.observed_at !== "string" || !data.observed_at || (data.creation_time !== undefined && typeof data.creation_time !== "string")) throw new Error("Native progress response was not supported. No progress was written.");
    text("native-result-asin", asin); text("native-location", data.location);
    text("native-location-kind", data.location_kind); text("native-content-type", data.content_type); text("native-record-type", data.record_type);
    text("native-creation-time", data.creation_time === undefined ? "Not supplied by provider." : data.creation_time);
    text("native-observed-at", data.observed_at); show("native-result", true);
  }
  $("native-probe-form").addEventListener("submit", async e => {
    e.preventDefault(); if (!csrf || mutation || nativeBusy || libraryBusy || previewBusy || kindleState === "not_registered") return;
    const asin = $("native-asin").value; clearNativeResult();
    if (!nativeAsinSupported(asin)) { text("native-feedback", "Enter a 10 or 32 character document identifier using ASCII letters or digits."); return; }
    const g = generation, n = nativeGeneration;
    nativeBusy = true; setBusy(mutation); text("native-feedback", "Reading once with saved device credentials…");
    try {
      const data = await api("/api/connections/registration/progress", { method: "POST", body: JSON.stringify({ asin }) }, g, csrf, () => n === nativeGeneration);
      guard(g); if (n !== nativeGeneration) return;
      renderNativeResult(data, asin); text("native-feedback", "Experimental read completed. No progress was written.");
    } catch (e) {
      if (g === generation && n === nativeGeneration && !(e instanceof StaleRequest)) text("native-feedback", (e.message || "Native progress could not be read.") + (e.safeCode ? " (" + e.safeCode + ")" : "") + (e.status === 429 ? " Wait at least 60 seconds before trying again; no retry will run automatically." : ""));
    } finally {
      if (g === generation && n === nativeGeneration) { nativeBusy = false; setBusy(mutation); }
    }
  });
  function validateMappings(books) {
    if (!Array.isArray(books) || books.length > 100) throw new Error("Use at most 100 mappings.");
    const ids = new Set();
    for (const book of books) {
      if (typeof book.id !== "string" || !book.id.trim() || Array.from(book.id).length > 512 || ids.has(book.id)) throw new Error("Book IDs must be unique, nonblank and at most 512 characters.");
      ids.add(book.id);
      if (typeof book.asin !== "string" || book.asin.length !== 10 || /[^A-Za-z0-9]/.test(book.asin)) throw new Error("Each ASIN must contain exactly 10 letters or digits.");
      if (typeof book.kosync_document !== "string" || !book.kosync_document.length || book.kosync_document.length > 512 || /[^A-Za-z0-9_]/.test(book.kosync_document)) throw new Error("Document IDs must contain 1–512 letters, digits or underscores.");
    }
  }
  function renderMappings() {
    const container = $("mapping-rows"); container.replaceChildren();
    mappingDraft.forEach((book, index) => {
      const row = element("fieldset", "mapping-row", ""); row.append(element("legend", "", "Book " + (index + 1)));
      for (const [key, label] of [["id", "Book ID"], ["asin", "ASIN"], ["kosync_document", "kosync document ID"]]) {
        const input = document.createElement("input"), caption = element("label", "", label);
        input.id = "mapping-" + index + "-" + key; caption.htmlFor = input.id; input.value = book[key]; input.type = "text"; input.autocomplete = "off";
        input.addEventListener("input", () => { book[key] = input.value; }); row.append(caption, input);
      }
      const remove = element("button", "secondary", "Remove book " + (index + 1)); remove.type = "button";
      remove.addEventListener("click", () => { if (mutation) return; mappingDraft.splice(index, 1); renderMappings(); $("mapping-add").focus(); }); row.append(remove); container.append(row);
    });
    setBusy(mutation);
  }
  async function loadMappings(g, reconcile = false) {
    const n = nativeGeneration;
    try {
      const data = await api("/api/mappings", {}, g); guard(g); validateMappings(data.books);
      if (!reconcile) { mappingDraft = data.books.map(book => ({ id: book.id, asin: book.asin, kosync_document: book.kosync_document })); renderMappings(); }
      mappingsLoaded = true; mappingUncertain = false; confirmNativeMappings(data.books, n);
      text("mappings-current", JSON.stringify({ books: data.books }, null, 2));
      text("mappings-message", reconcile ? "Saved list reloaded below. Your draft is unchanged. Compare it before choosing Save again; nothing is retried automatically." : "Mappings loaded. Saving replaces your entire list; an empty list removes all mappings.");
      setBusy(mutation);
    } catch (e) { if (g === generation) { text("mappings-message", "Mappings unavailable: " + e.message + (mappingUncertain ? " Save remains blocked. Reload the saved list before retrying." : "")); setBusy(mutation); } }
  }
  $("mapping-add").addEventListener("click", () => {
    if (!csrf || !mappingsLoaded || mutation || mappingDraft.length >= 100) return;
    mappingDraft.push({ id: "", asin: "", kosync_document: "" }); renderMappings(); $("mapping-rows").lastElementChild.querySelector("input").focus();
  });
  $("mapping-reload").addEventListener("click", () => runMutation("mappings-message", g => loadMappings(g, mappingsLoaded || mappingUncertain)));
  $("mapping-form").addEventListener("submit", e => { e.preventDefault();
    if (!auth || auth.mode !== "oidc" || !auth.mapping_management || !mappingsLoaded || mappingUncertain) return;
    runMutation("mappings-message", async g => {
      validateMappings(mappingDraft);
      const body = JSON.stringify({ books: mappingDraft }), n = nativeGeneration;
      if (new TextEncoder().encode(body).length > 65536) throw new Error("Mappings exceed the 64 KiB request limit. Shorten IDs or use fewer rows.");
      try {
        await api("/api/mappings", { method: "PUT", body }, g); guard(g);
        confirmNativeMappings(JSON.parse(body).books, n);
        text("mappings-current", body); text("mappings-message", "Mappings saved."); await refresh(g); guard(g);
      } catch (e) {
        guard(g);
        if (e.status !== 503) throw e;
        mappingUncertain = true; text("mappings-current", "");
        confirmedNativeMappings = null; observedNativeMappings = []; renderNativeChoices();
        text("mappings-message", "Save outcome is uncertain. Checking the saved list before any retry; your draft is preserved.");
        await loadMappings(g, true); guard(g);
      }
    });
  });
  async function start() {
    auth = null;
    const g = boundary(); show("startup", true); text("startup", "Opening your reading desk…");
    try {
      const data = await api("/api/auth", {}, g); guard(g);
      if (!data || !((data.mode === "legacy" && data.login_path === "" && data.mapping_management === false) || (data.mode === "oidc" && data.login_path === "/auth/oidc/login" && typeof data.mapping_management === "boolean"))) throw new Error("Unsupported authentication metadata.");
      auth = Object.freeze({ mode: data.mode, login_path: data.login_path, mapping_management: data.mapping_management });
      show("login-form", auth.mode === "legacy"); show("legacy-notice", auth.mode === "legacy"); show("sso-login", auth.mode === "oidc");
      text("login-description", auth.mode === "oidc" ? "Sign in with your SSO account to open your private reading desk." : "Sign in with your admin API token to view observations and manage connections.");
      const session = await api("/api/session", {}, g); guard(g); await enter(session, g); guard(g);
    } catch (e) {
      if (g !== generation) return;
      if (auth) signedOut("Session unavailable. Please sign in again.");
      else { boundary(); show("startup", true); text("startup", "Authentication is unavailable. Reload to try again. Sign-in is disabled until the server provides supported authentication metadata."); }
    }
  }
  // Do not retain a private desk (or an Amazon landing code) in back/forward page snapshots.
  window.addEventListener("pagehide", () => boundary());
  window.addEventListener("pageshow", e => { if (e.persisted) start(); });
  start();
})();
