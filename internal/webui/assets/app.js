"use strict";
(() => {
  const $ = id => document.getElementById(id);
  let csrf = null, transaction = null, refreshing = false, mutation = false, registrationGeneration = 0;
  const registrationSavedText = "Device credentials saved. Native progress reading is not implemented. Cloud Reader is separate and is not connected by registration.";
  const show = (id, visible) => { $(id).hidden = !visible; };
  const text = (id, value) => { $(id).textContent = value || ""; };
  function signedOut(message = "") {
    csrf = null; clearRegistrationPending(); $("token").value = "";
    $("cookie").value = ""; $("device-token").value = ""; $("credential").value = "";
    show("startup", false); show("desk", false); show("login", true); text("login-message", message);
  }
  async function api(path, options = {}) {
    const init = { credentials: "same-origin", cache: "no-store", ...options, headers: { ...options.headers } };
    if (init.method && init.method !== "GET") {
      init.headers["Content-Type"] = "application/json";
      if (csrf) init.headers["X-CSRF-Token"] = csrf;
      if (init.body === undefined) init.body = "{}";
    }
    const response = await fetch(path, init);
    let data = {}; try { data = await response.json(); } catch (_) { /* allow empty response */ }
    if (!response.ok) {
      if (response.status === 401 && path !== "/api/login" && path !== "/api/session") signedOut("Your session has ended. Please sign in again.");
      throw new Error(typeof data.error === "string" ? data.error : "Request failed. Please try again.");
    }
    return data;
  }
  async function runMutation(feedback, action) {
    if (mutation) return;
    mutation = true;
    document.querySelectorAll("#desk button, #login button").forEach(b => { b.disabled = true; });
    text(feedback, "Working…");
    try { await action(); } catch (e) { text(feedback, e.message || "Request failed."); }
    finally { mutation = false; document.querySelectorAll("#desk button, #login button").forEach(b => { b.disabled = false; }); }
  }
  async function enter(data) {
    if (!data.csrf_token) throw new Error("Session could not be established.");
    csrf = data.csrf_token; show("startup", false); show("login", false); show("desk", true); await refresh();
  }
  $("login-form").addEventListener("submit", e => {
    e.preventDefault();
    runMutation("login-message", async () => {
      const token = $("token").value; $("token").value = "";
      await enter(await api("/api/login", { method: "POST", body: JSON.stringify({ token }) }));
    });
  });
  $("logout").addEventListener("click", () => runMutation("connections-message", async () => {
    await api("/api/session", { method: "DELETE" }); signedOut("Signed out.");
  }));
  function connection(name, data) {
    const item = data || {};
    text(name + "-state", (item.state || "unknown").replaceAll("_", " "));
    text(name + "-message", item.message || "No connection status available.");
  }
  function registrationStatusText(status) {
    const marketplace = status.marketplace === "de" ? " Amazon.de (Germany)." : status.marketplace === "us" ? " Amazon.com (US)." : "";
    if (status.state === "registered_unverified") return registrationSavedText + marketplace + " Local deletion does not revoke the Amazon device.";
    return status.message || (status.available ? "Experimental registration available. Native progress reading is not implemented. Cloud Reader is separate." : "Native registration is not currently available.");
  }
  async function loadConnections() {
    try {
      const data = await api("/api/connections");
      connection("amazon", data.amazon); connection("kosync", data.kosync);
      const r = data.registration || {};
      text("registration", registrationStatusText(r));
      $("registration-start").hidden = !r.available;
      text("connections-message", "");
    } catch (e) { text("connections-message", "Connections unavailable: " + e.message); }
  }
  function element(tag, className, value) {
    const node = document.createElement(tag); if (className) node.className = className; node.textContent = value; return node;
  }
  function renderBooks(books) {
    const container = $("books"); container.replaceChildren();
    if (!Array.isArray(books) || books.length === 0) { text("books-message", "No books observed yet. Configure explicit ASIN ↔ kosync document mappings in your config to add books."); return; }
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
  async function refresh() {
    if (!csrf || refreshing || document.hidden) return;
    refreshing = true;
    try {
      await Promise.all([loadConnections(), (async () => {
        try { const status = await api("/api/status"); text("poll-status", pollStatusText(status)); }
        catch (e) { text("poll-status", "Status unavailable: " + e.message); }
      })(), (async () => {
        try { const data = await api("/api/books"); renderBooks(data.books); }
        catch (e) { text("books-message", "Books unavailable: " + e.message); }
      })()]);
    } finally { refreshing = false; }
  }
  $("refresh").addEventListener("click", refresh);
  document.addEventListener("visibilitychange", () => { if (!document.hidden) refresh(); });
  setInterval(() => { if (!document.hidden) refresh(); }, 60000);
  $("amazon-form").addEventListener("submit", e => { e.preventDefault(); runMutation("amazon-feedback", async () => {
    const body = { cookie: $("cookie").value, device_session_token: $("device-token").value }; $("cookie").value = ""; $("device-token").value = "";
    await api("/api/connections/amazon", { method: "PUT", body: JSON.stringify(body) }); text("amazon-feedback", "Credentials saved."); await loadConnections();
  }); });
  $("kosync-form").addEventListener("submit", e => { e.preventDefault(); runMutation("kosync-feedback", async () => {
    const credential = $("credential").value; $("credential").value = "";
    const url = $("url").value, username = $("username").value;
    if (new URL(url).protocol !== "https:") throw new Error("Use an HTTPS server URL.");
    const body = { url, username, [$("credential-type").value]: credential };
    await api("/api/connections/kosync", { method: "PUT", body: JSON.stringify(body) }); text("kosync-feedback", "Credentials saved."); await loadConnections();
  }); });
  $("amazon-test-form").addEventListener("submit", e => { e.preventDefault(); runMutation("amazon-feedback", async () => {
    await api("/api/connections/amazon/test", { method: "POST", body: JSON.stringify({ asin: $("asin").value }) }); text("amazon-feedback", "Test completed. See connection status."); await loadConnections();
  }); });
  $("kosync-test").addEventListener("click", () => runMutation("kosync-feedback", async () => { await api("/api/connections/kosync/test", { method: "POST" }); text("kosync-feedback", "Test completed. See connection status."); await loadConnections(); }));
  ["amazon", "kosync"].forEach(name => $(name + "-disconnect").addEventListener("click", () => {
    if (!confirm("Remove local " + name + " credentials? This does not revoke the remote account or session.")) return;
    runMutation(name + "-feedback", async () => { await api("/api/connections/" + name, { method: "DELETE" }); text(name + "-feedback", "Local credentials removed."); await loadConnections(); });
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
  function clearRegistrationPending() {
    registrationGeneration++; transaction = null; $("landing-url").value = "";
    $("registration-link").removeAttribute("href"); show("registration-step", false);
  }
  $("registration-marketplace").addEventListener("change", () => {
    clearRegistrationPending(); text("registration-feedback", "Marketplace changed. Start a new registration for the selected marketplace.");
  });
  $("registration-start").addEventListener("submit", e => { e.preventDefault(); runMutation("registration-feedback", async () => {
    clearRegistrationPending();
    const marketplace = $("registration-marketplace").value, generation = registrationGeneration;
    registrationProfile(marketplace);
    const data = await api("/api/amazon/registration/start", { method: "POST", body: JSON.stringify({ confirm_device_registration: true, marketplace }) });
    if (generation !== registrationGeneration || marketplace !== $("registration-marketplace").value) throw new Error("Marketplace changed. Start a new registration.");
    const url = registrationLoginURL(data.login_url, marketplace);
    if (!data.transaction_id || data.marketplace !== marketplace) throw new Error("Registration could not be started for the selected marketplace.");
    transaction = Object.freeze({ id: data.transaction_id, marketplace }); $("registration-link").href = url.href; show("registration-step", true); text("registration-feedback", "Open " + registrationProfile(marketplace).label + " sign-in to continue.");
  }); });
  $("registration-complete").addEventListener("submit", e => { e.preventDefault(); runMutation("registration-feedback", async () => {
    const landing = $("landing-url").value, pending = transaction; clearRegistrationPending();
    if (!pending || pending.marketplace !== $("registration-marketplace").value) throw new Error("Start a new registration for the selected marketplace first.");
    await api("/api/amazon/registration/complete", { method: "POST", body: JSON.stringify({ transaction_id: pending.id, landing_url: landing }) });
    text("registration-feedback", registrationSavedText); await loadConnections();
  }); });
  $("registration-delete").addEventListener("click", () => {
    if (!confirm("Remove local native credentials? This does not deregister the device on Amazon.")) return;
    runMutation("registration-feedback", async () => { await api("/api/amazon/registration", { method: "DELETE" }); clearRegistrationPending(); text("registration-feedback", "Local credentials removed. Use Amazon device management for remote revocation."); await loadConnections(); });
  });
  api("/api/session").then(enter).catch(() => signedOut());
})();
