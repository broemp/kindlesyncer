"use strict";
const assert = require("node:assert/strict");
const {app, reply, deferred, flush} = require("./test_harness.js");
const path = "/api/sync/preview";
const calls = ui => ui.calls.filter(c => c.path === path);
const result = {mode:"manual", direction:"kindle_to_kosync", eligible:false, writes_enabled:false, source:{location:"123",location_kind:"integer",record_type:"kindle.lpr",observed_at:"2026-01-01T00:00:00Z"},target:{progress:"synthetic",percentage:0.2},observed_at:"2026-01-01T00:00:01Z",blocked_reasons:[{code:"native_location_unmapped"},{code:"pairing_unverified"}]};
(async()=>{
 const ui=await app(); await ui.fire("refresh"); ui.intervals.forEach(fn=>fn()); await flush(); assert.equal(calls(ui).length,0);
 ui.get("native-asin").value="a".repeat(33); ui.get("sync-document").value="hash"; await ui.submit("sync-preview-form"); assert.equal(calls(ui).length,0);
 ui.get("native-asin").value="AbCd123456"; ui.enqueue("POST "+path,reply(result)); await ui.submit("sync-preview-form"); assert.equal(calls(ui).length,1); assert.deepEqual(calls(ui)[0].body,{native_document_id:"AbCd123456",kosync_document:"hash"}); assert.equal(ui.get("sync-result").hidden,false); assert.match(ui.get("sync-feedback").textContent,/No progress was written/);
 const pending=deferred(); ui.enqueue("POST "+path,()=>pending.promise); await ui.submit("sync-preview-form"); await ui.fire("logout"); pending.resolve(reply(result)); await flush(); assert.equal(ui.get("sync-document").value,""); assert.equal(ui.get("sync-result").hidden,true);
 const err=await app(); err.get("native-asin").value="AbCd123456"; err.get("sync-document").value="hash"; err.enqueue("POST "+path,reply({error:"secret raw payload"},502)); await err.submit("sync-preview-form"); assert.doesNotMatch(err.get("sync-feedback").textContent,/secret/);
 for (const boundary of ["registration-delete", "kosync-disconnect", "logout"]) for (const status of [200,401,503]) {
  const u=await app({mode:"oidc"}); u.get("native-asin").value="AbCd123456"; u.get("sync-document").value="private_hash";
  const pending=deferred(); u.enqueue("POST "+path,()=>pending.promise); await u.submit("sync-preview-form");
  await u.fire(boundary); pending.resolve(reply(status===200 ? result : {error:"private provider response"},status)); await flush();
  assert.equal(u.get("sync-result").hidden,true,boundary+" stale "+status); assert.equal(u.get("sync-document").value,""); assert.doesNotMatch(u.get("sync-feedback").textContent,/private|Preview complete/);
  if (boundary!=="logout") assert.equal(u.get("desk").hidden,false,"stale provider 401 must not sign out");
 }
 const explicit=await app(); await explicit.fire("native-library-load"); explicit.get("native-book").value="0"; await explicit.fire("native-book","change"); await explicit.fire("refresh");
 explicit.get("url").value="https://synthetic.invalid"; explicit.get("username").value="test"; explicit.get("credential").value="test"; await explicit.submit("kosync-form");
 assert.equal(calls(explicit).length,0,"selection, refresh and credential save never preview");
 const pasted=await app(); const before=pasted.calls.length; pasted.get("native-asin").value="a".repeat(33); await pasted.fire("native-asin","input"); pasted.get("sync-document").value="hash"; await pasted.submit("sync-preview-form"); assert.equal(pasted.calls.length,before,"33-character paste sends no request");
 console.log("Manual preview synthetic handler checks passed.");
})().catch(e=>{console.error(e);process.exitCode=1});
