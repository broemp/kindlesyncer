"use strict";
const assert = require("node:assert/strict");
const {app, reply, deferred, flush} = require("./test_harness.js");
const prepare = "/api/sync/manual/prepare", commit = "/api/sync/manual/commit";
const plan = (init=false) => ({plan_token:"private-token", expires_at:new Date(Date.now()+120000).toISOString(),source_kind:"USER_CONFIRMED_LOCAL_POSITION",document:"Doc_1",progress:"/body/p[1]",percentage:0.42,target_state:init?"not_found":"present",before:init?null:{progress:"old",percentage:0.2},requires_initialize:init,warnings:["Review carefully"]});
const outcomes = {
 verified: {state:"verified",source_kind:"USER_CONFIRMED_LOCAL_POSITION",write_attempted:true,readback_verified:true,acknowledgement:"grimmory_status",uncertain_write_ack:false,warnings:[]},
 already_current: {state:"already_current",source_kind:"USER_CONFIRMED_LOCAL_POSITION",write_attempted:false,readback_verified:false,acknowledgement:"none",uncertain_write_ack:false,warnings:[]},
 outcome_unknown: {state:"outcome_unknown",source_kind:"USER_CONFIRMED_LOCAL_POSITION",write_attempted:true,readback_verified:false,acknowledgement:"none",uncertain_write_ack:true,warnings:["Review target before another write; do not retry blindly."]}
};
const failure = attempted => ({code:"manual_unavailable",error:"synthetic private error",write_attempted:attempted,readback_verified:false,warnings:attempted?["Review target before another write; do not retry blindly."]:[]});
function fill(u) { u.get("manual-document").value="Doc_1"; u.get("manual-progress").value="/body/p[1]"; u.get("manual-percentage").value="0.42"; }
async function ready(init=false) { const u=await app(); fill(u); u.enqueue("POST "+prepare,reply(plan(init))); await u.submit("manual-form"); return u; }
(async()=>{
 const u=await app(); fill(u); await u.fire("manual-document","input"); await u.fire("refresh"); assert.equal(u.calls.filter(c=>c.path.startsWith("/api/sync/manual/")).length,0);
 u.get("manual-document").value="bad-id"; await u.submit("manual-form"); assert.equal(u.calls.filter(c=>c.path===prepare).length,0);
 for (const [id,value] of [["manual-progress","a\nb"],["manual-progress","a".repeat(16385)],["manual-percentage","1.1"]]) { fill(u); u.get(id).value=value; await u.submit("manual-form"); assert.equal(u.calls.filter(c=>c.path===prepare).length,0); }
 for (const state of ["verified","already_current","outcome_unknown"]) { const a=await ready(); assert.deepEqual(a.calls.find(c=>c.path===prepare).body,{document:"Doc_1",progress:"/body/p[1]",percentage:0.42}); assert.equal(a.get("manual-commit").disabled,true); a.get("manual-ack").checked=true; await a.fire("manual-ack","change"); a.enqueue("POST "+commit,reply(outcomes[state])); await a.fire("manual-commit"); assert.equal(a.calls.filter(c=>c.path===commit).length,1); assert.match(a.get("manual-feedback").textContent,state==="verified"?/target GET/:state==="already_current"?/no write/i:/Review the target/); await a.fire("manual-commit"); assert.equal(a.calls.filter(c=>c.path===commit).length,1); assert.doesNotMatch(a.get("diagnostics").textContent,/Doc_1|body|private-token/); }
 const acknowledged=await ready(); acknowledged.get("manual-ack").checked=true; await acknowledged.fire("manual-ack","change"); acknowledged.enqueue("POST "+commit,reply({...outcomes.verified,acknowledgement:"none",uncertain_write_ack:true})); await acknowledged.fire("manual-commit"); assert.match(acknowledged.get("manual-feedback").textContent,/acknowledgement was uncertain/i); assert.match(acknowledged.get("manual-feedback").textContent,/does not verify a device pull or navigation/i);
 const grimmory=await ready(); grimmory.get("manual-ack").checked=true; await grimmory.fire("manual-ack","change"); grimmory.enqueue("POST "+commit,reply(outcomes.verified)); await grimmory.fire("manual-commit"); assert.match(grimmory.get("manual-feedback").textContent,/does not supply a write time/i);
 const i=await ready(true); i.get("manual-ack").checked=true; await i.fire("manual-ack","change"); assert.equal(i.get("manual-commit").disabled,true); i.get("manual-init").checked=true; await i.fire("manual-init","change"); i.enqueue("POST "+commit,reply(outcomes.already_current)); await i.fire("manual-commit"); assert.equal(i.calls.find(c=>c.path===commit).body.allow_initialize,true);
 const a=await ready(); a.get("manual-ack").checked=true; await a.fire("manual-ack","change"); const p=deferred(); a.enqueue("POST "+commit,()=>p.promise); await a.fire("manual-commit"); await a.fire("manual-commit"); assert.equal(a.calls.filter(c=>c.path===commit).length,1); p.resolve(reply(failure(true),502)); await flush(); assert.match(a.get("manual-feedback").textContent,/Review the target/);
 for(const boundary of ["logout","kosync-disconnect"]) { const x=await app(); fill(x); const pending=deferred(); x.enqueue("POST "+prepare,()=>pending.promise); await x.submit("manual-form"); await x.fire(boundary); pending.resolve(reply(plan())); await flush(); assert.equal(x.get("manual-plan").hidden,true); }
 const e=await ready(); await e.fire("manual-document","input"); assert.equal(e.get("manual-plan").hidden,true); assert.equal(e.get("manual-commit").disabled,true);
 const expired=await app(); fill(expired); expired.enqueue("POST "+prepare,reply({...plan(),expires_at:new Date(Date.now()-1000).toISOString()})); await expired.submit("manual-form"); assert.equal(expired.get("manual-plan").hidden,true);
 for (const boundary of ["logout","kosync-disconnect"]) { const x=await ready(); x.get("manual-ack").checked=true; await x.fire("manual-ack","change"); const pending=deferred(); x.enqueue("POST "+commit,()=>pending.promise); await x.fire("manual-commit"); await x.fire(boundary); pending.resolve(reply(outcomes.verified)); await flush(); assert.doesNotMatch(x.get("manual-feedback").textContent,/Verified/); assert.match(boundary==="logout" ? x.get("login-message").textContent : x.get("manual-feedback").textContent,/Outcome unknown/); }
 const changed=await app({mode:"oidc"}); fill(changed); const delayed=deferred(); changed.enqueue("POST "+prepare,()=>delayed.promise); await changed.submit("manual-form"); changed.setSession({csrf_token:"csrf-B",mode:"oidc",identity:{issuer:"https://issuer.example",subject:"subject-B"}}); await changed.fire("refresh"); delayed.resolve(reply(plan())); await flush(); assert.equal(changed.get("manual-plan").hidden,true); assert.equal(changed.get("manual-document").value,"");
 const conflict=await ready(); conflict.get("manual-ack").checked=true; await conflict.fire("manual-ack","change"); conflict.enqueue("POST "+commit,reply(failure(false),409)); await conflict.fire("manual-commit"); assert.match(conflict.get("manual-feedback").textContent,/new plan/i); await conflict.fire("manual-commit"); assert.equal(conflict.calls.filter(c=>c.path===commit).length,1);
 // A dispatched commit is uncertain unless the decoded error explicitly says false.
 for (const [label, response, unknown] of [
  ["network failure", () => Promise.reject(new Error("network unavailable")), true],
  ["undecodable 409", {ok:false,status:409,json:async()=>{throw new Error("bad JSON");}}, true],
  ["missing flag 409", reply({code:"manual_stale",error:"synthetic private error"},409), true],
  ["nonboolean flag 409", reply({write_attempted:"false"},409), true],
  ["explicit false 409", reply(failure(false),409), false],
  ["attempted 502", reply(failure(true),502), true]
 ]) {
  const x=await ready(); x.get("manual-ack").checked=true; await x.fire("manual-ack","change");
  x.enqueue("POST "+commit,response); const before=x.calls.length; await x.fire("manual-commit"); await x.fire("manual-commit"); await flush();
  assert.equal(x.calls.length,before+1,label+" sends exactly one request"); assert.equal(x.calls.filter(c=>c.path===commit).length,1);
  const feedback=x.get("manual-feedback").textContent; assert.doesNotMatch(feedback,/synthetic private error/);
  if (unknown) { assert.match(feedback,/might already have applied/i,label); assert.match(feedback,/do not retry blindly/i,label); }
  else { assert.match(feedback,/not attempted/i,label); assert.doesNotMatch(feedback,/Outcome unknown/i); }
 }
 const unauthorized=await ready(); unauthorized.get("manual-ack").checked=true; await unauthorized.fire("manual-ack","change"); unauthorized.enqueue("POST "+commit,reply(failure(true),401)); const n=unauthorized.calls.length; await unauthorized.fire("manual-commit"); await flush(); assert.equal(unauthorized.calls.length,n+1); assert.match(unauthorized.get("login-message").textContent,/might already have applied/i); assert.doesNotMatch(unauthorized.get("login-message").textContent,/synthetic private error/);
 for (const boundary of ["session","kosync-disconnect","kosync-save"]) {
  const x=await app({mode:"oidc"}); fill(x); x.enqueue("POST "+prepare,reply(plan())); await x.submit("manual-form"); x.get("manual-ack").checked=true; await x.fire("manual-ack","change"); assert.equal(x.get("manual-commit").disabled,false);
  if (boundary==="session") { x.setSession({csrf_token:"csrf-B",mode:"oidc",identity:{issuer:"https://issuer.example",subject:"subject-B"}}); await x.fire("refresh"); }
  else if (boundary==="kosync-disconnect") await x.fire("kosync-disconnect");
  else { x.get("url").value="https://synthetic.invalid"; x.get("username").value="synthetic"; x.get("credential").value="synthetic"; await x.submit("kosync-form"); }
  const before=x.calls.length; await x.fire("manual-commit"); assert.equal(x.calls.length,before,boundary+" stale plan must send no request"); assert.equal(x.calls.filter(c=>c.path===commit).length,0);
 }
 for (const id of ["manual-document","manual-progress","manual-percentage"]) { const x=await ready(); x.get("manual-ack").checked=true; await x.fire("manual-ack","change"); await x.fire(id,"input"); const before=x.calls.length; await x.fire("manual-commit"); assert.equal(x.calls.length,before,id+" edit must invalidate"); }
 const expiry=await app(); fill(expiry); expiry.enqueue("POST "+prepare,reply({...plan(),expires_at:new Date(Date.now()+250).toISOString()})); await expiry.submit("manual-form"); expiry.get("manual-ack").checked=true; await expiry.fire("manual-ack","change"); await new Promise(resolve=>setTimeout(resolve,300)); const beforeExpiry=expiry.calls.length; await expiry.fire("manual-commit"); assert.equal(expiry.calls.length,beforeExpiry); assert.equal(expiry.get("manual-plan").hidden,true);
 console.log("Manual write synthetic handler checks passed.");
})().catch(e=>{console.error(e);process.exitCode=1});
