"use strict";
// Actual UI handlers against synthetic responses only. No browser storage or provider requests.
const assert = require("node:assert/strict");
const { app, reply, deferred, flush, source, html } = require("./test_harness.js");
const route = "/api/connections/registration/progress";
const response = overrides => ({ experimental: true, read_only: true, content_type: "PDOC", record_type: "kindle.lpr", location: "900719925474099312345678901234567890", location_kind: "integer", creation_time: "2026-02-03T04:05:06+00:00", observed_at: "2026-02-03T04:06:07Z", ...overrides });
const calls = ui => ui.calls.filter(call => call.path === route);
const fields = ["native-result-asin", "native-location", "native-location-kind", "native-content-type", "native-record-type", "native-creation-time", "native-observed-at", "native-feedback"];
async function probe(ui, asin = "B000000000") { ui.get("native-asin").value = asin; await ui.submit("native-probe-form"); }
function cleared(ui) {
  assert.equal(ui.get("native-asin").value, ""); assert.equal(ui.get("native-result").hidden, true);
  fields.forEach(id => assert.equal(ui.get(id).textContent, "", id + " cleared"));
  assert.equal(ui.get("native-probe-form")["aria-busy"], "false");
}
async function prepareComplete(ui) {
  ui.get("registration-consent").checked = true; await ui.submit("registration-start");
  ui.get("landing-url").value = "https://www.amazon.de/ap/maplanding?synthetic=1";
}
async function credentialChange(ui, change) {
  if (change === "start") { ui.get("registration-consent").checked = true; await ui.submit("registration-start"); }
  else if (change === "save") await ui.submit("registration-complete");
  else if (change === "delete") await ui.fire("registration-delete");
  else { ui.select("us"); await flush(); }
}
async function successAndValidation() {
  for (const mode of ["legacy", "oidc"]) {
    for (const location_kind of ["integer", "numeric_string"]) {
      const ui = await app({ mode }); const data = response({ location_kind, location: location_kind === "integer" ? "9".repeat(120) : "00090071992547409931234567890" });
      ui.enqueue("POST " + route, reply(data)); await probe(ui);
      assert.equal(calls(ui).length, 1); assert.equal(ui.get("native-result").hidden, false);
      assert.equal(ui.get("native-location").textContent, data.location, "exact decimal string never passes through Number");
      assert.equal(ui.get("native-location-kind").textContent, location_kind);
      assert.equal(ui.get("native-content-type").textContent, "PDOC"); assert.equal(ui.get("native-record-type").textContent, "kindle.lpr");
      assert.equal(ui.get("native-creation-time").textContent, data.creation_time); assert.equal(ui.get("native-observed-at").textContent, data.observed_at);
      assert.equal(ui.get("native-result-asin").textContent, "B000000000"); assert.equal(ui.get("native-probe-form")["aria-busy"], "false"); assert.equal(ui.get("native-probe-button").disabled, false);
      const request = calls(ui)[0]; assert.equal(request.method, "POST"); assert.deepEqual(request.body, { asin: "B000000000" });
      assert.equal(request.init.credentials, "same-origin"); assert.equal(request.init.cache, "no-store");
      assert.equal(request.init.headers["X-CSRF-Token"], "csrf-A"); assert.equal(request.init.headers.Origin, "https://desk.example"); assert.equal(request.init.headers["Content-Type"], "application/json");
    }
  }
  const missingTime = await app(); missingTime.enqueue("POST " + route, reply(response({ creation_time: undefined }))); await probe(missingTime); assert.equal(missingTime.get("native-creation-time").textContent, "Not supplied by provider.");
  const textOnly = await app(); const malicious = '<img src=x onerror="throw 1">'; textOnly.enqueue("POST " + route, reply(response({ creation_time: malicious, observed_at: malicious, raw: "SHOULD NOT RENDER" }))); await probe(textOnly);
  assert.equal(textOnly.get("native-creation-time").textContent, malicious); assert.equal(textOnly.get("native-observed-at").textContent, malicious); assert.equal(textOnly.get("native-creation-time").children.length, 0); assert.ok(!textOnly.get("native-result").textContent.includes("SHOULD NOT RENDER"));
  const htmlPattern = new RegExp("^(?:" + html.match(/id="native-asin"[^>]*pattern="([^"]+)"/)[1] + ")(?![\\s\\S])");
  for (const asin of ["ABCDEFGHI1", "abcdefghij", "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", "abcdefghijklmnopqrstuvwxyz234567"]) assert.equal(htmlPattern.test(asin), true);
  for (const asin of ["", "B00000000", "B0000000000", "a".repeat(31), "a".repeat(33), "B00000000!", "Ｂ000000000", "B00000000é", " B000000000", "B000000000\n", "B00000000 "]) {
    assert.equal(htmlPattern.test(asin), false);
    const invalid = await app(); await probe(invalid, asin); assert.equal(calls(invalid).length, 0); assert.match(invalid.get("native-feedback").textContent, /10 or 32 character document identifier/); assert.equal(invalid.get("native-result").hidden, true); assert.equal(invalid.get("native-probe-button").disabled, false);
  }
  for (const bad of [{ experimental: false }, { read_only: false }, { content_type: "EBOK" }, { record_type: "unknown" }, { location: 9007199254740992 }, { location: "123\n" }, { location: "" }, { location: "12.5" }, { location_kind: "guessed" }, { observed_at: undefined }, { creation_time: {} }]) {
    const invalid = await app(); invalid.enqueue("POST " + route, reply(response(bad))); await probe(invalid); assert.equal(invalid.get("native-result").hidden, true); assert.match(invalid.get("native-feedback").textContent, /response was not supported/);
  }
  assert.match(html, /<label for="native-asin">/); assert.match(html, /id="native-asin"[^>]*minlength="10" pattern="\[A-Za-z0-9\]\{10\}\|\[A-Za-z0-9\]\{32\}"/);
  assert.doesNotMatch(html.match(/<input\b[^>]*id="native-asin"[^>]*>/)[0], /\bmaxlength\s*=/i);
  // Model insertion from a paste into an empty input using the parsed HTML attribute.
  // This is an offline DOM model, not an actual browser clipboard implementation.
  const pasted = await app(), input = pasted.get("native-asin"), clipboard = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567X";
  assert.equal(input.maxlength, undefined, "parsed input must not clip a paste");
  const limit = input.maxlength === undefined ? Infinity : Number(input.maxlength);
  input.value = clipboard.slice(0, limit); await pasted.fire("native-asin", "input");
  assert.equal(input.value, clipboard); const beforePasteSubmit = pasted.calls.length;
  await pasted.submit("native-probe-form"); assert.equal(input.value, clipboard);
  assert.equal(pasted.calls.length, beforePasteSubmit, "overlength paste must not trigger any request");
  assert.match(pasted.get("native-feedback").textContent, /10 or 32 character document identifier/);
  assert.match(html, /Send to Kindle personal documents/); assert.match(html, /Native reading remains experimental and document-specific/); assert.doesNotMatch(html, /32-character progress compatibility is not yet verified/);
  assert.match(html, /Reads are manual and read-only/); assert.match(html, /Nothing was written or synced/); assert.match(html, /not a percentage or KOReader position/);
  assert.ok(!/native progress reading is not implemented/i.test(html + source));
  assert.ok(!/localStorage|sessionStorage|indexedDB|document\.cookie/.test(source));
}
async function explicitOnlyAndErrors() {
  const ui = await app({ mode: "oidc" }); assert.equal(calls(ui).length, 0, "no automatic read on initial session/render");
  ui.get("native-asin").value = "B000000000";
  await ui.fire("refresh"); ui.intervals.forEach(fn => fn()); ui.document.events.visibilitychange(); await flush();
  await prepareComplete(ui); await ui.submit("registration-complete"); await ui.fire("registration-delete");
  assert.equal(calls(ui).length, 0, "polling/refresh/registration/save/delete never start the probe");
  await probe(ui); const n = calls(ui).length; await ui.fire("refresh"); ui.intervals.forEach(fn => fn()); await flush(); assert.equal(calls(ui).length, n, "successful probe does not enable polling");
  for (const [status, code, error] of [[409, "native_not_registered", "No saved native device credentials."], [429, "native_rate_limited", "Native progress read is temporarily rate limited."], [404, "native_no_progress", "No supported native progress was found."], [502, "native_unsupported", "The provider response is not supported."], [503, "native_unavailable", "Native progress is temporarily unavailable."], [403, "native_forbidden", "Request not allowed."]]) {
    const failed = await app(); await probe(failed); failed.enqueue("POST " + route, reply({ error, code, raw: "DO NOT DISPLAY RAW RESPONSE" }, status)); await probe(failed);
    assert.ok(failed.get("native-feedback").textContent.startsWith(error)); assert.equal(failed.get("native-feedback").textContent.includes(code), code !== "native_unsupported"); assert.equal(failed.get("native-feedback").children.length, 0); assert.equal(failed.get("native-result").hidden, true); assert.equal(failed.get("native-location").textContent, ""); assert.equal(failed.get("desk").hidden, false); assert.equal(failed.get("native-probe-button").disabled, false);
    const n = calls(failed).length; failed.intervals.forEach(fn => fn()); await flush(); assert.equal(calls(failed).length, n, "safe error never retries automatically");
  }
  const current401 = await app({ mode: "oidc" }); current401.enqueue("POST " + route, reply({ error: "Session ended." }, 401)); await probe(current401); cleared(current401); assert.equal(current401.get("desk").hidden, true);
  const network = await app(); network.enqueue("POST " + route, () => Promise.reject(new Error("offline"))); await probe(network); assert.equal(network.get("native-feedback").textContent, "offline"); assert.equal(network.get("native-probe-button").disabled, false);
  const twice = await app(); const first = deferred(); twice.enqueue("POST " + route, () => first.promise); await probe(twice); await twice.submit("native-probe-form");
  assert.equal(calls(twice).length, 1); assert.equal(twice.get("native-probe-button").disabled, true); assert.equal(twice.get("native-asin").disabled, true); assert.equal(twice.get("native-probe-form")["aria-busy"], "true"); assert.equal(twice.get("registration-delete").disabled, false, "credentials can be removed during a pending read");
  const other = deferred(); twice.enqueue("POST /api/connections/kosync/test", () => other.promise); await twice.fire("kosync-test"); first.resolve(reply(response())); await flush(); assert.equal(twice.get("native-probe-button").disabled, true, "probe finally respects another current mutation lock"); other.resolve(reply({})); await flush(); assert.equal(twice.get("native-probe-button").disabled, false);
}
async function clearing() {
  for (const change of ["start", "save", "delete", "marketplace", "logout", "account", "bfcache"]) {
    const ui = await app({ mode: "oidc" }); if (change === "save") await prepareComplete(ui);
    await probe(ui); assert.equal(ui.get("native-result").hidden, false);
    if (["start", "save", "delete", "marketplace"].includes(change)) await credentialChange(ui, change);
    else if (change === "logout") await ui.fire("logout");
    else if (change === "bfcache") { ui.windowEvents.pagehide(); ui.windowEvents.pageshow({ persisted: true }); await flush(); }
    else { ui.setSession({ csrf_token: "csrf-B", mode: "oidc", identity: { issuer: "https://issuer.example", subject: "B" } }); await ui.fire("refresh"); }
    cleared(ui); assert.equal(ui.get("native-probe-button").disabled, false);
    // Errors are subject to exactly the same clearing rules.
    if (change !== "logout") { ui.enqueue("POST " + route, reply({ error: "Native read unavailable.", code: "native_unavailable" }, 503)); await probe(ui); assert.match(ui.get("native-feedback").textContent, /unavailable/); ui.select("de"); cleared(ui); }
  }
}
async function staleResponses() {
  // Exercise response headers, a delayed JSON body, network/catch, and finally for BOTH
  // account and credential generations. The new probe must stay locked until ITS response.
  for (const boundary of ["logout-login", "account", "start", "save", "delete", "marketplace", "bfcache"]) {
    for (const outcome of ["200", "401", "503", "network", "body200", "body401", "body503"]) {
      const ui = await app({ mode: boundary === "logout-login" ? "legacy" : "oidc" }); if (boundary === "save") await prepareComplete(ui);
      const old = deferred(); let oldBodyRead = false;
      if (outcome.startsWith("body")) ui.enqueue("POST " + route, { ok: outcome === "body200", status: Number(outcome.slice(4)), json: () => { oldBodyRead = true; return old.promise; } });
      else ui.enqueue("POST " + route, () => old.promise);
      await probe(ui); if (outcome.startsWith("body")) assert.equal(oldBodyRead, true);
      if (boundary === "logout-login") { await ui.fire("logout"); ui.setSession({ csrf_token: "csrf-B" }); ui.get("token").value = "dummy-B"; await ui.submit("login-form"); }
      else if (boundary === "account") { ui.setSession({ csrf_token: "csrf-B", mode: "oidc", identity: { issuer: "https://issuer.example", subject: "B" } }); ui.document.events.visibilitychange(); await flush(); }
      else if (boundary === "bfcache") { ui.windowEvents.pagehide(); ui.windowEvents.pageshow({ persisted: true }); await flush(); }
      else await credentialChange(ui, boundary);
      cleared(ui);
      const fresh = deferred(); ui.enqueue("POST " + route, () => fresh.promise); await probe(ui, "B111111111");
      const feedback = ui.get("native-feedback").textContent, requestCount = ui.calls.length;
      if (outcome === "network") old.reject(new Error("OLD CREDENTIAL ERROR"));
      else if (outcome.startsWith("body")) old.resolve(outcome === "body200" ? response({ location: "111111111" }) : { error: "OLD CREDENTIAL ERROR", code: "native_unavailable" });
      else old.resolve(reply(outcome === "200" ? response({ location: "111111111" }) : { error: "OLD CREDENTIAL ERROR", code: "native_unavailable" }, Number(outcome)));
      await flush();
      assert.equal(ui.get("desk").hidden, false, boundary + " stale " + outcome + " cannot invalidate current session");
      assert.equal(ui.get("native-feedback").textContent, feedback); assert.equal(ui.get("native-location").textContent, ""); assert.equal(ui.get("native-result").hidden, true);
      assert.equal(ui.get("native-probe-button").disabled, true, "stale finally cannot release current probe lock"); assert.equal(ui.get("native-probe-form")["aria-busy"], "true"); assert.equal(ui.calls.length, requestCount, "no stale follow-up request");
      fresh.resolve(reply(response({ location: "222222222" }))); await flush(); assert.equal(ui.get("native-location").textContent, "222222222"); assert.equal(ui.get("native-result-asin").textContent, "B111111111"); assert.equal(ui.get("native-probe-button").disabled, false);
      await ui.fire("refresh"); assert.equal(ui.get("desk").hidden, false);
    }
  }
  // Deletion invalidates immediately, not only once the credential mutation completes.
  const deleting = await app(); const old = deferred(), removal = deferred(); deleting.enqueue("POST " + route, () => old.promise); await probe(deleting); deleting.enqueue("DELETE /api/amazon/registration", () => removal.promise); await deleting.fire("registration-delete"); cleared(deleting);
  old.resolve(reply({}, 401)); await flush(); assert.equal(deleting.get("desk").hidden, false); assert.equal(deleting.get("native-probe-button").disabled, true, "pending credential operation remains locked");
  removal.resolve(reply({})); await flush(); assert.equal(deleting.get("native-probe-button").disabled, false); cleared(deleting);
  const signedOut = await app(); const pending = deferred(); signedOut.enqueue("POST " + route, () => pending.promise); await probe(signedOut); await signedOut.fire("logout"); cleared(signedOut); pending.resolve(reply(response())); await flush(); cleared(signedOut); await probe(signedOut); assert.equal(calls(signedOut).length, 1, "signed-out form cannot read");
}
(async () => { await successAndValidation(); await explicitOnlyAndErrors(); await clearing(); await staleResponses(); console.log("Native probe actual-handler checks passed: exact large positions/provenance, text-only rendering, explicit-only calls, validation/safe errors/CSRF/Origin, account+credential clearing, double-submit and stale headers/body/401/503/catch/finally isolation."); })().catch(error => { console.error(error); process.exitCode = 1; });
