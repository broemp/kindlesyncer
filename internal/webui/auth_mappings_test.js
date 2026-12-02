"use strict";
const assert = require("node:assert/strict");
const { app, reply, deferred, flush, source, html } = require("./test_harness.js");
const book = (id = "book-A") => ({ id, asin: "B000000000", kosync_document: "doc_1" });
const count = (ui, method, path) => ui.calls.filter(call => call.method === method && call.path === path).length;
async function loginB(ui) {
  ui.setSession({ csrf_token: "csrf-B" }); ui.get("token").value = "dummy-admin-B"; await ui.submit("login-form");
  assert.equal(ui.get("desk").hidden, false);
}
function assertCleared(ui) {
  for (const id of ["token", "cookie", "device-token", "credential", "url", "username", "asin", "landing-url", "native-asin"]) assert.equal(ui.get(id).value, "", id + " cleared");
  for (const id of ["identity-issuer", "identity-subject", "amazon-message", "kosync-message", "amazon-feedback", "kosync-feedback", "registration", "registration-feedback", "poll-status", "mappings-current"]) assert.equal(ui.get(id).textContent, "", id + " cleared");
  assert.equal(ui.get("native-library-books").textContent, ""); assert.equal(ui.get("native-library-feedback").textContent, ""); assert.equal(ui.get("native-library-observed").textContent, "");
  assert.equal(ui.get("native-library-controls")["aria-busy"], "false"); assert.equal(ui.get("native-book").descendants().filter(node => node.tagName === "option").length, 1);
  assert.equal(ui.get("native-result").hidden, true); assert.equal(ui.get("native-probe-form")["aria-busy"], "false");
  for (const id of ["native-location", "native-creation-time", "native-observed-at", "native-feedback"]) assert.equal(ui.get(id).textContent, "", id + " cleared");
  assert.equal(ui.rows().length, 0); assert.equal(ui.get("books").children.length, 0);
  assert.equal(ui.get("registration-link").href, undefined); assert.equal(ui.get("registration-step").hidden, true);
  assert.equal(ui.get("registration-consent").checked, false); assert.equal(ui.get("registration-marketplace").value, "de");
  assert.equal(ui.get("credential-type").value, "password"); assert.equal(ui.get("identity").hidden, true); assert.equal(ui.get("identity").open, false);
}
async function authTests() {
  const legacy = await app({ routes: { "GET /api/session": reply({ error: "not signed in" }, 401) } });
  assert.equal(legacy.get("login").hidden, false); assert.equal(legacy.get("login-form").hidden, false); assert.equal(legacy.get("sso-login").hidden, true);
  legacy.get("token").value = "dummy-admin"; await legacy.submit("login-form");
  assert.equal(legacy.get("desk").hidden, false); assert.equal(legacy.get("token").value, "");
  assert.equal(legacy.get("mappings").hidden, true); assert.equal(count(legacy, "GET", "/api/mappings"), 0);
  await legacy.submit("mapping-form"); assert.equal(count(legacy, "PUT", "/api/mappings"), 0);
  assert.deepEqual(legacy.calls.find(call => call.path === "/api/login").body, { token: "dummy-admin" });
  await legacy.fire("logout"); assert.match(legacy.get("login-message").textContent, /Signed out/); assertCleared(legacy);

  const oidc = await app({ mode: "oidc", routes: { "GET /api/session": reply({}, 401) } });
  assert.equal(oidc.get("login-form").hidden, true); assert.equal(oidc.get("sso-login").hidden, false);
  await oidc.submit("login-form"); assert.equal(count(oidc, "POST", "/api/login"), 0);
  await oidc.fire("sso-login"); assert.deepEqual(oidc.navigations, ["/auth/oidc/login"]);
  for (const metadata of [{ mode: "unknown" }, { mode: "oidc", login_url: "/auth/oidc/login", mapping_management: true }, { mode: "oidc", login_path: "https://evil.example", mapping_management: true }, { mode: "oidc", login_path: "/auth/oidc/login?return=evil", mapping_management: true }, { mode: "legacy", login_path: "", mapping_management: true }, null]) {
    const ui = await app({ routes: { "GET /api/auth": reply(metadata) } });
    assert.equal(ui.get("login").hidden, true); assert.equal(ui.get("desk").hidden, true); assert.match(ui.get("startup").textContent, /Sign-in is disabled/);
    assert.equal(count(ui, "GET", "/api/session"), 0); await ui.submit("login-form"); assert.equal(count(ui, "POST", "/api/login"), 0);
  }
  for (const result of [reply({}, 503), reply({}, 401), () => Promise.reject(new Error("offline"))]) {
    const ui = await app({ routes: { "GET /api/auth": result } }); assert.match(ui.get("startup").textContent, /Sign-in is disabled/); assert.equal(ui.get("login").hidden, true);
  }
  for (const session of [reply({}, 500), () => Promise.reject(new Error("offline")), reply({}), reply({ csrf_token: "bad", mode: "legacy" }), reply({ csrf_token: "bad", mode: "oidc", identity: { issuer: "issuer" } })]) {
    const ui = await app({ mode: "oidc", routes: { "GET /api/session": session } }); assert.equal(ui.get("desk").hidden, true); assert.equal(ui.get("login").hidden, false); assert.equal(ui.get("login-form").hidden, true); assert.equal(ui.get("identity-subject").textContent, "");
  }
  const malicious = '<img src=x onerror="throw 1"> & <script>throw 2</script>';
  const identity = await app({ mode: "oidc", session: { csrf_token: "dummy-csrf", mode: "oidc", identity: { issuer: malicious, subject: malicious } } });
  for (const id of ["identity-issuer", "identity-subject"]) { assert.equal(identity.get(id).textContent, malicious); assert.equal(identity.get(id).children.length, 0); }
  await identity.fire("logout"); assertCleared(identity); assert.match(identity.get("login-message").textContent, /Signed out locally.*SSO session is still active/);
  const noCapability = await app({ mode: "oidc", routes: { "GET /api/auth": reply({ mode: "oidc", login_path: "/auth/oidc/login", mapping_management: false }) } });
  assert.equal(noCapability.get("mappings").hidden, true); assert.equal(count(noCapability, "GET", "/api/mappings"), 0);
  for (const [status, expected] of [[{ poller_alive: true }, "Observing on schedule."], [{ poller_alive: true, polling: true }, "Checking providers."], [{ poller_alive: false }, "Poller is not running."], [{ poller_alive: false, polling: true }, "Poller is not running."], [{ poller_alive: true, polling: true, last_poll_error: "offline" }, "Polling error: offline"]]) {
    const ui = await app({ routes: { "GET /api/status": reply(status) } }); assert.equal(ui.get("poll-status").textContent, expected);
  }
  const failedLogin = await app({ routes: { "GET /api/session": reply({}, 401), "POST /api/login": reply({ error: "Invalid token" }, 401) } });
  failedLogin.get("token").value = "dummy-invalid"; await failedLogin.submit("login-form"); assert.equal(failedLogin.get("token").value, ""); assert.match(failedLogin.get("login-message").textContent, /Invalid token/); assert.equal(failedLogin.get("login-form").querySelector("button").disabled, false);
  assert.ok(!/localStorage|sessionStorage|indexedDB|document\.cookie|innerHTML/.test(source), "no browser persistence or HTML injection sink");
  assert.match(html, /id="identity"[^>]*hidden/); assert.match(html, /<label for="landing-url">/);
}
async function isolationTests() {
  // Test both late success and every error path. Logout remains usable while mutations run.
  for (const outcome of ["success", "401", "error", "network", "json"]) {
    for (const path of ["/api/session", "/api/books", "/api/status", "/api/connections"]) {
      const ui = await app(); const pending = deferred(); ui.enqueue("GET " + path, () => pending.promise); await ui.fire("refresh");
      ui.get("cookie").value = "old-cookie"; ui.get("url").value = "https://old-provider.example"; ui.get("username").value = "old-user";
      await ui.fire("logout"); assertCleared(ui); await loginB(ui);
      const before = [ui.get("books").textContent, ui.get("books-message").textContent, ui.get("poll-status").textContent, ui.get("connections-message").textContent];
      if (outcome === "network") pending.reject(new Error("OLD A NETWORK ERROR"));
      else if (outcome === "json") pending.resolve({ ok: true, status: 200, json: async () => { throw new Error("OLD JSON ERROR"); } });
      else pending.resolve(reply({ books: [book("OLD-A-BOOK")], last_poll_error: "OLD-A-ERROR", amazon: { message: "OLD-A-CONNECTION" }, error: "OLD A ERROR" }, outcome === "401" ? 401 : outcome === "error" ? 500 : 200));
      await flush();
      assert.equal(ui.get("desk").hidden, false, path + " late " + outcome + " must not sign B out");
      assert.deepEqual([ui.get("books").textContent, ui.get("books-message").textContent, ui.get("poll-status").textContent, ui.get("connections-message").textContent], before);
      assert.equal(ui.get("refresh").disabled, false);
      await ui.fire("kosync-test"); assert.equal(ui.calls.at(-2).init.headers["X-CSRF-Token"], "csrf-B");
    }
  }
  for (const [form, route, event] of [["amazon-form", "PUT /api/connections/amazon", "submit"], ["kosync-form", "PUT /api/connections/kosync", "submit"], ["amazon-test-form", "POST /api/connections/amazon/test", "submit"], ["kosync-test", "POST /api/connections/kosync/test", "click"], ["amazon-disconnect", "DELETE /api/connections/amazon", "click"], ["registration-start", "POST /api/amazon/registration/start", "submit"], ["registration-complete", "POST /api/amazon/registration/complete", "submit"], ["registration-delete", "DELETE /api/amazon/registration", "click"]]) {
    for (const outcome of ["success", "401", "network"]) {
      const ui = await app(); ui.get("registration-consent").checked = true;
      if (form === "registration-complete") await ui.submit("registration-start");
      const pending = deferred(); ui.enqueue(route, () => pending.promise);
      ui.get("cookie").value = "A-secret"; ui.get("device-token").value = "A-token"; ui.get("credential").value = "A-password"; ui.get("url").value = "https://provider.example"; ui.get("username").value = "A-user"; ui.get("landing-url").value = "https://www.amazon.de/ap/maplanding?synthetic=1";
      await ui.fire(form, event); assert.equal(ui.get("refresh").disabled, true); assert.equal(ui.get("logout").disabled, false);
      await ui.fire("logout"); assertCleared(ui); await loginB(ui);
      const calls = ui.calls.length;
      if (outcome === "network") pending.reject(new Error("OLD MUTATION ERROR"));
      else pending.resolve(reply({ transaction_id: "OLD-A-TRANSACTION", marketplace: "de", login_url: "https://www.amazon.de/ap/signin?synthetic=old", error: "OLD MUTATION ERROR" }, outcome === "401" ? 401 : 200));
      await flush(); assert.equal(ui.get("desk").hidden, false); assert.equal(ui.get("registration-link").href, undefined); assert.equal(ui.calls.length, calls, "stale mutation cannot chain a new B request");
      for (const id of ["amazon-feedback", "kosync-feedback", "registration-feedback"]) assert.equal(ui.get(id).textContent, "");
      assert.equal(ui.get("refresh").disabled, false);
    }
  }
  // Stale finally must not unlock B's current mutation.
  const ui = await app(); const a = deferred(), b = deferred(); ui.enqueue("POST /api/connections/kosync/test", () => a.promise); await ui.fire("kosync-test");
  await ui.fire("logout"); await loginB(ui); ui.enqueue("POST /api/connections/kosync/test", () => b.promise); await ui.fire("kosync-test");
  a.reject(new Error("OLD")); await flush(); assert.equal(ui.get("refresh").disabled, true); assert.equal(ui.get("kosync-feedback").textContent, "Working…");
  b.resolve(reply({})); await flush(); assert.equal(ui.get("refresh").disabled, false);
  // A cookie/account rotation discovered on visibility change clears the entire old account,
  // even when an earlier session check or provider response is still pending.
  for (const path of ["/api/session", "/api/books", "/api/mappings"]) {
    for (const outcome of ["success", "401", "network"]) {
      const switched = await app({ mode: "oidc", books: [book()] }); const old = deferred();
      if (path === "/api/mappings") { switched.enqueue("PUT /api/mappings", () => old.promise); await switched.submit("mapping-form"); }
      else { switched.enqueue("GET " + path, () => old.promise); await switched.fire("refresh"); }
      switched.get("registration-consent").checked = true; switched.get("cookie").value = "A-cookie";
      switched.setSession({ csrf_token: "csrf-B", mode: "oidc", identity: { issuer: "https://issuer.example", subject: "subject-B" } });
      switched.enqueue("GET /api/mappings", reply({ books: [book("B-mapping")] }));
      switched.document.events.visibilitychange(); await flush();
      assert.equal(switched.get("identity-subject").textContent, "subject-B"); assert.equal(switched.get("cookie").value, ""); assert.equal(switched.get("registration-consent").checked, false); assert.equal(switched.get("mapping-0-id").value, "B-mapping");
      if (outcome === "network") old.reject(new Error("A session error")); else old.resolve(reply({ csrf_token: "csrf-A", mode: "oidc", identity: { issuer: "https://issuer.example", subject: "subject-A" }, books: [book("A-mapping")] }, outcome === "401" ? 401 : 200));
      await flush(); assert.equal(switched.get("identity-subject").textContent, "subject-B"); assert.equal(switched.get("mapping-0-id").value, "B-mapping"); assert.equal(switched.get("desk").hidden, false); assert.equal(switched.get("refresh").disabled, false);
    }
  }
  // Page snapshots drop private state and restored pages rediscover metadata, fail closed.
  const restored = await app({ mode: "oidc", books: [book()] }); restored.get("credential").value = "old-secret"; restored.windowEvents.pagehide(); assertCleared(restored);
  restored.setSession({ csrf_token: "csrf-B", mode: "oidc", identity: { issuer: "https://issuer.example", subject: "subject-B" } }); restored.windowEvents.pageshow({ persisted: true }); await flush(); assert.equal(restored.get("identity-subject").textContent, "subject-B");
  restored.windowEvents.pagehide(); restored.enqueue("GET /api/auth", reply({ mode: "unknown" })); restored.windowEvents.pageshow({ persisted: true }); await flush(); assert.equal(restored.get("login").hidden, true); assert.match(restored.get("startup").textContent, /Sign-in is disabled/);
  // Unchanged session checks must not erase unsaved drafts.
  const unchanged = await app({ mode: "oidc", books: [book()] }); await unchanged.input(0, "id", "unsaved"); await unchanged.fire("refresh"); assert.equal(unchanged.get("mapping-0-id").value, "unsaved");
  // Revalidation failures fail closed as well; no previous identity/draft survives them.
  for (const result of [reply({}, 503), () => Promise.reject(new Error("offline")), reply({ csrf_token: "bad", mode: "oidc", identity: {} })]) {
    const invalidSession = await app({ mode: "oidc", books: [book()] }); invalidSession.get("url").value = "https://old.example"; invalidSession.enqueue("GET /api/session", result); await invalidSession.fire("refresh"); assertCleared(invalidSession); assert.equal(invalidSession.get("desk").hidden, true); assert.equal(invalidSession.get("login-form").hidden, true);
  }
  // Current 401 clears identity, drafts, provider inputs and native transaction together.
  const expired = await app({ mode: "oidc", books: [book()] }); expired.get("registration-consent").checked = true; await expired.submit("registration-start"); expired.get("credential").value = "secret";
  expired.enqueue("GET /api/status", reply({}, 401)); await expired.fire("refresh"); assertCleared(expired); assert.equal(expired.get("desk").hidden, true);
  await expired.submit("registration-complete"); assert.equal(expired.completions().length, 0);
}
async function mappingTests() {
  const ui = await app({ mode: "oidc", books: [book()] }); assert.equal(ui.rows().length, 1); assert.equal(ui.get("mapping-save").disabled, false);
  await ui.fire("mapping-add"); assert.equal(ui.rows().length, 2); assert.equal(ui.document.activeElement.id, "mapping-1-id");
  await ui.input(1, "id", "book-B"); await ui.input(1, "asin", "0123456789"); await ui.input(1, "kosync_document", "doc_B"); await ui.submit("mapping-form");
  let puts = ui.calls.filter(call => call.method === "PUT" && call.path === "/api/mappings");
  assert.deepEqual(puts[0].body, { books: [book(), { id: "book-B", asin: "0123456789", kosync_document: "doc_B" }] });
  assert.equal(puts[0].init.headers["X-CSRF-Token"], "csrf-A"); assert.equal(puts[0].init.headers.Origin, "https://desk.example"); assert.equal(puts[0].init.headers["Content-Type"], "application/json"); assert.equal(puts[0].init.credentials, "same-origin");
  ui.rows()[0].children.at(-1).events.click(); await flush(); assert.equal(ui.rows().length, 1); assert.equal(ui.get("mapping-0-id").value, "book-B");
  ui.rows()[0].children.at(-1).events.click(); await flush(); await ui.submit("mapping-form");
  assert.deepEqual(ui.calls.filter(call => call.method === "PUT" && call.path === "/api/mappings").at(-1).body, { books: [] });
  for (const [key, value, message] of [["id", " ", /Book IDs/], ["id", "a".repeat(513), /512/], ["asin", "B00000000!", /ASIN/], ["asin", "B000000000\n", /ASIN/], ["kosync_document", "doc\n", /Document/], ["kosync_document", "bad-doc", /Document/], ["kosync_document", "a".repeat(513), /Document/], ["kosync_document", "", /Document/]]) {
    const invalid = await app({ mode: "oidc", books: [book()] }); await invalid.input(0, key, value); await invalid.submit("mapping-form"); assert.equal(count(invalid, "PUT", "/api/mappings"), 0); assert.match(invalid.get("mappings-message").textContent, message);
  }
  const duplicate = await app({ mode: "oidc", books: [book("one"), book("two")] }); await duplicate.input(1, "id", "one"); await duplicate.submit("mapping-form"); assert.equal(count(duplicate, "PUT", "/api/mappings"), 0);
  const unicode = await app({ mode: "oidc", books: [book()] }); await unicode.input(0, "id", "📚".repeat(512)); await unicode.submit("mapping-form"); assert.equal(count(unicode, "PUT", "/api/mappings"), 1, "IDs count Unicode code points, not UTF-16 code units");
  const longestDoc = await app({ mode: "oidc", books: [{ ...book(), kosync_document: "d".repeat(512) }] }); await longestDoc.submit("mapping-form"); assert.equal(count(longestDoc, "PUT", "/api/mappings"), 1);
  const tooMany = await app({ mode: "oidc", books: Array.from({ length: 101 }, (_, i) => book("book" + i)) }); assert.equal(tooMany.get("mapping-save").disabled, true); assert.match(tooMany.get("mappings-message").textContent, /at most 100/);
  const max = await app({ mode: "oidc", books: Array.from({ length: 100 }, (_, i) => book("book" + i)) }); assert.equal(max.get("mapping-add").disabled, true); await max.fire("mapping-add"); assert.equal(max.rows().length, 100); await max.submit("mapping-form"); assert.equal(count(max, "PUT", "/api/mappings"), 1);
  const oversized = await app({ mode: "oidc", books: Array.from({ length: 100 }, (_, i) => ({ ...book(String(i)), id: String(i) + "z".repeat(500), kosync_document: "d".repeat(512) })) }); await oversized.submit("mapping-form"); assert.equal(count(oversized, "PUT", "/api/mappings"), 0); assert.match(oversized.get("mappings-message").textContent, /64 KiB/);
  // Both post-commit and pre-commit 503 are reconciled by GET without overwriting draft or auto PUT.
  for (const committed of [true, false]) {
    const uncertain = await app({ mode: "oidc", books: [book()] }); await uncertain.input(0, "id", "draft-B");
    uncertain.enqueue("PUT /api/mappings", reply({ error: "storage unavailable" }, 503)); uncertain.enqueue("GET /api/mappings", reply({ books: [book(committed ? "draft-B" : "book-A")] }));
    await uncertain.submit("mapping-form"); assert.equal(count(uncertain, "PUT", "/api/mappings"), 1); assert.equal(uncertain.get("mapping-0-id").value, "draft-B"); assert.match(uncertain.get("mappings-message").textContent, /draft is unchanged/); assert.match(uncertain.get("mappings-current").textContent, committed ? /draft-B/ : /book-A/);
    assert.deepEqual(uncertain.calls.filter(call => call.path === "/api/mappings").map(call => call.method), ["GET", "PUT", "GET"]);
  }
  const blocked = await app({ mode: "oidc", books: [book()] }); await blocked.input(0, "id", "keep-draft"); blocked.enqueue("PUT /api/mappings", reply({}, 503)); blocked.enqueue("GET /api/mappings", reply({}, 503)); await blocked.submit("mapping-form");
  assert.equal(blocked.get("mapping-save").disabled, true); assert.equal(blocked.get("mappings-current").textContent, "", "unknown saved outcome is not shown as the old saved list"); await blocked.submit("mapping-form"); assert.equal(count(blocked, "PUT", "/api/mappings"), 1);
  await blocked.fire("mapping-reload"); assert.equal(blocked.get("mapping-save").disabled, false); assert.equal(blocked.get("mapping-0-id").value, "keep-draft"); await blocked.submit("mapping-form"); assert.equal(count(blocked, "PUT", "/api/mappings"), 2);
  for (const stage of ["GET", "PUT", "reconcile"]) {
    const pending = deferred(); const isolated = await app({ mode: "oidc", books: [book()], routes: stage === "GET" ? { "GET /api/mappings": () => pending.promise } : {} });
    if (stage !== "GET") { isolated.enqueue("PUT /api/mappings", stage === "PUT" ? () => pending.promise : reply({}, 503)); if (stage === "reconcile") isolated.enqueue("GET /api/mappings", () => pending.promise); await isolated.submit("mapping-form"); }
    await isolated.fire("logout"); assertCleared(isolated); pending.resolve(reply({ books: [book("OLD-DRAFT")] })); await flush(); assertCleared(isolated); assert.equal(isolated.get("desk").hidden, true);
  }
}
(async () => { await authTests(); await isolationTests(); await mappingTests(); console.log("Auth/mappings actual-handler checks passed: auth modes, fail-closed metadata/session, identity text, generation isolation (success/error/401/finally/chained requests), full clearing, CRUD/limits/Unicode/CSRF/Origin and 503 reconciliation."); })().catch(error => { console.error(error); process.exitCode = 1; });
