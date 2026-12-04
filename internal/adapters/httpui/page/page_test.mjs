// Test du script de la page contre un faux DOM minimal : `mise run test-js`.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const html = readFileSync(new URL("./index.html", import.meta.url), "utf8");
const script = html.match(/<script>([\s\S]*)<\/script>/)[1];
const ID = "11111111-1111-4111-8111-111111111111";

class Node {
  constructor() { this.children = []; this.dataset = {}; this.hidden = false; this.textContent = ""; }
  append(...n) { this.children.push(...n); }
  replaceChildren(...n) { this.children = n; }
  addEventListener() {}
  hasChildNodes() { return this.children.length > 0; }
  get lastChild() { return this.children.at(-1); }
  remove() { for (const n of all) n.children = n.children.filter((c) => c !== this); }
}
let all;

// page charge le script ; responses est la suite des réponses de /api/sessions (la dernière se répète).
function page(responses, hash = "") {
  all = [];
  const byId = {};
  const timers = [];
  const sources = [];
  const make = () => { const n = new Node(); all.push(n); return n; };
  const ctx = {
    document: {
      getElementById: (id) => (byId[id] ??= Object.assign(make(), { hidden: id === "empty" })),
      createElement: make,
      querySelectorAll: () => [],
    },
    location: { hash },
    window: { addEventListener() {} },
    fetch: async () => {
      const r = responses.length > 1 ? responses.shift() : responses[0];
      return { ok: r.status === 200, status: r.status, text: async () => r.body };
    },
    EventSource: class { constructor(url) { this.url = url; sources.push(this); } close() {} },
    setTimeout: (f) => timers.push(f),
    clearTimeout() {},
  };
  vm.createContext(ctx);
  vm.runInContext(script, ctx);
  const tick = () => new Promise((r) => setImmediate(r));
  return {
    byId, sources, tick,
    async refresh() { await tick(); timers.shift()(); await tick(); },
    get: (name) => vm.runInContext(name, ctx),
  };
}

const ok = (body) => ({ status: 200, body });
const live = `{"sessionId":"${ID}","name":"x","cwd":"/","live":true,"startedAt":"2026-01-01T00:00:00Z"}`;

for (const [name, responses] of Object.entries({
  "[] dès le début": [ok("[]")],
  "502 puis []": [{ status: 502, body: "Bad Gateway" }, ok("[]")],
  "non-tableau puis []": [ok('{"a":1}'), ok("[]")],
  "sessions puis []": [ok(`[${live}]`), ok("[]")],
})) {
  test("Aucune session est visible : " + name, async () => {
    const later = responses.length - 1;
    const p = page(responses);
    await p.tick();
    for (let i = 0; i < later; i++) await p.refresh();
    assert.equal(p.byId.empty.hidden, false);
  });
}

test("un truncated après reset ne ramène pas l'ancien offset", () => {
  const p = page([ok("[]")], "#" + ID);
  const send = (id, ev) => p.sources[0].onmessage({ lastEventId: id, data: JSON.stringify(ev) });
  send("10", { kind: "user", text: "a" });
  assert.equal(p.get("lastId"), "10");
  send("10", { kind: "reset" });
  send("10", { kind: "truncated", skipped: 2 });
  assert.equal(p.get("lastId"), null);
});
