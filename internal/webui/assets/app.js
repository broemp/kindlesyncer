"use strict";
(() => {
  const $ = id => document.getElementById(id);
  const show = (id, visible) => { $(id).hidden = !visible; };
  const text = (id, value) => { $(id).textContent = value || ""; };
  let auth = null, csrf = null, generation = 0, transaction = null, registrationGeneration = 0;
  let refreshing = false, sessionSnapshot = null, mutation = false, mappingDraft = [], mappingsLoaded = false, mappingUncertain = false;
  // Credential generation changes only at native/auth boundaries, not when choosing or reading a book.
  let nativeGeneration = 0, nativeBusy = false, libraryBusy = false;
  let libraryBooks = [], confirmedNativeMappings = null, observedNativeMappings = [], nativeChoices = [];
  const registrationSavedText = "Device credentials saved. A manual experimental read probe is available; native progress access is not verified by registration. Automatic sync, conversion and writes are not implemented. Cloud Reader is separate and is not connected by registration.";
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
    generation++; csrf = null; refreshing = false; sessionSnapshot = null; mutation = false;
    clearRegistrationPending();
    ["token", "cookie", "device-token", "credential", "url", "username", "asin"].forEach(id => { $(id).value = ""; });
    $("credential-type").value = "password"; $("registration-marketplace").value = "de";
    $("registration-consent").checked = false;
    ["identity-issuer", "identity-subject", "connections-message", "amazon-state", "amazon-message", "amazon-feedback", "kosync-state", "kosync-message", "kosync-feedback", "registration", "registration-feedback", "books-message", "poll-status", "mappings-message", "mappings-current"].forEach(id => text(id, ""));
    $("identity").open = false; $("books").replaceChildren(); $("mapping-rows").replaceChildren();
    mappingDraft = []; mappingsLoaded = false; mappingUncertain = false;
    show("identity", false); show("mappings", false); show("desk", false); show("login", false);
    setBusy(false);
    return generation;
  }
  function signedOut(message = "") {
    boundary(); show("startup", false); show("login", !!auth); text("login-message", message);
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
    if (!response.ok) {
      if (response.status === 401 && path !== "/api/login" && path !== "/api/auth") {
        signedOut("Your session has ended. Please sign in again."); throw new StaleRequest();
      }
      const error = new Error(typeof data.error === "string" ? data.error : "Request failed. Please try again.");
      error.status = response.status;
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
    const nativeWorking = nativeBusy || libraryBusy;
    $("native-probe-button").disabled = busy || nativeWorking;
    $("native-library-load").disabled = busy || nativeWorking;
    $("native-library-raw-capture").disabled = busy || nativeWorking;
    $("native-asin").disabled = busy || nativeWorking;
    $("native-book").disabled = busy || nativeWorking || nativeChoices.length === 0;
    $("native-probe-form").setAttribute("aria-busy", String(nativeBusy));
    $("native-library-controls").setAttribute("aria-busy", String(libraryBusy));
    $("mapping-save").disabled = busy || !mappingsLoaded || mappingUncertain;
    $("mapping-add").disabled = busy || !mappingsLoaded || mappingDraft.length >= 100;
  }
  async function runMutation(feedback, action, g = generation) {
    if (mutation) return;
    mutation = true; setBusy(true); text(feedback, "Working…");
    try { await action(g); guard(g); }
    catch (e) { if (g === generation && !(e instanceof StaleRequest)) text(feedback, e.message || "Request failed."); }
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
    const item = data || {};
    text(name + "-state", (item.state || "unknown").replaceAll("_", " "));
    text(name + "-message", item.message || "No connection status available.");
  }
  function registrationStatusText(status) {
    const marketplace = status.marketplace === "de" ? " Amazon.de (Germany)." : status.marketplace === "us" ? " Amazon.com (US)." : "";
    if (status.state === "registered_unverified") return registrationSavedText + marketplace + " Local deletion does not revoke the Amazon device.";
    return status.message || (status.available ? "Experimental registration available. A manual experimental read probe is available; automatic sync, conversion and writes are not implemented. Cloud Reader is separate." : "Native registration is not currently available.");
  }
  async function loadConnections(g) {
    try {
      const data = await api("/api/connections", {}, g); guard(g);
      connection("amazon", data.amazon); connection("kosync", data.kosync);
      const r = data.registration || {};
      text("registration", registrationStatusText(r)); $("registration-start").hidden = !r.available; text("connections-message", "");
    } catch (e) { if (g === generation) text("connections-message", "Connections unavailable: " + e.message); }
  }
  function element(tag, className, value) {
    const node = document.createElement(tag); if (className) node.className = className; node.textContent = value; return node;
  }
  function renderBooks(books) {
    const container = $("books"); container.replaceChildren();
    if (!Array.isArray(books) || books.length === 0) { text("books-message", auth.mapping_management ? "No books observed yet. Add explicit ASIN ↔ kosync document mappings below." : "No books observed yet. Configure explicit ASIN ↔ kosync document mappings in your config to add books."); return; }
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
  $("amazon-form").addEventListener("submit", e => { e.preventDefault(); runMutation("amazon-feedback", async g => {
    const body = { cookie: $("cookie").value, device_session_token: $("device-token").value }; $("cookie").value = ""; $("device-token").value = "";
    await api("/api/connections/amazon", { method: "PUT", body: JSON.stringify(body) }, g); guard(g); text("amazon-feedback", "Credentials saved."); await loadConnections(g); guard(g);
  }); });
  $("kosync-form").addEventListener("submit", e => { e.preventDefault(); runMutation("kosync-feedback", async g => {
    const credential = $("credential").value; $("credential").value = "";
    const url = $("url").value, username = $("username").value;
    if (new URL(url).protocol !== "https:") throw new Error("Use an HTTPS server URL.");
    const body = { url, username, [$("credential-type").value]: credential };
    await api("/api/connections/kosync", { method: "PUT", body: JSON.stringify(body) }, g); guard(g); text("kosync-feedback", "Credentials saved."); await loadConnections(g); guard(g);
  }); });
  $("amazon-test-form").addEventListener("submit", e => { e.preventDefault(); runMutation("amazon-feedback", async g => {
    await api("/api/connections/amazon/test", { method: "POST", body: JSON.stringify({ asin: $("asin").value }) }, g); guard(g); text("amazon-feedback", "Test completed. See connection status."); await loadConnections(g); guard(g);
  }); });
  $("kosync-test").addEventListener("click", () => runMutation("kosync-feedback", async g => {
    await api("/api/connections/kosync/test", { method: "POST" }, g); guard(g); text("kosync-feedback", "Test completed. See connection status."); await loadConnections(g); guard(g);
  }));
  ["amazon", "kosync"].forEach(name => $(name + "-disconnect").addEventListener("click", () => {
    if (!confirm("Remove local " + name + " credentials? This does not revoke the remote account or session.")) return;
    runMutation(name + "-feedback", async g => { await api("/api/connections/" + name, { method: "DELETE" }, g); guard(g); text(name + "-feedback", "Local credentials removed."); await loadConnections(g); guard(g); });
  }));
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
    const data = await api("/api/amazon/registration/start", { method: "POST", body: JSON.stringify({ confirm_device_registration: true, marketplace }) }, g); guard(g);
    if (r !== registrationGeneration || marketplace !== $("registration-marketplace").value) throw new Error("Marketplace changed. Start a new registration.");
    const url = registrationLoginURL(data.login_url, marketplace);
    if (typeof data.transaction_id !== "string" || !data.transaction_id || data.marketplace !== marketplace) throw new Error("Registration could not be started for the selected marketplace.");
    transaction = Object.freeze({ id: data.transaction_id, marketplace }); $("registration-link").href = url.href; show("registration-step", true); text("registration-feedback", "Open " + registrationProfile(marketplace).label + " sign-in to continue.");
  }); });
  $("registration-complete").addEventListener("submit", e => { e.preventDefault(); runMutation("registration-feedback", async g => {
    const landing = $("landing-url").value, pending = transaction; clearRegistrationPending();
    if (!pending || pending.marketplace !== $("registration-marketplace").value) throw new Error("Start a new registration for the selected marketplace first.");
    const r = registrationGeneration;
    await api("/api/amazon/registration/complete", { method: "POST", body: JSON.stringify({ transaction_id: pending.id, landing_url: landing }) }, g); guard(g);
    if (r !== registrationGeneration) return;
    clearNativeProbe(); text("registration-feedback", registrationSavedText); await loadConnections(g); guard(g);
  }); });
  $("registration-delete").addEventListener("click", () => {
    if (!confirm("Remove local native credentials? This does not deregister the device on Amazon.")) return;
    runMutation("registration-feedback", async g => { clearRegistrationPending(); await api("/api/amazon/registration", { method: "DELETE" }, g); guard(g); text("registration-feedback", "Local credentials removed. Use Amazon device management for remote revocation."); await loadConnections(g); guard(g); });
  });
  function clearNativeResult() {
    show("native-result", false);
    ["native-result-asin", "native-location", "native-location-kind", "native-content-type", "native-record-type", "native-creation-time", "native-observed-at", "native-feedback"].forEach(id => text(id, ""));
  }
  function clearNativeProbe() {
    nativeGeneration++; nativeBusy = false; libraryBusy = false;
    confirmedNativeMappings = null; observedNativeMappings = []; clearNativeLibrary();
    $("native-asin").value = ""; clearNativeResult(); setBusy(mutation);
  }
  function nativeAsinSupported(asin) { return typeof asin === "string" && (asin.length === 10 || asin.length === 32) && !/[^A-Za-z0-9]/.test(asin); }
  function mappingChoices(books) {
    return Array.isArray(books) ? books.filter(book => book && typeof book.asin === "string" && typeof book.id === "string").map(book => ({ asin: book.asin, title: book.id })) : [];
  }
  function renderNativeChoices() {
    const select = $("native-book"), placeholder = element("option", "", "Choose a saved mapping or Amazon document…");
    placeholder.value = ""; select.replaceChildren(placeholder); nativeChoices = [];
    const sources = [["Saved mappings (server-confirmed)", confirmedNativeMappings === null ? observedNativeMappings : confirmedNativeMappings], ["Amazon documents (first batch, incomplete)", libraryBooks]];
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
    select.value = ""; text("native-selection", "");
    text("native-mappings-note", (confirmedNativeMappings === null ? observedNativeMappings : confirmedNativeMappings).length ? "Saved mappings come only from this session’s server-confirmed books, not unsaved edits. A mapping does not establish PDOC compatibility." : "No saved mappings received for this account. Load Amazon documents or enter a PDOC ASIN manually.");
    setBusy(mutation);
  }
  function clearNativeLibrary() {
    $("native-library-raw-capture").checked = false;
    libraryBooks = []; text("native-library-feedback", ""); text("native-library-observed", "");
    $("native-library-books").replaceChildren(); $("native-library-details").open = false; show("native-library-details", false); renderNativeChoices();
  }
  $("native-book").addEventListener("change", () => {
    if (!csrf || mutation || nativeBusy || libraryBusy) return;
    const book = nativeChoices.find((_, index) => String(index) === $("native-book").value);
    if (!book || !nativeAsinSupported(book.asin)) return;
    $("native-asin").value = book.asin; clearNativeResult();
    text("native-selection", book.source + ": " + (book.title || "Untitled document") + " — ASIN: " + book.asin + ". Selected only; use Read native progress to make a request.");
  });
  $("native-asin").addEventListener("input", () => {
    if (nativeBusy || libraryBusy || mutation) return;
    $("native-book").value = ""; text("native-selection", ""); clearNativeResult();
  });
  $("native-library-load").addEventListener("click", async () => {
    if (!csrf || mutation || nativeBusy || libraryBusy) return;
    const rawConsent = $("native-library-raw-capture").checked;
    const g = generation, n = nativeGeneration; clearNativeLibrary();
    libraryBusy = true; setBusy(mutation); text("native-library-feedback", "Loading one experimental Amazon document batch…");
    try {
      const data = await api("/api/connections/registration/library", { method: "POST", body: rawConsent ? '{"debug_raw":true}' : "{}" }, g, csrf, () => n === nativeGeneration);
      guard(g); if (n !== nativeGeneration) return;
      if (!data || data.source !== "amazon_website" || data.experimental !== true || data.complete !== false || !Array.isArray(data.books) || !data.books.every(book => book && typeof book.asin === "string" && typeof book.title === "string") || typeof data.observed_at !== "string" || !data.observed_at) throw new Error("Amazon document response was not supported.");
      libraryBooks = data.books.map(book => ({ asin: book.asin, title: book.title })); renderNativeChoices();
      libraryBooks.forEach(book => $("native-library-books").append(element("li", "", (book.title || "Untitled document") + " — ASIN: " + book.asin + (nativeAsinSupported(book.asin) ? "" : " — Unsupported identifier format; selection disabled."))));
      text("native-library-observed", "Observed at (server): " + data.observed_at);
      show("native-library-details", libraryBooks.length > 0);
      text("native-library-feedback", libraryBooks.length ? "Experimental first batch only — incomplete. Progress compatibility is experimental and unverified. Select a document to fill the ASIN/PDOC ID; no progress is read automatically." : "No documents were returned by this method. This is not proof your Amazon library is empty. Experimental first batch only — incomplete; progress compatibility is experimental and unverified.");
    } catch (e) {
      if (g === generation && n === nativeGeneration && !(e instanceof StaleRequest)) text("native-library-feedback", "Amazon documents could not be loaded: " + (e.message || "Request failed.") + (libraryErrorCodes.has(e.libraryCode) ? " (" + e.libraryCode + (libraryDiagnosticStages.has(e.libraryStage) ? ", " + e.libraryStage : "") + (e.libraryCode === "native_library_unsupported_response" && e.libraryStage === "catalog_schema" && libraryDiagnosticReasons.has(e.libraryReason) ? ", " + e.libraryReason : "") + ")" : "") + " This is a load failure, not an empty library.");
    } finally {
      if (g === generation && n === nativeGeneration) { libraryBusy = false; setBusy(mutation); }
    }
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
    e.preventDefault(); if (!csrf || mutation || nativeBusy || libraryBusy) return;
    const asin = $("native-asin").value; clearNativeResult();
    if (!nativeAsinSupported(asin)) { text("native-feedback", "Enter a 10 or 32 character document identifier using ASCII letters or digits."); return; }
    const g = generation, n = nativeGeneration;
    nativeBusy = true; setBusy(mutation); text("native-feedback", "Reading once with saved device credentials…");
    try {
      const data = await api("/api/connections/registration/progress", { method: "POST", body: JSON.stringify({ asin }) }, g, csrf, () => n === nativeGeneration);
      guard(g); if (n !== nativeGeneration) return;
      renderNativeResult(data, asin); text("native-feedback", "Experimental read completed. No progress was written.");
    } catch (e) {
      if (g === generation && n === nativeGeneration && !(e instanceof StaleRequest)) text("native-feedback", e.message || "Native progress could not be read.");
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
