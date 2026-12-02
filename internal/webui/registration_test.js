"use strict";
// Offline tests of the actual UI handlers with an in-memory DOM/fetch stub.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");
const source = fs.readFileSync(path.join(__dirname, "assets/app.js"), "utf8");
const html = fs.readFileSync(path.join(__dirname, "index.html"), "utf8");
const flush = () => new Promise(resolve => setImmediate(resolve));
const profileMatch = source.match(/  function registrationProfile\(marketplace\) \{[\s\S]*?\n  \}/);
const loginMatch = source.match(/  function registrationLoginURL\(value, marketplace\) \{[\s\S]*?\n  \}/);
assert.ok(profileMatch && loginMatch, "closed profile/link helpers exist");
const registrationProfile = vm.runInNewContext(`(${profileMatch[0].trim()})`);
const registrationLoginURL = vm.runInNewContext(`(${loginMatch[0].trim()})`, { registrationProfile, URL });
const login = marketplace => `https://${marketplace === "de" ? "www.amazon.de" : "www.amazon.com"}/ap/signin?synthetic=1`;
for (const marketplace of ["us", "de"]) {
  assert.equal(registrationLoginURL(login(marketplace), marketplace).href, login(marketplace));
  assert.throws(() => registrationLoginURL(login(marketplace === "de" ? "us" : "de"), marketplace), /selected Amazon marketplace/);
}
for (const bad of ["DE", "fr", "de ", "__proto__", "https://www.amazon.de"]) {
  assert.throws(() => registrationProfile(bad), /Select Amazon.de Germany or Amazon.com US/);
}
const invalidLinks = [
  "https://www.amazon.com/ap/signin?x=1", "https://evil.example/ap/signin?x=1",
  "https://www.amazon.de/ap/maplanding?x=1", "https://www.amazon.de/ap%2fsignin?x=1",
  "http://www.amazon.de/ap/signin?x=1", "https://user@www.amazon.de/ap/signin?x=1",
  "https://www.amazon.de:443/ap/signin?x=1", "https://www.amazon.de/ap/signin?x=1#",
  "https://www.amazon.de/ap/signin/extra?x=1", "/ap/signin?x=1", "not-a-url",
];
for (const value of invalidLinks) assert.throws(() => registrationLoginURL(value, "de"));
assert.match(html, /<select id="registration-marketplace"><option value="de" selected>Amazon.de — Germany<\/option><option value="us">Amazon.com — US<\/option><\/select>/);
assert.match(html, /id="registration-consent" type="checkbox" required/);

async function app(startResult = marketplace => ({ transaction_id: `${marketplace}-transaction`, marketplace, login_url: login(marketplace) })) {
  const ui = await require("./test_harness.js").app({ hidden: true, routes: {
    "POST /api/amazon/registration/start": async call => require("./test_harness.js").reply(await startResult(call.body.marketplace)),
  } });
  ui.get("registration-consent").checked = true;
  return ui;
}

async function run() {
  const ui = await app();
  assert.equal(ui.get("registration-marketplace").value, "de", "German UI default is explicit");
  ui.get("registration-consent").checked = false;
  await ui.submit("registration-start");
  assert.equal(ui.calls.filter(call => call.path.endsWith("/start")).length, 0, "unchecked consent cannot start registration");
  assert.match(ui.get("registration-feedback").textContent, /consent/);
  ui.get("registration-consent").checked = true;
  await ui.submit("registration-start");
  assert.deepEqual(ui.calls.find(call => call.path.endsWith("/start")).body, { confirm_device_registration: true, marketplace: "de" });
  assert.equal(ui.get("registration-link").href, login("de"));
  ui.get("landing-url").value = "synthetic-old-landing-url";
  ui.select("us");
  assert.equal(ui.get("landing-url").value, "");
  assert.equal(ui.get("registration-link").href, undefined);
  assert.equal(ui.get("registration-step").hidden, true);
  await ui.submit("registration-complete");
  assert.equal(ui.completions().length, 0, "selector changes clear the pending transaction");
  await ui.submit("registration-start");
  assert.equal(ui.get("registration-link").href, login("us"));
  ui.get("landing-url").value = "https://www.amazon.com/ap/maplanding?openid.oa2.authorization_code=synthetic";
  await ui.submit("registration-complete");
  assert.deepEqual(ui.completions()[0].body, { transaction_id: "us-transaction", landing_url: "https://www.amazon.com/ap/maplanding?openid.oa2.authorization_code=synthetic" });
  assert.equal(ui.get("landing-url").value, "");
  assert.match(ui.get("registration-feedback").textContent, /native progress access is not verified by registration/);
  assert.match(ui.get("registration-feedback").textContent, /Automatic sync, native conversion and native writes are not implemented/);
  assert.match(ui.get("registration").textContent, /Amazon.com \(US\)/);

  for (const value of invalidLinks) {
    const invalid = await app(marketplace => ({ transaction_id: "synthetic", marketplace, login_url: value }));
    await invalid.submit("registration-start");
    assert.equal(invalid.get("registration-link").href, undefined, "invalid/cross-profile link is never installed");
    assert.equal(invalid.get("registration-step").hidden, true);
    await invalid.submit("registration-complete");
    assert.equal(invalid.completions().length, 0, "invalid start link leaves no usable transaction");
  }
  const mismatch = await app(() => ({ transaction_id: "synthetic", marketplace: "us", login_url: login("de") }));
  await mismatch.submit("registration-start");
  assert.equal(mismatch.get("registration-link").href, undefined, "response profile must match the selector");

  let resolveStart;
  const stale = await app(() => new Promise(resolve => { resolveStart = resolve; }));
  await stale.submit("registration-start");
  stale.select("us");
  resolveStart({ transaction_id: "old-de-transaction", marketplace: "de", login_url: login("de") });
  await flush();
  assert.equal(stale.get("registration-link").href, undefined, "late response cannot restore old selection");
  assert.equal(stale.get("registration-step").hidden, true);
  await stale.submit("registration-complete");
  assert.equal(stale.completions().length, 0);
  console.log(`Registration UI checks passed: 2 profiles, 5 invalid selections, ${invalidLinks.length} invalid links, selection invalidation and stale-response guard.`);
}
run().catch(error => { console.error(error); process.exitCode = 1; });
