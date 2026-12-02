"use strict";
// Offline execution of shipped handlers. No server, provider or private fixtures.
const assert = require("node:assert/strict");
const { app, reply, deferred, flush, html, source } = require("./test_harness.js");
const connections = (state = "not_registered", kosync = "not_configured") => ({ registration: { available: true, experimental: true, state, marketplace: "de" }, kosync: { state: kosync }, amazon: { state: "configured" } });
const mutations = ui => ui.calls.filter(call => call.method !== "GET");
const route = "/api/connections/registration/library";
(async () => {
  for (const id of ["cookie", "device-token", "amazon-form", "amazon-test-form", "amazon-disconnect", "native-library-raw-capture"]) assert.doesNotMatch(html, new RegExp('id="' + id + '"'));
  assert.doesNotMatch(source, /debug_raw|device_session_token|\/api\/connections\/amazon/);
  assert.doesNotMatch(source, /localStorage|sessionStorage|indexedDB|document\.cookie|innerHTML/);
  for (const mode of ["oidc", "legacy"]) {
    const ui = await app({ mode, routes: { "GET /api/connections": reply(connections()) } });
    assert.equal(ui.get("kindle-state").textContent, "Not connected"); assert.equal(ui.get("kosync-state").textContent, "Not connected");
    assert.equal(ui.get("kindle-setup").open, true); assert.equal(ui.get("kosync-setup").open, true);
    assert.match(ui.get("next-action").textContent, /Connect Kindle/);
    assert.equal(ui.get("native-library-load").disabled, true); assert.equal(ui.get("documents-connection").hidden, false);
    const initialCalls = ui.calls.length;
    await ui.fire("nav-settings"); ui.get("advanced-tools").open = true; ui.get("connection-management").open = true; ui.get("legacy-observer").open = true;
    await ui.fire("debug-open-documents"); await ui.fire("nav-connections"); await ui.fire("next-button");
    ui.get("url").value = "https://synthetic.example"; ui.get("username").value = "synthetic-user"; ui.get("credential").value = "synthetic-password";
    assert.equal(ui.calls.length, initialCalls, "navigation, details and input never test/read/save anything");
    assert.equal(ui.document.activeElement.id, "registration-marketplace"); assert.equal(ui.get("nav-connections")["aria-current"], "page");
    ui.get("native-asin").value = "B000000000"; await ui.submit("native-probe-form"); await ui.fire("native-library-load");
    assert.equal(mutations(ui).length, 0, "missing native registration fails closed without a provider request");
    await ui.submit("kosync-form"); assert.deepEqual(mutations(ui)[0].body, { url: "https://synthetic.example", username: "synthetic-user", password: "synthetic-password" });
    assert.equal(ui.get("credential").value, ""); assert.equal(mutations(ui).length, 1, "save never auto-tests");
    await ui.fire("kosync-test"); assert.equal(mutations(ui)[1].path, "/api/connections/kosync/test");
    await ui.fire("logout");
    for (const id of ["credential", "url", "username", "landing-url", "native-asin"]) assert.equal(ui.get(id).value, "");
    for (const id of ["identity-issuer", "identity-subject", "management-feedback"]) assert.equal(ui.get(id).textContent, "");
    for (const id of ["advanced-tools", "legacy-observer", "connection-management"]) assert.equal(ui.get(id).open, false);
    assert.doesNotMatch(ui.get("diagnostics").textContent, /synthetic-password|synthetic-user|csrf-A/);
    const n = ui.calls.length; await ui.fire("kosync-test"); await ui.submit("kosync-form"); await ui.submit("registration-start"); assert.equal(ui.calls.length, n, "signed-out hidden forms have no network authority");
  }
  for (const [state, expected] of [["configured", "Saved · not verified"], ["connected", "Verified"], ["needs_reauth", "Needs attention"], ["challenge", "Needs attention"], ["cooldown", "Please wait"], ["anything_truthy", "Status unknown"], [true, "Status unknown"], ["__proto__", "Status unknown"]]) {
    const ui = await app({ routes: { "GET /api/connections": reply(connections("registered_unverified", state)) } });
    assert.equal(ui.get("kosync-state").textContent, expected); assert.equal(mutations(ui).length, 0);
  }
  for (const mode of ["oidc", "legacy"]) for (const state of ["configured", "connected", "needs_reauth", "unknown"]) {
    const checked = await app({ mode });
    const before = checked.calls.length;
    checked.enqueue("POST /api/connections/kosync/test", reply({ ...connections("registered_unverified", state), kosync: { state, message: "Read verification failed. Credentials remain configured. PRIVATE-PROVIDER-ERROR" } }));
    await checked.fire("kosync-test");
    assert.equal(checked.calls.length, before + 1, "check consumes returned status without a follow-up read or retry");
    assert.equal(checked.get("desk").hidden, false, "failed provider verification is not app logout");
    const feedback = checked.get("kosync-feedback").textContent;
    assert.match(feedback, state === "connected" ? /connection verified.*succeeded/ : state === "unknown" ? /check is unavailable.*Review/ : /check did not succeed.*Review/);
    assert.doesNotMatch(checked.get("kosync-message").textContent + feedback, /PRIVATE-PROVIDER-ERROR|Read verification failed|not tested|Test completed/);
    if (state === "configured") assert.equal(checked.get("kosync-state").textContent, "Saved · not verified");
    if (state !== "connected") assert.equal(checked.get("kosync-setup").open, true);
    await checked.fire("kosync-disconnect"); assert.equal(checked.get("kosync-feedback").textContent, "", "disconnect clears the previous check outcome");
  }
  const unavailable = await app(); unavailable.enqueue("POST /api/connections/kosync/test", reply({ error: "PRIVATE-PROVIDER-ERROR" }, 502));
  const beforeUnavailable = unavailable.calls.length; await unavailable.fire("kosync-test");
  assert.match(unavailable.get("kosync-feedback").textContent, /check is unavailable.*Review/); assert.doesNotMatch(unavailable.get("kosync-feedback").textContent, /PRIVATE-PROVIDER/);
  assert.equal(unavailable.calls.length, beforeUnavailable + 1); assert.equal(unavailable.get("desk").hidden, false);
  const ready = await app({ mode: "oidc", routes: { "GET /api/connections": reply(connections("registered_unverified", "configured")) } });
  assert.equal(ready.get("kindle-state").textContent, "Saved · experimental"); assert.match(ready.get("next-action").textContent, /saved but not verified/);
  await ready.fire("next-button"); assert.equal(ready.get("view-documents").hidden, false); assert.equal(ready.document.activeElement.id, "documents-title"); assert.equal(mutations(ready).length, 0);
  // Diagnostics deliberately accept fixed fields only, never arbitrary JSON, errors or IDs.
  const forbidden = "PRIVATE-DO-NOT-COPY";
  for (const valid of [true, false]) {
    ready.enqueue("POST " + route, reply({ error: "Library read failed.", code: valid ? "native_library_unsupported_response" : forbidden, diagnostic_stage: valid ? "catalog_schema" : forbidden, diagnostic_reason: valid ? "invalid_title" : forbidden, raw: forbidden, tokens: forbidden, email: forbidden, title: forbidden, asin: forbidden, observed_at: forbidden }, 502));
    await ready.fire("native-library-load"); const report = ready.get("diagnostics").textContent;
    assert.match(report, /http_status: 502/); assert.doesNotMatch(report, /PRIVATE-DO-NOT-COPY|issuer.example|subject-A|csrf-A|Library read failed/);
    assert.equal(report.includes("code: native_library_unsupported_response"), valid); assert.equal(report.includes("reason: invalid_title"), valid);
    assert.equal(report.includes("stage: catalog_schema"), valid);
  }
  for (const code of ["native_unauthorized", "native_forbidden"]) {
    ready.enqueue("POST /api/connections/registration/progress", reply({ error: "Native read failed.", code }, 502)); ready.get("native-asin").value = "B000000000"; await ready.submit("native-probe-form");
    assert.equal(ready.get("desk").hidden, false); assert.match(ready.get("diagnostics").textContent, new RegExp(code)); assert.ok(ready.get("native-feedback").textContent.includes(code));
  }
  ready.enqueue("POST /api/connections/registration/progress", reply({ error: "Native read temporarily limited.", code: "native_rate_limited" }, 429)); await ready.submit("native-probe-form"); assert.match(ready.get("native-feedback").textContent, /60 seconds.*no retry/);
  const beforeNav = ready.calls.length; await ready.fire("nav-settings"); assert.equal(ready.calls.length, beforeNav);
  const cancel = await app({ confirm: false }); for (const id of ["registration-delete", "kosync-disconnect"]) await cancel.fire(id);
  assert.equal(mutations(cancel).length, 0); assert.equal(cancel.confirmations.length, 2);
  // A pre-disconnect status read cannot overwrite the post-disconnect state.
  const pending = deferred(), ui = await app(); ui.enqueue("GET /api/connections", () => pending.promise); await ui.fire("refresh");
  ui.enqueue("GET /api/connections", reply(connections())); await ui.fire("registration-delete"); pending.resolve(reply(connections("registered_unverified", "connected"))); await flush();
  assert.equal(ui.get("kindle-state").textContent, "Not connected"); assert.equal(ui.get("native-probe-button").disabled, true);
  assert.match(ui.get("management-feedback").textContent, /remote revocation/);
  for (const boundary of ["marketplace-start", "marketplace-complete", "disconnect-status"]) {
    const stale = deferred(), current = await app();
    if (boundary === "disconnect-status") {
      current.enqueue("GET /api/connections", () => stale.promise); await current.fire("refresh");
      current.enqueue("GET /api/connections", reply(connections())); await current.fire("registration-delete");
    } else {
      current.get("registration-consent").checked = true;
      if (boundary === "marketplace-complete") { await current.submit("registration-start"); current.get("landing-url").value = "https://www.amazon.de/ap/maplanding?synthetic=1"; }
      current.enqueue("POST /api/amazon/registration/" + (boundary.endsWith("start") ? "start" : "complete"), () => stale.promise);
      await current.submit(boundary.endsWith("start") ? "registration-start" : "registration-complete"); current.select("us");
    }
    stale.resolve(reply({ error: "OLD SESSION ERROR" }, 401)); await flush();
    assert.equal(current.get("desk").hidden, false, "stale credential-scope 401 cannot expire current app session");
    assert.doesNotMatch(current.get("diagnostics").textContent, /OLD SESSION ERROR/);
  }
  const registrationFailure = await app(); registrationFailure.get("registration-consent").checked = true;
  registrationFailure.enqueue("POST /api/amazon/registration/start", reply({ error: "Unable to start experimental registration.", code: "registration_start_failed" }, 503));
  await registrationFailure.submit("registration-start"); assert.match(registrationFailure.get("diagnostics").textContent, /registration_start_failed/); assert.match(registrationFailure.get("registration-feedback").textContent, /registration_start_failed/);
  console.log("Redesign actual-handler checks passed: cookie/raw setup removed, staged onboarding + navigation/focus, KOSync save/test separation, qualified states, safe diagnostics, explicit destructive intent, no automatic provider actions and stale-disconnect protection.");
})().catch(error => { console.error(error); process.exitCode = 1; });
