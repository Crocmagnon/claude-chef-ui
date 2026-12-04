// Test du script de la page contre un faux DOM minimal : `mise run test-js`.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const html = readFileSync(new URL("./index.html", import.meta.url), "utf8");
const script = html.match(/<script>([\s\S]*)<\/script>/)[1];
const ID = "11111111-1111-4111-8111-111111111111";

class Text {
  constructor(data) { this.data = data; }
  get textContent() { return this.data; }
}
class Node {
  constructor(tagName = "") {
    this.tagName = tagName; this.children = []; this.dataset = {}; this.attrs = {}; this.hidden = false;
  }
  get textContent() { return this.children.map((c) => c.textContent).join(""); }
  set textContent(v) { this.children = v === "" ? [] : [new Text(v)]; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  // Comme le vrai DOM, ajouter un fragment ajoute ses enfants.
  append(...n) { this.children.push(...n.flatMap((c) => (c.tagName === "#fragment" ? c.children : [c]))); }
  replaceChildren(...n) { this.children = []; this.append(...n); }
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
  const make = (tag) => { const n = new Node(tag); all.push(n); return n; };
  const ctx = {
    document: {
      getElementById: (id) => (byId[id] ??= Object.assign(make(), { hidden: id === "empty" })),
      createElement: make,
      createDocumentFragment: () => make("#fragment"),
      createTextNode: (t) => new Text(t),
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

// ser rend un nœud en balisage compact ; le texte est échappé pour le distinguer d'un élément.
function ser(n) {
  if (n instanceof Text) return n.data.replaceAll("&", "&amp;").replaceAll("<", "&lt;");
  const kids = n.children.map(ser).join("");
  if (n.tagName === "#fragment") return kids;
  const attrs = Object.entries(n.attrs).map(([k, v]) => ` ${k}="${v}"`).join("");
  return n.tagName === "br" ? "<br>" : `<${n.tagName}${attrs}>${kids}</${n.tagName}>`;
}
const md = (text) => ser(page([ok("[]")]).get("renderMarkdown")(text));

const ok = (body) => ({ status: 200, body });
const live = `{"sessionId":"${ID}","name":"x","cwd":"/","live":true,"startedAt":"2026-01-01T00:00:00Z"}`;

for (const [name, responses, hadChild] of [
  ["[] dès le début", [ok("[]")], false],
  ["502 puis []", [{ status: 502, body: "Bad Gateway" }, ok("[]")], false],
  ["non-tableau puis []", [ok('{"a":1}'), ok("[]")], false],
  ["sessions puis []", [ok(`[${live}]`), ok("[]")], true],
]) {
  test("Aucune session est visible : " + name, async () => {
    const later = responses.length - 1;
    const p = page(responses);
    await p.tick();
    assert.equal(p.byId.live.hasChildNodes(), hadChild);
    for (let i = 0; i < later; i++) await p.refresh();
    assert.equal(p.byId.empty.hidden, false);
    assert.equal(p.byId["list-error"].textContent, "");
    assert.equal(p.byId.live.hasChildNodes(), false);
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

const cases = {
  "paragraphes, <br> pour un saut simple": ["a\nb\n\nc", "<p>a<br>b</p><p>c</p>"],
  "une liste interrompt un paragraphe": ["Étapes :\n- a", "<p>Étapes :</p><ul><li>a</li></ul>"],
  "un titre interrompt un paragraphe": ["a\n### T **x**\nb", "<p>a</p><h4>T <strong>x</strong></h4><p>b</p>"],
  "# sans espace est du texte": ["#a", "<p>#a</p>"],
  "bloc de code, information ignorée, rien d'interprété": [
    "a\n```go\nx **y** <b>\n\nz\n```\nfin", "<p>a</p><pre>x **y** &lt;b>\n\nz</pre><p>fin</p>"],
  "bloc de code non fermé": ["```\na\n\n- b", "<pre>a\n\n- b</pre>"],
  "~~~ est du texte": ["~~~\na\n~~~", "<p>~~~<br>a<br>~~~</p>"],
  "listes non ordonnées": ["- a\n* b\n+ c", "<ul><li>a</li><li>b</li><li>c</li></ul>"],
  "un élément indenté forme une liste imbriquée": [
    "- **a** :\n  - b\n  - c\n- d", "<ul><li><strong>a</strong> :<ul><li>b</li><li>c</li></ul></li><li>d</li></ul>"],
  "trois niveaux, ordonnés et non ordonnés mêlés": [
    "1. a\n   - b\n     1. c\n2. d",
    '<ol start="1"><li>a<ul><li>b<ol start="1"><li>c</li></ol></li></ul></li><li>d</li></ol>'],
  "retour de deux niveaux d'un coup": ["- a\n  - b\n    - c\n- d", "<ul><li>a<ul><li>b<ul><li>c</li></ul></li></ul></li><li>d</li></ul>"],
  "une ligne sans marqueur continue l'élément imbriqué": ["- a\n  - b\n    suite", "<ul><li>a<ul><li>b<br>suite</li></ul></li></ul>"],
  "changement de type dans un sous-niveau": ["- a\n  - b\n  1. c", '<ul><li>a<ul><li>b</li></ul><ol start="1"><li>c</li></ol></li></ul>'],
  "liste ordonnée qui commence à 3": ["3. a\n7. b", '<ol start="3"><li>a</li><li>b</li></ol>'],
  "3.14 est du texte": ["3.14 est pi", "<p>3.14 est pi</p>"],
  "-x est du texte": ["-x", "<p>-x</p>"],
  "une ligne sans marqueur continue l'élément": ["- a\nsuite\n- b\n\nfin", "<ul><li>a<br>suite</li><li>b</li></ul><p>fin</p>"],
  "deux lignes > forment une citation": ["> a\n> b\nc", "<blockquote><p>a<br>b</p></blockquote><p>c</p>"],
  "une ligne > vide sépare les paragraphes de la citation": ["> a\n>\n> **b**", "<blockquote><p>a</p><p><strong>b</strong></p></blockquote>"],
  "code, gras, italiques": ["`a *b*` **g** *i* _j_", "<p><code>a *b*</code> <strong>g</strong> <em>i</em> <em>j</em></p>"],
  "italique dans du gras": ["**a *b* c**", "<p><strong>a <em>b</em> c</strong></p>"],
  "__gras__ n'est pas reconnu": ["__g__", "<p>__g__</p>"],
  "un * isolé": ["a * b", "<p>a * b</p>"],
  "*.go et *.md": ["*.go et *.md", "<p>*.go et *.md</p>"],
  "snake_case_name": ["snake_case_name", "<p>snake_case_name</p>"],
  "a_b_c.go": ["a_b_c.go", "<p>a_b_c.go</p>"],
  "délimiteurs sans fermeture": ["**x et `y et _z", "<p>**x et `y et _z</p>"],
  "un \\* devient *": ["\\*a\\* \\b", "<p>*a* \\b</p>"],
  "un lien devient du texte": ["[doc](http://h/p) et ![i](u)", "<p>doc (http://h/p) et ![i](u)</p>"],
  "un [ dans le texte d'un lien n'en fait pas partie": ["[a [b](c)", "<p>[a b (c)</p>"],
  "une image dans un lien reste du texte": ["[![b](i)](l)", "<p>[![b](i)](l)</p>"],
  "un ( dans l'url d'un lien n'en fait pas partie": ["[a](b(c)", "<p>[a](b(c)</p>"],
  "un délimiteur ne se ferme pas dans un lien": ["*a [b*](u) c*", "<p><em>a b* (u) c</em></p>"],
  "un backtick dans un lien n'ouvre pas de code pour la fermeture": [
    "*a [`](u) *b* `x`", "<p><em>a ` (u) *b</em> <code>x</code></p>"],
  "un bloc de code indenté dans une liste": [
    "1. étape\n   ```bash\n   ls *.go _x_\n     suite\n   ```\n2. fin",
    "<ol start=\"1\"><li>étape</li></ol><pre>ls *.go _x_\n  suite</pre><ol start=\"2\"><li>fin</li></ol>"],
  "* * * et - - - restent du texte": ["* * *\n- - -", "<p>* * *<br>- - -</p>"],
  ">= en début de ligne n'est pas une citation": [">= 3 items", "<p>>= 3 items</p>"],
  "une ligne > interrompt un paragraphe": ["a\n> b", "<p>a</p><blockquote><p>b</p></blockquote>"],
  "CRLF": ["a\r\nb\r\n\r\nc", "<p>a<br>b</p><p>c</p>"],
  "chaîne vide": ["", ""],
  "sept # restent du texte": ["####### sept", "<p>####### sept</p>"],
  "tableau, règle, HTML brut restent du texte": [
    "| a | b |\n|---|---|\n---\n<b>x</b>", "<p>| a | b |<br>|---|---|<br>---<br>&lt;b>x&lt;/b></p>"],
};
for (const [name, [input, want]] of Object.entries(cases)) {
  test("markdown : " + name, () => assert.equal(md(input), want));
}

test("markdown : des délimiteurs sans fermeture restent linéaires", () => {
  const render = page([ok("[]")]).get("renderMarkdown");
  const t0 = performance.now();
  for (const t of ["*a _b **c ".repeat(20000), "[".repeat(40000), "![".repeat(40000), "[x](".repeat(40000)]) {
    render(t);
  }
  assert.ok(performance.now() - t0 < 1000, "rendu trop lent : " + (performance.now() - t0) + " ms");
});

test("markdown : seuls user et assistant sont rendus", () => {
  const p = page([ok("[]")], "#" + ID);
  const send = (ev) => p.sources[0].onmessage({ lastEventId: "", data: JSON.stringify(ev) });
  send({ kind: "assistant", text: "**a**" });
  send({ kind: "tool", text: "**a**" });
  send({ kind: "user", text: "**u**" });
  const [rendered, plain, user] = p.byId.transcript.children;
  assert.equal(ser(user.children[1]), "<div><p><strong>u</strong></p></div>");
  const body = (ev) => ev.children[1];
  assert.equal(body(rendered).className, "text md");
  assert.equal(ser(body(rendered)), "<div><p><strong>a</strong></p></div>");
  assert.equal(body(plain).className, "text");
  assert.equal(body(plain).textContent, "**a**");
});
