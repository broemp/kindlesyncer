"use strict";
// Exercise actual DOM handlers with an exact synthetic library API; never contact a provider.
const assert = require("node:assert/strict");
const { app, reply, deferred, flush, html } = require("./test_harness.js");
const library = "/api/connections/registration/library", progress = "/api/connections/registration/progress";
const catalog = (books = [{ asin: "B000000000", title: "Synthetic PDOC" }]) => ({ source: "amazon_website", experimental: true, complete: false, books, observed_at: "2026-03-04T05:06:07Z" });
const mapping = (id = "Saved book", asin = "B111111111") => ({ id, asin, kosync_document: "doc_1" });
const calls = (ui, route = library) => ui.calls.filter(call => call.path === route);
const options = ui => ui.get("native-book").descendants().filter(node => node.tagName === "option" && node.value !== "");
async function choose(ui, option) { ui.get("native-book").value = option.value; await ui.fire("native-book", "change"); }
function cleared(ui) {
  assert.equal(ui.get("native-library-raw-capture").checked, false, "raw consent cleared");
  assert.equal(options(ui).length, 0); assert.equal(ui.get("native-book").value, "");
  for (const id of ["native-library-feedback", "native-library-observed", "native-library-books", "native-selection"]) assert.equal(ui.get(id).textContent, "", id + " cleared");
  assert.equal(ui.get("native-library-details").hidden, true); assert.equal(ui.get("native-library-details").open, false);
  assert.equal(ui.get("native-library-controls")["aria-busy"], "false"); assert.equal(ui.get("native-asin").value, "");
}
async function prepareSave(ui) { ui.get("registration-consent").checked = true; await ui.submit("registration-start"); ui.get("landing-url").value = "https://www.amazon.de/ap/maplanding?synthetic=1"; }
async function crossBoundary(ui, boundary) {
  if (boundary === "account") { ui.setSession({ csrf_token: "csrf-B", mode: "oidc", identity: { issuer: "https://issuer.example", subject: "B" } }); ui.document.events.visibilitychange(); await flush(); }
  else if (boundary === "logout-login") { await ui.fire("logout"); ui.setSession({ csrf_token: "csrf-B" }); ui.get("token").value = "dummy-B"; await ui.submit("login-form"); }
  else if (boundary === "bfcache") { ui.windowEvents.pagehide(); ui.windowEvents.pageshow({ persisted: true }); await flush(); }
  else if (boundary === "start") { ui.get("registration-consent").checked = true; await ui.submit("registration-start"); }
  else if (boundary === "save") await ui.submit("registration-complete");
  else if (boundary === "delete") await ui.fire("registration-delete");
  else { ui.select("us"); await flush(); }
}
async function discoveryAndSelection() {
  for (const mode of ["legacy", "oidc"]) {
    const ui = await app({ mode }); assert.equal(calls(ui).length, 0);
    await ui.fire("refresh"); ui.intervals.forEach(fn => fn()); ui.document.events.visibilitychange(); await flush();
    await prepareSave(ui); await ui.submit("registration-complete"); await ui.fire("registration-delete"); assert.equal(calls(ui).length, 0, "no discovery on render/login/refresh/poll/registration/save/delete");
    await ui.fire("native-library-load"); assert.equal(calls(ui).length, 1);
    const request = calls(ui)[0]; assert.equal(request.method, "POST"); assert.equal(request.init.body, "{}"); assert.deepEqual(request.body, {});
    assert.equal(request.init.credentials, "same-origin"); assert.equal(request.init.cache, "no-store"); assert.equal(request.init.headers["X-CSRF-Token"], "csrf-A"); assert.equal(request.init.headers.Origin, "https://desk.example"); assert.equal(request.init.headers["Content-Type"], "application/json");
    assert.match(ui.get("native-library-feedback").textContent, /first batch only.*incomplete/); assert.match(ui.get("native-library-feedback").textContent, /Progress compatibility is experimental and unverified/);
    assert.equal(ui.get("native-library-observed").textContent, "Observed at (server): 2026-01-02T03:05:06Z"); assert.equal(options(ui).length, 1);
    assert.equal(calls(ui, progress).length, 0); await choose(ui, options(ui)[0]); assert.equal(ui.get("native-asin").value, "B000000000"); assert.match(ui.get("native-selection").textContent, /Amazon documents.*Synthetic Amazon document/); assert.equal(calls(ui, progress).length, 0, "selection alone never probes");
    await ui.submit("native-probe-form"); assert.equal(calls(ui, progress).length, 1); assert.equal(ui.get("native-result").hidden, false);
    await choose(ui, options(ui)[0]); assert.equal(ui.get("native-result").hidden, true); assert.equal(ui.get("native-location").textContent, ""); assert.equal(calls(ui, progress).length, 1, "reselection clears result, not a second read");
    await ui.fire("refresh"); ui.intervals.forEach(fn => fn()); await flush(); assert.equal(calls(ui).length, 1, "loaded discovery never becomes polling");
  }
  const id32 = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  const selected = await app(); selected.enqueue("POST " + library, reply(catalog([{ asin: id32, title: "Synthetic document" }]))); await selected.fire("native-library-load");
  const choice = options(selected)[0]; assert.equal(choice.disabled, false); assert.ok(choice.textContent.includes(id32));
  const before = selected.calls.length; await choose(selected, choice); assert.equal(selected.calls.length, before); assert.equal(selected.get("native-asin").value, id32);
  await selected.submit("native-probe-form"); assert.equal(calls(selected, progress).length, 1); assert.deepEqual(calls(selected, progress)[0].body, { asin: id32 });
  const malicious = '<img src=x onerror="throw 1"> & <script>throw 2</script>';
  const fullID = "PDOC-" + "x".repeat(180), data = catalog([{ asin: "B000000000", title: malicious }, { asin: fullID, title: "Long document ID" }, { asin: "B00000000é", title: "Non-ASCII ID" }, { asin: "B000000000\n", title: "Newline ID" }]);
  const ui = await app(); ui.enqueue("POST " + library, reply(data)); await ui.fire("native-library-load");
  const entries = options(ui); assert.equal(entries.length, 4); assert.equal(entries[0].textContent, malicious + " — ASIN: B000000000"); assert.equal(entries[0].children.length, 0);
  assert.ok(ui.get("native-library-books").textContent.includes(fullID), "full unsupported IDs are displayed, never truncated"); assert.equal(ui.get("native-library-books").children[0].children.length, 0);
  for (const option of entries.slice(1)) { assert.equal(option.disabled, true); await choose(ui, option); assert.equal(ui.get("native-asin").value, "", "forced unsupported selection cannot fill/truncate/guess"); }
  await choose(ui, entries[0]); assert.equal(ui.get("native-asin").value, "B000000000"); assert.ok(ui.get("native-selection").textContent.includes(malicious)); assert.equal(calls(ui, progress).length, 0);
  ui.get("native-asin").value = "B222222222"; await ui.fire("native-asin", "input"); assert.equal(ui.get("native-book").value, ""); assert.equal(ui.get("native-selection").textContent, ""); await ui.submit("native-probe-form"); assert.equal(calls(ui, progress)[0].body.asin, "B222222222", "manual fallback retained");
  for (const fragment of [/refresh token/, /temporary Amazon website cookies/, /server-side only/, /cookies are not saved or sent to this browser/, /No new registration, content download, writes or automatic sync/, /does NOT connect Cloud Reader/, /first batch is returned, never a complete library/]) assert.match(html, fragment);
}
async function mappingsAndIsolation() {
  const id = '<svg onload="throw 1">Saved title</svg>';
  const own = await app({ mode: "oidc", books: [mapping(id)] }); assert.equal(calls(own).length, 0); assert.equal(options(own).length, 1); assert.match(options(own)[0].parent.label, /Saved mappings/); assert.ok(options(own)[0].textContent.includes(id));
  await choose(own, options(own)[0]); assert.equal(own.get("native-asin").value, "B111111111"); assert.equal(calls(own, progress).length, 0);
  await own.input(0, "asin", "B222222222"); assert.ok(options(own)[0].textContent.includes("B111111111")); assert.ok(!options(own)[0].textContent.includes("B222222222"), "dirty draft is not an ASIN source");
  own.enqueue("PUT /api/mappings", reply({ error: "Invalid mapping" }, 400)); await own.submit("mapping-form"); assert.ok(options(own)[0].textContent.includes("B111111111"));
  await own.submit("mapping-form"); assert.ok(options(own)[0].textContent.includes("B222222222"), "successful whole-list save is server-confirmed"); assert.equal(calls(own).length, 0);
  const legacy = await app({ routes: { "GET /api/books": reply({ books: [mapping("Confirmed observation", "B333333333"), { id: "B444444444", kosync_document: "B555555555" }] }) } });
  assert.equal(options(legacy).length, 1); await choose(legacy, options(legacy)[0]); assert.equal(legacy.get("native-asin").value, "B333333333", "only explicit ASIN, never hash or title inference");
  const noMappings = await app(); assert.equal(options(noMappings).length, 0); assert.equal(noMappings.get("native-book").disabled, true);
  // Old book/mapping snapshots must not restore titles after a credential boundary.
  for (const endpoint of ["/api/books", "/api/mappings"]) {
    const pending = deferred(); const ui = await app({ mode: endpoint === "/api/mappings" ? "oidc" : "legacy", routes: { ["GET " + endpoint]: () => pending.promise } }); ui.select("us"); cleared(ui);
    pending.resolve(reply({ books: [mapping("OLD CREDENTIAL TITLE")] })); await flush(); cleared(ui);
  }
  const old = deferred(); const switched = await app({ mode: "oidc", books: [mapping("A own mapping")], routes: { "GET /api/books": () => old.promise } });
  switched.setSession({ csrf_token: "csrf-B", mode: "oidc", identity: { issuer: "https://issuer.example", subject: "B" } }); switched.enqueue("GET /api/mappings", reply({ books: [mapping("B own mapping", "B666666666")] })); await switched.fire("refresh");
  old.resolve(reply({ books: [mapping("A OTHER TITLE")] })); await flush(); assert.equal(options(switched).length, 1); assert.ok(options(switched)[0].textContent.includes("B own mapping")); assert.ok(!options(switched)[0].textContent.includes("A OTHER TITLE"));
}
async function emptyErrorsAndLocks() {
  const ui = await app({ mode: "oidc", books: [mapping()] }); ui.enqueue("POST " + library, reply(catalog([]))); await ui.fire("native-library-load");
  assert.match(ui.get("native-library-feedback").textContent, /No documents were returned by this method/); assert.match(ui.get("native-library-feedback").textContent, /not proof your Amazon library is empty/); assert.match(ui.get("native-library-feedback").textContent, /first batch only.*incomplete/); assert.equal(options(ui).length, 1, "empty batch leaves saved mappings available");
  for (const [status, code] of [[403, "forbidden"], [409, "not_registered"], [409, "missing_refresh_token"], [409, "credentials_changed"], [429, "rate_limited"], [502, "unauthorized"], [502, "forbidden"], [503, "unavailable"]]) {
    const failed = await app(); await failed.fire("native-library-load"); failed.enqueue("POST " + library, reply({ error: "Fixed safe library failure.", code: "native_library_" + code, raw: "DO NOT DISPLAY" }, status)); await failed.fire("native-library-load");
    assert.match(failed.get("native-library-feedback").textContent, /Fixed safe library failure/); assert.ok(failed.get("native-library-feedback").textContent.includes("(native_library_" + code + ")")); assert.match(failed.get("native-library-feedback").textContent, /load failure, not an empty library/); assert.ok(!failed.get("native-library-feedback").textContent.includes("DO NOT DISPLAY"));
    assert.equal(options(failed).length, 0); assert.equal(failed.get("native-library-observed").textContent, ""); assert.equal(failed.get("desk").hidden, false, "upstream 401/403 mapped to 502 must not log out");
    const n = calls(failed).length; failed.intervals.forEach(fn => fn()); await flush(); assert.equal(calls(failed).length, n, "failure never automatically retries");
  }
  for (const stage of ["cookie_exchange", "cookie_schema", "csrf_page", "catalog_request", "catalog_schema", "<secret-marker>", "catalog_schema_extra"]) {
    const failed = await app(); failed.enqueue("POST " + library, reply({ error: "Library read failed.", code: "native_library_unsupported_response", diagnostic_stage: stage }, 502)); await failed.fire("native-library-load");
    const feedback = failed.get("native-library-feedback").textContent;
    assert.equal(feedback.includes(", " + stage), !stage.includes("secret") && !stage.endsWith("_extra"));
  }
  for (const code of ["native_library_<img src=x onerror=alert(1)>", "native_library_unavailable_extra", "unavailable", { toString: "native_library_unavailable" }, null]) {
    const failed = await app(); failed.enqueue("POST " + library, reply({ error: "Library read failed.", code }, 502)); await failed.fire("native-library-load");
    assert.equal(failed.get("native-library-feedback").textContent, "Amazon documents could not be loaded: Library read failed. This is a load failure, not an empty library.");
    assert.equal(failed.get("native-library-feedback").children.length, 0);
  }
  const expired = await app(); expired.enqueue("POST " + library, reply({ error: "Session ended." }, 401)); await expired.fire("native-library-load"); cleared(expired); assert.equal(expired.get("desk").hidden, true);
  for (const bad of [{ source: "native" }, { experimental: false }, { complete: true }, { books: null }, { books: [{ asin: 123, title: "Wrong type" }] }, { books: [{ asin: "B000000000" }] }, { observed_at: null }]) {
    const malformed = await app(); malformed.enqueue("POST " + library, reply({ ...catalog(), ...bad })); await malformed.fire("native-library-load"); assert.equal(options(malformed).length, 0); assert.match(malformed.get("native-library-feedback").textContent, /load failure/);
  }
  const busy = await app(); const pending = deferred(); busy.enqueue("POST " + library, () => pending.promise); await busy.fire("native-library-load"); await busy.fire("native-library-load"); busy.get("native-asin").value = "B000000000"; await busy.submit("native-probe-form");
  assert.equal(calls(busy).length, 1); assert.equal(calls(busy, progress).length, 0); assert.equal(busy.get("native-probe-button").disabled, true); assert.equal(busy.get("native-library-load").disabled, true); assert.equal(busy.get("native-library-controls")["aria-busy"], "true");
  assert.equal(busy.get("registration-delete").disabled, false, "can revoke pending work"); pending.resolve(reply(catalog())); await flush(); assert.equal(busy.get("native-library-load").disabled, false);
  const probe = deferred(); busy.enqueue("POST " + progress, () => probe.promise); await busy.submit("native-probe-form"); await busy.fire("native-library-load"); assert.equal(calls(busy).length, 1, "probe blocks overlapping catalog mutation"); probe.resolve(reply({})); await flush(); assert.equal(busy.get("native-library-load").disabled, false);
  // Library finally respects an unrelated current mutation, too.
  const other = deferred(), lib = deferred(); busy.enqueue("POST " + library, () => lib.promise); await busy.fire("native-library-load"); busy.enqueue("POST /api/connections/kosync/test", () => other.promise); await busy.fire("kosync-test"); lib.resolve(reply(catalog())); await flush(); assert.equal(busy.get("native-library-load").disabled, true); other.resolve(reply({})); await flush(); assert.equal(busy.get("native-library-load").disabled, false);
}
async function catalogReasonDiagnostics() {
  const reasons = ["invalid_json_object", "invalid_success", "success_false", "missing_items", "ambiguous_items", "invalid_wrapper", "invalid_items", "items_limit", "invalid_item", "invalid_asin", "duplicate_asin", "invalid_title"];
  for (const reason of [...reasons, "<img src=x onerror=alert(1)>", "missing_items_extra", { toString: "missing_items" }, null]) {
    const ui = await app(); ui.enqueue("POST " + library, reply({ error: "Library read failed.", code: "native_library_unsupported_response", diagnostic_stage: "catalog_schema", diagnostic_reason: reason }, 502)); await ui.fire("native-library-load");
    const expected = "Amazon documents could not be loaded: Library read failed. (native_library_unsupported_response, catalog_schema" + (reasons.includes(reason) ? ", " + reason : "") + ") This is a load failure, not an empty library.";
    assert.equal(ui.get("native-library-feedback").textContent, expected); assert.equal(ui.get("native-library-feedback").children.length, 0);
    assert.equal(calls(ui).length, 1); assert.equal(calls(ui, progress).length, 0);
  }
  for (const stage of ["cookie_exchange", "cookie_schema", "csrf_page", "catalog_request", "catalog_schema_extra", "<hostile-stage>", null]) {
    const ui = await app(); ui.enqueue("POST " + library, reply({ error: "Library read failed.", code: "native_library_unsupported_response", diagnostic_stage: stage, diagnostic_reason: "missing_items" }, 502)); await ui.fire("native-library-load");
    assert.ok(!ui.get("native-library-feedback").textContent.includes("missing_items"));
  }
  for (const code of ["native_library_invalid_credentials", "native_library_credentials_changed", "native_library_missing_refresh_token", "native_library_unavailable", "native_library_unauthorized", "native_library_unsupported_response_extra", "<hostile-code>", null]) {
    const ui = await app(); ui.enqueue("POST " + library, reply({ error: "Library read failed.", code, diagnostic_stage: "catalog_schema", diagnostic_reason: "missing_items" }, 502)); await ui.fire("native-library-load");
    assert.ok(!ui.get("native-library-feedback").textContent.includes("missing_items"));
  }
  const ui = await app(); ui.enqueue("POST " + progress, reply({ error: "Native read failed.", code: "native_library_unsupported_response", diagnostic_stage: "catalog_schema", diagnostic_reason: "missing_items" }, 502)); ui.get("native-asin").value = "B000000000"; await ui.submit("native-probe-form");
  assert.equal(ui.get("native-feedback").textContent, "Native read failed."); assert.equal(ui.get("native-library-feedback").textContent, "");
}
async function rawConsent() {
  assert.match(html, /Capture raw Amazon HTTP for this attempt \(temporary diagnostics; includes credentials\)/);
  assert.match(html, /id="native-library-raw-capture" type="checkbox" autocomplete="off"/);
  for (const mode of ["legacy", "oidc"]) {
    const ui = await app({ mode }); assert.equal(ui.get("native-library-raw-capture").checked, false);
    ui.get("native-library-raw-capture").checked = true; await flush(); assert.equal(calls(ui).length, 0, "checking consent never makes a request");
    const old = deferred(); ui.enqueue("POST " + library, () => old.promise); await ui.fire("native-library-load");
    assert.deepEqual(calls(ui)[0].body, { debug_raw: true }); assert.equal(ui.get("native-library-raw-capture").checked, false, "consent consumed by one explicit attempt"); assert.equal(ui.get("native-library-raw-capture").disabled, true);
    old.resolve(reply({ error: "Temporary raw capture is unavailable.", code: "native_library_raw_capture_unavailable" }, 409)); await flush();
    assert.match(ui.get("native-library-feedback").textContent, /native_library_raw_capture_unavailable/); assert.equal(ui.get("desk").hidden, false); assert.equal(ui.get("native-library-raw-capture").disabled, false);
    const count = calls(ui).length; ui.intervals.forEach(fn => fn()); await flush(); assert.equal(calls(ui).length, count);
    await ui.fire("native-library-load"); assert.deepEqual(calls(ui)[1].body, {}, "consent never persists to next request"); assert.equal(calls(ui, progress).length, 0);
  }
}
async function staleAndClearing() {
  for (const boundary of ["logout-login", "account", "start", "save", "delete", "marketplace", "bfcache"]) {
    // Already-rendered options, titles and errors all clear, not just pending results.
    const visible = await app({ mode: boundary === "logout-login" ? "legacy" : "oidc" }); if (boundary === "save") await prepareSave(visible); await visible.fire("native-library-load"); visible.get("native-library-details").open = true; await choose(visible, options(visible)[0]); visible.get("native-library-raw-capture").checked = true; await crossBoundary(visible, boundary); cleared(visible);
    const failed = await app({ mode: boundary === "logout-login" ? "legacy" : "oidc" }); if (boundary === "save") await prepareSave(failed);
    failed.enqueue("POST " + library, reply({ error: "Safe unavailable message.", code: "native_library_unsupported_response", diagnostic_stage: "catalog_schema", diagnostic_reason: "missing_items" }, 502)); await failed.fire("native-library-load"); assert.match(failed.get("native-library-feedback").textContent, /unavailable/); await crossBoundary(failed, boundary); cleared(failed);
    for (const outcome of ["200", "401", "503", "network", "body200", "body401", "body503", "body-reject"]) {
      const ui = await app({ mode: boundary === "logout-login" ? "legacy" : "oidc" }); if (boundary === "save") await prepareSave(ui);
      const old = deferred();
      if (outcome.startsWith("body")) ui.enqueue("POST " + library, { ok: outcome === "body200", status: Number(outcome.slice(4)) || 401, json: () => old.promise });
      else ui.enqueue("POST " + library, () => old.promise);
      ui.get("native-library-raw-capture").checked = true;
      await ui.fire("native-library-load"); assert.deepEqual(calls(ui).at(-1).body, { debug_raw: true }); await crossBoundary(ui, boundary); cleared(ui);
      const fresh = deferred(), freshProbe = outcome === "401" || outcome === "body401";
      if (freshProbe) { ui.enqueue("POST " + progress, () => fresh.promise); ui.get("native-asin").value = "B111111111"; await ui.submit("native-probe-form"); }
      else { ui.enqueue("POST " + library, () => fresh.promise); await ui.fire("native-library-load"); assert.deepEqual(calls(ui).at(-1).body, {}, "new boundary must not reuse old consent"); }
      const feedback = ui.get("native-library-feedback").textContent, count = ui.calls.length;
      if (outcome === "network" || outcome === "body-reject") old.reject(new Error("OLD ERROR"));
      else if (outcome.startsWith("body")) old.resolve(outcome === "body200" ? catalog([{ asin: "B000000000", title: "OLD A TITLE" }]) : { error: "OLD ERROR", code: "native_library_unsupported_response", diagnostic_stage: "catalog_schema", diagnostic_reason: "missing_items" });
      else old.resolve(reply(outcome === "200" ? catalog([{ asin: "B000000000", title: "OLD A TITLE" }]) : { error: "OLD ERROR", code: "native_library_unsupported_response", diagnostic_stage: "catalog_schema", diagnostic_reason: "missing_items" }, Number(outcome)));
      await flush(); assert.equal(ui.get("desk").hidden, false, boundary + " stale " + outcome + " cannot expire current session"); assert.equal(ui.get("native-library-feedback").textContent, feedback); assert.equal(options(ui).length, 0); assert.equal(ui.get("native-library-books").textContent, "");
      assert.equal(ui.get("native-library-load").disabled, true, "old finally must not unlock new library/probe"); assert.equal(ui.get("native-probe-button").disabled, true); assert.equal(ui.get("native-library-controls")["aria-busy"], String(!freshProbe)); assert.equal(ui.calls.length, count);
      fresh.resolve(reply(freshProbe ? { experimental: true, read_only: true, content_type: "PDOC", record_type: "kindle.lpr", location: "123456789012345678901234567890", location_kind: "integer", observed_at: "2026-03-04T05:06:07Z" } : catalog([{ asin: "B222222222", title: "CURRENT TITLE" }]))); await flush(); assert.equal(ui.get("native-library-load").disabled, false); assert.equal(ui.get("native-probe-button").disabled, false); assert.ok(!ui.get("native-library-books").textContent.includes("OLD A TITLE"));
      if (!freshProbe) assert.ok(options(ui)[0].textContent.includes("CURRENT TITLE"));
    }
  }
  // The reciprocal case: an obsolete progress finally must not release a newer library load.
  for (const status of [200, 401, 503]) {
    const switched = await app(); const oldProbe = deferred(), currentLibrary = deferred();
    switched.enqueue("POST " + progress, () => oldProbe.promise); switched.get("native-asin").value = "B000000000"; await switched.submit("native-probe-form");
    switched.select("us"); switched.enqueue("POST " + library, () => currentLibrary.promise); await switched.fire("native-library-load");
    oldProbe.resolve(reply({ error: "OLD PROGRESS ERROR" }, status)); await flush(); assert.equal(switched.get("desk").hidden, false); assert.equal(switched.get("native-library-load").disabled, true); assert.equal(switched.get("native-library-controls")["aria-busy"], "true");
    currentLibrary.resolve(reply(catalog())); await flush(); assert.equal(switched.get("native-library-load").disabled, false); assert.equal(options(switched).length, 1);
  }
  const ui = await app(); const old = deferred(), deletion = deferred(); ui.enqueue("POST " + library, () => old.promise); await ui.fire("native-library-load"); ui.enqueue("DELETE /api/amazon/registration", () => deletion.promise); await ui.fire("registration-delete"); cleared(ui); old.resolve(reply({}, 401)); await flush(); assert.equal(ui.get("desk").hidden, false); assert.equal(ui.get("native-library-load").disabled, true); deletion.resolve(reply({})); await flush(); assert.equal(ui.get("native-library-load").disabled, false);
  await ui.fire("logout"); await ui.fire("native-library-load"); assert.equal(calls(ui).length, 1, "signed-out controls cannot discover");
}
(async () => { await discoveryAndSelection(); await mappingsAndIsolation(); await emptyErrorsAndLocks(); await catalogReasonDiagnostics(); await rawConsent(); await staleAndClearing(); console.log("Native library actual-handler checks passed: explicit POST {}, disclosure/incomplete/empty/error semantics, safe full titles/IDs, saved-mapping-only choices, fill without read, native/probe locks and stale auth/credential headers/body/401/503/catch/finally isolation."); })().catch(error => { console.error(error); process.exitCode = 1; });
