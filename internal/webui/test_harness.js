"use strict";
// Minimal offline DOM with real HTML structure. No handler/helper is reimplemented.
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");
const source = fs.readFileSync(path.join(__dirname, "assets/app.js"), "utf8");
const html = fs.readFileSync(path.join(__dirname, "index.html"), "utf8");
const flush = () => new Promise(resolve => setImmediate(resolve));
const deferred = () => { let resolve, reject; const promise = new Promise((a, b) => { resolve = a; reject = b; }); return { promise, resolve, reject }; };
const reply = (data, status = 200) => ({ ok: status >= 200 && status < 300, status, json: async () => data });
class Node {
  constructor(tag, document) { this.tagName = tag.toLowerCase(); this.document = document; this.children = []; this.events = {}; this.hidden = false; this.disabled = false; this.checked = false; this.value = ""; this._text = ""; }
  set textContent(value) { this._text = String(value); this.children = []; }
  get textContent() { return this._text + this.children.map(child => child.textContent).join(""); }
  set innerHTML(_) { throw new Error("HTML injection sink used"); }
  get lastElementChild() { return this.children.at(-1); }
  append(...nodes) { nodes.forEach(node => { node.parent = this; this.children.push(node); }); }
  appendChild(node) { this.append(node); return node; }
  replaceChildren(...nodes) { this.children = []; this._text = ""; this.append(...nodes); }
  addEventListener(event, callback) { this.events[event] = callback; }
  setAttribute(name, value) { this[name] = String(value); }
  removeAttribute(name) { delete this[name]; }
  focus() { this.document.activeElement = this; }
  descendants() { return this.children.flatMap(child => [child, ...child.descendants()]); }
  querySelector(selector) { return this.descendants().find(node => node.tagName === selector); }
}
async function app(options = {}) {
  const document = { hidden: !!options.hidden, events: {}, addEventListener(name, fn) { this.events[name] = fn; } };
  const root = new Node("document", document), stack = [root];
  document.createElement = tag => new Node(tag, document);
  document.getElementById = id => root.descendants().find(node => node.id === id) || null;
  document.querySelectorAll = selectors => [...new Set(selectors.split(",").flatMap(selector => {
    const [parent, tag] = selector.trim().split(" ");
    return document.getElementById(parent.slice(1)).descendants().filter(node => node.tagName === tag);
  }))];
  for (const match of html.matchAll(/<\/?([a-z][a-z0-9-]*)\b([^>]*)>/gi)) {
    const [full, tag, attrs] = match;
    if (full.startsWith("</")) { if (stack.at(-1).tagName === tag) stack.pop(); continue; }
    const node = document.createElement(tag);
    for (const attr of attrs.matchAll(/([\w-]+)(?:="([^"]*)")?/g)) node[attr[1]] = attr[2] === undefined ? true : attr[2];
    if (node.tagName === "option" && (node.selected || !stack.at(-1).value)) stack.at(-1).value = node.value;
    stack.at(-1).append(node);
    if (!["input", "meta", "link", "br"].includes(tag)) stack.push(node);
  }
  const get = document.getElementById;
  const mode = options.mode || "legacy", calls = [], queues = new Map();
  let session = options.session || (mode === "oidc" ? { csrf_token: "csrf-A", mode, identity: { issuer: "https://issuer.example", subject: "subject-A" } } : { csrf_token: "csrf-A" });
  const enqueue = (route, result) => { if (!queues.has(route)) queues.set(route, []); queues.get(route).push(result); };
  for (const [key, value] of Object.entries(options.routes || {})) enqueue(key, value);
  let saved = options.books || [];
  const fetch = async (requestPath, init) => {
    const call = { path: requestPath, method: init.method || "GET", init, body: init.body ? JSON.parse(init.body) : null }; calls.push(call);
    const key = call.method + " " + requestPath, queue = queues.get(key);
    if (queue && queue.length) { const result = queue.shift(); return typeof result === "function" ? result(call) : result; }
    if (requestPath === "/api/auth") return reply({ mode, login_path: mode === "oidc" ? "/auth/oidc/login" : "", mapping_management: mode === "oidc" });
    if (key === "GET /api/session" || requestPath === "/api/login") return reply(session);
    if (key === "DELETE /api/session") return reply({ ok: true });
    if (requestPath === "/api/connections" || requestPath === "/api/connections/kosync/test") return reply({ amazon: { state: "connected", message: "Amazon A" }, kosync: { state: "connected", message: "kosync A" }, registration: { available: true, state: "registered_unverified", marketplace: get("registration-marketplace").value } });
    if (requestPath === "/api/status") return reply({ poller_alive: true, polling: false });
    if (requestPath === "/api/books") return reply({ books: [] });
    if (requestPath === "/api/mappings") { if (call.method === "PUT") saved = call.body.books; return reply({ books: saved }); }
    if (requestPath === "/api/connections/registration/library") return reply({ source: "amazon_website", experimental: true, complete: false, books: [{ asin: "B000000000", title: "Synthetic Amazon document" }], observed_at: "2026-01-02T03:05:06Z" });
    if (requestPath === "/api/connections/registration/progress") return reply({ experimental: true, read_only: true, content_type: "PDOC", record_type: "kindle.lpr", location: "90071992547409931234567890", location_kind: "integer", creation_time: "2026-01-02T03:04:05Z", observed_at: "2026-01-02T03:05:06Z" });
    if (requestPath === "/api/amazon/registration/start") return reply({ transaction_id: call.body.marketplace + "-transaction", marketplace: call.body.marketplace, login_url: `https://www.amazon.${call.body.marketplace === "de" ? "de" : "com"}/ap/signin?synthetic=1` });
    if (requestPath === "/api/amazon/registration/complete" || requestPath.startsWith("/api/connections/") || requestPath === "/api/amazon/registration") return reply({ ok: true });
    throw new Error("Unexpected synthetic request: " + key);
  };
  const navigations = [], intervals = [], windowEvents = {}, confirmations = [];
  vm.runInNewContext(source, { document, fetch, URL, TextEncoder, window: { addEventListener: (name, fn) => { windowEvents[name] = fn; }, location: { origin: "https://desk.example", assign: value => navigations.push(value) } }, setTimeout: (fn, delay) => { const timer = setTimeout(fn, delay); timer.unref(); return timer; }, clearTimeout, setInterval: fn => { intervals.push(fn); }, confirm: message => { confirmations.push(message); return options.confirm !== false; } });
  await flush();
  return { get, calls, enqueue, document, navigations, intervals, windowEvents, confirmations, setSession: data => { session = data; },
    async fire(id, event = "click") { const node = get(id); if (!node || !node.events[event]) throw new Error("Missing handler: " + id + " " + event); node.events[event]({ preventDefault() {} }); await flush(); },
    async submit(id) { await this.fire(id, "submit"); },
    select(value) { get("registration-marketplace").value = value; get("registration-marketplace").events.change(); },
    rows() { return get("mapping-rows").children; },
    async input(index, key, value) { const node = get(`mapping-${index}-${key}`); node.value = value; node.events.input(); await flush(); },
    completions() { return calls.filter(call => call.path === "/api/amazon/registration/complete"); },
  };
}
module.exports = { app, reply, deferred, flush, source, html };
