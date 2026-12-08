// Test du script de la page contre un faux DOM minimal : `mise run test-js`.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const html = readFileSync(new URL("./index.html", import.meta.url), "utf8");
const script = readFileSync(new URL("./app.js", import.meta.url), "utf8");
const ID = "11111111-1111-4111-8111-111111111111";
// Instant figé pour la page chargée par page() ; null : l'horloge réelle. Un test qui suppose que
// l'horloge n'est pas un jour des fixtures fige un instant loin d'elles avec farFromFixtures,
// sinon il échoue le jour où l'horloge réelle y tombe (le 5 décembre 2026).
let frozen = null;
function frozenAt(iso, fn) {
  frozen = Date.parse(iso);
  try { return fn(); } finally { frozen = null; }
}
const farFromFixtures = (fn) => frozenAt("2030-01-15T12:00:00Z", fn);

class Text {
  constructor(data) { this.data = data; }
  get textContent() { return this.data; }
}
class Node {
  constructor(tagName = "") {
    this.tagName = tagName; this.children = []; this.dataset = {}; this.attrs = {}; this.hidden = false;
    this.style = { setProperty(k, v) { this[k] = v; } }; this.classes = new Set(); this.listeners = {}; this.open = false;
    this.classList = { toggle: (c, on) => (on ? this.classes.add(c) : this.classes.delete(c)) };
  }
  get textContent() { return this.children.map((c) => c.textContent).join(""); }
  set textContent(v) { this.children = v === "" ? [] : [new Text(v)]; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  // Comme le vrai DOM, ajouter un fragment ajoute ses enfants, et une chaîne devient du texte.
  append(...n) {
    const added = n.map((c) => (typeof c === "string" ? new Text(c) : c)).flatMap((c) => (c.tagName === "#fragment" ? c.children : [c]));
    for (const c of added) c.parentNode = this;
    this.children.push(...added);
  }
  replaceChildren(...n) { this.children = []; this.append(...n); }
  addEventListener(type, fn) { this.listeners[type] = fn; }
  hasChildNodes() { return this.children.length > 0; }
  get lastChild() { return this.children.at(-1); }
  get nextElementSibling() { const c = this.parentNode.children; return c[c.indexOf(this) + 1] ?? null; }
  get previousElementSibling() { const c = this.parentNode.children; return c[c.indexOf(this) - 1] ?? null; }
  remove() { for (const n of all) n.children = n.children.filter((c) => c !== this); }
  // Comme un navigateur, un élément désactivé ne prend pas le focus.
  // focusOptions : les options du dernier focus(), que le navigateur suivrait (preventScroll).
  focus(o) { if (!this.disabled) { doc.activeElement = this; this.focusOptions = o; } }
  setSelectionRange(start, end) { this.selectionStart = start; this.selectionEnd = end; }
  // Position à l'écran : rect, posé par le test (le faux DOM n'a pas de mise en page).
  getBoundingClientRect() { return this.rect ?? { top: 0, bottom: 0, height: 0 }; }
  setPointerCapture(id) { this.captured = id; }
}
let all;
let doc;

// page charge le script ; responses est la suite des réponses de /api/sessions (la dernière se répète),
// usageResponse celle de /api/usage (204 par défaut).
// narrow simule un écran étroit (matchMedia).
// opts.refuseWrites : localStorage refuse d'écrire, comme en navigation privée sur Safari.
// opts : storage et session sont le localStorage et le sessionStorage (objets simples, partageables
// entre deux pages), pathname et search l'adresse de la page.
function page(responses, hash = "", usageResponse = { status: 204, body: "" }, narrow = false, opts = {}) {
  all = [];
  const store = (o = {}) => ({
    getItem: (k) => (k in o ? o[k] : null),
    setItem: (k, v) => { o[k] = String(v); },
    removeItem: (k) => { delete o[k]; },
  });
  const storage = opts.storage ?? {};
  const session = opts.session ?? {};
  const fetched = [];
  const assigned = [];
  const headers = (r) => ({ get: (n) => r.headers?.[n] ?? null });
  const byId = {};
  const timers = [];
  const soon = [];
  let nextTimer = 1;
  // Les autres timers (reconnexions), avec leur délai : ils ne se mêlent pas à ceux de la liste.
  const delayed = [];
  const sources = [];
  const sockets = [];
  const terms = [];
  const fits = { n: 0 };
  const winListeners = {};
  const copied = [];
  const warned = [];
  // Écritures de la page : chacune notée, réponses prises dans replies (204 par défaut).
  const posts = [];
  const replies = [];
  const make = (tag) => { const n = new Node(tag); all.push(n); return n; };
  const docListeners = {};
  doc = {
    activeElement: null,
    visibilityState: "visible",
    addEventListener: (type, fn) => { docListeners[type] = fn; },
    body: make("body"),
    getElementById: (id) => (byId[id] ??= Object.assign(make(), { hidden: id === "empty" })),
      createElement: make,
      createElementNS: (_ns, tag) => make(tag),
      createDocumentFragment: () => make("#fragment"),
      createTextNode: (t) => new Text(t),
      fonts: opts.fonts,
      querySelectorAll: (sel) => all.filter((n) => sel.startsWith(".") && (n.className || "").split(" ").includes(sel.slice(1))),
  };
  const replaced = [];
  const location = { hash, host: "chef.test", protocol: "https:", pathname: opts.pathname ?? "/", search: opts.search ?? "", assign: (u) => { assigned.push(u); } };
  const ctx = {
    document: doc,
    location,
    history: { replaceState: (state, title, url) => { replaced.push(url); if (url.startsWith("#")) location.hash = url; } },
    localStorage: opts.refuseWrites ? { ...store(storage), setItem: () => { throw new Error("QuotaExceededError"); } } : store(storage),
    sessionStorage: store(session),
    navigator: { clipboard: { writeText: async (t) => { if (opts.clipboard?.refuses) throw new Error("NotAllowedError"); copied.push(t); } } },
    console: { warn: (...a) => warned.push(a) },
    window: { addEventListener: (type, fn) => { winListeners[type] = fn; }, matchMedia: () => ({ matches: narrow, addEventListener: (type, f) => opts.mediaListeners?.push([type, f]) }) },
    fetch: async (url, init) => {
      fetched.push({ url, key: init?.headers?.["X-Chef-Key"] });
      if (init?.method === "POST") {
        // Un corps JSON est relu ; un autre (l'image collée) est gardé tel quel.
        const json = init.headers?.["Content-Type"] === "application/json";
        posts.push({ url, body: json ? JSON.parse(init.body) : init.body, headers: init.headers });
        const r = replies.length ? replies.shift() : { status: 204, body: "" };
        if (r.throws) throw new Error(r.throws);
        return { ok: r.status >= 200 && r.status < 300, status: r.status, json: async () => JSON.parse(r.body) };
      }
      if (url === "/api/usage") {
        const u = usageResponse;
        return { ok: u.status === 200, status: u.status, headers: headers(u), json: async () => JSON.parse(u.body) };
      }
      const r = responses.length > 1 ? responses.shift() : responses[0];
      r.during?.();
      // Un tableau de sessions nu, que les tests écrivent encore, est servi comme l'objet du serveur
      // (served) ; raw laisse le corps tel quel.
      const body = !r.raw && typeof r.body === "string" && r.body.startsWith("[") ? JSON.stringify(served(JSON.parse(r.body))) : r.body;
      return { ok: r.status === 200, status: r.status, headers: headers(r), text: async () => body };
    },
    EventSource: class {
      constructor(url) { this.url = url; this.on = {}; sources.push(this); }
      addEventListener(type, fn) { this.on[type] = fn; }
      close() {}
    },
    // Le terminal : xterm.js et le WebSocket sont des doublures qui notent ce que la page leur fait.
    WebSocket: opts.noTerminal ? undefined : class {
      constructor(url) { this.url = url; this.sent = []; this.readyState = 0; this.closed = null; sockets.push(this); }
      send(d) { this.sent.push(d); }
      close(code) { this.closed = code; this.readyState = 3; }
    },
    Terminal: opts.noTerminal ? undefined : class {
      constructor(o) {
        this.options = o; this.modes = { applicationCursorKeysMode: false }; this.cols = 80; this.rows = 24; this.written = []; this.on = {}; this.resets = 0; this.disposed = false;
        this.osc = {};
        this.parser = { registerOscHandler: (id, f) => { this.osc[id] = f; return { dispose() {} }; } };
        terms.push(this);
      }
      loadAddon() {}
      open(e) { this.el = e; }
      onData(f) { this.on.data = f; }
      onBinary(f) { this.on.binary = f; }
      onResize(f) { this.on.resize = f; }
      attachCustomKeyEventHandler(f) { this.on.key = f; }
      write(d) { this.written.push(d); }
      paste(t) { this.pasted = (this.pasted ?? []).concat(t); this.on.data?.(t); }
      reset() { this.resets++; }
      focus() { this.focused = true; }
      dispose() { this.disposed = true; }
    },
    TextEncoder,
    TextDecoder,
    atob,
    FitAddon: opts.noTerminal ? undefined : { FitAddon: class { fit() { fits.n++; } } },
    getComputedStyle: opts.computedStyle,
    // Seuls les timers de la liste (3 s) vont dans timers ; ceux de /api/usage (60 s) sont ignorés.
    // La lecture prévue de la liste (runList, au plus une par seconde) va dans soon, que flushSoon vide.
    setTimeout: (f, delay) => {
      const id = nextTimer++;
      if (delay === 3000) timers.push({ id, f });
      else if (f.name === "runList") soon.push({ id, f, delay });
      else if (delay !== 60000) delayed.push({ id, f, delay });
      return id;
    },
    clearTimeout: (id) => { for (const q of [timers, soon, delayed]) { const i = q.findIndex((t) => t.id === id); if (i >= 0) q.splice(i, 1); } },
  };
  // Horloge de la page : la réelle, sauf si le test en fige une (frozen).
  let at = frozen;
  if (frozen !== null) {
    ctx.Date = class extends Date {
      constructor(...a) { super(...(a.length ? a : [at])); }
      static now() { return at; }
    };
  }
  vm.createContext(ctx);
  vm.runInContext(script, ctx);
  const tick = () => new Promise((r) => setImmediate(r));
  return {
    setClock: (t) => { at = Date.parse(t); },
    sockets, terms, fits, winListeners, location,
    byId, sources, tick, copied, warned, doc, docListeners, delayed, fetched, assigned, replaced, storage, session, posts, replies,
    // Le flux du transcript ouvert en dernier ; celui du tableau s'ouvre aussi au chargement.
    get tx() { return sources.filter((x) => x.url.includes("/transcript")).at(-1); },
    get board() { return sources.find((x) => x.url.startsWith("/api/board/stream")); },
    // La relecture des 3 s, puis la lecture que l'ordonnanceur a prévue à la fin de la seconde.
    async refresh() { await tick(); timers.shift().f(); this.flushSoon(); await tick(); },
    async flushSoon() { for (const t of soon.splice(0)) t.f(); await tick(); },
    // La relecture des 3 s seule, sans la lecture que l'ordonnanceur retarde à la fin de la seconde.
    async firePoll() { await tick(); timers.shift().f(); await tick(); },
    get soon() { return soon; },
    get polls() { return timers; },
    get: (name) => vm.runInContext(name, ctx),
  };
}

// ser rend un nœud en balisage compact ; le texte est échappé pour le distinguer d'un élément.
function ser(n) {
  if (n instanceof Text) return n.data.replaceAll("&", "&amp;").replaceAll("<", "&lt;");
  const kids = n.children.map(ser).join("");
  if (n.tagName === "#fragment") return kids;
  const attrs = Object.entries(n.attrs).map(([k, v]) => ` ${k}="${v}"`).join("") +
    (n.style.textAlign ? ` style="text-align: ${n.style.textAlign}"` : "");
  return n.tagName === "br" ? "<br>" : `<${n.tagName}${attrs}>${kids}</${n.tagName}>`;
}
// Bandeau du tableau : le message (seul annoncé) puis l'âge du dernier tableau.
function banner(p) {
  return p.byId["board-error-msg"].textContent + p.byId["board-error-age"].textContent;
}

test("tableau : seul le message du bandeau est annoncé, pas l'âge qui change chaque minute", () => {
  const box = html.match(/<div id="board-error"[^>]*>([\s\S]*?)<\/div>/);
  assert.doesNotMatch(box[0].split(">")[0], /role=|aria-live/);
  assert.match(box[1], /<span id="board-error-msg" role="status"><\/span>/);
  assert.match(box[1], /<span id="board-error-age"><\/span>/);
});

const md = (text) => ser(page([ok("[]")]).get("renderMarkdown")(text));

const ok = (body) => ({ status: 200, body });
// La réponse de /api/sessions : la vue, puis le rattachement que calcule le serveur. Sans live, ended
// ni chef donnés, chaque session est une entrée sans ligne (raccourci de fixture : le rattachement
// est testé en Go) ; son état est state0, sinon « au repos » si elle vit, « arrêtée » sinon.
// Un test qui a des lignes ou des assignées donne ses entrées (entry) et ses items.
const served = (agents, extra = {}) => {
  const entries = agents.map((a) => ({ key: a.sessionId, sessionId: a.sessionId, state: a.state0 ?? (a.live ? "idle" : "stopped") }));
  return {
    known: true, sessions: agents, chef: null, items: {},
    live: entries.filter((_, i) => agents[i].live), ended: entries.filter((_, i) => !agents[i].live),
    ...extra,
  };
};
// Une entrée : ses champs sont ceux de la réponse du serveur.
const entry = (e) => ({ key: e.sessionId ?? "line:" + e.line, ...e });
// L'entrée d'une session sans ligne, dans l'état donné.
const entryOf = (a, state, extra = {}) => entry({ sessionId: a.sessionId, state, ...extra });
// Une réponse de /api/sessions telle que le serveur la rend (le faux fetch n'y touche pas).
const raw = (body) => ({ status: 200, body: JSON.stringify(body), raw: true });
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
  const send = (id, ev) => p.tx.onmessage({ lastEventId: id, data: JSON.stringify(ev) });
  send("10", { kind: "user", text: "a" });
  assert.equal(p.get("lastId"), "10");
  send("10", { kind: "reset" });
  send("10", { kind: "truncated", skipped: 2 });
  assert.equal(p.get("lastId"), null);
});

test("l'événement model remplit l'en-tête sans entrer dans le transcript ni toucher lastId", () => {
  const p = page([ok("[]")], "#" + ID);
  const send = (id, ev) => p.tx.onmessage({ lastEventId: id, data: JSON.stringify(ev) });
  send("10", { kind: "user", text: "a" });
  const shown = p.byId.transcript.children.length;
  send("10", { kind: "model", model: "claude-opus-5-5", effort: "xhigh" });
  assert.equal(p.byId["title-model"].textContent, "opus-5-5 · xhigh");
  send("10", { kind: "model", model: "claude-sonnet-5-5" });
  assert.equal(p.byId["title-model"].textContent, "sonnet-5-5");
  assert.equal(p.byId.transcript.children.length, shown);
  assert.equal(p.get("lastId"), "10");
  send("10", { kind: "reset" });
  assert.equal(p.byId["title-model"].textContent, "");
});

const cases = {
  "paragraphes, <br> pour un saut simple": ["a\nb\n\nc", "<p>a<br>b</p><p>c</p>"],
  "une liste interrompt un paragraphe": ["Étapes :\n- a", "<p>Étapes :</p><ul><li>a</li></ul>"],
  "un titre interrompt un paragraphe": ["a\n### T **x**\nb", "<p>a</p><h4>T <strong>x</strong></h4><p>b</p>"],
  "# sans espace est du texte": ["#a", "<p>#a</p>"],
  "bloc de code, rien d'interprété": [
    "a\n```go\nx **y** <b>\n\nz\n```\nfin", '<p>a</p><pre data-lang="go">x **y** &lt;b>\n\nz</pre><p>fin</p>'],
  "bloc de code non fermé": ["```\na\n\n- b", "<pre>a\n\n- b</pre>"],
  "le langage d'un bloc de code est affiché": ["```go\nx\n```", '<pre data-lang="go">x</pre>'],
  "un texte collé après les ``` devient la première ligne du bloc": [
    "```echo salut le monde\nsuite\n```", "<pre>echo salut le monde\nsuite</pre>"],
  "quatre accents graves d'ouverture : le langage est lu après tous": ["````md\nx\n```", '<pre data-lang="md">x</pre>'],
  "quatre accents graves seuls n'ajoutent pas de ligne": ["````\nx\n```", "<pre>x</pre>"],
  "un bloc de code tient sur une ligne": ["```a b```\nfin", "<pre>a b</pre><p>fin</p>"],
  "un bloc d'une ligne ne cherche pas sa clôture plus bas": ["```x```\n- a\n```\ny", "<pre>x</pre><ul><li>a</li></ul><pre>y</pre>"],
  "a_http reste du texte, comme xhttp": ["a_https://x.org 1_http://b", "<p>a_https://x.org 1_http://b</p>"],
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
  "un lien devient du texte": ["[doc](http://h/p) et ![i](u)", '<p>doc (<a href="http://h/p" target="_blank" rel="noopener noreferrer">http://h/p</a>) et ![i](u)</p>'],
  "un [ dans le texte d'un lien n'en fait pas partie": ["[a [b](c)", "<p>[a b (c)</p>"],
  "une image dans un lien reste du texte": ["[![b](i)](l)", "<p>[![b](i)](l)</p>"],
  "un ( dans l'url d'un lien n'en fait pas partie": ["[a](b(c)", "<p>[a](b(c)</p>"],
  "un délimiteur ne se ferme pas dans un lien": ["*a [b*](u) c*", "<p><em>a b* (u) c</em></p>"],
  "un backtick dans un lien n'ouvre pas de code pour la fermeture": [
    "*a [`](u) *b* `x`", "<p><em>a ` (u) *b</em> <code>x</code></p>"],
  "un bloc de code indenté dans une liste": [
    "1. étape\n   ```bash\n   ls *.go _x_\n     suite\n   ```\n2. fin",
    "<ol start=\"1\"><li>étape</li></ol><pre data-lang=\"bash\">ls *.go _x_\n  suite</pre><ol start=\"2\"><li>fin</li></ol>"],
  "un bloc indenté de 4 espaces en tête est du code": [
    "    go test ./...\n    ok  pkg 1.2s\n\nCe bloc…", "<pre>go test ./...\nok  pkg 1.2s</pre><p>Ce bloc…</p>"],
  "un bloc indenté garde ses lignes vides internes et son indentation en plus": [
    "a\n\n\tx **y**\n\n      z\n\nfin", "<p>a</p><pre>x **y**\n\n  z</pre><p>fin</p>"],
  "une ligne indentée n'interrompt pas un paragraphe": ["a\n    b", "<p>a<br>    b</p>"],
  "après une liste, une ligne indentée n'est pas du code": ["- a\n\n    suite", "<ul><li>a</li></ul><p>    suite</p>"],
  "une liste indentée de 4 espaces après un paragraphe reste une liste": [
    "Voici :\n    - a\n    - b", "<p>Voici :</p><ul><li>a</li><li>b</li></ul>"],
  "une clôture indentée après la continuation d'une liste reste une clôture": [
    "- a\n- b\n\n  texte\n\n    ```\n    x\n    ```", "<ul><li>a</li><li>b</li></ul><p>  texte</p><pre>x</pre>"],
  "une ligne indentée plus loin après une liste n'est pas du code": [
    "1. a\n   ```\n   x\n   ```\n    suite", '<ol start="1"><li>a</li></ol><pre>x</pre><p>    suite</p>'],
  "une tabulation après moins de 4 espaces ouvre un bloc": ["  \tx", "<pre>x</pre>"],
  "* * * et - - - restent du texte": ["* * *\n- - -", "<p>* * *<br>- - -</p>"],
  ">= en début de ligne n'est pas une citation": [">= 3 items", "<p>>= 3 items</p>"],
  "une ligne > interrompt un paragraphe": ["a\n> b", "<p>a</p><blockquote><p>b</p></blockquote>"],
  "CRLF": ["a\r\nb\r\n\r\nc", "<p>a<br>b</p><p>c</p>"],
  "chaîne vide": ["", ""],
  "sept # restent du texte": ["####### sept", "<p>####### sept</p>"],
  "une URL devient un lien sans le point final": [
    "https://github.com/o/r/pull/20.",
    '<p><a href="https://github.com/o/r/pull/20" target="_blank" rel="noopener noreferrer">https://github.com/o/r/pull/20</a>.</p>'],
  "une ) finale reste hors du lien": [
    "(voir https://ex.org/a)",
    '<p>(voir <a href="https://ex.org/a" target="_blank" rel="noopener noreferrer">https://ex.org/a</a>)</p>'],
  "une ) fermant une ( de l'URL reste dans le lien": [
    "https://fr.wikipedia.org/wiki/Go_(langage)",
    '<p><a href="https://fr.wikipedia.org/wiki/Go_(langage)" target="_blank" rel="noopener noreferrer">https://fr.wikipedia.org/wiki/Go_(langage)</a></p>'],
  "ponctuation et guillemets finaux hors du lien": [
    "\"http://h/a\", http://h/b?! 'http://h/c';",
    '<p>"<a href="http://h/a" target="_blank" rel="noopener noreferrer">http://h/a</a>", <a href="http://h/b" target="_blank" rel="noopener noreferrer">http://h/b</a>?! \'<a href="http://h/c" target="_blank" rel="noopener noreferrer">http://h/c</a>\';</p>'],
  "une URL garde ses * et _ internes": [
    "https://x.org/_a_*b*c",
    '<p><a href="https://x.org/_a_*b*c" target="_blank" rel="noopener noreferrer">https://x.org/_a_*b*c</a></p>'],
  "une URL ne ferme pas une emphase mais le * final en sort": [
    "*a https://x.org/b* c*",
    '<p><em>a <a href="https://x.org/b" target="_blank" rel="noopener noreferrer">https://x.org/b</a></em> c*</p>'],
  "une URL dans du gras": [
    "**PR : https://github.com/o/r/pull/20**",
    '<p><strong>PR : <a href="https://github.com/o/r/pull/20" target="_blank" rel="noopener noreferrer">https://github.com/o/r/pull/20</a></strong></p>'],
  "une URL dans de l'italique _": [
    "_https://x.org/a_",
    '<p><em><a href="https://x.org/a" target="_blank" rel="noopener noreferrer">https://x.org/a</a></em></p>'],
  "http après une lettre reste du texte": ["xhttps://evil.com 1http://a", "<p>xhttps://evil.com 1http://a</p>"],
  "http après une lettre ou un chiffre non ASCII reste du texte": ["éhttps://x.org/a ٣http://b", "<p>éhttps://x.org/a ٣http://b</p>"],
  "backtick, … et ponctuation pleine chasse finaux hors du lien": [
    "http://h/a` http://h/b… http://h/c。 http://h/d）」",
    '<p><a href="http://h/a" target="_blank" rel="noopener noreferrer">http://h/a</a>` <a href="http://h/b" target="_blank" rel="noopener noreferrer">http://h/b</a>… <a href="http://h/c" target="_blank" rel="noopener noreferrer">http://h/c</a>。 <a href="http://h/d" target="_blank" rel="noopener noreferrer">http://h/d</a>）」</p>'],
  "l'URL d'un lien markdown est cliquable": [
    "[doc](http://h/p)",
    '<p>doc (<a href="http://h/p" target="_blank" rel="noopener noreferrer">http://h/p</a>)</p>'],
  "javascript: et ftp:// restent du texte": ["javascript:alert(1) ftp://x", "<p>javascript:alert(1) ftp://x</p>"],
  "http:// seul reste du texte": ["http:// et https://.", "<p>http:// et https://.</p>"],
  "une URL en code en ligne reste du texte": ["`https://x.org/a`", "<p><code>https://x.org/a</code></p>"],
  "une URL dans un bloc de code reste du texte": ["```\nhttps://x.org/a\n```", "<pre>https://x.org/a</pre>"],
  "une URL s'arrête à < > et \"": [
    "http://h/a<b>c http://h/d\"e",
    '<p><a href="http://h/a" target="_blank" rel="noopener noreferrer">http://h/a</a>&lt;b>c <a href="http://h/d" target="_blank" rel="noopener noreferrer">http://h/d</a>"e</p>'],
  "un tableau s'affiche ; règle et HTML brut restent du texte": [
    "| a | b |\n|---|---|\n---\n<b>x</b>",
    "<div><table><thead><tr><th>a</th><th>b</th></tr></thead><tbody></tbody></table></div><p>---<br>&lt;b>x&lt;/b></p>"],
  "règle et HTML brut restent du texte": ["a\n---\n<b>x</b>", "<p>a<br>---<br>&lt;b>x&lt;/b></p>"],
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
  const send = (ev) => p.tx.onmessage({ lastEventId: "", data: JSON.stringify(ev) });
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

test("command : texte brut, étiquette et couleurs de user", () => {
  const p = page([ok("[]")], "#" + ID);
  const text = "! git log\n# pas un titre\n- pas une liste\n*x*";
  p.tx.onmessage({ lastEventId: "", data: JSON.stringify({ kind: "command", text }) });
  const [ev] = p.byId.transcript.children;
  assert.equal(ev.className, "ev user command");
  assert.equal(ev.children[0].children[0].textContent, "Utilisateur");
  assert.equal(ev.children[1].className, "text");
  assert.equal(ev.children[1].tagName.toLowerCase(), "pre");
  assert.equal(ev.children[1].textContent, text);
});

// Quotas d'usage. Le 4 déc. 2026, Paris est en UTC+1.
const NOW = Date.parse("2026-12-04T10:00:00Z");
const usageFns = () => page([ok("[]")]);
const iso = (min) => new Date(NOW + min * 60000).toISOString();

test("quotas : pourcentage arrondi", () => {
  assert.equal(usageFns().get("formatPercent")(42.5), "43 %");
  assert.equal(usageFns().get("formatPercent")(7), "7 %");
});

test("quotas : remise à zéro en heure de Paris, avec le jour s'il diffère", () => {
  const f = usageFns().get("formatReset");
  assert.equal(f("2026-12-04T13:30:00Z", NOW), "14:30");
  // 23:30 UTC est déjà le lendemain à Paris.
  assert.equal(f("2026-12-04T23:30:00Z", NOW), "sam. 05/12 00:30");
  assert.equal(f("2026-12-06T08:00:00Z", NOW), "dim. 06/12 09:00");
  // Même jour de semaine, une semaine plus tard : la date lève l'ambiguïté.
  assert.equal(f("2026-12-11T08:00:00Z", NOW), "ven. 11/12 09:00");
});

test("quotas : âge de la donnée", () => {
  const f = usageFns().get("usageAge");
  assert.equal(f(iso(-0.2), NOW), "mis à jour à l'instant");
  assert.equal(f(iso(-5), NOW), "mis à jour il y a 5 min");
  assert.equal(f(iso(-120), NOW), "mis à jour il y a 2 h");
});

test("quotas : grisé au-delà de 30 minutes", () => {
  const f = usageFns().get("usageStale");
  assert.equal(f(iso(-30), NOW), false);
  assert.equal(f(iso(-31), NOW), true);
});

test("quotas : une fenêtre null n'affiche pas sa barre", () => {
  const p = usageFns();
  p.get("renderUsage")({ fiveHour: null, sevenDay: { usedPercent: 9, resetsAt: iso(60) }, writtenAt: iso(-1) }, NOW);
  const bars = ser(p.byId["usage-bars"]);
  assert.match(bars, /Semaine/);
  assert.doesNotMatch(bars, /Session/);
  assert.equal(p.byId.usage.hidden, false);
  assert.equal(p.byId.usage.classes.has("stale"), false);
});

test("quotas : donnée ancienne grisée, barre à largeur du pourcentage", () => {
  const p = usageFns();
  p.get("renderUsage")({ fiveHour: { usedPercent: 85, resetsAt: iso(60) }, sevenDay: null, writtenAt: iso(-45) }, NOW);
  assert.equal(p.byId.usage.classes.has("stale"), true);
  const bar = p.byId["usage-bars"].children[0].children[1];
  assert.equal(bar.className, "bar high");
  assert.equal(bar.children[0].style.width, "85%");
  assert.match(ser(p.byId["usage-bars"]), /85 %/);
});

test("quotas : 204 masque le bloc, une erreur le laisse tel quel", async () => {
  const body = JSON.stringify({ fiveHour: { usedPercent: 10, resetsAt: new Date(Date.now() + 3600e3).toISOString() }, sevenDay: null, writtenAt: new Date().toISOString() });
  const p = page([ok("[]")], "", ok(body));
  p.get("$")("usage").hidden = true;
  await p.tick();
  assert.equal(p.byId.usage.hidden, false);
  assert.ok(p.byId["usage-bars"].hasChildNodes());
  const q = page([ok("[]")]);
  q.get("$")("usage").hidden = false;
  await q.tick();
  assert.equal(q.byId.usage.hidden, true);
  const e = page([ok("[]")], "", { status: 500, body: "" });
  e.get("$")("usage").hidden = false;
  await e.tick();
  assert.equal(e.byId.usage.hidden, false);
});

test("quotas : une erreur re-rend le dernier snapshot pour faire avancer l'âge", async () => {
  const written = new Date(Date.now() - 5 * 60000).toISOString();
  const body = JSON.stringify({ fiveHour: { usedPercent: 10, resetsAt: new Date(Date.now() + 3600e3).toISOString() }, sevenDay: null, writtenAt: written });
  const resp = ok(body);
  const p = page([ok("[]")], "", resp);
  await p.tick();
  assert.equal(p.byId["usage-age"].textContent, "mis à jour il y a 5 min");
  p.byId["usage-age"].textContent = "figé";
  resp.status = 500;
  await p.get("refreshUsage")();
  assert.equal(p.byId["usage-age"].textContent, "mis à jour il y a 5 min");
  p.byId["usage-age"].textContent = "figé";
  resp.status = 200;
  resp.body = "pas du json";
  await p.get("refreshUsage")();
  assert.equal(p.byId["usage-age"].textContent, "mis à jour il y a 5 min");
});

test("quotas : sans snapshot précédent, une erreur ne change rien", async () => {
  const p = page([ok("[]")], "", { status: 500, body: "" });
  p.get("$")("usage").hidden = true;
  await p.tick();
  assert.equal(p.byId.usage.hidden, true);
  assert.equal(p.get("$")("usage-age").textContent, "");
});

test("quotas : une fenêtre à resetsAt non fini n'est pas affichée", () => {
  const p = usageFns();
  p.get("renderUsage")({ fiveHour: { usedPercent: 9, resetsAt: "n'importe quoi" }, sevenDay: { usedPercent: 9, resetsAt: iso(60) }, writtenAt: iso(-1) }, NOW);
  const bars = ser(p.byId["usage-bars"]);
  assert.match(bars, /Semaine/);
  assert.doesNotMatch(bars, /Session|Invalid/);
});

test("quotas : un writtenAt non fini masque le bloc", () => {
  const p = usageFns();
  p.get("renderUsage")({ fiveHour: { usedPercent: 9, resetsAt: iso(60) }, sevenDay: null, writtenAt: "?" }, NOW);
  assert.equal(p.byId.usage.hidden, true);
});

test("quotas : les seuils portent sur la valeur arrondie affichée", () => {
  const p = usageFns();
  const barClass = (pct) => {
    p.get("renderUsage")({ fiveHour: { usedPercent: pct, resetsAt: iso(60) }, sevenDay: null, writtenAt: iso(-1) }, NOW);
    return p.byId["usage-bars"].children[0].children[1].className;
  };
  assert.equal(barClass(99.6), "bar full");
  assert.equal(barClass(79.5), "bar high");
  assert.equal(barClass(79.4), "bar");
});

test("quotas : une fenêtre déjà remise à zéro n'est pas affichée", () => {
  const p = usageFns();
  p.get("renderUsage")({ fiveHour: { usedPercent: 9, resetsAt: iso(-1) }, sevenDay: { usedPercent: 9, resetsAt: iso(60) }, writtenAt: iso(-1) }, NOW);
  const bars = ser(p.byId["usage-bars"]);
  assert.match(bars, /Semaine/);
  assert.doesNotMatch(bars, /Session/);
});

test("quotas : snapshot, puis 204, puis 500 : le bloc reste masqué", async () => {
  const body = JSON.stringify({ fiveHour: { usedPercent: 10, resetsAt: new Date(Date.now() + 3600e3).toISOString() }, sevenDay: null, writtenAt: new Date().toISOString() });
  const resp = ok(body);
  const p = page([ok("[]")], "", resp);
  await p.tick();
  assert.equal(p.byId.usage.hidden, false);
  resp.status = 204;
  await p.get("refreshUsage")();
  assert.equal(p.byId.usage.hidden, true);
  resp.status = 500;
  await p.get("refreshUsage")();
  assert.equal(p.byId.usage.hidden, true);
});

test("quotas : la re-rendu sur erreur bascule le grisé quand la donnée dépasse 30 min", async () => {
  const body = JSON.stringify({ fiveHour: { usedPercent: 10, resetsAt: new Date(Date.now() + 3600e3).toISOString() }, sevenDay: null, writtenAt: new Date(Date.now() - 45 * 60000).toISOString() });
  const resp = ok(body);
  const p = page([ok("[]")], "", resp);
  await p.tick();
  p.byId.usage.classes.delete("stale");
  resp.status = 500;
  await p.get("refreshUsage")();
  assert.equal(p.byId.usage.classes.has("stale"), true);
});

test("command : une URL de la commande est un lien dans le pre", () => {
  const p = page([ok("[]")], "#" + ID);
  const text = "! curl https://x.org/a.";
  p.tx.onmessage({ lastEventId: "", data: JSON.stringify({ kind: "command", text }) });
  const [ev] = p.byId.transcript.children;
  assert.equal(ser(ev.children[1]),
    '<pre>! curl <a href="https://x.org/a" target="_blank" rel="noopener noreferrer">https://x.org/a</a>.</pre>');
});

test("markdown : une longue suite de ) finales reste linéaire", () => {
  const tail = ")".repeat(20000);
  const start = performance.now();
  const out = md("http://a" + tail);
  assert.ok(performance.now() - start < 1000);
  assert.equal(out, '<p><a href="http://a" target="_blank" rel="noopener noreferrer">http://a</a>' + tail + "</p>");
});

// Appels d'outils et messages entre sessions.
const transcriptPage = () => {
  const p = page([ok("[]")], "#" + ID);
  p.send = (ev) => p.tx.onmessage({ lastEventId: "", data: JSON.stringify(ev) });
  return p;
};
const call = (name, summary = "", detail = "") => ({ name, summary, detail });
const tools = (...calls) => ({ kind: "tool", at: "2026-12-04T10:00:00Z", tools: calls });
// descendants rend les nœuds sous n dont la classe contient cls, dans l'ordre du document.
const descendants = (n, cls) =>
  (n.children || []).flatMap((c) => [...((c.className || "").split(" ").includes(cls) ? [c] : []), ...descendants(c, cls)]);
const groupHead = (n) => descendants(n, "count")[0].textContent;

test("outils : trois tool de suite forment un groupe replié, qui suit les suivants", () => {
  const p = transcriptPage();
  p.send(tools(call("Bash", "Liste", "ls")));
  p.send(tools(call("Read", "/a")));
  p.send(tools(call("Bash", "Compile", "make")));
  const [box, ...rest] = p.byId.transcript.children;
  assert.equal(rest.length, 0);
  assert.equal(groupHead(box), "3 outils : Bash ×2, Read ×1");
  const [group] = descendants(box, "group");
  assert.equal(group.tagName, "details");
  assert.equal(group.open, false);
  const calls = descendants(box, "call");
  assert.equal(calls.length, 3);
  // L'heure vient en tête : une ligne trop longue est coupée à la fin, l'heure reste visible.
  assert.deepEqual(group.children[0].children.map((n) => n.className), ["time", "count"]);
  assert.deepEqual(calls[0].children[0].children.map((n) => n.className), ["time", "tool-name", "tool-summary"]);
  assert.equal(calls[0].children[0].children[1].textContent, "→ Bash");
  assert.equal(calls[0].children[0].children[2].textContent, " · Liste");
  assert.equal(ser(calls[0].children[1]), "<pre>ls</pre>");

  p.send(tools(call("Bash", "Teste")));
  assert.equal(p.byId.transcript.children.length, 1);
  assert.equal(groupHead(box), "4 outils : Bash ×3, Read ×1");
  p.send(tools(call("Read", "/b"), call("Read", "/c")));
  assert.equal(groupHead(box), "6 outils : Bash ×3, Read ×3");
  p.send(tools(call("Read", "/d")));
  assert.equal(groupHead(box), "7 outils : Read ×4, Bash ×3");
  assert.equal(descendants(box, "call").length, 7);
});

test("outils : une fin de tâche coupe le groupe et n'est pas comptée", () => {
  const p = transcriptPage();
  p.send(tools(call("Bash")));
  p.send(tools(call("Read")));
  p.send({ kind: "tool", text: "— tâche terminée —" });
  p.send(tools(call("Grep", "x")));
  const [group, done, single] = p.byId.transcript.children;
  assert.equal(p.byId.transcript.children.length, 3);
  assert.equal(groupHead(group), "2 outils : Bash ×1, Read ×1");
  assert.equal(done.className, "ev tool");
  assert.equal(done.children[1].textContent, "— tâche terminée —");
  assert.equal(descendants(single, "group").length, 0);
  assert.equal(descendants(single, "call").length, 1);
});

test("outils : un appel seul s'affiche sans groupe, dépliable sur son détail", () => {
  const p = transcriptPage();
  p.send(tools(call("Edit", "/src/a.go", "{\n  \"file_path\": \"/src/a.go\"\n}")));
  const [box] = p.byId.transcript.children;
  assert.equal(descendants(box, "group").length, 0);
  const [c] = descendants(box, "call");
  assert.equal(c.tagName, "details");
  assert.equal(c.children[0].tagName, "summary");
  assert.equal(c.children[0].children[0].className, "time");
  assert.match(c.children[0].textContent, /→ Edit · \/src\/a\.go$/);
  assert.equal(c.children[1].tagName, "pre");
  assert.equal(c.children[1].textContent, "{\n  \"file_path\": \"/src/a.go\"\n}");
});

// open déplie un bloc replié comme le ferait un clic.
const open = (d) => { d.open = true; d.listeners.toggle?.(); };

test("messages : un peer-in coupe le groupe et s'affiche replié sur son expéditeur, l'heure et le résumé", () => {
  const p = transcriptPage();
  p.send(tools(call("Bash")));
  p.send(tools(call("Bash")));
  p.send({ kind: "peer-in", at: "2026-12-04T10:00:00Z", peer: "chef", text: "**go** https://x.org/a\nsuite", summary: "**go** https://x.org/a" });
  p.send(tools(call("Read")));
  const [group, msg, single] = p.byId.transcript.children;
  assert.equal(p.byId.transcript.children.length, 3);
  assert.equal(groupHead(group), "2 outils : Bash ×2");
  assert.equal(msg.tagName, "details");
  assert.equal(msg.className, "ev peer peer-in");
  assert.equal(msg.open, false);
  const head = msg.children[0];
  assert.equal(head.tagName, "summary");
  assert.deepEqual(head.children.map((n) => n.className), ["peer-title", "time", "peer-summary"]);
  assert.equal(head.children[0].textContent, "Message de chef");
  // Un nom long est coupé sur une ligne étroite : le survol le rend entier.
  assert.equal(head.children[0].attrs.title, "Message de chef");
  // Le résumé est du texte brut : pas de markdown ni de lien dans la ligne repliée.
  assert.equal(ser(head.children[2]), "<span>**go** https://x.org/a</span>");
  assert.equal(msg.children.length, 1);
  assert.equal(descendants(single, "call").length, 1);

  open(msg);
  assert.equal(ser(msg.children[1]),
    '<div><p><strong>go</strong> <a href="https://x.org/a" target="_blank" rel="noopener noreferrer">https://x.org/a</a><br>suite</p></div>');
  // Replier puis déplier ne rend pas le texte deux fois.
  msg.open = false; msg.listeners.toggle();
  open(msg);
  assert.equal(msg.children.length, 2);
});

test("messages : un message qui s'ouvre sur une ligne indentée la montre en bloc de code une fois déplié", () => {
  const p = transcriptPage();
  p.send({ kind: "peer-in", peer: "chef", text: "    go test ./...\n    ok  pkg 1.2s\n\nCe bloc…", summary: "go test ./..." });
  const [msg] = p.byId.transcript.children;
  open(msg);
  assert.equal(ser(msg.children[1]), "<div><pre>go test ./...\nok  pkg 1.2s</pre><p>Ce bloc…</p></div>");
});

test("messages : un retour de sous-agent s'affiche « Rapport de … »", () => {
  const p = transcriptPage();
  p.send({ kind: "peer-in", peer: "relecture", handback: true, text: "rien à signaler", summary: "rien à signaler" });
  const [msg] = p.byId.transcript.children;
  assert.equal(msg.className, "ev peer peer-in handback");
  assert.equal(msg.children[0].children[0].textContent, "Rapport de relecture");
  assert.equal(descendants(msg, "peer-summary")[0].textContent, "rien à signaler");
});

test("messages : un peer-out long se déplie en entier, sans « Voir tout »", () => {
  const p = transcriptPage();
  const lines = Array.from({ length: 20 }, (_, i) => "ligne " + (i + 1));
  p.send({ kind: "peer-out", peer: "worker-1", text: lines.join("\n\n"), summary: "à relire" });
  const [msg] = p.byId.transcript.children;
  assert.equal(msg.className, "ev peer peer-out");
  assert.equal(msg.children[0].children[0].textContent, "Message à worker-1");
  assert.equal(descendants(msg, "peer-summary")[0].textContent, "à relire");
  open(msg);
  assert.match(msg.children[1].textContent, /^ligne 1ligne 2.*ligne 20$/);
  assert.equal(descendants(msg, "more").length, 0);
});

test("messages : les notes du système sont discrètes et dépliables", () => {
  const p = transcriptPage();
  p.send({ kind: "peer-in", peer: "chef", text: "fait", summary: "fait", notes: ["<balise/>\nnote un", "note deux"] });
  const [msg] = p.byId.transcript.children;
  assert.equal(descendants(msg, "sys-note").length, 0);
  open(msg);
  const [note] = descendants(msg, "sys-note");
  assert.equal(note.tagName, "details");
  assert.equal(note.open, false);
  assert.equal(note.children[0].tagName, "summary");
  assert.equal(note.children[0].textContent, "2 notes du système");
  // Texte brut : la balise ne devient pas un élément.
  assert.equal(ser(note.children[1]), "<pre>&lt;balise/>\nnote un\n\nnote deux</pre>");

  const q = transcriptPage();
  q.send({ kind: "peer-in", peer: "chef", text: "fait", summary: "fait", notes: ["note"] });
  const [m] = q.byId.transcript.children;
  open(m);
  assert.equal(descendants(m, "sys-note")[0].children[0].textContent, "note du système");

  const r = transcriptPage();
  r.send({ kind: "peer-in", peer: "chef", text: "fait", summary: "fait" });
  const [n] = r.byId.transcript.children;
  open(n);
  assert.equal(descendants(n, "sys-note").length, 0);
});

// Tableaux GFM.
const wrap = (inner) => `<div><table>${inner}</table></div>`;
const row = (tag, cells, aligns = []) =>
  "<tr>" + cells.map((c, i) => `<${tag}${aligns[i] ? ` style="text-align: ${aligns[i]}"` : ""}>${c}</${tag}>`).join("") + "</tr>";
const table = (head, rows, aligns) =>
  wrap(`<thead>${row("th", head, aligns)}</thead><tbody>${rows.map((r) => row("td", r, aligns)).join("")}</tbody>`);

const tables = {
  "simple, 3 colonnes": [
    "| a | b | c |\n|---|---|---|\n| 1 | 2 | 3 |\n| 4 | 5 | 6 |",
    table(["a", "b", "c"], [["1", "2", "3"], ["4", "5", "6"]])],
  "sans | de bord": ["a | b\n--- | ---\n1 | 2", table(["a", "b"], [["1", "2"]])],
  "alignements": [
    "| g | d | c | n |\n|:--|--:|:-:|---|\n| 1 | 2 | 3 | 4 |",
    table(["g", "d", "c", "n"], [["1", "2", "3", "4"]], ["left", "right", "center", ""])],
  "\\| dans une cellule": ["| a | b |\n|---|---|\n| x\\|y | z |", table(["a", "b"], [["x|y", "z"]])],
  "\\| dans du code en ligne": [
    "| a | b |\n|---|---|\n| `x\\|y` | z |", table(["a", "b"], [["<code>x|y</code>", "z"]])],
  "gras, code, lien, URL brute": [
    "| a | b |\n|---|---|\n| **g** `c` | [t](http://h/p) http://h/q |",
    table(["a", "b"], [[
      "<strong>g</strong> <code>c</code>",
      't (<a href="http://h/p" target="_blank" rel="noopener noreferrer">http://h/p</a>) <a href="http://h/q" target="_blank" rel="noopener noreferrer">http://h/q</a>']])],
  "ligne courte : cellules vides": ["| a | b | c |\n|---|---|---|\n| 1 |", table(["a", "b", "c"], [["1", "", ""]])],
  "ligne longue : l'excédent va dans la dernière cellule": [
    "| a | b |\n|---|---|\n| 1 | 2 | 3 | 4 |", table(["a", "b"], [["1", "2 | 3 | 4"]])],
  "ligne longue : les cellules en trop gardent chacune leur Markdown": [
    "| a | b |\n|---|---|\n| 1 | **x | y** |", table(["a", "b"], [["1", "**x | y**"]])],
  "ligne longue : les cellules vides en trop ne laissent pas de | pendants": [
    "| a | b |\n|---|---|\n| 1 | 2 | | |", table(["a", "b"], [["1", "2"]])],
  "séparation au mauvais nombre de cellules": [
    "| a | b |\n|---|\n| 1 | 2 |", "<p>| a | b |<br>|---|<br>| 1 | 2 |</p>"],
  "séparation invalide": ["| a | b |\n| x | y |\n| 1 | 2 |", "<p>| a | b |<br>| x | y |<br>| 1 | 2 |</p>"],
  "sans | dans l'en-tête": ["a\n|---|", "<p>a<br>|---|</p>"],
  "suivi d'un paragraphe après une ligne vide": [
    "| a |\n|---|\n| 1 |\n\nFin", table(["a"], [["1"]]) + "<p>Fin</p>"],
  "s'arrête à une ligne sans |": ["| a |\n|---|\n| 1 |\nFin", table(["a"], [["1"]]) + "<p>Fin</p>"],
  "s'arrête à un titre ou une liste": [
    "| a |\n|---|\n| 1 |\n# T\n- x | y",
    table(["a"], [["1"]]) + "<h4>T</h4><ul><li>x | y</li></ul>"],
  "interrompt un paragraphe": ["Avant\n| a |\n|---|\n| 1 |", "<p>Avant</p>" + table(["a"], [["1"]])],
  "dans un bloc de code": ["```\n| a |\n|---|\n```", "<pre>| a |\n|---|</pre>"],
};
for (const [name, [input, want]] of Object.entries(tables)) {
  test("tableau : " + name, () => assert.equal(md(input), want));
}

// Plafonds des tableaux (tableAt, renderMarkdown) : sans eux, 18 Kio de « | » donnaient des
// millions de cellules vides.
// Lus dans chaque test : une page sans ces constantes fait échouer ces tests seuls, pas tout le fichier.
const maxCols = () => page([ok("[]")]).get("MAX_TABLE_COLS");
const maxCells = () => page([ok("[]")]).get("MAX_TABLE_CELLS");
const countTags = (out, tag) => (out.match(new RegExp("<" + tag + "[ >]", "g")) || []).length;

test("tableau : plus de colonnes que le plafond reste du texte", () => {
  const n = maxCols() + 1;
  const input = "|" + " a |".repeat(n) + "\n|" + "---|".repeat(n) + "\n" + "|\n".repeat(3);
  const out = md(input);
  assert.equal(countTags(out, "table"), 0);
  assert.match(out, /^<p>\| a \|/);
  // Au plafond exact, c'est encore un tableau.
  assert.equal(countTags(md("|" + " a |".repeat(maxCols()) + "\n|" + "---|".repeat(maxCols()) + "\n| 1 |"), "table"), 1);
});

test("tableau : les lignes au-delà du plafond de cellules restent du texte, rien n'est perdu", () => {
  const cols = 50;
  const rows = 200;
  const input = "|" + " h |".repeat(cols) + "\n|" + "---|".repeat(cols) + "\n" + Array.from({ length: rows }, (_, k) => "| r" + k + " |").join("\n");
  const out = md(input);
  const cellsShown = countTags(out, "th") + countTags(out, "td");
  assert.ok(cellsShown <= maxCells(), cellsShown + " cellules");
  const kept = Math.floor(maxCells() / cols) - 1;
  assert.equal(countTags(out, "tr"), kept + 1);
  // La suite est un paragraphe : la première ligne non affichée en tableau y est, la dernière aussi.
  assert.match(out, new RegExp("</table></div><p>\\| r" + kept + " \\|"));
  assert.match(out, new RegExp("\\| r" + (rows - 1) + " \\|</p>$"));
});

test("tableau : le plafond de cellules vaut pour tout le message, pas pour chaque tableau", () => {
  // Chaque bloc ferme un tableau au plafond de lignes ; sans budget par message, le bloc suivant en
  // ouvrirait un nouveau.
  const block = "|" + " a |".repeat(maxCols()) + "\n|" + "-|".repeat(maxCols()) + "\n" + "|\n".repeat(80);
  const out = md(block.repeat(20));
  assert.ok(countTags(out, "td") + countTags(out, "th") <= maxCells(), countTags(out, "td") + " cellules");
  // Rien n'est perdu : chaque « a » des 20 en-têtes est là, en cellule ou en texte.
  assert.equal(out.replace(/<[^>]+>/g, " ").match(/\ba\b/g).length, 20 * maxCols());
});

test("tableau : 18 Kio de | ne donnent pas des millions de cellules", () => {
  const n = 3000;
  const input = "|".repeat(n) + "\n" + "|-".repeat(n - 1) + "|\n" + "|\n".repeat(3000);
  const out = md(input);
  assert.ok(countTags(out, "td") + countTags(out, "th") <= maxCells());
});

test("tableau : le conteneur défile horizontalement", () => {
  assert.match(html, /\.table-wrap\s*\{[^}]*overflow-x:\s*auto/);
});

// Une piste de grille auto prend le min-content du texte nowrap le plus large : un nom long ferait
// sortir les pastilles de la barre latérale. Les pistes sont donc minmax(0, 1fr).
test("barre latérale : les grilles de cartes et de sous-agents ne s'élargissent pas", () => {
  for (const sel of ["\\.cards", "\\.subs"]) {
    assert.match(html, new RegExp("\\n" + sel + "\\s*\\{[^}]*grid-template-columns:\\s*minmax\\(0,\\s*1fr\\)"), sel);
  }
  assert.match(html, /\n#title-name\s*\{[^}]*min-width:\s*0/);
});

// Un worktree sans tiret ni espace ne se coupe pas seul : il déborderait de l'en-tête à 400 px.
test("en-tête : le dossier se coupe n'importe où", () => {
  assert.match(html, /\n#title-cwd\s*\{[^}]*min-width:\s*0[^}]*overflow-wrap:\s*anywhere/);
});

// now, waitingFor et la PR sont du texte libre : une URL longue ne doit pas sortir de la carte.
test("carte : la ligne now se coupe n'importe où", () => {
  assert.match(html, /\n\.now\s*\{[^}]*overflow-wrap:\s*anywhere/);
});

test("tableau du chef : un titre d'entrée passe à la ligne au lieu d'être tronqué", () => {
  const rule = html.match(/\n\.entry \.title \{([^}]*)\}/)[1];
  assert.match(rule, /white-space:\s*normal/);
  assert.match(rule, /overflow-wrap:\s*anywhere/);
  assert.doesNotMatch(rule, /ellipsis|nowrap/);
  const when = html.match(/\n\.entry \.when \{([^}]*)\}/)[1];
  assert.doesNotMatch(when, /ellipsis/);
});

test("tableau : le conteneur porte la classe table-wrap", () => {
  const out = page([ok("[]")]).get("renderMarkdown")("| a |\n|---|\n| 1 |");
  assert.equal(out.children[0].className, "table-wrap");
});

const more = {
  "en-tête sans cellule : le texte reste": ["|\n|\nx | y", "<p>|<br>|<br>x | y</p>"],
  "suivi d'un bloc de code": ["| a |\n|---|\n| 1 |\n```\nx\n```", table(["a"], [["1"]]) + "<pre>x</pre>"],
  "une ligne |---| dans le corps est une ligne": ["| a |\n|---|\n|---|\n| 1 |", table(["a"], [["---"], ["1"]])],
};
for (const [name, [input, want]] of Object.entries(more)) {
  test("tableau : " + name, () => assert.equal(md(input), want));
}

// Barre latérale : état, rattachement des lignes du tableau aux sessions, carte du chef.
const fns = () => page([ok("[]")]);
const agent = (over) => ({ sessionId: ID, shortId: "", name: "s", cwd: "/home/x/Projects/r", status: "idle", live: true, startedAt: "2026-12-04T09:00:00Z", subagents: [], ...over });
const plain = (v) => JSON.parse(JSON.stringify(v));

// Relevés réels de `claude agents --json --all` (5 décembre 2026), tels que la page les reçoit.
const READINGS = {
  busy: { state: "working", status: "busy", live: true },
  idle: { state: "working", status: "idle", live: true },
  doneAlive: { state: "done", status: "idle", live: true },
  done: { state: "done", status: "", live: false },
  stopped: { state: "stopped", status: "", live: false },
  permission: { state: "blocked", status: "waiting", waitingFor: "permission prompt", live: true },
};
// Les cartes que la page tire d'une réponse du serveur, des lignes du tableau et du chef.
const joinedOf = (p, resp, lines = [], chef = {}) => p.get("joinedFrom")(resp, lines, chef);

test("carte : un long rôle se raccourcit seul, le nom et la puce d'état restent", () => {
  const role = html.match(/\n\.role \{([^}]*)\}/)[1];
  assert.match(role, /min-width:\s*0/);
  assert.match(role, /text-overflow:\s*ellipsis/);
  assert.match(role, /flex:\s*1 1 0[;\s]/);
  assert.match(html.match(/\n\.l1 \.chip \{([^}]*)\}/)[1], /flex:\s*none/);
});

test("carte : le rôle et « sa ligne dit » sont affichés", () => {
  const p = fns();
  const a = agent({ ...READINGS.busy, name: "w", shortId: "abcd1234" });
  const resp = served([a], { live: [entry({ sessionId: a.sessionId, line: "w", state: "run", lineSays: "you" })] });
  const c = joinedOf(p, resp, [{ name: "w", sessionId: "abcd1234", role: "reviewer", state: "you" }]).live[0];
  const text = p.get("sessionCard")(c).textContent;
  assert.match(text, /reviewer/);
  assert.match(text, /sa ligne dit «\u00a0t.attend\u00a0»/);
});

const names = (cards) => plain(cards.map((c) => c.name));

test("dépôt · worktree : derniers éléments", () => {
  const f = fns().get("repoAndWorktree");
  assert.equal(f("/home/x/Projects/r/.claude/worktrees/w"), "r · w");
  assert.equal(f("/home/x/Projects/r"), "r");
  assert.equal(f("/home/x/Projects/r", "/home/x/wt/w2"), "r · w2");
  assert.equal(f("/home/x/Projects/r/", "r"), "r");
});

test("heure et jour de Paris", () => {
  const p = fns();
  assert.equal(p.get("parisDay")("2026-12-04T23:30:00Z"), "2026-12-05");
  assert.equal(p.get("parisDay")("2026-07-01T21:59:00Z"), "2026-07-01");
  assert.equal(p.get("parisTime")("2026-12-04T23:30:00Z"), "00:30");
  assert.equal(p.get("parisTime")("2026-12-04T08:05:00Z"), "09:05");
});

test("heure et jour de Paris : une date vide ou illisible donne une chaîne vide", () => {
  const p = fns();
  for (const iso of ["", "pas une date", undefined]) {
    assert.equal(p.get("parisDay")(iso), "");
    assert.equal(p.get("parisTime")(iso), "");
  }
});

test("carte : nom, état, dépôt · worktree, now, PR, sous-agents", () => {
  const p = fns();
  const s = agent({ name: "w", cwd: "/home/x/Projects/r/.claude/worktrees/w", status: "busy", subagents: [
    { description: "Relecture", type: "general-purpose", startedAt: "2026-12-04T09:00:00Z", unknown: false },
    { description: "", type: "", startedAt: "2026-12-04T09:00:00Z", unknown: true },
  ] });
  const resp = served([s], { live: [entry({ sessionId: s.sessionId, line: "w", state: "run" })] });
  const c = joinedOf(p, resp, [{ name: "w", state: "run", now: "Teste", pr: "https://github.com/o/r/pull/19", updatedAt: "2026-12-04T09:00:00Z" }]).live[0];
  const card = p.get("sessionCard")(c);
  assert.equal(card.className, "card run");
  const text = ser(card);
  for (const want of ["w", "travaille", "r · ", "Teste", "PR\u00a0r#19", "Relecture", "format inconnu"]) assert.ok(text.includes(want), want + " dans " + text);
  assert.equal(descendants(card, "sub").length, 2);
  // Comme la maquette : le dépôt en sans-serif, seul le worktree en mono.
  const [where] = descendants(card, "where");
  assert.equal(ser(where), "<span>r · <span>w</span></span>");
  assert.equal(descendants(where, "wt").length, 1);
  // Un « · » dans un nom ne coupe pas le dépôt du worktree au mauvais endroit.
  const dot = joinedOf(p, served([], { live: [entry({ line: "o", state: "run" })] }), [{ name: "o", repo: "a · b", worktree: "c · d", state: "run" }]).live[0];
  assert.equal(ser(descendants(p.get("sessionCard")(dot), "where")[0]), "<span>a · b · <span>c · d</span></span>");
});

test("PR : « dépôt#n » pour GitHub, Codeberg et Bitbucket Server, URL entière sinon", () => {
  const label = fns().get("prLabel");
  for (const [url, want] of [
    ["https://github.com/Crocmagnon/claude-chef-ui/pull/205", "claude-chef-ui#205"],
    ["https://github.com/o/r/pull/7/files", "r#7"],
    ["https://codeberg.org/readeck/readeck/pulls/42", "readeck#42"],
    ["https://stash.example.test/projects/PROJ/repos/mon-service/pull-requests/42", "mon-service#42"],
    ["https://stash.example.test/stash/projects/PROJ/repos/mon-service/pull-requests/42/overview", "mon-service#42"],
    ["https://stash.example.test/users/gabriel/repos/essai/pull-requests/3?at=x", "essai#3"],
    ["https://codeberg.org/o/d%C3%A9p%C3%B4t/pulls/4", "dépôt#4"],
    ["https://codeberg.org/o/mal%E0form%C3/pulls/5", "mal%E0form%C3#5"],
    // Un chemin Stash après ? ou # ne fait pas d'une autre URL une PR Stash.
    ["https://github.com/o/r/pull/7#/projects/P/repos/z/pull-requests/1", "r#7"],
    ["https://github.com/o/r/issues/1?x=/projects/P/repos/evil/pull-requests/9", "https://github.com/o/r/issues/1?x=/projects/P/repos/evil/pull-requests/9"],
    ["https://exemple.org/autre/chose/12", "https://exemple.org/autre/chose/12"],
  ]) assert.equal(label(url), "PR\u00a0" + want, url);
  // Avec l'espace insécable, « PR nom-très-long#1234 » déborderait de la carte du kanban.
  assert.match(html, /\.k-prs a \{[^}]*overflow-wrap: anywhere/);
});

test("carte : les éléments de la ligne now sont séparés par un vrai espace, pas une marge", () => {
  const p = fns();
  const a = agent({ name: "w", waitingFor: "permission Bash" });
  const resp = served([a], { live: [entry({ sessionId: a.sessionId, line: "w", state: "run" })] });
  const c = joinedOf(p, resp, [{ name: "w", state: "run", now: "Voir https://exemple.org/un/long/chemin", pr: "https://github.com/o/r/pull/29", updatedAt: "2026-12-04T09:00:00Z" }]).live[0];
  const [now] = descendants(p.get("sessionCard")(c), "now");
  // Sans espace, la fin de l'URL, l'âge et « PR #29 » forment un seul mot qu'overflow-wrap coupe n'importe où.
  const kinds = now.children.map((n) => (n instanceof Text ? JSON.stringify(n.data) : n.className || "texte"));
  assert.deepEqual(kinds, ["texte", '" "', "age", '" "', "pr", '" "', "waiting-for"]);
  assert.doesNotMatch(html, /\.now > \* \+ \* \{ margin-left/);
});

test("tableau : le flux donne le nombre de points ouverts dans la pastille", async () => {
  const p = page([ok("[]")]);
  await p.tick();
  assert.equal(p.byId["board-badge"].hidden, true);
  const board = { points: [{ id: "a", open: true }, { id: "b", open: true }], sessions: [], resources: [], notes: [], done: [], rules: [], projects: [], frictions: [], chef: {}, readAt: "2026-12-04T10:00:00Z" };
  p.board.on.board({ data: JSON.stringify(board) });
  assert.equal(p.byId["board-badge"].hidden, false);
  assert.equal(p.byId["board-badge"].textContent, "2");
  p.board.on.error({ data: JSON.stringify({ error: "base absente" }) });
  assert.match(banner(p), /base absente/);
});

test("tableau : un point répondu en attente de fermeture n'est compté ni dans le titre, ni dans la pastille, ni dans l'icône", () => {
  const p = page([ok("[]")]);
  const pt = (id, extra) => ({ id, session: "s", kind: "question", title: "T " + id, open: true, createdAt: "2026-12-05T09:00:00Z", ...extra });
  const points = [pt("a", { replies: [{ pos: 1, text: "ok", at: "2026-12-05T09:30:00Z" }] }), pt("b")];
  p.board.on.board({ data: JSON.stringify({ points, sessions: [], resources: [], notes: [], done: [], rules: [], projects: [], frictions: [], chef: {}, readAt: "2026-12-04T10:00:00Z" }) });
  p.get("renderBoard")(NOW5);
  assert.equal(p.byId["board-title"].textContent, "1 point t'attend");
  assert.equal(p.byId["board-badge"].textContent, "1");
  assert.equal(p.byId.favicon.href, "/favicon.svg?n=1");
  p.board.on.board({ data: JSON.stringify({ points: [points[0]], sessions: [], resources: [], notes: [], done: [], rules: [], projects: [], frictions: [], chef: {}, readAt: "2026-12-04T10:00:01Z" }) });
  p.get("renderBoard")(NOW5);
  assert.equal(p.byId["board-title"].textContent, "Rien ne t'attend");
  assert.equal(p.byId["board-badge"].hidden, true);
  assert.equal(p.byId.favicon.href, "/favicon.svg");
});

test("tableau : le favicon porte le nombre de points ouverts, rien quand il n'y en a pas", async () => {
  const p = page([ok("[]")]);
  await p.tick();
  const board = (points) => ({ data: JSON.stringify({ points, sessions: [], resources: [], notes: [], done: [], rules: [], projects: [], frictions: [], chef: {}, readAt: "2026-12-04T10:00:00Z" }) });
  p.board.on.board(board([{ id: "a", open: true }, { id: "b", open: true }, { id: "c", open: false }]));
  assert.equal(p.byId.favicon.href, "/favicon.svg?n=2");
  let sets = 0;
  Object.defineProperty(p.byId.favicon, "href", { get: () => "http://x/favicon.svg?n=2", set: () => { sets++; }, configurable: true });
  p.board.on.board(board([{ id: "a", open: true }, { id: "b", open: true }]));
  // Le même compte ne réaffecte pas l'icône, même si link.href rend une URL absolue.
  assert.equal(sets, 0);
  delete p.byId.favicon.href;
  p.board.on.board(board([{ id: "c", open: false }]));
  assert.equal(p.byId.favicon.href, "/favicon.svg");
});

test("tableau : un événement qui ne change pas les cartes ne les reconstruit pas (focus gardé)", async () => {
  const p = page([raw(served([JSON.parse(live)], { live: [entry({ sessionId: ID, line: "x", state: "run" })] }))]);
  await p.tick();
  const board = (points, now) => ({ data: JSON.stringify({ points, sessions: [{ name: "x", state: "run", now, updatedAt: "2026-01-01T00:00:00Z" }], resources: [], notes: [], done: [], rules: [], projects: [], frictions: [], chef: {}, readAt: "2026-12-04T10:00:00Z" }) });
  p.board.on.board(board([], "a"));
  const card = p.byId.live.children[0];
  const [ageOfNow] = descendants(card, "age");
  ageOfNow.textContent = "figé";
  p.board.on.board(board([{ id: "p", open: true }], "a"));
  assert.equal(p.byId["board-badge"].textContent, "1");
  assert.equal(p.byId.live.children[0], card);
  // Reconstruction sautée : les âges avancent quand même.
  assert.match(ageOfNow.textContent, /^\d+ j$/);
  p.board.on.board(board([{ id: "p", open: true }], "b"));
  assert.notEqual(p.byId.live.children[0], card);
});

test("cartes : un changement de sélection les reconstruit (aria-current)", async () => {
  const p = page([ok(`[${live}]`)]);
  await p.tick();
  const card = p.byId.live.children[0];
  assert.equal(card.attrs["aria-current"], "false");
  p.get("location").hash = "#" + ID;
  p.get("select")();
  assert.notEqual(p.byId.live.children[0], card);
  assert.equal(p.byId.live.children[0].attrs["aria-current"], "true");
});

test("vue : #tableau ou rien montre le tableau, un id ouvre le transcript", () => {
  const empty = page([ok("[]")]);
  assert.equal(empty.byId["board-view"].hidden, false);
  assert.equal(empty.byId["session-view"].hidden, true);
  assert.equal(empty.tx, undefined);
  const board = page([ok("[]")], "#tableau");
  assert.equal(board.byId["board-view"].hidden, false);
  assert.equal(board.tx, undefined);
  const s = page([ok("[]")], "#" + ID);
  assert.equal(s.byId["board-view"].hidden, true);
  assert.equal(s.byId["session-view"].hidden, false);
  assert.ok(s.tx.url.includes(ID));
});

// Contenu du tableau. Le 5 déc. 2026, Paris est en UTC+1.
const ids = (xs) => plain(xs.map((x) => x.id));

test("tableau : sortPoints, priorités 1 à 3 puis non triés, à égalité createdAt croissant", () => {
  const sortPoints = fns().get("sortPoints");
  const pts = [
    { id: "a", priority: 2, createdAt: "2026-12-04T10:00:00Z" },
    { id: "b", createdAt: "2026-12-04T08:00:00Z" },
    { id: "c", priority: 1, createdAt: "2026-12-04T11:00:00Z" },
    { id: "d", priority: 2, createdAt: "2026-12-04T09:00:00Z" },
    { id: "e", priority: 3 },
    { id: "f", createdAt: "2026-12-04T07:00:00Z" },
    { id: "g", priority: 2 },
  ];
  assert.deepEqual(ids(sortPoints(pts)), ["c", "d", "a", "g", "e", "f", "b"]);
  // La liste reçue n'est pas modifiée.
  assert.equal(pts[0].id, "a");
});

test("tableau : headline", () => {
  const headline = fns().get("headline");
  assert.equal(headline(0), "Rien ne t'attend");
  assert.equal(headline(1), "1 point t'attend");
  assert.equal(headline(2), "2 points t'attendent");
});

test("tableau : counters", () => {
  const counters = fns().get("counters");
  const card = (key) => ({ state: { key } });
  const cards = [card("run"), card("run"), card("hold"), card("you"), card("idle")];
  assert.deepEqual(plain(counters(cards)), { sessions: 5, travaillent: 2, attendent: 1 });
});

// Un tableau inventé : 2 points, 7 faits aujourd'hui (5 décembre à Paris).
const NOW5 = Date.parse("2026-12-05T15:00:00+01:00");
const at5 = (h) => new Date(Date.parse("2026-12-05T00:00:00+01:00") + h * 3600e3).toISOString();
const CHECKED = new Date(Date.now() - 4 * 60000).toISOString();
const sampleBoard = () => ({
  points: [
    { id: "p-b", session: "atelier", sessionId: "abcd1234", kind: "question", title: "Quelle couleur ?", context: "Voir https://exemple.org/a.", where: "claude attach abcd1234", priority: 2, open: true, createdAt: "2026-12-05T09:00:00Z" },
    { id: "p-a", session: "jardin", kind: "approval", title: "Redéployer", open: true, priority: 1, createdAt: "2026-12-05T10:00:00Z" },
  ],
  sessions: [], resources: [
    { id: "r1", name: "Banc d'essai", holder: "atelier", queue: ["jardin"], note: "Voir https://exemple.org/banc." },
    { id: "r2", name: "Imprimante" },
  ],
  notes: [{ id: "n1", title: "Une note", text: "texte" }],
  done: [1, 2, 3, 4, 5, 6, 7].map((i) => ({ id: "f" + i, title: "Fait " + i, at: at5(i) })),
  rules: [{ id: "c1", title: "Une consigne", given: "le 01/12" }],
  projects: [],
  frictions: [],
  chef: { word: "Tout va bien.", wordAt: "2026-12-05T13:52:00Z", checkedAt: CHECKED },
  readAt: "2026-12-05T12:00:00Z",
});
const boardPage = () => {
  const p = page([ok("[]")]);
  p.board.on.board({ data: JSON.stringify(sampleBoard()) });
  p.get("renderBoard")(NOW5);
  return p;
};
const texts = (nodes) => plain(nodes.map((n) => n.textContent));

test("tableau : titre, points triés, mot du chef, sessions vues", () => {
  const p = boardPage();
  assert.equal(p.byId["board-title"].textContent, "2 points t'attendent");
  const pts = descendants(p.byId["backlog-body"], "pt");
  assert.equal(pts.length, 2);
  assert.match(pts[0].textContent, /Redéployer/);
  assert.match(pts[1].textContent, /Quelle couleur/);
  assert.match(p.byId.strip.textContent, /Tout va bien\..*14:52/);
  assert.equal(p.byId["board-checked"].textContent, "sessions vues il y a 4 min");
  assert.doesNotMatch(p.byId["board-figs"].textContent, /fait/);
});

const wordLabel = (wordAt, now) => {
  const p = page([ok("[]")]);
  const b = sampleBoard();
  b.chef = { word: "Mot", wordAt, checkedAt: "" };
  p.board.on.board({ data: JSON.stringify(b) });
  p.get("renderBoard")(Date.parse(now));
  return descendants(p.byId.strip, "strip-word")[0].children.at(-1).textContent;
};

test("tableau : le mot du chef est daté selon son âge", () => {
  const now = "2026-12-05T13:00:00Z";
  assert.match(wordLabel("2026-12-05T08:05:00Z", now), /le chef, 09:05$/);
  assert.match(wordLabel("2026-12-04T08:05:00Z", now), /le chef, hier 09:05$/);
  assert.match(wordLabel("2026-12-02T08:05:00Z", now), /le chef, mer\. 02\/12 09:05$/);
  assert.match(wordLabel("", now), /le chef$/);
  assert.match(wordLabel("??", now), /le chef$/);
});

test("tableau : le mot du chef suit le jour de Paris à minuit", () => {
  assert.match(wordLabel("2026-12-04T22:50:00Z", "2026-12-05T00:10:00+01:00"), /le chef, hier 23:50$/);
  assert.match(wordLabel("2026-12-04T22:50:00Z", "2026-12-04T23:10:00+01:00"), /le chef, 23:50$/);
  assert.match(wordLabel("2026-03-27T23:30:00Z", "2026-03-30T00:10:00+02:00"), /le chef, sam. 28\/03 00:30$/);
  assert.match(wordLabel("2026-03-29T00:30:00Z", "2026-03-30T00:10:00+02:00"), /le chef, hier 01:30$/);
});

test("tableau : la veille du mot suit le calendrier au passage à l'heure d'hiver", () => {
  const now = "2026-10-26T00:10:00+01:00";
  assert.match(wordLabel("2026-10-24T22:30:00Z", now), /le chef, hier 00:30$/);
  assert.match(wordLabel("2026-10-25T10:00:00Z", now), /le chef, hier 11:00$/);
  assert.match(wordLabel("2026-10-24T08:00:00Z", now), /le chef, sam\. 24\/10 10:00$/);
});

test("tableau : un mot daté dans le futur n'est jamais « hier »", () => {
  const now = "2026-12-05T13:00:00Z";
  assert.match(wordLabel("2026-12-05T20:00:00Z", now), /le chef, 21:00$/);
  assert.match(wordLabel("2026-12-06T08:05:00Z", now), /le chef, dim\. 06\/12 09:05$/);
});

test("tableau : un point déplié donne son contexte avec liens, où répondre et Copier", async () => {
  const p = boardPage();
  const pt = descendants(p.byId["backlog-body"], "pt")[1];
  assert.equal(pt.tagName, "details");
  const body = ser(pt);
  assert.ok(body.includes('<a href="https://exemple.org/a" target="_blank" rel="noopener noreferrer">https://exemple.org/a</a>.'), body);
  assert.match(pt.textContent, /claude attach abcd1234/);
  const [copy] = descendants(pt, "copy");
  assert.equal(copy.textContent, "Copier");
  copy.listeners.click();
  await p.tick();
  assert.deepEqual(plain(p.copied), ["claude attach abcd1234"]);
  assert.equal(copy.textContent, "Copié");
});

test("tableau : sans sessionId, « où répondre » est du texte, sans bouton Copier", () => {
  const p = page([ok("[]")]);
  const b = sampleBoard();
  b.points = [{ id: "p", title: "Redéployer", where: "dans la session du chef", open: true }];
  p.board.on.board({ data: JSON.stringify(b) });
  const [pt] = descendants(p.byId["backlog-body"], "pt");
  assert.match(pt.textContent, /Où répondre :dans la session du chef/);
  assert.equal(descendants(pt, "copy").length, 0);
});

const projectsPage = (projects) => {
  const p = page([ok("[]")]);
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects }) });
  p.get("renderBoard")(NOW5);
  return p;
};
const sampleProjects = () => [
  { id: "liseuse", title: "Liseuse", updatedAt: "2026-12-04T09:00:00Z" },
  {
    id: "vue-web", title: "Vue web du chef", repo: "Crocmagnon/claude-chef-ui", phase: "Finitions de la page tableau",
    progress: { done: 3, total: 5 }, updatedAt: "2026-12-04T19:00:00Z",
  },
];

test("tableau : sans projet, pas de bloc Projets", () => {
  const p = projectsPage([]);
  assert.equal(descendants(p.byId["backlog-body"], "projects").length, 0);
});

test("tableau : un board puis un error, bandeau visible, points gardés, âge compté depuis le board", () => {
  const p = boardPage();
  // readAt est vieux de plusieurs heures : l'âge vient de la réception, pas de readAt.
  p.get("boardAt = new Date(Date.now() - 5 * 60000).toISOString()");
  p.board.on.error({ data: JSON.stringify({ error: "base absente" }) });
  assert.equal(p.byId["board-error-msg"].textContent, "Tableau indisponible : base absente");
  assert.match(banner(p), /Tableau indisponible : base absente · dernier tableau reçu il y a 5 min/);
  assert.equal(p.byId["board-error"].classes.has("empty"), false);
  assert.equal(descendants(p.byId["backlog-body"], "pt").length, 2);
  assert.equal(p.byId.board.classes.has("stale"), true);
  // Un nouveau board efface le bandeau.
  p.board.on.board({ data: JSON.stringify(sampleBoard()) });
  assert.equal(banner(p), "");
  assert.equal(p.byId.board.classes.has("stale"), false);
});

test("tableau : un flux coupé affiche le bandeau et rouvre le flux", () => {
  const p = boardPage();
  const first = p.board;
  let closed = false;
  first.close = () => { closed = true; };
  first.on.error({});
  assert.match(banner(p), /coupé.*dernier tableau reçu à l'instant/);
  assert.equal(descendants(p.byId["backlog-body"], "pt").length, 2);
  assert.equal(closed, true);
  const boards = () => p.sources.filter((s) => s.url === "/api/board/stream");
  assert.equal(boards().length, 1);
  const reopen = p.delayed.filter((t) => t.delay === 2000);
  assert.equal(reopen.length, 1);
  reopen[0].f();
  assert.equal(boards().length, 2);
  // L'ancien flux ne compte plus ; le nouveau efface le bandeau.
  first.on.board({ data: JSON.stringify({ ...sampleBoard(), points: [] }) });
  assert.equal(descendants(p.byId["backlog-body"], "pt").length, 2);
  boards()[1].on.board({ data: JSON.stringify(sampleBoard()) });
  assert.equal(banner(p), "");
});

test("tableau : des dates absentes ou illisibles n'affichent rien et ne cassent pas le rendu", () => {
  const p = page([ok("[]")]);
  const b = sampleBoard();
  b.points = [{ id: "p", title: "Sans date", open: true }, { id: "q", title: "Date folle", open: true, createdAt: "n'importe" }];
  b.done = [{ id: "d1", title: "Sans at" }, { id: "d2", title: "At fou", at: "xx" }];
  b.chef = { word: "Mot", wordAt: "??", checkedAt: "" };
  b.rules = [{ id: "r", title: "R" }];
  p.board.on.board({ data: JSON.stringify(b) });
  const out = ser(p.byId["backlog-body"]) + ser(p.byId.strip) + p.byId["board-checked"].textContent;
  assert.doesNotMatch(out, /Invalid|NaN|undefined/);
  assert.match(out, /Sans date/);
  assert.equal(p.byId["board-checked"].textContent, "");
});

test("tableau : vide", () => {
  const p = page([ok("[]")]);
  p.board.on.board({ data: JSON.stringify({ points: [], sessions: [], resources: [], notes: [], done: [], rules: [], projects: [], frictions: [], chef: {}, readAt: "" }) });
  assert.equal(p.byId["board-title"].textContent, "Rien ne t'attend");
  assert.equal(p.byId.strip.hidden, true);
});

test("tableau : un envoi identique (readAt mis à part) ne reconstruit rien", () => {
  const p = page([ok("[]")]);
  const send = (b) => p.board.on.board({ data: JSON.stringify(b) });
  send(sampleBoard());
  const [grid] = p.byId["backlog-body"].children;
  const [pt] = descendants(grid, "pt");
  send({ ...sampleBoard(), readAt: "2026-12-05T12:05:00Z" });
  assert.equal(p.byId["backlog-body"].children[0], grid);
  // Après une erreur, le même tableau efface le bandeau sans reconstruire.
  p.board.on.error({ data: JSON.stringify({ error: "base absente" }) });
  send(sampleBoard());
  assert.equal(banner(p), "");
  assert.equal(p.byId["backlog-body"].children[0], grid);
  assert.equal(descendants(p.byId["backlog-body"], "pt")[0], pt);
  // Un tableau changé est rendu.
  const changed = sampleBoard();
  changed.points[0].title = "Autre couleur ?";
  send(changed);
  assert.notEqual(p.byId["backlog-body"].children[0], grid);
  assert.match(p.byId["backlog-body"].textContent, /Autre couleur/);
});

test("tableau : un tableau hors contrat est refusé, le précédent reste, le bandeau le dit", async () => {
  const p = page([ok(`[${live}]`)]);
  await p.tick();
  const send = (b) => p.board.on.board({ data: JSON.stringify(b) });
  send(sampleBoard());
  const [grid] = p.byId["backlog-body"].children;
  for (const [bad, why] of [
    [{ ...sampleBoard(), points: {} }, /points/],
    [{ ...sampleBoard(), chef: "x" }, /chef/],
    [{ ...sampleBoard(), done: [null] }, /done/],
    [[], /tableau/],
    [null, /tableau/],
  ]) {
    assert.doesNotThrow(() => send(bad));
    assert.match(banner(p), /Tableau indisponible : forme inattendue/);
    assert.match(banner(p), why);
    assert.equal(p.byId["backlog-body"].children[0], grid);
    assert.equal(p.get("board.points.length"), 2);
    assert.doesNotThrow(() => p.get("renderList")());
  }
  // Sans tableau précédent, rien n'est rendu et la liste des sessions vit.
  const q = page([ok("[]")]);
  q.board.on.board({ data: JSON.stringify({ ...sampleBoard(), notes: 3 }) });
  assert.equal(q.get("board"), null);
  assert.match(banner(q), /notes/);
});

test("tableau : un champ de type inattendu qui casse le rendu remet le tableau précédent et le dit", () => {
  const p = page([ok("[]")]);
  const send = (b) => p.board.on.board({ data: JSON.stringify(b) });
  send(sampleBoard());
  const bad = sampleBoard();
  bad.points[0].context = 42;
  bad.points[0].title = "Nouveau titre";
  p.get("boardAt = new Date(Date.now() - 5 * 60000).toISOString()");
  assert.doesNotThrow(() => send(bad));
  assert.match(banner(p), /^Tableau illisible : .* · dernier tableau reçu il y a 5 min$/);
  assert.equal(p.get("board.points[0].title"), "Quelle couleur ?");
  const body = p.byId["backlog-body"].textContent;
  assert.match(body, /Quelle couleur/);
  assert.doesNotMatch(body, /Nouveau titre/);
  // Le même tableau correct, renvoyé, efface le bandeau.
  send(sampleBoard());
  assert.equal(banner(p), "");
  // Sans tableau précédent : rien d'affiché à moitié.
  const q = page([ok("[]")]);
  q.board.on.board({ data: JSON.stringify(bad) });
  assert.equal(q.get("board"), null);
  assert.match(banner(q), /^Tableau illisible : /);
  assert.doesNotMatch(q.byId["backlog-body"].textContent, /Nouveau titre/);
  // La pastille et les compteurs du tableau cassé ne restent pas affichés.
  assert.equal(q.byId["board-badge"].hidden, true);
  assert.equal(q.byId["board-figs"].textContent, "");
});

test("tableau : un point déplié le reste au tableau suivant", () => {
  const p = page([ok("[]")]);
  const send = (b) => p.board.on.board({ data: JSON.stringify(b) });
  send(sampleBoard());
  const [first] = descendants(p.byId["backlog-body"], "pt");
  first.open = true;
  first.listeners.toggle();
  const changed = sampleBoard();
  changed.points.push({ id: "p-c", session: "jardin", kind: "question", title: "Autre ?", open: true, priority: 3, createdAt: "2026-12-05T11:00:00Z" });
  send(changed);
  const [again] = descendants(p.byId["backlog-body"], "pt");
  assert.notEqual(again, first);
  assert.equal(again.open, true);
});

test("écran étroit : les sessions sont repliées au chargement, pas sur grand écran", () => {
  const folded = (p) => Boolean(p.byId.side && p.byId.side.classes.has("folded"));
  const narrow = page([ok("[]")], "", undefined, true);
  assert.ok(folded(narrow));
  assert.equal(narrow.byId["side-toggle"].attrs["aria-expanded"], "false");
  assert.ok(!folded(page([ok("[]")])));
});

test("bouton des sessions : nombre de sessions non terminées, chef compris", async () => {
  const chef = agent({ sessionId: "aaaaaaaa-0000-4000-8000-000000000001", name: "chef" });
  const w = agent({ sessionId: "aaaaaaaa-0000-4000-8000-000000000002", name: "w" });
  const stopped = agent({ sessionId: "aaaaaaaa-0000-4000-8000-000000000003", name: "old", status: "", live: false });
  const p = page([ok(JSON.stringify([chef, w, stopped])), ok(JSON.stringify([stopped]))], "", undefined, true);
  assert.equal(p.byId["side-toggle"].textContent, "Sessions");
  await p.tick();
  assert.equal(p.byId["side-toggle"].textContent, "Sessions (2)");
  await p.refresh();
  assert.equal(p.byId["side-toggle"].textContent, "Sessions (0)");
});

test("transcript : les heures sont celles de Paris, quel que soit le fuseau du navigateur", () => {
  const p = transcriptPage();
  p.send({ kind: "user", at: "2026-12-04T22:15:30Z", text: "u" });
  p.send(tools(call("Bash")));
  const times = descendants(p.byId.transcript, "time").map((n) => n.textContent);
  assert.deepEqual(times, ["23:15:30", "11:00:00"]);
  const clock = p.get("parisClock");
  assert.equal(clock("2026-07-01T22:15:30Z"), "00:15:30");
  assert.equal(clock("n'importe"), "");
});

test("écran étroit : une erreur de la liste reste visible quand les sessions sont repliées", () => {
  const rule = html.match(/aside\.folded > ([^{]+)\{\s*display:\s*none/);
  assert.ok(rule, "règle du repli introuvable");
  assert.match(rule[1], /:not\(#list-error\)/);
});

test("en-tête : « N sessions » compte les non terminées, comme le bouton des sessions", async () => {
  // Un chef arrêté n'est reconnu que par chefSessionId.
  const chefStopped = agent({ sessionId: "aaaaaaaa-0000-4000-8000-000000000001", shortId: "aaaaaaaa", name: "chef", status: "", live: false });
  const p = page([raw(served([chefStopped], { chef: entryOf(chefStopped, "stopped") }))]);
  const b = sampleBoard();
  b.sessions = [];
  b.chef = { ...b.chef, chefSessionId: "aaaaaaaa" };
  p.board.on.board({ data: JSON.stringify(b) });
  await p.tick();
  assert.equal(p.get("joined").chef.state.key, "stopped");
  assert.match(p.byId["board-figs"].textContent, /^0 sessions/);
  assert.equal(p.byId["side-toggle"].textContent, "Sessions (0)");
});

test("en-tête : avant la première liste, les lignes du tableau ne sont pas comptées comme sessions", async () => {
  const p = page([raw(served([], { live: [entry({ line: "jardin", state: "run" }), entry({ line: "atelier", state: "hold" })] }))]);
  const b = sampleBoard();
  b.sessions = [
    { name: "jardin", state: "run", now: "a", updatedAt: "2026-12-05T09:00:00Z" },
    { name: "atelier", state: "hold", now: "b", updatedAt: "2026-12-05T09:00:00Z" },
  ];
  p.board.on.board({ data: JSON.stringify(b) });
  // Sans la liste, rien ne dit si ces lignes ont une session : seuls les chiffres des cartes s'affichent.
  assert.doesNotMatch(p.byId["board-figs"].textContent, /session|travaille|attend/);
  await p.tick();
  assert.match(p.byId["board-figs"].textContent, /2 sessions1 travaille1 attend$/);
});

test("quotas : la semaine est découpée en 7 jours, avec la part déjà écoulée et le jour en cours", () => {
  const p = usageFns();
  const day = 24 * 60;
  // Remise à zéro dans 4 jours : 3 jours sur 7 sont écoulés, on est au 4e.
  p.get("renderUsage")({ fiveHour: { usedPercent: 10, resetsAt: iso(60) }, sevenDay: { usedPercent: 60, resetsAt: iso(4 * day) }, writtenAt: iso(-1) }, NOW);
  const [five, week] = p.byId["usage-bars"].children;
  const marks = (q) => q.children[1].children.filter((c) => c.tagName === "i");
  assert.equal(marks(five).length, 0);
  const ticks = marks(week).filter((c) => c.className === "tick");
  assert.deepEqual(ticks.map((t) => t.style.left), [1, 2, 3, 4, 5, 6].map((i) => (i / 7) * 100 + "%"));
  // La part écoulée est une zone claire derrière le remplissage, pas un trait.
  assert.equal(marks(week).filter((c) => c.className === "pace").length, 0);
  const [allowed] = marks(week).filter((c) => c.className === "allowed");
  // Permis : jusqu'à la fin du 4e jour, 4/7.
  assert.equal(Number(allowed.dataset.part).toFixed(6), (4 / 7).toFixed(6));
  assert.equal(parseFloat(allowed.style.width).toFixed(6), ((4 / 7) * 100).toFixed(6));
  // 60 % consommés pour 57 % permis : en avance, seul le dépassement est orange.
  assert.equal(week.children[1].className, "bar ahead");
  const split = ((4 / 7) * 100 * 100) / 60;
  assert.equal(week.children[1].children[0].style.background, `linear-gradient(to right, var(--run) ${split}%, var(--you) ${split}%)`);
  assert.match(week.children.at(-1).textContent, /jour 4\/7$/);
  assert.doesNotMatch(five.children[2].textContent, /jour/);
});

test("quotas : la légende nomme le jour qui contient le plus d'heures travaillées (8 h à 18 h) de chaque cran", () => {
  const p = usageFns();
  const legend = (resetsAt, now = NOW) => {
    p.get("renderUsage")({ fiveHour: { usedPercent: 10, resetsAt: new Date(now + 3600000).toISOString() }, sevenDay: { usedPercent: 5, resetsAt }, writtenAt: new Date(now - 60000).toISOString() }, now);
    const [five, week] = p.byId["usage-bars"].children;
    assert.equal(five.children.some((c) => c.className === "week-days"), false);
    return week.children.find((c) => c.className === "week-days").children;
  };
  const names = (cells) => cells.map((c) => c.textContent);
  // Remise à zéro le vendredi 11 décembre à 21 h de Paris : le cran ven. 21 h → sam. 21 h contient
  // samedi de 8 h à 18 h en entier, il s'appelle « sam. 5 ».
  let cells = legend("2026-12-11T20:00:00Z");
  assert.deepEqual(names(cells), ["sam. 5", "dim. 6", "lun. 7", "mar. 8", "mer. 9", "jeu. 10", "ven. 11"]);
  assert.equal(cells[0].attrs.title, "ven. 4 21:00 → sam. 5 21:00");
  assert.equal(cells[6].attrs.title, "jeu. 10 21:00 → ven. 11 21:00");
  // La remise à zéro est à plus de 7 jours de NOW : le jour est borné à 1, le premier cran est le courant.
  assert.deepEqual(cells.map((c) => c.className ?? ""), ["cur", "", "", "", "", "", ""]);
  // En milieu de semaine (remise à zéro mardi 8 à 11 h, jour 4/7) : le 4e cran est le courant.
  cells = legend(iso(4 * 24 * 60));
  assert.deepEqual(names(cells), ["mar. 1", "mer. 2", "jeu. 3", "ven. 4", "sam. 5", "dim. 6", "lun. 7"]);
  assert.deepEqual(cells.map((c) => c.className ?? ""), ["", "", "", "cur", "", "", ""]);
  // Une autre heure de remise à zéro : l'heure des bornes et le nom du cran suivent resetsAt.
  cells = legend("2026-12-11T18:30:00Z"); // 19 h 30 : samedi y est en entier
  assert.equal(cells[0].attrs.title, "ven. 4 19:30 → sam. 5 19:30");
  assert.equal(names(cells)[0], "sam. 5");
  assert.equal(names(legend("2026-12-11T07:00:00Z"))[0], "ven. 4"); // 8 h : vendredi y est en entier
  // 13 h : 5 h travaillées vendredi, 5 h samedi, égalité : le jour où le cran finit.
  assert.equal(names(legend("2026-12-11T12:00:00Z"))[0], "sam. 5");
});

test("quotas : la légende suit le passage à l'heure d'été (dimanche 29 mars 2026, 2 h → 3 h)", () => {
  const p = usageFns();
  const now = Date.parse("2026-03-27T10:00:00Z");
  const names = (resetsAt, at) => {
    p.get("renderUsage")({ fiveHour: null, sevenDay: { usedPercent: 5, resetsAt }, writtenAt: new Date(at - 60000).toISOString() }, at);
    const week = p.byId["usage-bars"].children[0];
    return week.children.find((c) => c.className === "week-days").children.map((c) => c.textContent);
  };
  // Remise à zéro dimanche à 13 h (heure d'été, 11:00Z) : le cran qui contient le passage va de
  // samedi 12 h (heure d'hiver) à dimanche 13 h. Ce cas vérifie que la légende traverse le
  // changement d'heure sans décalage ; il ne distingue pas l'heure d'été de l'heure d'hiver.
  assert.deepEqual(names("2026-03-29T11:00:00Z", now), ["dim. 22", "lun. 23", "mar. 24", "mer. 25", "jeu. 26", "ven. 27", "sam. 28"]);
  // En été, 13 h est 11:00Z : le dernier cran (vendredi 13 h → samedi 13 h) compte 5 h travaillées
  // chaque jour, égalité, donc samedi. Avec Paris figé en UTC+1 ce serait 12 h : 6 h contre 4 h, vendredi.
  const summer = names("2027-07-10T11:00:00Z", Date.parse("2027-07-08T10:00:00Z"));
  assert.equal(summer[6], "sam. 10");
});

test("quotas : un cran qui enjambe trois jours civils (nuit du changement d'heure, remise à zéro à 0 h 30) reçoit un nom", () => {
  const p = usageFns();
  const now = Date.parse("2027-03-24T10:00:00Z");
  // Remise à zéro le 1er avril à 0 h 30 (22:30Z la veille) : le cran de samedi 27 mars 23 h 30 à
  // lundi 29 à 0 h 30 touche trois jours, et celui du milieu (dimanche 28) en est le nom.
  p.get("renderUsage")({ fiveHour: null, sevenDay: { usedPercent: 5, resetsAt: "2027-03-31T22:30:00Z" }, writtenAt: "2027-03-24T09:59:00Z" }, now);
  const week = p.byId["usage-bars"].children[0];
  const cells = week.children.find((c) => c.className === "week-days").children;
  assert.deepEqual(cells.map((c) => c.textContent), ["jeu. 25", "ven. 26", "sam. 27", "dim. 28", "lun. 29", "mar. 30", "mer. 31"]);
});

test("quotas : bornes de la semaine, jour 1/7 au-delà de 7 jours, jour 7/7 juste avant la remise à zéro", () => {
  const p = usageFns();
  const week = (resetsAt) => {
    p.get("renderUsage")({ fiveHour: null, sevenDay: { usedPercent: 5, resetsAt }, writtenAt: iso(-1) }, NOW);
    const q = p.byId["usage-bars"].children[0];
    const allowed = q.children[1].children.find((c) => c.className === "allowed");
    return [allowed.dataset.part, q.children.at(-1).textContent.match(/jour \d\/7$/)[0]];
  };
  assert.deepEqual(week(iso(8 * 24 * 60)), [String(1 / 7), "jour 1/7"]);
  assert.deepEqual(week(iso(1)), ["1", "jour 7/7"]);
});

test("quotas : la semaine n'est pas « en avance » tant que la consommation reste dans la part écoulée", () => {
  const p = usageFns();
  const day = 24 * 60;
  const barFor = (usedPercent, daysLeft) => {
    p.get("renderUsage")({ fiveHour: null, sevenDay: { usedPercent, resetsAt: iso(daysLeft * day) }, writtenAt: iso(-1) }, NOW);
    return p.byId["usage-bars"].children[0].children[1].className;
  };
  // Le cas vu par Gabriel : 10 % au jour 1 (14 % permis) n'est pas en avance.
  assert.equal(barFor(10, 6.2), "bar");
  // Début de semaine : 3 % après 2 h restent dans le premier jour permis.
  assert.equal(barFor(3, 7 - 2 / 24), "bar");
  assert.equal(barFor(57, 4), "bar");
  // Un dépassement de moins d'un point ferait un orange de quelques pixels : pas d'avance.
  assert.equal(barFor(14.5, 6.2), "bar");
  assert.equal(barFor(58, 4), "bar");
  assert.equal(barFor(59, 4), "bar ahead");
  // À 80 % et plus, le seuil existant l'emporte, en avance ou non.
  assert.equal(barFor(85, 1), "bar high");
  assert.equal(barFor(85, 6), "bar high");
});

// Connexion : la clé de page et le 401 avec X-Chef-Login.
const unauthorized = (extra = {}) => ({ status: 401, body: "", headers: { "X-Chef-Login": "/auth/login" }, ...extra });
const listFetches = (p) => p.fetched.filter((f) => f.url === "/api/sessions");

test("connexion : un 401 sans X-Chef-Login ne redirige pas et garde la clé", async () => {
  const p = page([{ status: 401, body: "" }], "", { status: 401, body: "" }, false, { storage: { chef_key: "k1" } });
  await p.tick();
  assert.deepEqual(p.assigned, []);
  assert.equal(p.storage.chef_key, "k1");
  assert.match(p.byId["list-error"].textContent, /401/);
});

test("connexion : un 401 avec X-Chef-Login efface la clé envoyée et va se connecter, fragment compris", async () => {
  const p = page([unauthorized()], "#tableau", undefined, false, { storage: { chef_key: "k1" }, pathname: "/vue", search: "?a=b" });
  await p.tick();
  assert.deepEqual(p.assigned, ["/auth/login?next=" + encodeURIComponent("/vue?a=b#tableau")]);
  assert.equal(p.storage.chef_key, undefined);
});

test("connexion : sans clé, le premier 401 avec X-Chef-Login redirige", async () => {
  const p = page([unauthorized()]);
  await p.tick();
  assert.deepEqual(p.assigned, ["/auth/login?next=%2F"]);
  assert.equal(p.fetched[0].key, undefined);
});

test("connexion : deux 401 simultanés ne font qu'une redirection, sans message d'erreur", async () => {
  const p = page([unauthorized()], "", unauthorized());
  await p.tick();
  assert.equal(p.assigned.length, 1);
  assert.equal(p.byId["login-error"]?.hasChildNodes() ?? false, false);
});

test("connexion : la clé change pendant la requête (autre onglet) : pas d'effacement ni de redirection, on réessaie avec la nouvelle", async () => {
  const storage = { chef_key: "vieille" };
  const p = page([unauthorized({ during: () => { storage.chef_key = "neuve"; } }), { status: 200, body: "[]" }], "", undefined, false, { storage });
  await p.tick();
  assert.deepEqual(p.assigned, []);
  assert.equal(storage.chef_key, "neuve");
  await p.refresh();
  assert.deepEqual(listFetches(p).map((f) => f.key), ["vieille", "neuve"]);
});

test("connexion : la clé est relue dans localStorage à chaque requête", async () => {
  const storage = { chef_key: "a" };
  const p = page([{ status: 200, body: "[]" }], "", undefined, false, { storage });
  await p.tick();
  storage.chef_key = "b";
  await p.refresh();
  assert.deepEqual(listFetches(p).map((f) => f.key), ["a", "b"]);
});

test("connexion : sans clé, ni X-Chef-Key ni paramètre k", () => {
  const p = page([{ status: 200, body: "[]" }], "#" + ID);
  assert.equal(p.tx.url, "/api/sessions/" + ID + "/transcript");
  assert.equal(p.board.url, "/api/board/stream");
});

test("connexion : la clé part en paramètre k des flux", () => {
  const p = page([{ status: 200, body: "[]" }], "#" + ID, undefined, false, { storage: { chef_key: "a/b+c" } });
  assert.equal(p.tx.url, "/api/sessions/" + ID + "/transcript?k=a%2Fb%2Bc");
  assert.equal(p.board.url, "/api/board/stream?k=a%2Fb%2Bc");
});

test("connexion : la reprise d'un flux garde from et ajoute k", () => {
  const p = page([{ status: 200, body: "[]" }], "#" + ID, undefined, false, { storage: { chef_key: "a" } });
  p.tx.onmessage({ lastEventId: "10", data: JSON.stringify({ kind: "user", text: "x" }) });
  p.tx.onerror();
  p.delayed.at(-1).f();
  assert.equal(p.tx.url, "/api/sessions/" + ID + "/transcript?from=10&k=a");
});

test("connexion : une seule boucle, puis l'erreur avec le lien /auth/basic", async () => {
  const session = {};
  const first = page([unauthorized()], "", undefined, false, { session });
  await first.tick();
  assert.equal(first.assigned.length, 1);
  assert.ok(session.chef_login_at);
  const second = page([unauthorized()], "", undefined, false, { session });
  await second.tick();
  assert.deepEqual(second.assigned, []);
  const box = second.byId["login-error"];
  assert.equal(box.hidden, false);
  assert.match(ser(box), /<a href="\/auth\/basic\?next=%2F">/);
});

test("connexion : le marqueur anti-boucle expire au bout d'une minute", async () => {
  const session = { chef_login_at: String(Date.now() - 61000) };
  const p = page([unauthorized()], "", undefined, false, { session });
  await p.tick();
  assert.equal(p.assigned.length, 1);
});

// Backlog
const item = (id, state, extra = {}) => ({
  id, project: "web", title: "Carte " + id, state, rank: 1, prs: [], createdAt: "2026-12-05T08:00:00Z", stateAt: "2026-12-05T08:00:00Z", ...extra,
});
const backlogPage = (items, extra = {}, hash = "#backlog", narrow = false, opts = {}) => {
  const p = page(opts.responses ?? [ok("[]")], hash, undefined, narrow, opts);
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }, { id: "kobo", title: "Liseuse" }], items, ...extra }) });
  p.get("renderBoard")(NOW5);
  return p;
};
// Le kanban avec ce que le serveur rend de /api/sessions (resp : entrées et items), une fois la liste lue.
const joinedPage = async (items, resp, extra = {}, hash = "#backlog") => {
  const p = backlogPage(items, extra, hash, false, { responses: [raw(resp)] });
  await p.tick();
  return p;
};
const columns = (p) => descendants(p.byId["backlog-body"], "kcol");
const titlesIn = (col) => texts(descendants(col, "k-title"));
const colHead = (col) => col.children[0].textContent;

test("backlog : cinq colonnes, Conception, Implémentation et Relecture réunies dans « En cours », dans l'ordre du flux (empilées ainsi sur téléphone), « Fait » repliée", () => {
  const p = backlogPage([
    item("a2", "ready", { rank: 2 }), item("a1", "ready", { rank: 1 }), item("b", "validate"), item("c", "build"),
    item("c3", "review"), item("c2", "design", { rank: 4 }), item("d", "done"), item("e", "trial"),
  ], {}, "#backlog");
  const cols = columns(p);
  assert.deepEqual(plain(cols.map(colHead)), ["À valider1", "Prêt2", "En cours3", "À tester1", "Fait1"]);
  assert.deepEqual(cols.map((c) => c.open), [true, true, true, true, false]);
  assert.deepEqual(titlesIn(cols[1]), ["Carte a1", "Carte a2"]);
  // En cours : par étape, de la conception à la relecture, puis par rang.
  assert.deepEqual(titlesIn(cols[2]), ["Carte c2", "Carte c", "Carte c3"]);
  // « Fait » hors de la grille des quatre autres : elle prend toute la largeur, et la grille replie
  // ses pistes vides.
  const kanban = descendants(p.byId["backlog-body"], "kanban")[0];
  assert.deepEqual(kanban.children.map((c) => c.className), ["kcols", "kcol done"]);
  assert.equal(kanban.children[0].children.length, 4);
  // Le choix d'ouvrir « Fait » est gardé d'un tableau au suivant.
  cols[4].open = true;
  cols[4].listeners.toggle();
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [], items: [item("d", "done")], readAt: "2026-12-05T12:01:00Z" }) });
  p.get("renderBoard")(NOW5);
  assert.equal(columns(p)[4].open, true);
});

test("backlog : un tableau reçu (SSE) garde le défilement de chaque colonne", () => {
  const boardWith = (items) => JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items });
  const p = backlogPage([item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 }), item("v", "validate"), item("d", "done")]);
  const list = (i) => descendants(columns(p)[i], "klist")[0];
  list(1).scrollTop = 120;
  list(4).scrollTop = 30;
  // Une carte change ailleurs : le kanban se reconstruit.
  p.board.on.board({ data: boardWith([item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 }), item("v", "validate", { title: "Autre" }), item("d", "done")]) });
  p.get("renderBoard")(NOW5);
  assert.equal(titlesIn(columns(p)[0])[0], "Autre", "kanban reconstruit");
  assert.equal(list(1).scrollTop, 120);
  assert.equal(list(4).scrollTop, 30);
  assert.equal(list(0).scrollTop || 0, 0);
});

test("backlog : un autre projet choisi ouvre ses colonnes en haut", () => {
  const p = backlogPage([item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 }), item("k", "ready", { project: "kobo" })]);
  const ready = () => descendants(columns(p)[1], "klist")[0];
  ready().scrollTop = 400;
  const sel = p.byId["backlog-project"];
  sel.value = "kobo";
  sel.listeners.change();
  assert.deepEqual(titlesIn(columns(p)[1]), ["Carte k"]);
  assert.equal(ready().scrollTop || 0, 0);
  ready().scrollTop = 50;
  sel.value = "";
  sel.listeners.change();
  assert.equal(ready().scrollTop || 0, 0);
});

test("backlog : une carte en cours montre son étape dans une frise ; les autres n'en ont pas", () => {
  const p = backlogPage([item("c", "build"), item("r", "review"), item("a", "ready")]);
  const frise = (id) => {
    const card = descendants(p.byId["backlog-body"], "kcard").find((c) => texts(descendants(c, "k-title"))[0] === "Carte " + id);
    const steps = descendants(card, "k-steps")[0];
    if (!steps) return null;
    return {
      pips: descendants(steps, "k-step").map((s) => s.className),
      label: texts(descendants(steps, "k-step-label"))[0],
      aria: [steps.attrs.role, steps.attrs["aria-label"]],
    };
  };
  assert.deepEqual(plain(frise("c")), {
    pips: ["k-step past", "k-step on", "k-step"],
    label: "Implémentation",
    aria: ["img", "Étape 2 sur 3 : Implémentation"],
  });
  assert.deepEqual(plain(frise("r").pips), ["k-step past", "k-step past", "k-step on"]);
  assert.equal(frise("r").label, "Relecture");
  assert.equal(frise("a"), null);
});

test("backlog : une carte écartée n'est dans aucune colonne ; le téléphone n'ouvre d'abord que À valider et À tester", () => {
  const p = backlogPage([item("a", "validate"), item("b", "build"), item("c", "trial"), item("x", "dropped", { title: "Écartée" })], {}, "#backlog", true);
  assert.deepEqual(columns(p).map((c) => c.open), [true, false, false, true, false]);
  assert.equal(columns(p).length, 5);
  assert.match(columns(p)[1].textContent, /Rien\./);
  assert.equal(p.byId["backlog-body"].textContent.includes("Écartée"), false);
});

test("backlog : le sélecteur filtre par projet, « Tous les projets » groupe par projet", () => {
  const p = backlogPage([item("a", "ready", { project: "web" }), item("b", "ready", { project: "kobo", rank: 2 }), item("c", "ready", { project: "web", rank: 3 })]);
  const sel = p.byId["backlog-project"];
  assert.deepEqual(texts(sel.children), ["Tous les projets", "Vue web", "Liseuse"]);
  assert.deepEqual(plain(sel.children.map((o) => o.attrs.value)), ["", "web", "kobo"]);
  const ready = () => columns(p)[1];
  assert.deepEqual(texts(descendants(ready(), "kproj")), ["Vue web (2) ▾", "Liseuse (1) ▾"]);
  assert.deepEqual(titlesIn(ready()), ["Carte a", "Carte c", "Carte b"]);
  sel.value = "kobo";
  sel.listeners.change();
  assert.deepEqual(titlesIn(ready()), ["Carte b"]);
  assert.equal(descendants(ready(), "kproj").length, 0);
});

test("backlog : le projet d'une carte inconnu du tableau entre dans le sélecteur ; un projet choisi qui disparaît ramène à « Tous »", () => {
  const p = backlogPage([item("a", "ready", { project: "orphelin" }), item("b", "ready", { project: "kobo", rank: 2 })]);
  const sel = p.byId["backlog-project"];
  assert.deepEqual(texts(sel.children), ["Tous les projets", "Vue web", "Liseuse", "orphelin"]);
  assert.deepEqual(texts(descendants(columns(p)[1], "kproj")), ["Liseuse (1) ▾", "orphelin (1) ▾"]);
  sel.value = "orphelin";
  sel.listeners.change();
  assert.deepEqual(titlesIn(columns(p)[1]), ["Carte a"]);
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [], items: [item("b", "ready", { project: "kobo" })], readAt: "2026-12-05T12:01:00Z" }) });
  p.get("renderBoard")(NOW5);
  assert.equal(sel.value, "");
  assert.deepEqual(titlesIn(columns(p)[1]), ["Carte b"]);
});

test("backlog : le détail ouvert d'une carte se garde d'un tableau au suivant", () => {
  const p = backlogPage([item("a", "ready", { text: "le texte" })]);
  const details = descendants(p.byId["backlog-body"], "kcard")[0].children.find((c) => c.tagName === "details");
  details.open = true;
  details.listeners.toggle();
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [], items: [item("a", "ready", { text: "le texte" }), item("b", "validate")], readAt: "2026-12-05T12:01:00Z" }) });
  p.get("renderBoard")(NOW5);
  const again = descendants(columns(p)[1], "kcard")[0].children.find((c) => c.tagName === "details");
  assert.equal(again.open, true);
});

test("backlog : la carte montre l'assignée que le serveur donne : rôle, état, phrase now ; une carte sans assignée donnée n'en montre pas", async () => {
  const lines = [
    { name: "worker-a", sessionId: "aaaaaaaa", state: "run", role: "worker", now: "écrit les tests", updatedAt: "2026-12-05T13:00:00Z" },
    { name: "worker-b", sessionId: "bbbbbbbb", state: "hold", role: "reviewer", now: "autre chose", updatedAt: "2026-12-05T13:00:00Z" },
  ];
  const resp = served([], {
    live: [entry({ line: "worker-a", state: "run" }), entry({ line: "worker-b", state: "hold" })],
    items: { a: { assignee: "line:worker-a" } },
  });
  const p = await joinedPage([
    item("a", "build", { assignee: "worker-a", assigneeId: "aaaaaaaa" }),
    item("b", "build", { assignee: "worker-a", assigneeId: "cccccccc", rank: 2 }),
  ], resp, { sessions: lines });
  const [a, b] = descendants(p.byId["backlog-body"], "kcard");
  assert.match(a.textContent, /worker-a.*travaille.*écrit les tests/);
  assert.doesNotMatch(a.textContent, /autre chose/);
  assert.equal(b.textContent.includes("écrit les tests"), false);
  assert.match(b.textContent, /worker-a/);
});

const contraPage = (items, hash = "#backlog") => {
  const p = page([ok("[]")], hash);
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items }) });
  return p;
};
const pushContra = (p, items) => p.board.on.contradictions({ data: JSON.stringify({ items }) });

test("backlog : la carte montre ses contradictions poussées, sur une seule ligne, et les perd quand elles cessent", () => {
  const p = contraPage([item("a", "build"), item("b", "build", { rank: 2 })]);
  pushContra(p, { a: [{ kind: "session-ended", text: "session arrêtée" }, { kind: "pr-merged", text: "PR fusionnée" }] });
  const [a, b] = descendants(p.byId["backlog-body"], "kcard");
  assert.deepEqual(texts(descendants(a, "k-contra")), ["session arrêtée · PR fusionnée"]);
  assert.equal(descendants(b, "k-contra").length, 0);
  pushContra(p, {});
  assert.equal(descendants(p.byId["backlog-body"], "k-contra").length, 0);
});

test("backlog : « travaillée par » reste en alerte, sans pastille", () => {
  const p = contraPage([item("b", "build")]);
  pushContra(p, { b: [{ kind: "worked-by", text: "travaillée par autre" }] });
  const b = cardOf(p, "b");
  assert.deepEqual(texts(descendants(b, "k-contra")), ["travaillée par autre"]);
  assert.equal(descendants(b, "k-who").length, 0);
});

const revLine = (name, state, extra = {}) => ({ name, sessionId: "rrrrrrr" + name.slice(-1), state, role: "reviewer", item: "a", updatedAt: "2026-12-05T13:00:00Z", ...extra });
const whoOf = (p, id) => texts(descendants(cardOf(p, id), "k-who"));

test("backlog : une relecture montre deux pastilles, l'assignée « attend » et le relecteur « travaille » avec son rôle", async () => {
  const resp = served([], {
    live: [entry({ line: "w", state: "hold" }), entry({ line: "review-12", state: "run" })],
    items: { a: { assignee: "line:w", reviewers: ["line:review-12"] } },
  });
  const p = await joinedPage([item("a", "review", { assignee: "w", assigneeId: "aaaaaaaa" })], resp, {
    sessions: [{ name: "w", sessionId: "aaaaaaaa", state: "hold", role: "worker", item: "a" }, revLine("review-12", "run")],
  });
  assert.deepEqual(whoOf(p, "a"), ["wattend", "relecturereview-12travaille"]);
  assert.equal(descendants(cardOf(p, "a"), "k-contra").length, 0);
});

test("backlog : les relecteurs viennent dans l'ordre du serveur, quel que soit l'état de la carte", async () => {
  const resp = served([], {
    live: [entry({ line: "review-9", state: "run" }), entry({ line: "review-10", state: "hold" }), entry({ line: "w", state: "run" })],
    items: { a: { assignee: "line:w", reviewers: ["line:review-10", "line:review-9"] } },
  });
  const p = await joinedPage([item("a", "build", { assignee: "w", assigneeId: "aaaaaaaa" })], resp, {
    sessions: [revLine("review-9", "run"), revLine("review-10", "hold"), { name: "w", sessionId: "aaaaaaaa", state: "run", role: "worker", item: "a" }],
  });
  assert.deepEqual(whoOf(p, "a"), ["wtravaille", "relecturereview-10attend", "relecturereview-9travaille"]);
});

test("backlog : une carte sans assignée montre la pastille du relecteur", async () => {
  const resp = served([], { live: [entry({ line: "review-12", state: "run" })], items: { a: { reviewers: ["line:review-12"] } } });
  const p = await joinedPage([item("a", "review")], resp, { sessions: [revLine("review-12", "run")] });
  assert.deepEqual(whoOf(p, "a"), ["relecturereview-12travaille"]);
});

test("backlog : la page ne montre que les pastilles que le serveur donne, pas celles des lignes du tableau", async () => {
  const resp = served([], {
    live: [entry({ line: "review-1", state: "run" }), entry({ line: "review-2", state: "run" }), entry({ line: "tester", state: "run" })],
    items: { a: { assignee: "line:review-1" } },
  });
  const p = await joinedPage([item("a", "review", { assignee: "review-1", assigneeId: "rrrrrrr1" })], resp, {
    sessions: [revLine("review-1", "run"), revLine("review-2", "run"), revLine("tester", "run", { role: "trial" })],
  });
  assert.deepEqual(whoOf(p, "a"), ["review-1travaille"]);
});

test("backlog : la pastille du relecteur se redessine quand seul son état change, ou qu'il apparaît ou disparaît", async () => {
  const items = [item("a", "review", { assignee: "w", assigneeId: "aaaaaaaa" })];
  const lines = [{ name: "w", sessionId: "aaaaaaaa", state: "hold", role: "worker", item: "a" }, revLine("review-12", "run")];
  const w = entry({ line: "w", state: "hold" });
  const rev = (state) => entry({ line: "review-12", state });
  const reply = (live, reviewers) => raw(served([], { live, items: { a: { assignee: "line:w", reviewers } } }));
  const p = backlogPage(items, { sessions: lines }, "#backlog", false, { responses: [
    reply([w], []), reply([w, rev("run")], ["line:review-12"]), reply([w, rev("hold")], ["line:review-12"]), reply([w], []),
  ] });
  await p.tick();
  assert.deepEqual(whoOf(p, "a"), ["wattend"]);
  await p.refresh();
  assert.deepEqual(whoOf(p, "a"), ["wattend", "relecturereview-12travaille"]);
  await p.refresh();
  assert.deepEqual(whoOf(p, "a"), ["wattend", "relecturereview-12attend"]);
  await p.refresh();
  assert.deepEqual(whoOf(p, "a"), ["wattend"]);
});

test("backlog : la page n'interroge plus les contradictions, le serveur les pousse", async () => {
  const p = contraPage([item("a", "build")]);
  await p.tick();
  await p.tick();
  assert.equal(p.fetched.some((f) => f.url.includes("contradictions")), false);
  assert.equal(p.delayed.some((t) => t.delay === 10000), false);
});

test("backlog : un événement hors contrat garde les contradictions déjà reçues", () => {
  const p = contraPage([item("a", "build")]);
  pushContra(p, { a: [{ kind: "pr-merged", text: "PR fusionnée" }] });
  p.board.on.contradictions({ data: "pas du json" });
  p.board.on.contradictions({ data: '{"items":null}' });
  p.board.on.contradictions({ data: '{"error":"x"}' });
  p.board.on.contradictions({ data: '{"items":{"a":null}}' });
  p.board.on.contradictions({ data: '{"items":{"a":[null]}}' });
  p.board.on.contradictions({ data: '{"items":{"a":"texte"}}' });
  p.board.on.contradictions({ data: '{"items":[]}' });
  assert.deepEqual(texts(descendants(p.byId["backlog-body"], "k-contra")), ["PR fusionnée"]);
});

test("backlog : PR en liens (http seulement), note, âge de l'état, détail replié", () => {
  const p = backlogPage([item("a", "trial", {
    prs: ["https://example.test/o/web/pull/83", "javascript:alert(1)"], note: "à essayer sur la page", text: "voir https://exemple.org/plan",
    stateAt: "2026-12-04T12:00:00Z",
  })]);
  const [card] = descendants(p.byId["backlog-body"], "kcard");
  const links = descendants(card, "k-prs")[0].children;
  assert.equal(links.length, 1);
  assert.equal(links[0].textContent, "PR\u00a0web#83");
  assert.deepEqual(plain(links[0].attrs), { href: "https://example.test/o/web/pull/83", title: "https://example.test/o/web/pull/83", target: "_blank", rel: "noopener noreferrer" });
  assert.equal(descendants(card, "k-note")[0].textContent, "À tester : à essayer sur la page");
  assert.match(descendants(card, "k-since")[0].textContent, /^depuis \d+ (j|h)$/);
  const details = card.children.find((c) => c.tagName === "details");
  assert.equal(details.open, false);
  assert.equal(details.children[0].textContent, "Détail");
});

test("tableau : un serveur sans items reste lisible ; items qui n'est pas une liste d'objets est refusé", () => {
  const p = page([ok("[]")]);
  const b = sampleBoard();
  p.board.on.board({ data: JSON.stringify(b) });
  p.get("renderBoard")(NOW5);
  assert.equal(p.byId["board-title"].textContent, "2 points t'attendent");
  const shape = p.get("boardShapeError");
  assert.equal(shape({ ...b, items: [] }), "");
  assert.match(shape({ ...b, items: {} }), /items n'est pas une liste/);
  assert.match(shape({ ...b, items: [1] }), /items contient autre chose/);
});

test("connexion : après l'erreur anti-boucle, une requête réussie la masque et rend la main", async () => {
  const session = { chef_login_at: String(Date.now()) };
  const p = page([unauthorized(), ok("[]"), unauthorized()], "", undefined, false, { session });
  await p.tick();
  assert.equal(p.byId["login-error"].hidden, false);
  await p.refresh();
  assert.equal(p.byId["login-error"].hidden, true);
  assert.equal(p.assigned.length, 0);
  // Une nouvelle expiration est de nouveau traitée : le marqueur est encore récent, donc l'erreur revient.
  await p.refresh();
  assert.equal(p.byId["login-error"].hidden, false);
});

// Gestes de Gabriel sur les cartes (tâche 3).
const cardOf = (p, id) => descendants(p.byId["backlog-body"], "kcard").find((c) => texts(descendants(c, "k-title"))[0] === "Carte " + id);
const actsOf = (card) => texts(descendants(card, "k-act"));
const button = (card, label) => descendants(card, "k-act").find((b) => b.textContent === label);
const click = async (p, node) => { node.listeners.click(); await p.tick(); await p.tick(); };
// La pastille « nouveau » d'une carte : c'est elle qui marque lu.
const pill = (p, id) => descendants(cardOf(p, id), "k-read")[0];

test("backlog : les boutons de chaque carte suivent son état", () => {
  const p = backlogPage([
    item("v", "validate"), item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 }), item("r3", "ready", { rank: 3 }),
    item("k", "ready", { project: "kobo" }), item("b", "build"), item("t", "trial", { assignee: "w" }), item("d", "done"),
    item("m", "trial"),
  ]);
  assert.deepEqual(actsOf(cardOf(p, "v")), ["Valider", "Écarter"]);
  for (const id of ["r1", "r2", "r3"]) assert.deepEqual(actsOf(cardOf(p, id)), ["Reprendre"]);
  assert.deepEqual(actsOf(cardOf(p, "k")), ["Reprendre"]);
  assert.deepEqual(actsOf(cardOf(p, "t")), ["Vu", "Renvoyer"]);
  // Sans assigné (une carte migrée), un renvoi n'aurait pas de session où revenir.
  assert.deepEqual(actsOf(cardOf(p, "m")), ["Vu"]);
  assert.deepEqual(actsOf(cardOf(p, "b")), []);
  assert.deepEqual(actsOf(cardOf(p, "d")), []);
});

test("backlog : Valider envoie le déplacement en JSON et bloque la carte le temps de la réponse", async () => {
  const p = backlogPage([item("v", "validate")]);
  button(cardOf(p, "v"), "Valider").listeners.click();
  assert.equal(button(cardOf(p, "v"), "Valider").disabled, true);
  await p.tick();
  await p.tick();
  assert.deepEqual(plain(p.posts), [{ url: "/api/board/items/v/move", body: { to: "ready" }, headers: { "Content-Type": "application/json" } }]);
  assert.equal(button(cardOf(p, "v"), "Valider").disabled, false);
});

test("backlog : un geste refusé s'affiche sur la carte, qui reste où elle est ; le suivant l'efface", async () => {
  const p = backlogPage([item("t", "trial", { assignee: "w" })]);
  p.replies.push({ status: 409, body: JSON.stringify({ error: "carte t : trial → done : transition impossible" }) });
  await click(p, button(cardOf(p, "t"), "Vu"));
  assert.deepEqual(texts(descendants(cardOf(p, "t"), "k-error")), ["carte t : trial → done : transition impossible"]);
  p.replies.push({ throws: "Failed to fetch" });
  await click(p, button(cardOf(p, "t"), "Vu"));
  assert.deepEqual(texts(descendants(cardOf(p, "t"), "k-error")), ["Échec réseau : Failed to fetch"]);
  await click(p, button(cardOf(p, "t"), "Vu"));
  assert.deepEqual(descendants(cardOf(p, "t"), "k-error"), []);
});

test("backlog : Renvoyer demande ce qui ne va pas ; sans note, rien ne part", async () => {
  const p = backlogPage([item("t", "trial", { assignee: "w" })]);
  await click(p, button(cardOf(p, "t"), "Renvoyer"));
  const note = () => descendants(cardOf(p, "t"), "k-note-input")[0];
  assert.ok(note(), "champ de note absent");
  assert.deepEqual(actsOf(cardOf(p, "t")), ["Renvoyer", "Annuler"]);
  await click(p, button(cardOf(p, "t"), "Renvoyer"));
  assert.equal(p.posts.length, 0);
  assert.deepEqual(texts(descendants(cardOf(p, "t"), "k-error")), ["Dis ce qui ne va pas."]);
  note().value = "le bouton ne marche pas";
  note().listeners.input();
  await click(p, button(cardOf(p, "t"), "Renvoyer"));
  assert.deepEqual(plain(p.posts.map((x) => x.body)), [{ to: "build", note: "le bouton ne marche pas" }]);
  assert.deepEqual(actsOf(cardOf(p, "t")), ["Vu", "Renvoyer"]);
});

test("backlog : Écarter prend une note facultative ; Annuler referme sans rien envoyer", async () => {
  const p = backlogPage([item("v", "validate"), item("w", "validate", { rank: 2 })]);
  await click(p, button(cardOf(p, "v"), "Écarter"));
  await click(p, button(cardOf(p, "v"), "Annuler"));
  assert.deepEqual(actsOf(cardOf(p, "v")), ["Valider", "Écarter"]);
  await click(p, button(cardOf(p, "v"), "Écarter"));
  await click(p, button(cardOf(p, "v"), "Écarter"));
  await click(p, button(cardOf(p, "w"), "Écarter"));
  const note = descendants(cardOf(p, "w"), "k-note-input")[0];
  note.value = "doublon";
  note.listeners.input();
  await click(p, button(cardOf(p, "w"), "Écarter"));
  assert.deepEqual(plain(p.posts), [
    { url: "/api/board/items/v/move", body: { to: "dropped" }, headers: { "Content-Type": "application/json" } },
    { url: "/api/board/items/w/move", body: { to: "dropped", note: "doublon" }, headers: { "Content-Type": "application/json" } },
  ]);
});

// Modifier : dans le détail de la carte, un formulaire titre et texte.
const editButton = (card) => descendants(card, "k-edit")[0];
const editTitle = (card) => descendants(card, "k-edit-title")[0];
const editText = (card) => descendants(card, "k-edit-text")[0];
const typeIn = (field, value) => { field.value = value; field.listeners.input(); };

test("backlog : Modifier, dans le détail de chaque carte, même sans texte", () => {
  const p = backlogPage([item("v", "validate", { text: "un détail" }), item("b", "build"), item("d", "done")]);
  for (const id of ["v", "b", "d"]) {
    const details = descendants(cardOf(p, id), "k-detail")[0];
    assert.ok(details, "pas de détail sur " + id);
    assert.equal(editButton(details).textContent, "Modifier");
  }
  assert.deepEqual(texts(descendants(cardOf(p, "v"), "k-text")), ["un détail"]);
  // Le bouton n'est pas un geste de la ligne d'actions.
  assert.deepEqual(actsOf(cardOf(p, "v")), ["Valider", "Écarter"]);
});

test("backlog : Modifier envoie le titre et le texte, puis referme le formulaire", async () => {
  const p = backlogPage([item("v", "validate", { text: "un détail" })]);
  await click(p, editButton(cardOf(p, "v")));
  assert.equal(editTitle(cardOf(p, "v")).value, "Carte v");
  assert.equal(editText(cardOf(p, "v")).value, "un détail");
  assert.equal(editText(cardOf(p, "v")).tagName.toUpperCase(), "TEXTAREA");
  assert.deepEqual(actsOf(cardOf(p, "v")), ["Enregistrer", "Annuler"]);
  assert.equal(p.doc.activeElement, editTitle(cardOf(p, "v")));
  typeIn(editTitle(cardOf(p, "v")), "  Nouveau titre ");
  typeIn(editText(cardOf(p, "v")), "un détail\nune question ?\n");
  await click(p, button(cardOf(p, "v"), "Enregistrer"));
  assert.deepEqual(plain(p.posts), [{
    url: "/api/board/items/v/edit", body: { title: "Nouveau titre", text: "un détail\nune question ?" },
    headers: { "Content-Type": "application/json" },
  }]);
  assert.equal(editTitle(cardOf(p, "v")), undefined);
  assert.deepEqual(actsOf(cardOf(p, "v")), ["Valider", "Écarter"]);
});

test("backlog : Modifier sans titre ne part pas ; sans changement, referme sans rien envoyer", async () => {
  const p = backlogPage([item("v", "validate")]);
  await click(p, editButton(cardOf(p, "v")));
  typeIn(editTitle(cardOf(p, "v")), "  ");
  await click(p, button(cardOf(p, "v"), "Enregistrer"));
  assert.equal(p.posts.length, 0);
  assert.deepEqual(texts(descendants(cardOf(p, "v"), "k-error")), ["Il faut un titre."]);
  typeIn(editTitle(cardOf(p, "v")), "Carte v");
  await click(p, button(cardOf(p, "v"), "Enregistrer"));
  assert.equal(p.posts.length, 0);
  assert.equal(editTitle(cardOf(p, "v")), undefined);
  assert.deepEqual(descendants(cardOf(p, "v"), "k-error"), []);
});

test("backlog : Modifier, Annuler ou Échap referment sans rien envoyer ; refusé, le formulaire reste", async () => {
  const p = backlogPage([item("v", "validate")]);
  await click(p, editButton(cardOf(p, "v")));
  typeIn(editTitle(cardOf(p, "v")), "Autre");
  await click(p, button(cardOf(p, "v"), "Annuler"));
  assert.equal(editTitle(cardOf(p, "v")), undefined);
  await click(p, editButton(cardOf(p, "v")));
  assert.equal(editTitle(cardOf(p, "v")).value, "Carte v");
  editText(cardOf(p, "v")).listeners.keydown({ key: "Escape" });
  assert.equal(editTitle(cardOf(p, "v")), undefined);
  assert.equal(p.posts.length, 0);
  await click(p, editButton(cardOf(p, "v")));
  typeIn(editText(cardOf(p, "v")), "texte");
  p.replies.push({ status: 400, body: JSON.stringify({ error: "titre : trop long" }) });
  // Ctrl+Entrée dans le texte enregistre ; Entrée seule y va à la ligne.
  editText(cardOf(p, "v")).listeners.keydown({ key: "Enter" });
  assert.equal(p.posts.length, 0);
  editText(cardOf(p, "v")).listeners.keydown({ key: "Enter", ctrlKey: true });
  await p.tick();
  await p.tick();
  assert.equal(p.posts.length, 1);
  assert.deepEqual(texts(descendants(cardOf(p, "v"), "k-error")), ["titre : trop long"]);
  assert.equal(editText(cardOf(p, "v")).value, "texte");
});

test("backlog : le formulaire de Modifier survit à un nouveau tableau et garde la saisie", async () => {
  const p = backlogPage([item("v", "validate")]);
  await click(p, editButton(cardOf(p, "v")));
  typeIn(editText(cardOf(p, "v")), "en cours");
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items: [item("v", "validate", { text: "autre" })], readAt: "2026-12-05T12:01:00Z" }) });
  p.get("renderBoard")(NOW5);
  assert.equal(editText(cardOf(p, "v")).value, "en cours");
});

test("backlog : un tableau reçu pendant la saisie garde le défilement et la hauteur du texte de Modifier", async () => {
  const p = backlogPage([item("v", "validate")]);
  await click(p, editButton(cardOf(p, "v")));
  const t = editText(cardOf(p, "v"));
  typeIn(t, "une\nlongue\nsaisie");
  t.focus();
  t.setSelectionRange(5, 5);
  t.scrollTop = 40;
  t.style.height = "220px";
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items: [item("v", "validate", { text: "autre" })], readAt: "2026-12-05T12:01:00Z" }) });
  p.get("renderBoard")(NOW5);
  const again = editText(cardOf(p, "v"));
  assert.notEqual(again, t);
  assert.equal(p.doc.activeElement, again);
  assert.deepEqual([again.selectionStart, again.scrollTop, again.style.height], [5, 40, "220px"]);
});

test("backlog : Modifier est grisé tant qu'une note d'Écarter ou de Renvoyer est ouverte", async () => {
  const p = backlogPage([item("v", "validate")]);
  await click(p, button(cardOf(p, "v"), "Écarter"));
  const note = descendants(cardOf(p, "v"), "k-note-input")[0];
  typeIn(note, "doublon");
  assert.equal(editButton(cardOf(p, "v")).disabled, true);
  editButton(cardOf(p, "v")).listeners.click();
  assert.equal(editTitle(cardOf(p, "v")), undefined);
  assert.equal(descendants(cardOf(p, "v"), "k-note-input")[0].value, "doublon");
});

test("backlog : pendant l'envoi de Modifier, le titre et le texte sont en lecture seule", async () => {
  const p = backlogPage([item("v", "validate")]);
  await click(p, editButton(cardOf(p, "v")));
  assert.equal(!!editTitle(cardOf(p, "v")).readOnly, false);
  typeIn(editTitle(cardOf(p, "v")), "Neuf");
  button(cardOf(p, "v"), "Enregistrer").listeners.click();
  assert.equal(editTitle(cardOf(p, "v")).readOnly, true);
  assert.equal(editText(cardOf(p, "v")).readOnly, true);
  await p.tick();
  await p.tick();
  assert.equal(editTitle(cardOf(p, "v")), undefined);
});

test("backlog : Reprendre renvoie une carte prête à valider", async () => {
  const p = backlogPage([item("r", "ready")]);
  await click(p, button(cardOf(p, "r"), "Reprendre"));
  assert.deepEqual(plain(p.posts), [{ url: "/api/board/items/r/move", body: { to: "validate" }, headers: { "Content-Type": "application/json" } }]);
});

// layout pose les cartes les unes sous les autres, 100 px chacune, dans l'ordre donné.
const layout = (p, ids) => ids.forEach((id, i) => { cardOf(p, id).rect = { top: i * 100, bottom: i * 100 + 100, height: 100 }; });
const grip = (p, id) => descendants(cardOf(p, id), "k-grip")[0];
const press = (g, pointerId = 1, button = 0) => g.listeners.pointerdown({ button, pointerId, clientY: 500, preventDefault() {} });
// drag glisse la carte de dy pixels et la lâche.
const drag = async (p, id, dy) => {
  const g = grip(p, id);
  press(g);
  g.listeners.pointermove({ pointerId: 1, clientY: 500 + dy });
  g.listeners.pointerup({ pointerId: 1, clientY: 500 + dy });
  await p.tick(); await p.tick();
};
const rankPosts = (p) => plain(p.posts.map((x) => [x.url, x.body]));

test("backlog : glisser-déposer une carte envoie sa nouvelle position dans la colonne du projet", async () => {
  const p = backlogPage([
    item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 }), item("r3", "ready", { rank: 3 }),
    item("k", "ready", { project: "kobo", rank: 1 }), item("v1", "validate", { rank: 1 }), item("v2", "validate", { rank: 2 }),
    item("t1", "trial", { rank: 1, assignee: "w" }), item("t2", "trial", { rank: 2, assignee: "w" }),
    item("b1", "build"), item("b2", "build"), item("d1", "done"), item("d2", "done"),
  ]);
  // Une poignée dans les colonnes rangées par Gabriel, quand le projet y a plus d'une carte.
  for (const id of ["r1", "r2", "r3", "v1", "v2", "t1", "t2"]) assert.ok(grip(p, id), id);
  for (const id of ["k", "b1", "b2", "d1", "d2"]) assert.equal(grip(p, id), undefined, id);
  assert.deepEqual(actsOf(cardOf(p, "r2")), ["Reprendre"]);
  // Le milieu de la carte décide. r3 (milieu à 250) montée de 250 : rang 1.
  layout(p, ["r1", "r2", "r3"]);
  await drag(p, "r3", -250);
  // r1 (milieu à 50) descendue de 110, sous le milieu de r2 : rang 2, parmi les autres.
  layout(p, ["r1", "r2", "r3"]);
  await drag(p, "r1", 110);
  // Dans « À valider » et « À tester » aussi.
  layout(p, ["v1", "v2"]);
  await drag(p, "v1", 110);
  layout(p, ["t1", "t2"]);
  await drag(p, "t2", -110);
  assert.deepEqual(rankPosts(p), [
    ["/api/board/items/r3/rank", { rank: 1 }], ["/api/board/items/r1/rank", { rank: 2 }],
    ["/api/board/items/v1/rank", { rank: 2 }], ["/api/board/items/t2/rank", { rank: 1 }],
  ]);
  // Lâchée à sa place, ou d'un clic sans bouger : rien ne part.
  layout(p, ["r1", "r2", "r3"]);
  await drag(p, "r2", 30);
  await drag(p, "r2", 0);
  assert.equal(p.posts.length, 4);
});

test("backlog : sous « Tous les projets », la carte se range parmi celles de son projet seulement", async () => {
  const p = backlogPage([
    item("k1", "ready", { project: "kobo", rank: 1 }), item("k2", "ready", { project: "kobo", rank: 2 }),
    item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 }),
  ]);
  // Ordre affiché : web d'abord (ordre des projets), puis kobo.
  layout(p, ["r1", "r2", "k1", "k2"]);
  // r1 lâchée tout en bas, sous les cartes de kobo : dernière de web, rang 2.
  await drag(p, "r1", 330);
  // k2 lâchée tout en haut, au-dessus des cartes de web : première de kobo.
  layout(p, ["r1", "r2", "k1", "k2"]);
  const g = grip(p, "k2");
  press(g);
  g.listeners.pointermove({ pointerId: 1, clientY: 500 - 350 });
  assert.ok(cardOf(p, "k1").classes.has("drop-before"));
  assert.ok(!cardOf(p, "r1").classes.has("drop-before"));
  g.listeners.pointerup({ pointerId: 1, clientY: 500 - 350 });
  await p.tick(); await p.tick();
  assert.deepEqual(rankPosts(p), [["/api/board/items/r1/rank", { rank: 2 }], ["/api/board/items/k2/rank", { rank: 1 }]]);
});

test("backlog : pendant le glisser, les voisines s'écartent pour ouvrir la place d'arrivée", () => {
  const p = backlogPage([
    item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 }), item("r3", "ready", { rank: 3 }), item("r4", "ready", { rank: 4 }),
  ]);
  // r1 fait 70 px, les autres 90, 10 px d'écart : le cran est la hauteur de la carte glissée et un écart.
  const place = () => {
    cardOf(p, "r1").rect = { top: 0, bottom: 70, height: 70 };
    ["r2", "r3", "r4"].forEach((id, i) => { cardOf(p, id).rect = { top: 80 + i * 100, bottom: 170 + i * 100, height: 90 }; });
  };
  place();
  const ul = cardOf(p, "r1").parentNode;
  const shifts = () => ["r1", "r2", "r3", "r4"].map((id) => cardOf(p, id).style.transform || "");
  const g = grip(p, "r1");
  press(g);
  assert.deepEqual([ul.style["--slot"], ul.style["--slot-gap"]], ["70px", "10px"]);
  // r1 (milieu à 35) descendue de 160 : entre r2 et r3. r2 remonte d'un cran.
  g.listeners.pointermove({ pointerId: 1, clientY: 500 + 160 });
  assert.deepEqual(shifts(), ["translateY(160px)", "translateY(-80px)", "", ""]);
  assert.ok(cardOf(p, "r3").classes.has("drop-before"));
  // Le navigateur a déplacé r2 : sa place se lit toujours à sa position de départ.
  cardOf(p, "r2").rect = { top: 0, bottom: 90, height: 90 };
  g.listeners.pointermove({ pointerId: 1, clientY: 500 + 160 });
  assert.deepEqual(shifts(), ["translateY(160px)", "translateY(-80px)", "", ""]);
  // La liste défile de 50 px sous le pointeur immobile : la carte suit, les voisines montent, r1
  // passe sous r3.
  ul.scrollTop = 50;
  g.listeners.pointermove({ pointerId: 1, clientY: 500 + 160 });
  assert.deepEqual(shifts(), ["translateY(210px)", "translateY(-80px)", "translateY(-80px)", ""]);
  assert.ok(cardOf(p, "r4").classes.has("drop-before"));
  ul.scrollTop = 0;
  g.listeners.pointercancel({ pointerId: 1 });
  assert.deepEqual(shifts(), ["", "", "", ""]);
  assert.deepEqual([ul.style["--slot"], ul.style["--slot-gap"]], ["", ""]);
  assert.ok(!cardOf(p, "r4").classes.has("drop-before"));
  // r4 (milieu à 325) montée de 250 : entre r1 et r2. r2 et r3 descendent.
  place();
  const g4 = grip(p, "r4");
  press(g4);
  g4.listeners.pointermove({ pointerId: 1, clientY: 500 - 250 });
  assert.deepEqual(shifts(), ["", "translateY(100px)", "translateY(100px)", "translateY(-250px)"]);
  assert.ok(cardOf(p, "r2").classes.has("drop-before"));
});

test("backlog : une carte datée entre deux cartes libres (À tester, par rang) s'écarte aussi", () => {
  const p = backlogPage([
    item("t1", "trial", { rank: 1, assignee: "w" }), item("td", "trial", { rank: 2, assignee: "w", due: "2099-12-07" }),
    item("t2", "trial", { rank: 3, assignee: "w" }),
  ]);
  cardOf(p, "t1").rect = { top: 0, bottom: 90, height: 90 };
  cardOf(p, "td").rect = { top: 100, bottom: 240, height: 140 };
  cardOf(p, "t2").rect = { top: 250, bottom: 340, height: 90 };
  const ul = cardOf(p, "t1").parentNode;
  const shifts = () => ["t1", "td", "t2"].map((id) => cardOf(p, id).style.transform || "");
  // t1 lâchée sous t2 : td et t2 remontent de la hauteur de t1 et d'un écart, la place est sous t2.
  const g = grip(p, "t1");
  press(g);
  assert.equal(ul.style["--slot-gap"], "10px");
  g.listeners.pointermove({ pointerId: 1, clientY: 500 + 260 });
  assert.deepEqual(shifts(), ["translateY(260px)", "translateY(-100px)", "translateY(-100px)"]);
  assert.ok(cardOf(p, "t2").classes.has("drop-after"));
  g.listeners.pointercancel({ pointerId: 1 });
  // t2 à peine bougée reste à sa place, sous la datée : rien ne s'écarte, la place est la sienne.
  const g2 = grip(p, "t2");
  press(g2);
  g2.listeners.pointermove({ pointerId: 1, clientY: 500 - 20 });
  assert.deepEqual(shifts(), ["", "", "translateY(-20px)"]);
  assert.ok(cardOf(p, "td").classes.has("drop-after"));
  assert.ok(!cardOf(p, "t1").classes.has("drop-after"));
  g2.listeners.pointercancel({ pointerId: 1 });
  // t2 montée au-dessus de t1 : t1 et la datée descendent d'un cran, la place est au-dessus de t1.
  press(g2);
  g2.listeners.pointermove({ pointerId: 1, clientY: 500 - 260 });
  assert.deepEqual(shifts(), ["translateY(100px)", "translateY(100px)", "translateY(-260px)"]);
  assert.ok(cardOf(p, "t1").classes.has("drop-before"));
});

test("backlog : l'intertitre « En attente » ne bouge pas ; la place sous la dernière carte libre", () => {
  const p = backlogPage([item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 }), item("rw", "ready", { rank: 3, waiting: "x" })],
    {}, "#backlog", false, { storage: { kanban_waiting_open: '{"ready":true}' } });
  cardOf(p, "r1").rect = { top: 0, bottom: 90, height: 90 };
  cardOf(p, "r2").rect = { top: 100, bottom: 190, height: 90 };
  const ul = cardOf(p, "r1").parentNode;
  const sub = ul.children.find((c) => c.className === "ksub");
  const g = grip(p, "r1");
  press(g);
  g.listeners.pointermove({ pointerId: 1, clientY: 500 + 120 });
  assert.equal(cardOf(p, "r2").style.transform, "translateY(-100px)");
  assert.equal(sub.style.transform || "", "");
  assert.equal(cardOf(p, "rw").style.transform || "", "");
  assert.ok(cardOf(p, "r2").classes.has("drop-after"));
});

test("backlog : la barre de dépôt passe sous la dernière carte", () => {
  const p = backlogPage([item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 }), item("r3", "ready", { rank: 3 })]);
  layout(p, ["r1", "r2", "r3"]);
  const g = grip(p, "r1");
  press(g);
  g.listeners.pointermove({ pointerId: 1, clientY: 500 + 250 });
  assert.ok(cardOf(p, "r3").classes.has("drop-after"));
  assert.ok(!cardOf(p, "r2").classes.has("drop-before"));
});

test("backlog : pendant un glisser, un nouveau tableau attend le dépôt ; annulé, rien ne part", async () => {
  const boardWith = (items) => JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items });
  const p = backlogPage([item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 })]);
  layout(p, ["r1", "r2"]);
  const g = grip(p, "r2");
  const card = cardOf(p, "r2");
  press(g, 7);
  assert.equal(g.captured, 7);
  assert.ok(card.classes.has("dragging"));
  g.listeners.pointermove({ pointerId: 7, clientY: 500 - 130 });
  assert.ok(cardOf(p, "r1").classes.has("drop-before"));
  p.board.on.board({ data: boardWith([item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 }), item("r3", "ready", { rank: 3 })]) });
  p.get("renderBoard")(NOW5);
  assert.equal(cardOf(p, "r2"), card, "carte reconstruite sous le doigt");
  // Un autre doigt qui se lève ne lâche pas la carte.
  g.listeners.pointerup({ pointerId: 9, clientY: 0 });
  assert.ok(card.classes.has("dragging"));
  g.listeners.pointercancel({ pointerId: 7 });
  await p.tick();
  assert.equal(p.posts.length, 0);
  // Le tableau en attente s'affiche après.
  assert.ok(cardOf(p, "r3"));
  assert.ok(!cardOf(p, "r2").classes.has("dragging"));
  // La capture perdue annule aussi.
  layout(p, ["r1", "r2", "r3"]);
  press(grip(p, "r2"), 3);
  grip(p, "r2").listeners.lostpointercapture({ pointerId: 3 });
  assert.ok(!cardOf(p, "r2").classes.has("dragging"));
  // Un bouton autre que le principal ne lance rien.
  press(grip(p, "r2"), 8, 2);
  assert.ok(!cardOf(p, "r2").classes.has("dragging"));
});

test("backlog : une carte passée dans une autre colonne pendant le glisser n'est pas rangée", async () => {
  const boardWith = (items) => JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items });
  const p = backlogPage([item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 })]);
  layout(p, ["r1", "r2"]);
  const g = grip(p, "r2");
  press(g);
  p.board.on.board({ data: boardWith([item("r1", "ready", { rank: 1 }), item("r2", "build", { assignee: "w" })]) });
  p.get("renderBoard")(NOW5);
  g.listeners.pointerup({ pointerId: 1, clientY: 500 - 150 });
  await p.tick(); await p.tick();
  assert.equal(p.posts.length, 0);
  assert.equal(grip(p, "r1"), undefined, "le tableau reçu est affiché");
});

test("backlog : une carte arrivée pendant le glisser ne décale pas le dépôt", async () => {
  const boardWith = (items) => JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items });
  const p = backlogPage([item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 }), item("r3", "ready", { rank: 3 })]);
  layout(p, ["r1", "r2", "r3"]);
  // r3 lâchée juste au-dessus de r2 (barre sur r2)…
  const g = grip(p, "r3");
  press(g);
  g.listeners.pointermove({ pointerId: 1, clientY: 500 - 110 });
  assert.ok(cardOf(p, "r2").classes.has("drop-before"));
  // … pendant qu'une carte arrive en tête de la colonne : r2 est maintenant 3e, r3 doit être 3e.
  p.board.on.board({ data: boardWith([item("n", "ready", { rank: 1 }), item("r1", "ready", { rank: 2 }), item("r2", "ready", { rank: 3 }), item("r3", "ready", { rank: 4 })]) });
  p.get("renderBoard")(NOW5);
  g.listeners.pointerup({ pointerId: 1, clientY: 500 - 110 });
  await p.tick(); await p.tick();
  // Lâchée sous la dernière : après elle, dans le nouvel ordre aussi.
  layout(p, ["n", "r1", "r2", "r3"]);
  const g2 = grip(p, "n");
  press(g2);
  g2.listeners.pointermove({ pointerId: 1, clientY: 500 + 400 });
  assert.ok(cardOf(p, "r3").classes.has("drop-after"));
  p.board.on.board({ data: boardWith([item("n", "ready", { rank: 1 }), item("r1", "ready", { rank: 2 }), item("r3", "ready", { rank: 3 }), item("r2", "ready", { rank: 4 })]) });
  p.get("renderBoard")(NOW5);
  g2.listeners.pointerup({ pointerId: 1, clientY: 500 + 400 });
  await p.tick(); await p.tick();
  assert.deepEqual(rankPosts(p), [["/api/board/items/r3/rank", { rank: 3 }], ["/api/board/items/n/rank", { rank: 3 }]]);
});

test("backlog : pas de glisser pendant un geste en attente sur la carte", async () => {
  const p = backlogPage([item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 })]);
  button(cardOf(p, "r2"), "Reprendre").listeners.click();
  assert.equal(p.get("gestures").pending.has("r2"), true);
  press(grip(p, "r2"));
  assert.ok(!cardOf(p, "r2").classes.has("dragging"));
  await p.tick(); await p.tick();
});

// Cartes en attente et échéances.
const subsIn = (col) => texts(descendants(col, "ksub"));

test("backlog : l'ordre d'une colonne est celui du Go (jeu d'essai commun avec column_order_test.go)", () => {
  const { items, want } = JSON.parse(readFileSync(new URL("./testdata/column-order.json", import.meta.url), "utf8"));
  const inColumn = page([ok("[]")]).get("inColumn");
  const full = items.map((it) => ({ createdAt: "2026-12-05T08:00:00Z", ...it }));
  assert.deepEqual(full.sort(inColumn).map((it) => it.id), want);
});

const fold = (col) => descendants(col, "k-fold")[0];

test("backlog : dans À valider et Prêt, les datées d'abord par échéance, puis le rang ; les cartes en attente repliées en bas sous « En attente (N) »", () => {
  const p = backlogPage([
    item("w1", "ready", { rank: 1, waiting: "la X4 Pro" }), item("r1", "ready", { rank: 2 }),
    item("late", "ready", { rank: 3, due: "2099-12-10" }), item("soon", "ready", { rank: 4, due: "2099-12-07" }),
    item("wd", "ready", { rank: 5, waiting: "lundi", due: "2099-12-01" }),
    item("v1", "validate", { rank: 1 }), item("vd", "validate", { rank: 2, due: "2099-12-01" }),
    item("b1", "build", { rank: 1 }), item("b2", "build", { rank: 2, due: "2099-12-01" }), item("rv", "review", { due: "2099-01-01" }),
  ]);
  const [validate, ready, doing] = columns(p);
  assert.deepEqual(titlesIn(ready), ["Carte soon", "Carte late", "Carte r1"]);
  assert.deepEqual(subsIn(ready), ["En attente (2) ▸"]);
  assert.equal(fold(ready).attrs["aria-expanded"], "false");
  assert.deepEqual(titlesIn(validate), ["Carte vd", "Carte v1"]);
  assert.deepEqual(subsIn(validate), []);
  // En cours : l'étape d'abord, puis l'ordre commun dans l'étape.
  assert.deepEqual(titlesIn(doing), ["Carte b2", "Carte b1", "Carte rv"]);
});

test("backlog : l'en-tête d'une colonne compte les cartes à lancer, celles en attente dans leur pastille", () => {
  const p = backlogPage([
    item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 }),
    item("w1", "ready", { rank: 3, waiting: "x" }), item("w2", "ready", { rank: 4, waiting: "y", due: "2099-12-01" }),
    item("v1", "validate", { rank: 1 }),
    // Échéance atteinte : la carte en attente passe en tête, elle compte avec les autres.
    item("wr", "trial", { rank: 1, assignee: "w", waiting: "x", due: "2026-01-02" }),
    item("f", "done", { waiting: "x" }),
  ]);
  const count = (col) => descendants(col.children[0], "kcol-count")[0];
  const waits = (col) => descendants(col.children[0], "kcol-wait");
  const [validate, ready, , trial, done] = columns(p);
  assert.equal(count(ready).textContent, "2");
  assert.equal(count(ready).attrs.title, "2 cartes hors attente");
  assert.deepEqual(texts(waits(ready)), ["2"]);
  assert.equal(waits(ready)[0].attrs.title, "2 cartes en attente");
  assert.equal(waits(ready)[0].attrs["aria-label"], "2 cartes en attente");
  // Le sablier vient du sprite de la page : le CSP refuserait une image data:.
  const [svg] = waits(ready)[0].children;
  assert.equal(svg.tagName, "svg");
  assert.equal(svg.children[0].attrs.href, "#i-wait");
  assert.equal(count(validate).textContent, "1");
  assert.equal(count(validate).attrs.title, "1 carte");
  assert.equal(waits(validate).length, 0);
  assert.equal(count(trial).textContent, "1");
  assert.equal(count(done).textContent, "1");
  assert.equal(waits(done).length, 0);
  // Les comptes forment un bloc : il passe sous le titre d'un coup, jamais pastille par pastille.
  for (const col of [validate, ready, trial, done]) assert.equal(descendants(col.children[0], "kcol-counts").length, 1);
});

test("backlog : un clic déplie « En attente » ; le choix est gardé par colonne dans le navigateur", () => {
  const items = [
    item("r1", "ready", { rank: 1 }), item("w1", "ready", { rank: 2, waiting: "x" }), item("wd", "ready", { rank: 3, waiting: "y", due: "2099-12-01" }),
    item("v1", "validate", { rank: 1 }), item("vw", "validate", { rank: 2, waiting: "z" }),
  ];
  const p = backlogPage(items);
  fold(columns(p)[1]).listeners.click();
  const ready = columns(p)[1];
  assert.deepEqual(titlesIn(ready), ["Carte r1", "Carte wd", "Carte w1"]);
  assert.deepEqual(subsIn(ready), ["En attente (2) ▾"]);
  assert.equal(fold(ready).attrs["aria-expanded"], "true");
  // L'intertitre précède les cartes en attente.
  const ul = descendants(ready, "klist")[0];
  const at = ul.children.findIndex((c) => c.className === "ksub");
  assert.equal(texts(descendants(ul.children[at + 1], "k-title"))[0], "Carte wd");
  // « À valider » reste repliée : le choix est par colonne.
  assert.deepEqual(titlesIn(columns(p)[0]), ["Carte v1"]);
  // Une autre page du même navigateur retrouve « Prêt » dépliée ; un second clic la replie.
  const again = backlogPage(items, {}, "#backlog", false, { storage: p.storage });
  assert.deepEqual(titlesIn(columns(again)[1]), ["Carte r1", "Carte wd", "Carte w1"]);
  fold(columns(again)[1]).listeners.click();
  assert.deepEqual(titlesIn(columns(again)[1]), ["Carte r1"]);
  assert.deepEqual(subsIn(columns(again)[1]), ["En attente (2) ▸"]);
});

test("backlog : stockage refusé ou illisible, « En attente » se déplie quand même", () => {
  const items = [item("r1", "ready", { rank: 1 }), item("w1", "ready", { rank: 2, waiting: "x" })];
  for (const opts of [{ refuseWrites: true }, { storage: { kanban_waiting_open: '"x"' } }, { storage: { kanban_waiting_open: "5" } }, { storage: { kanban_waiting_open: "null" } }]) {
    const p = backlogPage(items, {}, "#backlog", false, opts);
    assert.deepEqual(titlesIn(columns(p)[1]), ["Carte r1"], JSON.stringify(opts));
    fold(columns(p)[1]).listeners.click();
    assert.deepEqual(titlesIn(columns(p)[1]), ["Carte r1", "Carte w1"], JSON.stringify(opts));
    fold(columns(p)[1]).listeners.click();
    assert.deepEqual(titlesIn(columns(p)[1]), ["Carte r1"], JSON.stringify(opts));
  }
});

test("backlog : après un clic sur « En attente », le focus reste sur le bouton", () => {
  const p = backlogPage([item("r1", "ready", { rank: 1 }), item("w1", "ready", { rank: 2, waiting: "x" })]);
  const b = fold(columns(p)[1]);
  b.focus();
  b.listeners.click();
  const again = fold(columns(p)[1]);
  assert.notEqual(again, b);
  assert.equal(p.doc.activeElement, again);
  // Rendu au bouton sans faire défiler la page vers lui : Gabriel a pu défiler ailleurs avant qu'un
  // tableau reçu redessine le kanban.
  assert.deepEqual(plain(again.focusOptions ?? null), { preventScroll: true });
});

test("backlog : une carte en attente à l'échéance atteinte n'est pas repliée, elle reste en tête avec son alerte", () => {
  const p = backlogPage([
    item("r1", "ready", { rank: 1 }), item("w1", "ready", { rank: 2, waiting: "x" }),
    item("wr", "ready", { rank: 3, waiting: "NixOS 26.11", due: "2026-01-02" }),
    item("t1", "trial", { rank: 1, assignee: "w" }), item("tw", "trial", { rank: 2, assignee: "w", waiting: "x" }),
    item("f", "done", { waiting: "x" }),
  ]);
  const [, ready, , trial, done] = columns(p);
  assert.deepEqual(titlesIn(ready), ["Carte wr", "Carte r1"]);
  assert.deepEqual(subsIn(ready), ["En attente (1) ▸"]);
  assert.deepEqual(texts(descendants(cardOf(p, "wr"), "k-due")), ["Échéance atteinte 02/01"]);
  // « À tester » replie aussi ; « Fait » non.
  assert.deepEqual(titlesIn(trial), ["Carte t1"]);
  assert.deepEqual(subsIn(trial), ["En attente (1) ▸"]);
  assert.deepEqual(titlesIn(done), ["Carte f"]);
  assert.deepEqual(subsIn(done), []);
});

test("backlog : « Tous les projets » met un seul « En attente » en bas de la colonne, après tous les projets ; sans carte en attente, pas d'intertitre", () => {
  const items = [
    item("a", "ready"), item("aw", "ready", { rank: 2, waiting: "x" }),
    item("k", "ready", { project: "kobo" }), item("kw", "ready", { project: "kobo", rank: 2, waiting: "y" }),
    item("kw2", "ready", { project: "kobo", rank: 3, waiting: "z" }),
  ];
  const p = backlogPage(items);
  const ready = columns(p)[1];
  assert.deepEqual(subsIn(ready), ["En attente (3) ▸"]);
  assert.equal(fold(ready).dataset.field, "fold:ready");
  const ul = descendants(ready, "klist")[0];
  assert.equal(ul.children.at(-1).className, "ksub");
  assert.deepEqual(titlesIn(ready), ["Carte a", "Carte k"]);
  // Déplié : les cartes en attente rangées par projet, chacune rappelle le sien.
  fold(ready).listeners.click();
  const open = columns(p)[1];
  assert.deepEqual(titlesIn(open), ["Carte a", "Carte k", "Carte aw", "Carte kw", "Carte kw2"]);
  assert.deepEqual(texts(descendants(cardOf(p, "kw"), "k-proj")), ["Liseuse"]);
  assert.deepEqual(texts(descendants(cardOf(p, "a"), "k-proj")), []);
  assert.deepEqual(subsIn(columns(backlogPage([item("a", "ready")]))[1]), []);
});

test("backlog : le groupe du bas de « Tous les projets » range les datées d'abord par échéance, puis l'ordre des projets", () => {
  const p = backlogPage([
    item("aw", "ready", { waiting: "x" }), item("aw2", "ready", { rank: 2, waiting: "x" }),
    item("kw", "ready", { project: "kobo", waiting: "y", due: "2099-01-02" }),
    item("kw2", "ready", { project: "kobo", rank: 2, waiting: "y" }),
    item("ad", "ready", { rank: 3, waiting: "x", due: "2099-01-03" }),
  ], {}, "#backlog", false, { storage: { kanban_waiting_open: '{"ready":true}' } });
  assert.deepEqual(titlesIn(columns(p)[1]), ["Carte kw", "Carte ad", "Carte aw", "Carte aw2", "Carte kw2"]);
});

test("backlog : l'en-tête d'un projet compte à part ses cartes parties dans le groupe du bas ; l'échéance atteinte et « Fait » comptent comme visibles", () => {
  const p = backlogPage([
    item("a", "ready"), item("aw", "ready", { rank: 2, waiting: "x" }), item("ar", "ready", { rank: 3, waiting: "x", due: "2026-01-02" }),
    item("f", "done", { waiting: "x" }),
  ]);
  const cols = columns(p);
  assert.deepEqual(texts(descendants(cols[1], "kproj")), ["Vue web (2 + 1 en attente) ▾"]);
  assert.deepEqual(texts(descendants(cols.at(-1), "kproj")), ["Vue web (1) ▾"]);
});

test("backlog : sous « Tous les projets », un projet replié ne compte pas ses cartes en attente dans le groupe du bas", () => {
  const items = [
    item("a", "ready"), item("aw", "ready", { rank: 2, waiting: "x" }),
    item("k", "ready", { project: "kobo" }), item("kw", "ready", { project: "kobo", rank: 2, waiting: "y" }),
  ];
  const p = backlogPage(items, {}, "#backlog", false, { storage: { kanban_waiting_open: '{"ready":true}', kanban_projects_closed: '{"kobo":true}' } });
  const ready = columns(p)[1];
  assert.deepEqual(subsIn(ready), ["En attente (1) ▾"]);
  assert.deepEqual(titlesIn(ready), ["Carte a", "Carte aw"]);
  // Un projet sans carte libre garde son en-tête : c'est là qu'on le replie.
  const only = backlogPage([item("a", "ready"), item("kw", "ready", { project: "kobo", waiting: "y" })]);
  assert.deepEqual(texts(descendants(columns(only)[1], "kproj")), ["Vue web (1) ▾", "Liseuse (0 + 1 en attente) ▾"]);
  assert.deepEqual(subsIn(columns(only)[1]), ["En attente (1) ▸"]);
});

const pfold = (col, i = 0) => descendants(col, "k-pfold")[i];

test("backlog : replier un projet masque ses cartes dans toutes les colonnes, les autres restent, et le choix est gardé", () => {
  const items = [
    item("a", "ready", { project: "web" }), item("b", "ready", { project: "kobo", rank: 2 }),
    item("c", "validate", { project: "web" }), item("d", "validate", { project: "kobo", rank: 2 }),
    item("aw", "ready", { project: "web", rank: 3, waiting: "x" }),
  ];
  const p = backlogPage(items);
  assert.equal(pfold(columns(p)[1]).attrs["aria-expanded"], "true");
  pfold(columns(p)[1]).listeners.click();
  const [v2, r2] = columns(p);
  // Replié, l'en-tête dit encore ce qu'il cache.
  assert.deepEqual(texts(descendants(r2, "kproj")), ["Vue web (1 + 1 en attente) ▸", "Liseuse (1) ▾"]);
  assert.deepEqual(titlesIn(r2), ["Carte b"]);
  assert.deepEqual(titlesIn(v2), ["Carte d"]);
  assert.deepEqual(subsIn(r2), []);
  assert.equal(pfold(r2).attrs["aria-expanded"], "false");
  assert.equal(p.storage.kanban_projects_closed, '{"web":true}');
  // Une autre page du même navigateur retrouve le projet replié ; un second clic le rouvre.
  const again = backlogPage(items, {}, "#backlog", false, { storage: p.storage });
  assert.deepEqual(titlesIn(columns(again)[1]), ["Carte b"]);
  pfold(columns(again)[1]).listeners.click();
  assert.deepEqual(titlesIn(columns(again)[1]), ["Carte a", "Carte b"]);
});

test("backlog : un projet nommé constructor ou __proto__ n'est pas replié d'office et se replie puis se déplie", () => {
  const items = [item("a", "ready", { project: "constructor" }), item("b", "ready", { project: "__proto__", rank: 2 }), item("c", "ready", { project: "toString", rank: 3 })];
  for (const storage of [{}, { kanban_projects_closed: "{}" }]) {
    const p = backlogPage(items, {}, "#backlog", false, { storage });
    assert.deepEqual(titlesIn(columns(p)[1]), ["Carte a", "Carte b", "Carte c"]);
    pfold(columns(p)[1], 1).listeners.click();
    assert.deepEqual(titlesIn(columns(p)[1]), ["Carte a", "Carte c"]);
    pfold(columns(p)[1], 1).listeners.click();
    assert.deepEqual(titlesIn(columns(p)[1]), ["Carte a", "Carte b", "Carte c"]);
  }
});

test("backlog : un projet replié ne l'est plus quand on filtre dessus ; stockage refusé, le repli vaut pour la page", () => {
  const items = [item("a", "ready", { project: "web" }), item("b", "ready", { project: "kobo", rank: 2 })];
  for (const opts of [{ refuseWrites: true }, { storage: { kanban_projects_closed: "5" } }]) {
    const p = backlogPage(items, {}, "#backlog", false, opts);
    pfold(columns(p)[1]).listeners.click();
    assert.deepEqual(titlesIn(columns(p)[1]), ["Carte b"], JSON.stringify(opts));
    const sel = p.byId["backlog-project"];
    sel.value = "web";
    sel.listeners.change();
    assert.deepEqual(titlesIn(columns(p)[1]), ["Carte a"], JSON.stringify(opts));
    assert.equal(descendants(columns(p)[1], "k-pfold").length, 0);
  }
});

test("backlog : la carte montre son attente et son échéance, en alerte une fois atteinte", () => {
  const p = backlogPage([
    item("w", "ready", { waiting: "réception de la X4 Pro", due: "2099-12-07" }), item("old", "ready", { due: "2026-01-02" }), item("n", "ready"),
  ], {}, "#backlog", false, { storage: { kanban_waiting_open: '{"ready":true}' } });
  assert.deepEqual(texts(descendants(cardOf(p, "w"), "k-wait")), ["En attente : réception de la X4 Pro"]);
  const due = (id) => descendants(cardOf(p, id), "due");
  assert.deepEqual(texts(due("w")), ["07/12"]);
  assert.equal(due("w")[0].className, "due");
  assert.equal(due("old")[0].className, "due reached");
  assert.deepEqual(texts(descendants(cardOf(p, "w"), "k-due")), ["Échéance 07/12"]);
  assert.deepEqual(texts(descendants(cardOf(p, "old"), "k-due")), ["Échéance atteinte 02/01"]);
  assert.equal(due("n").length, 0);
  assert.equal(descendants(cardOf(p, "n"), "k-wait").length, 0);
});

test("backlog : « D'autres PR à venir » se voit discrètement sur la carte", () => {
  const p = backlogPage([item("m", "build", { morePrs: true }), item("n", "build")]);
  assert.deepEqual(texts(descendants(cardOf(p, "m"), "k-wait")), ["D'autres PR à venir"]);
  assert.equal(descendants(cardOf(p, "n"), "k-wait").length, 0);
});

test("backlog : la demande de Gabriel se lit sur la carte née prête", () => {
  const p = backlogPage([item("r", "ready", { requested: "demandée dans le chat le 6/12" }), item("s", "ready")]);
  assert.deepEqual(texts(descendants(cardOf(p, "r"), "k-requested")), ["Demandée par Gabriel : demandée dans le chat le 6/12"]);
  assert.equal(descendants(cardOf(p, "s"), "k-requested").length, 0);
});

test("backlog : une carte faite garde son échéance sans alerte", () => {
  const card = cardOf(backlogPage([item("f", "done", { due: "2026-01-02" })]), "f");
  assert.deepEqual(texts(descendants(card, "k-due")), ["Échéance 02/01"]);
  assert.equal(descendants(card, "due")[0].className, "due");
});

test("backlog : la poignée seulement sur les cartes sans échéance ni attente, rangées entre elles", async () => {
  const p = backlogPage([
    item("v1", "validate", { rank: 1 }), item("vd", "validate", { rank: 2, due: "2099-12-07" }),
    item("v2", "validate", { rank: 3 }), item("v3", "validate", { rank: 4 }),
    item("r1", "ready", { rank: 1 }), item("rw", "ready", { rank: 2, waiting: "x" }),
    item("t1", "trial", { rank: 1, assignee: "w" }), item("td", "trial", { rank: 2, assignee: "w", due: "2099-12-07" }),
  ], {}, "#backlog", false, { storage: { kanban_waiting_open: '{"ready":true}' } });
  for (const id of ["v1", "v2", "v3"]) assert.ok(grip(p, id), id);
  // Une datée ou en attente n'a pas de poignée ; une carte libre seule de sa colonne non plus.
  for (const id of ["vd", "r1", "rw", "t1", "td"]) assert.equal(grip(p, id), undefined, id);
  // Seules les cartes libres sont des places : la datée, affichée en tête, n'en est pas une.
  layout(p, ["v1", "v2", "v3"]);
  const g = grip(p, "v1");
  press(g);
  g.listeners.pointermove({ pointerId: 1, clientY: 500 + 110 });
  assert.ok(cardOf(p, "v3").classes.has("drop-before"));
  assert.ok(!cardOf(p, "vd").classes.has("drop-before"));
  g.listeners.pointerup({ pointerId: 1, clientY: 500 + 110 });
  await p.tick(); await p.tick();
  // v1 entre v2 et v3 : à la place de v3 dans toute la colonne par rang (v1 ôtée : vd, v2, v3).
  // v3 en tête : à la place de v1, avant la datée par rang, ce qui ne la déplace pas à l'écran.
  layout(p, ["v1", "v2", "v3"]);
  await drag(p, "v3", -250);
  assert.deepEqual(rankPosts(p), [["/api/board/items/v1/rank", { rank: 3 }], ["/api/board/items/v3/rank", { rank: 1 }]]);
});

test("backlog : un clic sans mouvement sur la poignée d'une carte qui suit une datée par rang n'envoie rien", async () => {
  const p = backlogPage([
    item("v1", "validate", { rank: 1 }), item("vd", "validate", { rank: 2, due: "2099-12-07" }), item("v2", "validate", { rank: 3 }),
  ]);
  layout(p, ["v1", "v2"]);
  await drag(p, "v2", 0);
  await drag(p, "v1", 0);
  assert.equal(p.posts.length, 0);
});

test("backlog : une voisine datée ou mise en attente pendant le glisser n'est pas visée", async () => {
  const boardWith = (items) => JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items });
  const p = backlogPage([item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2 }), item("r3", "ready", { rank: 3 })]);
  layout(p, ["r1", "r2", "r3"]);
  const g = grip(p, "r3");
  press(g);
  g.listeners.pointermove({ pointerId: 1, clientY: 500 - 110 });
  assert.ok(cardOf(p, "r2").classes.has("drop-before"));
  p.board.on.board({ data: boardWith([item("r1", "ready", { rank: 1 }), item("r2", "ready", { rank: 2, waiting: "x" }), item("r3", "ready", { rank: 3 })]) });
  p.get("renderBoard")(NOW5);
  g.listeners.pointerup({ pointerId: 1, clientY: 500 - 110 });
  await p.tick(); await p.tick();
  assert.equal(p.posts.length, 0);
});

test("backlog : l'échéance est atteinte au jour de Paris, pas au jour UTC", () => {
  const reached = (iso) => frozenAt(iso, () => descendants(cardOf(backlogPage([item("d", "ready", { due: "2026-12-07" })]), "d"), "due")[0].className);
  // 22 h 30 UTC le 6 : 23 h 30 à Paris, encore le 6.
  assert.equal(reached("2026-12-06T22:30:00Z"), "due");
  // 23 h 30 UTC le 6 : 0 h 30 à Paris, déjà le 7.
  assert.equal(reached("2026-12-06T23:30:00Z"), "due reached");
});

test("backlog : « Prêt » ne se range que par la poignée, sur les cartes sans échéance ni attente, entre elles", async () => {
  const p = backlogPage([
    item("r1", "ready", { rank: 1 }), item("d", "ready", { rank: 2, due: "2099-12-07" }), item("r2", "ready", { rank: 3 }),
    item("w", "ready", { rank: 4, waiting: "x" }), item("r3", "ready", { rank: 6 }),
  ], {}, "#backlog", false, { storage: { kanban_waiting_open: '{"ready":true}' } });
  for (const id of ["r1", "r2", "r3"]) assert.ok(grip(p, id), id);
  for (const id of ["d", "w"]) assert.equal(grip(p, id), undefined, id);
  for (const id of ["r1", "d", "r2", "w", "r3"]) assert.deepEqual(actsOf(cardOf(p, id)), ["Reprendre"], id);
  // La position envoyée se lit dans toute la colonne, par rang : r1 déposée avant r3 prend le rang 4
  // (r1 ôtée : d, r2, w, r3), r3 montée en tête prend celui de r1.
  layout(p, ["r1", "r2", "r3"]);
  await drag(p, "r1", 110);
  layout(p, ["r1", "r2", "r3"]);
  await drag(p, "r3", -250);
  assert.deepEqual(rankPosts(p), [["/api/board/items/r1/rank", { rank: 4 }], ["/api/board/items/r3/rank", { rank: 1 }]]);
});

test("backlog : une note en cours de saisie survit à un nouveau tableau", async () => {
  const p = backlogPage([item("t", "trial", { assignee: "w" }), item("v", "validate")]);
  await click(p, button(cardOf(p, "t"), "Renvoyer"));
  const note = descendants(cardOf(p, "t"), "k-note-input")[0];
  note.value = "presque";
  note.listeners.input();
  // Le même tableau ne reconstruit pas la carte : le champ, et son focus, restent.
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }, { id: "kobo", title: "Liseuse" }], items: [item("t", "trial", { assignee: "w" }), item("v", "validate")], readAt: "2026-12-05T12:09:00Z" }) });
  p.get("renderBoard")(NOW5);
  assert.equal(descendants(cardOf(p, "t"), "k-note-input")[0], note);
  // Un tableau qui change reconstruit la carte, avec le brouillon.
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items: [item("t", "trial", { assignee: "w" }), item("v", "ready")], readAt: "2026-12-05T12:10:00Z" }) });
  p.get("renderBoard")(NOW5);
  const again = descendants(cardOf(p, "t"), "k-note-input")[0];
  assert.notEqual(again, note);
  assert.equal(again.value, "presque");
});

test("backlog : le champ en cours de saisie garde le focus et le curseur quand le kanban est reconstruit", async () => {
  const boardWith = (items) => JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items });
  const p = backlogPage([item("t", "trial", { assignee: "w" }), item("v", "validate")]);
  await click(p, button(cardOf(p, "t"), "Renvoyer"));
  const note = descendants(cardOf(p, "t"), "k-note-input")[0];
  note.value = "presque";
  note.listeners.input();
  note.focus();
  note.setSelectionRange(3, 5);
  p.board.on.board({ data: boardWith([item("t", "trial", { assignee: "w" }), item("v", "ready")]) });
  p.get("renderBoard")(NOW5);
  const again = descendants(cardOf(p, "t"), "k-note-input")[0];
  assert.notEqual(again, note);
  assert.equal(p.doc.activeElement, again);
  assert.deepEqual([again.selectionStart, again.selectionEnd], [3, 5]);
  // Entrée sur « Nouvelle idée » : le champ, vidé après l'envoi, garde le focus pour la suivante.
  const title = () => descendants(descendants(p.byId["backlog-body"], "k-idea")[0], "k-idea-title")[0];
  const field = title();
  field.value = "Glisser";
  field.listeners.input();
  field.focus();
  field.setSelectionRange(7, 7);
  field.listeners.keydown({ key: "Enter" });
  await p.tick();
  await p.tick();
  assert.notEqual(title(), field);
  assert.equal(title().value, "");
  assert.equal(p.doc.activeElement, title());
});

test("backlog : une double Entrée n'envoie qu'une fois, sur la note comme sur la nouvelle idée", async () => {
  const p = backlogPage([item("t", "trial", { assignee: "w" })]);
  await click(p, button(cardOf(p, "t"), "Renvoyer"));
  const note = () => descendants(cardOf(p, "t"), "k-note-input")[0];
  note().value = "presque";
  note().listeners.input();
  note().listeners.keydown({ key: "Enter" });
  // Le champ reconstruit garde la note jusqu'à la réponse : une seconde Entrée part de lui.
  note().listeners.keydown({ key: "Enter" });
  const title = () => descendants(descendants(p.byId["backlog-body"], "k-idea")[0], "k-idea-title")[0];
  title().value = "Glisser";
  title().listeners.input();
  title().listeners.keydown({ key: "Enter" });
  title().listeners.keydown({ key: "Enter" });
  await p.tick();
  await p.tick();
  assert.deepEqual(plain(p.posts.map((x) => x.url)), ["/api/board/items/t/move", "/api/board/items"]);
});

test("backlog : Nouveau projet crée un projet et l'affiche quand le tableau l'apporte", async () => {
  const p = backlogPage([item("v", "validate")]);
  const form = () => descendants(p.byId["backlog-body"], "k-newproj")[0];
  const field = (cls) => descendants(form(), cls)[0];
  const type = (cls, v) => { field(cls).value = v; field(cls).listeners.input(); };
  assert.equal(form(), undefined);
  await click(p, p.byId["backlog-new-project"]);
  assert.deepEqual(texts(descendants(form(), "k-act")), ["Créer", "Annuler"]);
  // Sans identifiant ni titre, rien ne part.
  await click(p, descendants(form(), "k-act")[0]);
  assert.equal(p.posts.length, 0);
  assert.deepEqual(texts(descendants(form(), "k-error")), ["Il faut un identifiant et un titre."]);
  type("k-np-id", " liseuses ");
  type("k-np-title", "Liseuses");
  p.replies.push({ status: 409, body: JSON.stringify({ error: "projet liseuses : existe déjà" }) });
  await click(p, descendants(form(), "k-act")[0]);
  assert.deepEqual(plain([p.posts.at(-1).url, p.posts.at(-1).body]), ["/api/board/projects", { id: "liseuses", title: "Liseuses" }]);
  assert.deepEqual(texts(descendants(form(), "k-error")), ["projet liseuses : existe déjà"]);
  assert.equal(field("k-np-title").value, "Liseuses");
  type("k-np-repo", "Crocmagnon/reader-hub");
  field("k-np-title").listeners.keydown({ key: "Enter" });
  await p.tick(); await p.tick();
  assert.deepEqual(plain(p.posts.at(-1).body), { id: "liseuses", title: "Liseuses", repo: "Crocmagnon/reader-hub" });
  assert.equal(form(), undefined);
  // Le projet est choisi en haut dès que le tableau l'apporte.
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }, { id: "liseuses", title: "Liseuses" }], items: [item("v", "validate")] }) });
  p.get("renderBoard")(NOW5);
  assert.equal(p.byId["backlog-project"].value, "liseuses");
  // Annuler referme sans rien envoyer.
  await click(p, p.byId["backlog-new-project"]);
  type("k-np-id", "x");
  await click(p, descendants(form(), "k-act")[1]);
  assert.equal(form(), undefined);
  assert.equal(p.posts.length, 2);
});

test("backlog : Nouveau projet au clavier, pendant l'envoi et sans aucune carte", async () => {
  const p = backlogPage([]);
  const btn = p.byId["backlog-new-project"];
  const form = () => descendants(p.byId["backlog-body"], "k-newproj")[0];
  const field = (cls) => descendants(form(), cls)[0];
  const type = (cls, v) => { field(cls).value = v; field(cls).listeners.input(); };
  // Des projets, aucune carte : le kanban vide et « Nouvelle idée » restent là.
  assert.equal(descendants(p.byId["backlog-body"], "k-idea").length, 1);
  assert.equal(btn.attrs["aria-expanded"], "false");
  await click(p, btn);
  assert.equal(btn.attrs["aria-expanded"], "true");
  assert.equal(p.doc.activeElement, field("k-np-id"));
  // Le flux reconstruit le kanban : la saisie et le focus restent.
  type("k-np-title", "Lis");
  field("k-np-title").focus();
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items: [item("v", "validate")] }) });
  p.get("renderBoard")(NOW5);
  assert.equal(field("k-np-title").value, "Lis");
  assert.equal(p.doc.activeElement, field("k-np-title"));
  // Échap referme, vide, et rend le focus au bouton.
  field("k-np-title").listeners.keydown({ key: "Escape" });
  assert.equal(form(), undefined);
  assert.equal(p.doc.activeElement, btn);
  await click(p, btn);
  assert.equal(field("k-np-title").value, "");
  // Pendant l'envoi, ni le bouton ni Échap ne referment le formulaire : le refus s'y affiche.
  type("k-np-id", "web");
  type("k-np-title", "Encore");
  p.replies.push({ status: 409, body: JSON.stringify({ error: "projet web : existe déjà" }) });
  descendants(form(), "k-act")[0].listeners.click();
  assert.equal(btn.disabled, true);
  field("k-np-title").listeners.keydown({ key: "Escape" });
  assert.ok(form(), "Échap pendant l'envoi");
  await p.tick(); await p.tick();
  assert.equal(btn.disabled, false);
  assert.deepEqual(texts(descendants(form(), "k-error")), ["projet web : existe déjà"]);
  // Créé : le focus revient au bouton. Puis Gabriel choisit un autre projet avant que le tableau
  // n'apporte le nouveau : son choix tient.
  type("k-np-id", "lis");
  field("k-np-id").focus();
  await click(p, descendants(form(), "k-act")[0]);
  assert.equal(form(), undefined);
  assert.equal(p.doc.activeElement, btn);
  p.byId["backlog-project"].value = "web";
  p.byId["backlog-project"].listeners.change();
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }, { id: "lis", title: "Lis" }], items: [] }) });
  p.get("renderBoard")(NOW5);
  assert.equal(p.byId["backlog-project"].value, "web");
});

test("backlog : Nouvelle idée crée une carte à valider dans le projet choisi", async () => {
  const p = backlogPage([item("v", "validate")]);
  const idea = () => descendants(p.byId["backlog-body"], "k-idea")[0];
  const field = (cls) => descendants(idea(), cls)[0];
  // « Tous les projets » : il faut choisir le projet.
  assert.deepEqual(texts(field("k-idea-project").children), ["Vue web", "Liseuse"]);
  field("k-idea-title").value = "Glisser-déposer";
  field("k-idea-title").listeners.input();
  field("k-idea-project").value = "kobo";
  field("k-idea-project").listeners.change();
  await click(p, descendants(idea(), "k-act")[0]);
  assert.deepEqual(plain(p.posts.map((x) => [x.url, x.body])), [["/api/board/items", { project: "kobo", title: "Glisser-déposer" }]]);
  assert.equal(field("k-idea-title").value, "");
  // Un projet choisi en haut : pas de second choix.
  p.byId["backlog-project"].value = "web";
  p.byId["backlog-project"].listeners.change();
  assert.equal(field("k-idea-project"), undefined);
  field("k-idea-title").value = "Autre";
  field("k-idea-title").listeners.input();
  p.replies.push({ status: 409, body: JSON.stringify({ error: "carte web-autre : existe déjà" }) });
  await click(p, descendants(idea(), "k-act")[0]);
  assert.deepEqual(plain(p.posts.at(-1).body), { project: "web", title: "Autre" });
  assert.deepEqual(texts(descendants(idea(), "k-error")), ["carte web-autre : existe déjà"]);
  assert.equal(field("k-idea-title").value, "Autre");
});

// Colonne de gauche réduite en rail (grand écran) : les états restent visibles.
const A1 = "aaaaaaaa-0000-4000-8000-000000000001";
const A2 = "aaaaaaaa-0000-4000-8000-000000000002";
const A3 = "aaaaaaaa-0000-4000-8000-000000000003";
const railed = (p) => p.byId.side.classes.has("rail");

test("rail : déployée par défaut, le bouton réduit puis déplie et la page s'en souvient", () => {
  const p = page([ok("[]")]);
  assert.ok(!railed(p));
  assert.equal(p.byId["rail-toggle"].attrs["aria-expanded"], "true");
  p.byId["rail-toggle"].listeners.click();
  assert.ok(railed(p));
  assert.equal(p.byId["rail-toggle"].attrs["aria-expanded"], "false");
  assert.deepEqual(JSON.parse(p.storage.side_rail), { on: true });
  const again = page([ok("[]")], "", undefined, false, { storage: p.storage });
  assert.ok(railed(again));
  assert.equal(again.byId["rail-toggle"].attrs["aria-expanded"], "false");
  again.byId["rail-toggle"].listeners.click();
  assert.ok(!railed(again));
  assert.deepEqual(JSON.parse(again.storage.side_rail), { on: false });
});

test("rail : stockage refusé ou illisible, la colonne se réduit quand même", () => {
  for (const opts of [{ refuseWrites: true }, { storage: { side_rail: '"x"' } }, { storage: { side_rail: "null" } }, { storage: { side_rail: "{" } }]) {
    const p = page([ok("[]")], "", undefined, false, opts);
    assert.ok(!railed(p), JSON.stringify(opts));
    p.byId["rail-toggle"].listeners.click();
    assert.ok(railed(p), JSON.stringify(opts));
  }
});

test("rail : une pastille par session non terminée, chef compris, avec son état", async () => {
  const chef = agent({ sessionId: A1, name: "chef", status: "waiting" });
  const w = agent({ sessionId: A2, name: "worker", status: "busy" });
  const stopped = agent({ sessionId: A3, name: "old", status: "", live: false });
  const p = page([raw(served([chef, w, stopped], { chef: entryOf(chef, "you"), live: [entryOf(w, "run")], ended: [entryOf(stopped, "stopped")] }))]);
  await p.tick();
  const dots = p.byId.rail.children;
  assert.deepEqual(dots.map((d) => d.className), ["dot you", "dot run"]);
  assert.deepEqual(dots.map((d) => d.attrs.title), ["chef · t'attend", "worker · travaille"]);
  assert.deepEqual(dots.map((d) => d.attrs["aria-label"]), ["chef · t'attend", "worker · travaille"]);
  assert.deepEqual(dots.map((d) => d.textContent), ["chef", "worker"]);
  assert.deepEqual(dots.map((d) => d.tagName), ["button", "button"]);
  dots[1].listeners.click();
  assert.equal(p.get("location.hash"), A2);
});

test("rail : un nom trop long est coupé par « … » dans le texte, le nom entier reste en infobulle", async () => {
  const long = "une-session-au-nom-vraiment-trop-long";
  const mid = "quotas-colonne";
  const emoji = "🌿".repeat(25);
  const sessions = [long, mid, emoji].map((name, i) => agent({ sessionId: [A1, A2, A3][i], name, status: "busy", state0: "run" }));
  const p = page([ok(JSON.stringify(sessions))]);
  await p.tick();
  const dots = p.byId.rail.children;
  assert.deepEqual(dots.map((d) => d.textContent), ["une-session-au-no…", mid, "🌿".repeat(17) + "…"]);
  assert.deepEqual(dots.map((d) => d.attrs.title), [long, mid, emoji].map((n) => n + " · travaille"));
});

test("rail : la pastille de la session ouverte est marquée, et suit les changements d'état", async () => {
  const w = agent({ sessionId: A2, name: "worker", status: "busy", state0: "run" });
  const p = page([ok(JSON.stringify([w])), ok(JSON.stringify([{ ...w, status: "waiting", state0: "you" }]))], "#" + A2);
  await p.tick();
  assert.equal(p.byId.rail.children[0].attrs["aria-current"], "true");
  assert.equal(p.byId.rail.children[0].className, "dot run");
  await p.refresh();
  assert.equal(p.byId.rail.children[0].className, "dot you");
});

test("rail : les règles ne valent que sur grand écran, et la liste garde son erreur visible", () => {
  // Hors du bloc « grand écran », l'écran étroit garderait un rail sans bouton pour en sortir.
  const wide = html.match(/@media \(min-width: 721px\) \{([\s\S]*?)\n\}\n/);
  assert.ok(wide, "bloc grand écran introuvable");
  for (const sel of ["#side.rail", "body:has(#side.rail)", "#rail-toggle"]) assert.ok(wide[1].includes(sel), sel);
  // Dans l'en-tête d'une règle : le « ::before » du même sélecteur ne compte pas.
  assert.match(wide[1], /#side\.rail #list-error:not\(:empty\)\s*[,{]/);
  assert.doesNotMatch(html.replace(wide[0], ""), /#side\.rail/);
});

// Le faux DOM n'a pas de mise en page : vérifié dans le source. Mesuré dans Chromium (1280×800, 12
// sessions) : toute la colonne défilait, si bien que le haut et le bas des pastilles passaient sous
// le bord de la colonne et sous le bouton « Déplier » — des noms coupés net (« hub-rec », « reveil-ge »),
// sans « … ». Le nom lui-même tenait en entier. La liste doit défiler seule, entre les icônes et le pied.
test("rail : la liste défile seule entre les icônes et le pied, les pastilles gardent leur taille", () => {
  const wide = html.match(/@media \(min-width: 721px\) \{([\s\S]*?)\n\}\n/)[1];
  const rule = (src, sel) => {
    const m = src.match(new RegExp("\\n\\s*" + sel.replace(/[.#:()]/g, "\\$&") + " \\{([^}]*)\\}"));
    assert.ok(m, "règle introuvable : " + sel);
    return m[1];
  };
  assert.match(rule(wide, "#side.rail"), /overflow:\s*hidden/);
  const list = rule(wide, "#side.rail #rail");
  assert.match(list, /flex:\s*1 1 0/);
  assert.match(list, /min-height:\s*0/);
  assert.match(list, /overflow-y:\s*auto/);
  // Une pastille ne se serre pas : à 12 sessions elles tombaient à 4 caractères lisibles.
  assert.match(rule(html, ".dot"), /flex:\s*none/);
});

// Mesuré dans Chromium avec ses barres de défilement classiques : la barre de #rail (10 px) poussait
// les pastilles 5 px à gauche des icônes et du bouton, restés centrés. Sans barre, rien à centrer.
test("rail : la liste n'a pas de barre de défilement qui décentre les pastilles", () => {
  const wide = html.match(/@media \(min-width: 721px\) \{([\s\S]*?)\n\}\n/)[1];
  assert.match(wide.match(/\n\s*#side\.rail #rail \{([^}]*)\}/)[1], /scrollbar-width:\s*none/);
});

// « WWWWWWWWWWWWWWWWWW » (18 caractères) est plus haut que la pastille : Firefox le coupe net, sans « … ».
// Le faux DOM n'a pas de mise en page : la hauteur est simulée à 10 px par caractère.
test("rail : un nom plus haut que la pastille, même de moins de 18 caractères, perd des caractères jusqu'à tenir, avec « … »", () => {
  const nm = (text, room, full) => ({ textContent: text, dataset: { full }, clientHeight: room, get scrollHeight() { return Array.from(this.textContent).length * 10; } });
  const fit = fns().get("fitRailName");
  const w = nm("W".repeat(18), 152, "W".repeat(18));
  fit(w);
  assert.equal(w.textContent, "W".repeat(14) + "…");
  const short = nm("chef", 152, "chef");
  fit(short);
  assert.equal(short.textContent, "chef");
  const emoji = nm("🌿".repeat(17) + "…", 60, "🌿".repeat(25));
  fit(emoji);
  assert.equal(emoji.textContent, "🌿".repeat(5) + "…");
  const none = { textContent: "x", dataset: { full: "x" }, clientHeight: undefined, scrollHeight: undefined };
  fit(none);
  assert.equal(none.textContent, "x");
});

// Colonne dépliée, #rail est en display:none : toute mesure y vaut 0. Le rail doit donc se retailler
// quand on le montre (chemin normal : charger déplié, puis « Réduire »), et ne rien mesurer avant.
test("rail : les noms sont retaillés au passage en rail, et rien n'est mesuré colonne dépliée", async () => {
  const name = "W".repeat(18);
  const p = page([ok(JSON.stringify([agent({ sessionId: A1, name, status: "busy" })]))]);
  await p.tick();
  const nm = p.byId.rail.children[0].children[1];
  let reads = 0;
  Object.defineProperty(nm, "scrollHeight", { get() { reads++; return Array.from(nm.textContent).length * 10; } });
  Object.defineProperty(nm, "clientHeight", { get() { return 152; } });
  await p.refresh();
  assert.equal(reads, 0, "mesuré colonne dépliée");
  assert.equal(nm.textContent, name);
  p.byId["rail-toggle"].listeners.click();
  assert.equal(nm.textContent, "W".repeat(14) + "…");
});

test("rail : un nom qui tient ne coûte qu'une mesure, un nom trop haut en coûte peu", () => {
  let reads = 0;
  const nm = (text, full) => ({ textContent: text, dataset: { full }, clientHeight: 152, get scrollHeight() { reads++; return Array.from(this.textContent).length * 10; } });
  const fit = fns().get("fitRailName");
  fit(nm("chef", "chef"), "chef");
  const w = nm("W".repeat(18), "W".repeat(18));
  reads = 0;
  fit(w);
  assert.equal(w.textContent, "W".repeat(14) + "…");
  assert.ok(reads <= 8, "lectures : " + reads);
});

// Le rail et le terminal suivent chacun une fois les polices et un changement de média : un rendu de plus n'en ajoute pas.
test("rail : les polices et la largeur d'écran sont suivies une seule fois, pas à chaque rendu", async () => {
  let ready = 0;
  const mediaListeners = [];
  const fonts = { ready: { then() { ready++; } } };
  const p = page([ok(JSON.stringify([agent({ sessionId: A1, name: "a", status: "busy" })])), ok("[]"), ok("[]")], "", undefined, false, { fonts, mediaListeners });
  await p.tick();
  await p.refresh();
  await p.refresh();
  assert.equal(ready, 2);
  assert.deepEqual(mediaListeners.map(([type]) => type), ["change", "change"]);
});

test("rail : une ligne sans session n'est pas un bouton, un emoji dans le nom reste entier", async () => {
  const w = agent({ sessionId: A2, name: "🌿 jardin", status: "busy" });
  const p = page([raw(served([w], { live: [entryOf(w, "run"), entry({ line: "fantome", state: "hold" })] }))]);
  const b = sampleBoard();
  b.sessions = [{ name: "fantome", state: "hold", now: "x", updatedAt: "2026-12-05T09:00:00Z" }];
  p.board.on.board({ data: JSON.stringify(b) });
  await p.tick();
  const dots = p.byId.rail.children;
  assert.deepEqual(dots.map((d) => d.textContent), ["🌿 jardin", "fantome"]);
  assert.deepEqual(dots.map((d) => d.tagName), ["button", "div"]);
  assert.equal(dots[1].listeners.click, undefined);
});

test("rail : l'erreur de la liste est aussi en infobulle, et disparaît avec elle", async () => {
  const p = page([{ status: 502, body: "Bad Gateway" }, ok("[]")]);
  await p.tick();
  assert.match(p.byId["list-error"].title, /502/);
  await p.refresh();
  assert.equal(p.byId["list-error"].title, "");
});

test("rail : les sessions qui t'attendent ou bloquées passent en tête, après le chef, l'ordre gardé sinon", async () => {
  const id = (n) => "aaaaaaaa-0000-4000-8000-00000000001" + n;
  const list = [
    agent({ sessionId: id(1), name: "w1", status: "busy" }),
    agent({ sessionId: id(2), name: "chef", status: "idle" }),
    agent({ sessionId: id(3), name: "y1", status: "waiting" }),
    agent({ sessionId: id(4), name: "w2", status: "busy" }),
    agent({ sessionId: id(5), name: "b1", status: "waiting", waitingFor: "permission prompt" }),
    agent({ sessionId: id(6), name: "y2", status: "waiting" }),
  ];
  const [w1, chef, y1, w2, b1, y2] = list;
  const resp = served(list, { chef: entryOf(chef, "idle"), live: [entryOf(w1, "run"), entryOf(y1, "you"), entryOf(w2, "run"), entryOf(b1, "blocked"), entryOf(y2, "you")] });
  const p = page([raw(resp)]);
  await p.tick();
  assert.deepEqual(p.byId.rail.children.map((d) => d.textContent), ["chef", "y1", "b1", "y2", "w1", "w2"]);
});

// Le faux DOM n'a pas de mise en page : la structure et le CSS qui poussent le pied en bas sont
// vérifiés dans le source. Quand les quotas et le bouton avaient chacun une marge auto, ils se
// partageaient l'espace libre et les quotas flottaient au milieu de la colonne (mesuré dans un
// vrai navigateur avec 3 sessions : 65 px entre les quotas et « Réduire », 8 px après).
test("colonne : quotas et bouton Réduire/Déplier forment un pied collé en bas, seul à pousser", () => {
  const foot = html.match(/<div id="side-foot">([\s\S]*?)<\/aside>/);
  assert.ok(foot, "pied de colonne introuvable");
  assert.match(foot[1], /id="usage"[\s\S]*id="rail-toggle"/);
  const rule = html.match(/\n#side-foot \{([^}]*)\}/);
  assert.ok(rule, "règle du pied introuvable");
  assert.match(rule[1], /position: sticky/);
  assert.match(rule[1], /margin: auto /);
  for (const id of ["usage", "rail-toggle"]) {
    for (const m of html.matchAll(new RegExp("\\n\\s*#" + id + " \\{([^}]*)\\}", "g"))) {
      assert.doesNotMatch(m[1], /margin(-top)?: auto/, "#" + id + " ne pousse pas lui-même");
    }
  }
});

// Mode pause
const PAUSE_AT = "2026-12-05T22:10:00Z"; // 23:10 à Paris
const NIGHT = Date.parse("2026-12-05T22:30:00Z");
const banner_ = (chef, team = [], viewKnown = true, now = NIGHT) => fns().get("pauseBanner")(chef, team, viewKnown, now);
const FULL = "Pause complète depuis 23:10 : les sessions finissent leur étape — ";
// Une session de l'équipe : ce que pauseTeam garde des cartes.
const mate = (reading, line = {}) => ({ session: agent({ ...READINGS[reading] }), line: { name: "w", role: "worker", sessionId: "abcd1234", ...line } });
const fullBanner = (...team) => banner_({ pause: "full", pauseAt: PAUSE_AT }, team);

test("bandeau : rien en normal", () => {
  assert.equal(banner_({}), "");
  assert.equal(banner_({ pause: "", pauseAt: "" }), "");
});

test("bandeau : pause démarrage depuis l'heure de Paris", () => {
  assert.equal(banner_({ pause: "start", pauseAt: PAUSE_AT }), "Pause démarrage depuis 23:10 : le chef ne démarre aucune carte.");
});

test("bandeau : pause d'un autre jour", () => {
  const veille = { pause: "start", pauseAt: "2026-12-04T22:10:00Z" };
  assert.match(banner_(veille, [], true, Date.parse("2026-12-05T10:00:00Z")), /^Pause démarrage depuis hier 23:10 : /);
  assert.match(banner_(veille, [], true, Date.parse("2026-12-07T10:00:00Z")), /^Pause démarrage depuis ven\. 04\/12 23:10 : /);
});

test("bandeau : liste non chargée", () => {
  assert.equal(banner_({ pause: "full", pauseAt: PAUSE_AT }, [], false), FULL + "état des sessions en cours de chargement.");
});

test("bandeau : les sessions qui travaillent et celles bloquées sur une permission", () => {
  assert.equal(
    fullBanner(mate("busy"), mate("busy"), mate("permission"), mate("permission", { label: "en pause" }), mate("idle"), mate("idle")),
    FULL + "2 travaillent encore, 1 bloquée sur une permission.",
  );
  assert.equal(fullBanner(mate("permission"), mate("permission")), FULL + "2 bloquées sur une permission.");
});

test("bandeau : une seule session qui travaille", () => {
  assert.equal(fullBanner(mate("busy")), FULL + "1 travaille encore.");
});

test("bandeau : une session à la fois busy et bloquée n'est comptée qu'une fois, comme bloquée", () => {
  const both = { session: agent({ status: "busy", waitingFor: "permission prompt", live: true }), line: { name: "w", role: "worker", sessionId: "abcd1234" } };
  assert.equal(fullBanner(both), FULL + "1 bloquée sur une permission.");
});

test("bandeau : plus aucune session ne travaille", () => {
  assert.equal(fullBanner(mate("idle"), mate("idle", { label: "en pause" })), FULL + "plus aucune session ne travaille.");
  assert.equal(fullBanner(), FULL + "plus aucune session ne travaille.");
});

test("équipe de la pause : ni session sans ligne, ni ligne sans sessionId, ni autre rôle, ni session arrêtée", () => {
  const w = (id, over) => agent({ ...READINGS.busy, sessionId: id.repeat(8), shortId: id.repeat(4), name: "n" + id, ...over });
  const agents = [w("a"), w("b"), w("c"), w("d"), w("e"), w("f", READINGS.stopped), w("g")];
  const lines = [
    { name: "na", role: "worker", sessionId: "a".repeat(4) },
    { name: "nb", role: "reviewer", sessionId: "b".repeat(4) },
    { name: "nc", role: "chef", sessionId: "c".repeat(4) },
    { name: "nd", role: "worker" },
    { name: "nf", role: "worker", sessionId: "f".repeat(4) },
  ];
  const [a, b, c, , e, f, g] = agents;
  const resp = served(agents, {
    live: [entryOf(a, "run", { line: "na" }), entryOf(b, "run", { line: "nb" }), entryOf(c, "run", { line: "nc" }),
      entry({ line: "nd", state: "run" }), entryOf(e, "run"), entryOf(g, "run")],
    ended: [entryOf(f, "stopped", { line: "nf" })],
  });
  const p = fns();
  const team = p.get("pauseTeam")(joinedOf(p, resp, lines));
  assert.deepEqual(plain(team.map((c) => c.name)), ["na", "nb"]);
});

const pausedBoard = async (chef, items = [item("r1", "ready")], opts = {}) => {
  const p = page([ok("[]")], "#backlog");
  await p.tick();
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items, chef: { checkedAt: CHECKED, ...chef }, ...opts }) });
  p.get("renderBoard")(NIGHT);
  return p;
};

test("pause : le bandeau et « Prêt » le disent, la navigation seulement en infobulle, sans icône", async () => {
  const p = await frozenAt("2026-12-05T22:30:00Z", () => pausedBoard({ pause: "start", pauseAt: PAUSE_AT }));
  const text = "Pause démarrage depuis 23:10 : le chef ne démarre aucune carte.";
  assert.equal(p.byId["board-pause"].textContent, text);
  assert.equal(p.byId["board-pause"].hidden, false);
  assert.match(colHead(columns(p)[1]), /^Prêten pause/);
  assert.doesNotMatch(colHead(columns(p)[0]), /en pause/);
  assert.doesNotMatch(html, /pause-mark|i-pause/);
  assert.match(p.byId["nav-board"].attrs.title, /pause démarrage/i);
});

test("pause : en normal, ni bandeau, ni « en pause »", async () => {
  const p = await pausedBoard({});
  assert.equal(p.byId["board-pause"].textContent, "");
  assert.equal(p.byId["board-pause"].hidden, true);
  assert.doesNotMatch(colHead(columns(p)[1]), /en pause/);
  assert.equal(p.byId["nav-board"].attrs.title, "Tableau");
});

test("pause : le niveau levé, le bandeau et « en pause » disparaissent du kanban déjà dessiné", async () => {
  const p = await pausedBoard({ pause: "full", pauseAt: PAUSE_AT });
  assert.match(colHead(columns(p)[1]), /en pause/);
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items: [item("r1", "ready")], chef: { checkedAt: CHECKED }, readAt: "2026-12-05T12:01:00Z" }) });
  p.get("renderBoard")(NIGHT);
  assert.doesNotMatch(colHead(columns(p)[1]), /en pause/);
  assert.equal(p.byId["board-pause"].hidden, true);
});

test("pause : le sélecteur marque le niveau courant et un clic poste le niveau", async () => {
  const p = await pausedBoard({ pause: "start", pauseAt: PAUSE_AT });
  const btns = p.byId["board-pause-select"].children;
  assert.deepEqual(plain(btns.map((b) => b.textContent)), ["Normal", "Pause démarrage", "Pause complète"]);
  assert.deepEqual(plain(btns.map((b) => b.attrs["aria-pressed"])), ["false", "true", "false"]);
  p.byId["board-pause-select"].children[2].listeners.click();
  await p.tick();
  assert.deepEqual(plain(p.posts.map((x) => [x.url, x.body])), [["/api/board/pause", { pause: "full" }]]);
  p.byId["board-pause-select"].children[0].listeners.click();
  await p.tick();
  assert.deepEqual(plain(p.posts.at(-1).body), { pause: "" });
});

test("pause : un refus du serveur reste affiché sous le bandeau", async () => {
  const p = await pausedBoard({});
  p.replies.push({ status: 400, body: JSON.stringify({ error: "niveau inconnu" }) });
  p.byId["board-pause-select"].children[1].listeners.click();
  await p.tick();
  assert.match(p.byId["board-pause"].textContent, /niveau inconnu/);
  assert.equal(p.byId["board-pause"].hidden, false);
});

test("pause : pendant l'envoi les boutons sont aria-disabled, jamais disabled (le focus reste)", async () => {
  const p = await pausedBoard({});
  const btn = p.byId["board-pause-select"].children[1];
  btn.listeners.click();
  assert.equal(btn.attrs["aria-disabled"], "true");
  assert.notEqual(btn.disabled, true);
  await p.tick();
  assert.equal(btn.attrs["aria-disabled"], "false");
});

test("pause : le refus affiché s'efface quand le flux apporte un autre niveau", async () => {
  const p = await pausedBoard({});
  p.replies.push({ status: 400, body: JSON.stringify({ error: "niveau inconnu" }) });
  p.byId["board-pause-select"].children[1].listeners.click();
  await p.tick();
  assert.match(p.byId["board-pause"].textContent, /niveau inconnu/);
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [], items: [], chef: { checkedAt: CHECKED, pause: "full", pauseAt: PAUSE_AT }, readAt: "2026-12-05T12:02:00Z" }) });
  p.get("renderBoard")(NIGHT);
  assert.doesNotMatch(p.byId["board-pause"].textContent, /niveau inconnu/);
  assert.match(p.byId["board-pause"].textContent, /^Pause complète/);
});

test("pause : « en pause » de « Prêt » suit le niveau", async () => {
  const p = await pausedBoard({ pause: "full", pauseAt: PAUSE_AT });
  assert.match(descendants(columns(p)[1], "kcol-pause")[0].className, /pause-full/);
});

// Flux cartes : dernier état, « Lu », points sur la carte, réponses
const T = "2026-12-05T10:00:00Z";
const statusItem = (id, state, extra = {}) => item(id, state, { status: "Ligne 1\nLigne 2 https://exemple.org/x", statusAt: T, statusBy: "sess", newAt: T, ...extra });
const ask = (id, extra = {}) => ({ id, session: "sess", kind: "question", title: "Quelle couleur ?", open: true, priority: 2, createdAt: T, ...extra });
const NOON = "2026-12-05T13:02:00Z";
const boardOf = (p, extra) => {
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], ...extra }) });
  p.get("renderBoard")(NOW5);
};
const inBoard = (p, cls) => descendants(p.byId["backlog-body"], cls);
const sendReply = async (p, area, text) => {
  area.value = text;
  area.listeners.input();
  await click(p, button(area.parentNode, "Envoyer"));
};

test("carte : le dernier état remplace la phrase de la session ; sans état, la phrase reste", async () => {
  const lines = [{ name: "w", sessionId: "aaaaaaaa", state: "run", role: "worker", now: "écrit les tests", updatedAt: "2026-12-05T13:00:00Z" }];
  const resp = served([], { live: [entry({ line: "w", state: "run" })], items: { a: { assignee: "line:w" }, b: { assignee: "line:w" } } });
  const p = await joinedPage([
    statusItem("a", "build", { assignee: "w", assigneeId: "aaaaaaaa" }),
    item("b", "build", { rank: 2, assignee: "w", assigneeId: "aaaaaaaa" }),
  ], resp, { sessions: lines });
  const a = cardOf(p, "a"), b = cardOf(p, "b");
  assert.deepEqual(texts(descendants(a, "k-status-line")), ["Ligne 1"]);
  assert.equal(descendants(a, "k-status")[0].children.some((c) => c.dataset?.at === T), false);
  assert.equal(descendants(a, "k-now").length, 0);
  assert.equal(descendants(b, "k-status").length, 0);
  assert.match(texts(descendants(b, "k-now"))[0], /^écrit les tests/);
});

test("carte : nouveau tant que non lue", () => {
  const p = backlogPage([
    statusItem("n", "build"),
    statusItem("r", "build", { rank: 2, readAt: T }),
    statusItem("o", "build", { rank: 3, readAt: "2026-12-05T11:00:00Z" }),
    item("v", "build", { rank: 4 }),
    item("w", "build", { rank: 5, waiting: "la CI", waitingAt: T, newAt: T }),
    item("g", "build", { rank: 6, waitingAt: T, newAt: T }),
  ], {}, "#backlog", false, { storage: { kanban_waiting_open: '{"doing":true}' } });
  const flags = (id) => [descendants(cardOf(p, id), "k-new").length, !!pill(p, id)];
  assert.deepEqual(flags("n"), [1, true]);
  assert.deepEqual(flags("r"), [0, false]);
  assert.deepEqual(flags("o"), [0, false]);
  assert.deepEqual(flags("v"), [0, false]);
  // Un point sans texte : le nom accessible dit « nouveau, marquer lu ».
  assert.deepEqual(texts(descendants(cardOf(p, "n"), "k-new")), [""]);
  assert.equal(pill(p, "n").attrs["aria-label"], "nouveau, marquer lu");
  // Mise en attente ou sortie d'attente sans nouvel état : nouvelle, « Lu », la raison dite.
  assert.deepEqual(flags("w"), [1, true]);
  assert.match(texts(descendants(cardOf(p, "w"), "k-status-line"))[0], /en attente de la CI/);
  assert.deepEqual(flags("g"), [1, true]);
  assert.match(texts(descendants(cardOf(p, "g"), "k-status-line"))[0], /plus en attente/);
});

test("carte : la pastille « nouveau » envoie l'heure de l'état affiché, pas l'heure courante", async () => {
  const p = backlogPage([statusItem("a", "build")]);
  await click(p, pill(p, "a"));
  assert.deepEqual(plain(p.posts.map((x) => [x.url, x.body])), [["/api/board/items/a/read", { newAt: T }]]);
});

test("carte : marquer lu refusé affiche l'erreur et la carte reste nouvelle", async () => {
  const p = backlogPage([statusItem("a", "build")]);
  p.replies.push({ status: 500, body: '{"error":"base indisponible"}' });
  await click(p, pill(p, "a"));
  assert.deepEqual(texts(descendants(cardOf(p, "a"), "k-error")), ["base indisponible"]);
  assert.equal(descendants(cardOf(p, "a"), "k-new").length, 1);
});

test("carte : le Détail montre l'état entier, ses liens et son auteur", () => {
  const p = backlogPage([statusItem("a", "build")]);
  const detail = descendants(cardOf(p, "a"), "k-detail")[0];
  const full = descendants(detail, "k-fullstatus")[0];
  assert.match(full.textContent, /Ligne 1[\s\S]*Ligne 2/);
  assert.equal(full.children.some((c) => c.tagName === "a" && c.attrs.href === "https://exemple.org/x"), true);
  assert.doesNotMatch(detail.textContent, /par sess/);
});

test("carte : « nouveau » précède la frise ; sans frise, il est en tête du titre ; lu, rien", () => {
  const p = backlogPage([statusItem("a", "build"), statusItem("b", "ready", { rank: 2 }), statusItem("c", "build", { rank: 3, readAt: T })]);
  const top = (id) => descendants(cardOf(p, id), "k-top")[0];
  assert.deepEqual(top("a").children.map((c) => c.className), ["k-new k-read", "k-steps"]);
  assert.equal(top("b"), undefined);
  assert.deepEqual(descendants(cardOf(p, "b"), "k-title")[0].children.filter((c) => c.className).map((c) => c.className), ["k-new k-read"]);
  assert.equal(descendants(cardOf(p, "b"), "k-title")[0].textContent, "Carte b");
  assert.deepEqual(top("c").children.map((c) => c.className), ["k-steps"]);
});

test("carte : l'état est sous le titre, sans âge, et la ligne grise porte la session, la durée et les PR", () => {
  const p = backlogPage([statusItem("a", "build", { assignee: "w", prs: ["https://example.test/web/pull/8"], stateAt: T })]);
  const kids = cardOf(p, "a").children.map((c) => c.className);
  assert.ok(kids.indexOf("k-title") < kids.indexOf("k-status") && kids.indexOf("k-status") < kids.indexOf("k-foot"));
  assert.deepEqual(descendants(cardOf(p, "a"), "k-foot")[0].children.map((c) => c.className), ["k-who", "k-since", "k-prs"]);
});

const tabsOf = (p, id) => descendants(cardOf(p, id), "k-tab");
const headOf = (p, id) => descendants(cardOf(p, id), "k-head")[0].textContent;

test("carte : le Détail a deux onglets, État puis Carte, chacun sous son en-tête", async () => {
  const p = backlogPage([statusItem("a", "build", { text: "Le texte de la carte" })]);
  assert.deepEqual(texts(tabsOf(p, "a")), ["État", "Carte"]);
  assert.match(headOf(p, "a"), /^Dernier état · sess · /);
  assert.equal(descendants(cardOf(p, "a"), "k-cardtext").length, 0);
  await click(p, tabsOf(p, "a")[1]);
  assert.equal(headOf(p, "a"), "Carte");
  assert.equal(descendants(cardOf(p, "a"), "k-cardtext")[0].textContent, "Le texte de la carte");
  assert.equal(descendants(cardOf(p, "a"), "k-fullstatus").length, 0);
  assert.match(tabsOf(p, "a")[1].className, /\bon\b/);
});

test("carte : demandée par Gabriel, l'onglet et l'en-tête disent « Demande » ; un seul bloc, pas d'onglets", async () => {
  const p = backlogPage([item("a", "ready", { text: "Fais ça", requested: "dans le chat" }), statusItem("b", "build", { rank: 2 })]);
  assert.equal(tabsOf(p, "a").length, 0);
  assert.equal(headOf(p, "a"), "Demande de Gabriel");
  assert.deepEqual(texts(descendants(cardOf(p, "a"), "k-requested")), ["Demandée par Gabriel : dans le chat"]);
  assert.equal(tabsOf(p, "b").length, 0);
  assert.match(headOf(p, "b"), /^Dernier état/);
  const both = backlogPage([statusItem("c", "build", { text: "Fais ça", requested: "dans le chat" })]);
  assert.deepEqual(texts(tabsOf(both, "c")), ["État", "Demande"]);
});

test("point sur sa carte : dans la carte, la carte repliée le dit ; hors carte, seul le point orphelin", () => {
  const p = backlogPage([item("a", "build"), item("b", "build", { rank: 2 })], {
    points: [ask("q1", { item: "a" }), ask("q2", { item: "ghost", title: "Orpheline" }), ask("q3", { item: "a", title: "Autre ?" })],
  });
  const a = cardOf(p, "a");
  // Les points sont sur la face, pas dans le détail replié.
  const detail = descendants(a, "k-detail")[0];
  assert.equal(detail.children[0].textContent, "Détail");
  assert.equal(descendants(detail, "pt").length, 0);
  assert.equal(descendants(a, "pt").length, 2);
  assert.equal(a.children.filter((c) => c.className === "pt").length, 2);
  assert.equal(descendants(cardOf(p, "b"), "pt").length, 0);
  assert.deepEqual(texts(descendants(descendants(p.byId["backlog-body"], "offcard")[0], "t")), ["Orpheline"]);
});

test("point sur sa carte : l'en-tête n'a pas le nom de session", () => {
  const p = backlogPage([item("a", "build")], { points: [ask("q1", { item: "a" })] });
  assert.equal(descendants(descendants(cardOf(p, "a"), "pt")[0], "sess").length, 0);
});

test("réponse : une zone et « Envoyer » sous une question, rien sous un accord (son où-répondre reste)", () => {
  const p = backlogPage([item("a", "build")], {
    points: [ask("q1", { item: "a" }), ask("ap", { kind: "approval", title: "Redéployer", where: "claude attach abcd1234", sessionId: "abcd1234" })],
  });
  const by = (title) => inBoard(p, "pt").find((pt) => descendants(pt, "t")[0].textContent === title);
  assert.equal(descendants(by("Quelle couleur ?"), "rp-text").length, 1);
  assert.deepEqual(texts(descendants(by("Quelle couleur ?"), "k-act")), ["Envoyer"]);
  assert.equal(descendants(by("Redéployer"), "rp-text").length, 0);
  assert.equal(descendants(by("Redéployer"), "k-act").length, 0);
  assert.match(by("Redéployer").textContent, /Où répondre/);
});

test("réponse : envoyée, elle part vers la route du point, puis s'affiche en attente de transmission, puis transmise", async () => {
  const p = frozenAt(NOON, () => backlogPage([item("a", "build")], { points: [ask("q1", { item: "a" })] }));
  const area = inBoard(p, "rp-text")[0];
  await sendReply(p, area, "  bleu  ");
  assert.deepEqual(plain(p.posts.map((x) => [x.url, x.body])), [["/api/board/points/q1/reply", { text: "bleu" }]]);
  assert.equal(inBoard(p, "rp-text")[0].value, "");
  boardOf(p, { items: [item("a", "build")], points: [ask("q1", { item: "a", replies: [{ pos: 1, at: "2026-12-05T13:00:00Z", text: "bleu" }] })] });
  assert.deepEqual(texts(inBoard(p, "rp-status")), ["en attente de transmission"]);
  assert.equal(inBoard(p, "rp-status")[0].className.includes("rp-late"), false);
  boardOf(p, { items: [item("a", "build")], points: [ask("q1", { item: "a", replies: [{ pos: 1, at: "2026-12-05T13:00:00Z", text: "bleu", forwardedAt: "2026-12-05T13:01:00Z" }] })] });
  assert.deepEqual(texts(inBoard(p, "rp-status")), ["transmise à sess, 14 h 01"]);
  assert.equal(texts(descendants(cardOf(p, "a"), "rp-status")).length, 1);
});

test("réponse : non transmise depuis plus de 5 minutes, elle passe en alerte au seuil franchi, sans nouveau tableau", () => {
  const p = frozenAt("2026-12-05T14:00:00Z", () => backlogPage([item("a", "build")], {
    points: [ask("q1", { item: "a", replies: [{ pos: 1, at: "2026-12-05T13:56:00Z", text: "bleu" }] })],
  }));
  const late = () => [inBoard(p, "rp-status")[0], descendants(cardOf(p, "a"), "rp-status")[0]].map((n) => n.className.includes("rp-late"));
  assert.deepEqual(late(), [false, false]);
  p.setClock("2026-12-05T14:02:00Z");
  p.get("updateAges")();
  assert.deepEqual(late(), [true, true]);
});

const deafNote = (p) => [inBoard(p, "rp-deaf")[0], descendants(cardOf(p, "a"), "rp-deaf")[0]];
const withChef = (listeningAt) => ({ points: [ask("q1", { item: "a" })], chef: listeningAt ? { listeningAt } : {} });

test("écoute : sans battement du chef, la zone de réponse dit qu'il n'écoute pas et renvoie au chat", () => {
  const p = frozenAt(NOON, () => backlogPage([item("a", "build")], withChef("")));
  const [inList, onCard] = deafNote(p);
  for (const n of [inList, onCard]) {
    assert.ok(n, "note absente");
    assert.match(n.textContent, /n'écoute pas les réponses/);
    assert.match(n.textContent, /dis-le-lui dans le chat/);
  }
});

test("écoute : un battement de moins de 90 secondes, aucune alerte", () => {
  const p = frozenAt(NOON, () => backlogPage([item("a", "build")], withChef("2026-12-05T13:01:31Z")));
  assert.deepEqual(deafNote(p), [undefined, undefined]);
});

test("écoute : un battement de plus de 90 secondes déclenche l'alerte au seuil franchi, sans nouveau tableau, et un nouveau battement la retire", () => {
  const p = frozenAt(NOON, () => backlogPage([item("a", "build")], withChef("2026-12-05T13:01:31Z")));
  assert.deepEqual(deafNote(p), [undefined, undefined]);
  p.setClock("2026-12-05T13:03:30Z");
  p.get("updateAges")();
  assert.ok(deafNote(p)[0] && deafNote(p)[1]);
  boardOf(p, { items: [item("a", "build")], ...withChef("2026-12-05T13:03:20Z") });
  assert.deepEqual(deafNote(p), [undefined, undefined]);
});

test("écoute : un battement seul ne reconstruit pas le tableau, et l'alerte ne vient pas tant que les battements arrivent", () => {
  const p = frozenAt(NOON, () => backlogPage([item("a", "build")], withChef("2026-12-05T13:02:00Z")));
  const area = inBoard(p, "rp-text")[0];
  // Comme le serveur : seul le battement change, la page se redessine d'elle-même ou pas du tout.
  const beat = (at) => p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }, { id: "kobo", title: "Liseuse" }], items: [item("a", "build")], ...withChef(at) }) });
  p.setClock("2026-12-05T13:02:30Z");
  beat("2026-12-05T13:02:30Z");
  assert.equal(inBoard(p, "rp-text")[0], area, "le champ de réponse a été remplacé par un battement");
  for (const t of ["13:03:00", "13:03:30", "13:04:00"]) {
    p.setClock("2026-12-05T" + t + "Z");
    beat("2026-12-05T" + t + "Z");
  }
  p.get("updateAges")();
  assert.equal(inBoard(p, "rp-text")[0], area);
  assert.deepEqual(deafNote(p), [undefined, undefined]);
});

test("réponse : un refus du serveur garde le texte dans la zone et montre l'erreur", async () => {
  const p = backlogPage([item("a", "build")], { points: [ask("q1", { item: "a" })] });
  p.replies.push({ status: 409, body: '{"error":"point fermé"}' });
  await sendReply(p, inBoard(p, "rp-text")[0], "bleu");
  assert.equal(inBoard(p, "rp-text")[0].value, "bleu");
  assert.deepEqual(texts(inBoard(p, "k-error")), ["point fermé"]);
  assert.deepEqual(texts(descendants(cardOf(p, "a"), "k-error")), ["point fermé"]);
});

test("réponse : une réponse vide n'est pas envoyée", async () => {
  const p = backlogPage([item("a", "build")], { points: [ask("q1", { item: "a" })] });
  await sendReply(p, inBoard(p, "rp-text")[0], "   ");
  assert.equal(p.posts.length, 0);
  assert.equal(texts(inBoard(p, "k-error")).length, 1);
});

test("T'attend : la réponse en cours survit au flux, avec le focus et le curseur", () => {
  const p = backlogPage([item("a", "build")], { points: [ask("q1", { item: "a" })] });
  const area = inBoard(p, "rp-text")[0];
  area.value = "bleu ciel";
  area.listeners.input();
  area.focus();
  area.setSelectionRange(2, 4);
  boardOf(p, { items: [item("a", "build")], points: [ask("q1", { item: "a" })], chef: { word: "Autre mot.", checkedAt: CHECKED } });
  const again = inBoard(p, "rp-text")[0];
  assert.notEqual(again, area);
  assert.equal(again.value, "bleu ciel");
  assert.equal(p.doc.activeElement, again);
  assert.deepEqual([again.selectionStart, again.selectionEnd], [2, 4]);
});

test("T'attend : un point sans carte se répond aussi, et son refus s'y affiche", async () => {
  const p = backlogPage([], { points: [ask("q1")] });
  p.replies.push({ status: 409, body: '{"error":"point fermé"}' });
  await sendReply(p, inBoard(p, "rp-text")[0], "oui");
  assert.deepEqual(texts(inBoard(p, "k-error")), ["point fermé"]);
});

const waitingNew = (id, extra = {}) => item(id, "ready", { waiting: "x", waitingAt: T, newAt: T, ...extra });
test("En attente : la nouveauté ne se cache pas sous le groupe replié", () => {
  const items = [item("r1", "ready", { rank: 1 }), waitingNew("w1", { rank: 2 }), waitingNew("w2", { rank: 3 }), waitingNew("w3", { rank: 4, readAt: T })];
  const p = backlogPage(items);
  const badge = (pg) => texts(descendants(fold(columns(pg)[1]), "k-new"));
  assert.equal(fold(columns(p)[1]).children[0].textContent, "En attente (3) ▸");
  assert.deepEqual(badge(p), ["2 nouvelles"]);
  // Une seule : le singulier ; lue : elle ne compte plus.
  boardOf(p, { items: [items[0], items[1], { ...items[2], readAt: T }, items[3]] });
  assert.deepEqual(badge(p), ["1 nouvelle"]);
  boardOf(p, { items: [items[0], { ...items[1], readAt: T }, { ...items[2], readAt: T }, items[3]] });
  assert.deepEqual(badge(p), []);
  // Le groupe ouvert montre les cartes avec leur pastille, sans pastille de groupe.
  const open = backlogPage(items, {}, "#backlog", false, { storage: { kanban_waiting_open: '{"ready":true}' } });
  assert.deepEqual(badge(open), []);
  assert.equal(descendants(columns(open)[1], "k-new").length, 2);
});

test("En attente : un projet replié ne dit que les cartes nouvelles qu'il cache dans sa colonne", () => {
  const folded = { storage: { kanban_projects_closed: '{"web":true}' } };
  const heads = (p, state) => descendants(columns(p).find((c) => c.className.includes(state)), "k-pfold");
  const p = backlogPage([waitingNew("w1"), statusItem("t", "trial", { rank: 2 }), waitingNew("w2", { rank: 3, readAt: T })], {}, "#backlog", false, folded);
  assert.deepEqual(heads(p, "ready").map((h) => texts(descendants(h, "k-new"))), [["1 nouvelle"]]);
  assert.deepEqual(heads(p, "trial").map((h) => texts(descendants(h, "k-new"))), [["1 nouvelle"]]);
  // Aucune carte nouvelle dans la colonne : pas de pastille, même si le projet en a ailleurs.
  const other = backlogPage([waitingNew("w1"), statusItem("t", "trial", { rank: 2, readAt: T })], {}, "#backlog", false, folded);
  assert.equal(heads(other, "trial").length, 1);
  assert.equal(descendants(heads(other, "trial")[0], "k-new").length, 0);
  const open = backlogPage([waitingNew("w1")]);
  for (const h of descendants(open.byId["backlog-body"], "k-pfold")) assert.equal(descendants(h, "k-new").length, 0);
});

test("carte : nouvelle par sa création, sans état, elle le dit ; lue, plus rien", () => {
  const born = item("n", "validate", { createdBy: "chef", newAt: "2026-12-05T08:00:00Z" });
  const p = backlogPage([born, item("l", "validate", { rank: 2, createdBy: "chef", newAt: "2026-12-05T08:00:00Z", readAt: "2026-12-05T08:00:00Z" })]);
  assert.deepEqual(texts(descendants(cardOf(p, "n"), "k-status-line")), ["nouvelle carte"]);
  assert.ok(pill(p, "n"));
  assert.equal(descendants(cardOf(p, "l"), "k-status").length, 0);
  // Née nouvelle avec une attente (WaitingAt = création) : l'attente est dite, la pastille reste.
  const waiting = backlogPage([item("w", "validate", { createdBy: "chef", waiting: "la CI", waitingAt: "2026-12-05T08:00:00Z", newAt: "2026-12-05T08:00:00Z" })],
    {}, "#backlog", false, { storage: { kanban_waiting_open: '{"validate":true}' } });
  assert.deepEqual(texts(descendants(cardOf(waiting, "w"), "k-status-line")), ["en attente de la CI"]);
  assert.equal(descendants(cardOf(waiting, "w"), "k-read").length, 1);
});

test("colonne : l'en-tête compte les cartes nouvelles et les points sans réponse", () => {
  const head = (col) => col.children[0];
  const badges = (col) => [texts(descendants(head(col), "kcol-new")), texts(descendants(head(col), "kcol-pts"))];
  const items = [
    item("v1", "validate", { rank: 1, createdBy: "chef", newAt: T }), item("v2", "validate", { rank: 2 }),
    // Repliée dans « En attente » : comptée quand même.
    waitingNew("w1", { state: "validate", rank: 3 }),
    item("r1", "ready", { rank: 1 }),
  ];
  const points = [
    ask("q1", { item: "v2" }), ask("q2", { item: "v1", kind: "approval" }),
    ask("fermé", { item: "v2", open: false }),
    ask("répondu", { item: "v2", replies: [{ pos: 1, at: T, text: "bleu" }] }),
    ask("libre"), ask("ailleurs", { item: "r1" }),
  ];
  const p = backlogPage(items, { points });
  const [validate, ready, doing] = columns(p);
  assert.deepEqual(badges(validate), [["2"], ["2"]]);
  assert.deepEqual(badges(ready), [[], ["1"]]);
  assert.deepEqual(badges(doing), [[], []]);
  // Un chiffre seul : l'infobulle et l'aria-label disent ce qu'il compte.
  const tips = (col, cls) => descendants(head(col), cls).map((n) => [n.attrs.title, n.attrs["aria-label"], n.attrs.role]);
  assert.deepEqual(tips(validate, "kcol-new"), [["2 cartes nouvelles", "2 cartes nouvelles", "img"]]);
  assert.deepEqual(tips(validate, "kcol-pts"), [["2 points sans ta réponse", "2 points sans ta réponse", "img"]]);
  assert.deepEqual(tips(ready, "kcol-pts"), [["1 point sans ta réponse", "1 point sans ta réponse", "img"]]);
  // Un projet replié sous « Tous les projets » : la colonne compte encore ses cartes.
  const closed = backlogPage(items, { points }, "#backlog", false, { storage: { kanban_projects_closed: '{"web":true}' } });
  assert.deepEqual(badges(columns(closed)[0]), [["2"], ["2"]]);
});

test("kanban : redessiné quand un point change, une réponse arrive ou est transmise", () => {
  const p = backlogPage([item("a", "build")], { points: [ask("q1", { item: "a" })] });
  assert.equal(descendants(cardOf(p, "a"), "rp-status").length, 0);
  boardOf(p, { items: [item("a", "build")], points: [ask("q1", { item: "a", replies: [{ pos: 1, at: T, text: "bleu" }] })] });
  assert.equal(descendants(cardOf(p, "a"), "rp-status").length, 1);
  boardOf(p, { items: [item("a", "build")], points: [ask("q1", { item: "a", replies: [{ pos: 1, at: T, text: "bleu", forwardedAt: T }] })] });
  assert.match(texts(descendants(cardOf(p, "a"), "rp-status"))[0], /^transmise/);
});

// Les gestes de la page : ce que la page dit du journal (heures de Paris, hiver : UTC + 1).
const GNOW = Date.parse("2026-12-06T08:40:00Z"); // 9 h 40 à Paris
const gago = (s) => new Date(GNOW - s * 1000).toISOString();
const gfn = (name, ...args) => fns().get(name)(...args);
// Un chef à l'écoute des gestes ; over le change.
const hearing = (over = {}) => ({ listeningAt: gago(10), gesturesListeningAt: gago(10), ...over });
const gesture_ = (id, kind, over = {}) => ({ id, at: "2026-12-06T08:31:00Z", kind, item: "a", ...over });
const gboard = (chef, gestures = [], items = [item("a", "ready")]) => ({ chef, gestures, items, points: [], wakeQuietMs: 15000 });
const ready_ = (b, it = b.items[0]) => gfn("readyReason", it, b, GNOW);

// Les blocages : ce que la page dit de chaque épisode (9 h 40 à Paris, hiver : UTC + 1).
const SIT = "Carte a : personne n'agit";
const blk = (over = {}) => ({ id: 1, rule: "unattended", subject: "a", item: "a", situation: SIT, startedAt: gago(540), ...over });
// Un chef dont la vérification bat et qui écoute les blocages ; over le change.
const hearingBlockers = (over = {}) => hearing({ blockersCheckedAt: gago(20), blockersListeningAt: gago(10), ...over });
const bline = (bl, chef = hearingBlockers()) => gfn("blockerLine", bl, gboard(chef), GNOW);

test("blocage : chaque cas de la ligne, dans l'ordre", () => {
  assert.equal(bline(blk({ endedAt: gago(0), notifiedAt: gago(60) })), "réglé à 9 h 40 : " + SIT);
  assert.equal(bline(blk({ endedAt: gago(0) })), "");
  assert.equal(bline(blk({ notifiedAt: gago(480), handledAt: gago(420), note: "je m'en occupe" })), "vu par le chef à 9 h 33 : je m'en occupe");
  assert.equal(bline(blk({ notifiedAt: gago(480), handledAt: gago(420) })), "chef prévenu à 9 h 32 : " + SIT);
  assert.equal(bline(blk({ handledAt: gago(420) })), "chef prévenu à 9 h 33 : " + SIT);
  assert.equal(bline(blk(), hearingBlockers({ blockersCheckedAt: gago(540) })), SIT + ", vu à 9 h 31 : la vérification ne tourne plus");
  assert.equal(bline(blk(), hearingBlockers({ blockersCheckedAt: undefined })), SIT + " : la vérification ne tourne plus");
  assert.equal(bline(blk(), { blockersCheckedAt: gago(20) }), SIT + " : aucun chef pour le voir");
  assert.equal(bline(blk(), hearingBlockers({ blockersListeningAt: gago(100) })), SIT + " : le chef le verra à sa passe (h13, h43)");
  assert.equal(bline(blk({ notifiedAt: gago(60) })), SIT + " : le chef s'en occupe");
  assert.equal(bline(blk()), SIT + " depuis 9 h 31 : le chef sera prévenu");
});

test("blocage : l'ordre des cas : fermé avant traité, traité avant vérification arrêtée", () => {
  const stale = hearingBlockers({ blockersCheckedAt: gago(540) });
  assert.equal(bline(blk({ endedAt: gago(0), notifiedAt: gago(60), handledAt: gago(30) }), stale), "réglé à 9 h 40 : " + SIT);
  assert.equal(bline(blk({ handledAt: gago(420) }), stale), "chef prévenu à 9 h 33 : " + SIT);
  assert.equal(bline(blk(), hearingBlockers({ blockersCheckedAt: gago(540), listeningAt: gago(100), gesturesListeningAt: gago(100) })), SIT + ", vu à 9 h 31 : la vérification ne tourne plus");
});

test("blocage : un traitement en cours compte comme une écoute des blocages", () => {
  const chef = hearingBlockers({ blockersListeningAt: gago(100), handlingAt: gago(20), handlingUpto: 1 });
  assert.equal(bline(blk(), chef), SIT + " depuis 9 h 31 : le chef sera prévenu");
});

test("blocage : en retard 5 minutes après dueAt, le chef écoutant les blocages", () => {
  const late = (bl, chef = hearingBlockers()) => gfn("lateBlocker", bl, gboard(chef), GNOW);
  assert.equal(late(blk({ dueAt: gago(301) })), true);
  assert.equal(late(blk({ dueAt: gago(299) })), false);
  assert.equal(late(blk()), false, "sans dueAt");
  assert.equal(late(blk({ dueAt: gago(301), notifiedAt: gago(100) })), false);
  assert.equal(late(blk({ dueAt: gago(301), handledAt: gago(100) })), false);
  assert.equal(late(blk({ dueAt: gago(301), endedAt: gago(100) })), false);
  // Pendant un traitement : le chef ne bat plus, il n'est pas en retard.
  assert.equal(late(blk({ dueAt: gago(301) }), hearingBlockers({ handlingAt: gago(20), handlingUpto: 1 })), false);
  // Il n'écoute que les gestes.
  assert.equal(late(blk({ dueAt: gago(301) }), hearingBlockers({ blockersListeningAt: gago(100) })), false);
  assert.equal(late(blk({ dueAt: gago(301) }), hearing()), false);
  // Il vient de reprendre l'écoute : le retard se compte depuis là.
  assert.equal(late(blk({ dueAt: gago(901) }), hearingBlockers({ gesturesListeningSince: gago(100) })), false);
  assert.equal(late(blk({ dueAt: gago(901) }), hearingBlockers({ gesturesListeningSince: gago(400) })), true);
});

// Sur la page réelle, l'horloge est celle de la machine : les heures se comptent depuis maintenant.
const nowAgo = (s) => new Date(Date.now() - s * 1000).toISOString();
const liveChef = (over = {}) => ({ listeningAt: nowAgo(10), gesturesListeningAt: nowAgo(10), blockersCheckedAt: nowAgo(20), blockersListeningAt: nowAgo(10), ...over });
const kBlocks = (p, id) => texts(descendants(cardOf(p, id), "k-block"));

test("blocage : la ligne de règle 1 remplace « session arrêtée » sur la carte, « travaillée par » reste", () => {
  const p = backlogPage([item("a", "build", { assignee: "w" })], { chef: liveChef(), blockers: [blk({ startedAt: nowAgo(60) })] });
  pushContra(p, { a: [{ kind: "session-ended", text: "session arrêtée" }, { kind: "worked-by", text: "travaillée par x" }] });
  assert.deepEqual(texts(descendants(cardOf(p, "a"), "k-contra")), ["travaillée par x"]);
  assert.equal(kBlocks(p, "a").length, 1);
  assert.match(kBlocks(p, "a")[0], new RegExp("^" + SIT + " depuis .* : le chef sera prévenu$"));
});

test("blocage : un épisode réglé ne masque pas une contradiction toujours vraie", () => {
  const p = backlogPage([item("a", "build", { assignee: "w" })], { chef: liveChef(), blockers: [blk({ endedAt: nowAgo(30), notifiedAt: nowAgo(300) })] });
  pushContra(p, { a: [{ kind: "session-ended", text: "session arrêtée" }] });
  assert.deepEqual(texts(descendants(cardOf(p, "a"), "k-contra")), ["session arrêtée"]);
  assert.match(kBlocks(p, "a")[0], /^réglé à /);
});

test("blocage : la ligne a un style, l'alerte en retard est en rouge, et c'est un span (la carte est un bouton)", () => {
  const rule = html.match(/\n\.k-block \{([^}]*)\}/)[1];
  assert.match(rule, /display:\s*block/);
  assert.match(rule, /font-size:\s*12\.5px/);
  assert.match(html.match(/\n\.k-block\.k-late \{([^}]*)\}/)[1], /color:\s*var\(--err\)/);
  const p = backlogPage([item("a", "build")], { chef: liveChef(), blockers: [blk({ dueAt: nowAgo(400) })] });
  assert.equal(descendants(cardOf(p, "a"), "k-block")[0].tagName.toLowerCase(), "span");
});

test("blocage : sans épisode (ou fermé jamais rendu), « session arrêtée » reste", () => {
  for (const blockers of [[], [blk({ endedAt: nowAgo(30) })]]) {
    const p = backlogPage([item("a", "build", { assignee: "w" })], { chef: liveChef(), blockers });
    pushContra(p, { a: [{ kind: "session-ended", text: "session arrêtée" }] });
    assert.deepEqual(texts(descendants(cardOf(p, "a"), "k-contra")), ["session arrêtée"]);
    assert.equal(kBlocks(p, "a").length, 0);
  }
});

test("blocage : la ligne de règle 2 remplace « fusionnée, à passer À tester »", () => {
  const p = backlogPage([item("a", "review")], { chef: liveChef(), blockers: [blk({ rule: "prs-closed", situation: "Carte a : PR toutes fusionnées", startedAt: nowAgo(60) })] });
  pushContra(p, { a: [{ kind: "pr-merged", text: "fusionnée, à passer À tester" }, { kind: "all-merged", text: "toutes fusionnées" }, { kind: "all-closed", text: "toutes closes" }, { kind: "worked-by", text: "travaillée par x" }] });
  assert.deepEqual(texts(descendants(cardOf(p, "a"), "k-contra")), ["travaillée par x"]);
  assert.match(kBlocks(p, "a")[0], /^Carte a : PR toutes fusionnées depuis /);
});

test("blocage : un épisode d'une autre règle ne masque pas la contradiction", () => {
  const p = backlogPage([item("a", "build")], { chef: liveChef(), blockers: [blk({ rule: "prs-closed" })] });
  pushContra(p, { a: [{ kind: "session-ended", text: "session arrêtée" }] });
  assert.deepEqual(texts(descendants(cardOf(p, "a"), "k-contra")), ["session arrêtée"]);
});

test("blocage : règle 3 sans carte sur la carte de la session, règle 4 hors carte sous le point", () => {
  const board3 = { chef: liveChef(), blockers: [
    blk({ id: 3, rule: "session-waiting", subject: "w", item: undefined, situation: "w attend", startedAt: nowAgo(60) }),
    blk({ id: 4, rule: "point-untriaged", subject: "q1", item: undefined, situation: "q1 sans priorité", startedAt: nowAgo(60) }),
  ] };
  const p = backlogPage([item("r", "ready")], { ...board3, points: [ask("q1")] });
  const off = descendants(offcard(p), "k-block");
  assert.equal(off.length, 1);
  assert.match(off[0].textContent, /^q1 sans priorité depuis .* : le chef sera prévenu$/);
  const kinds = offcard(p).children.map((n) => (n.className || "").split(" ")[0]);
  assert.equal(kinds.indexOf("k-block"), kinds.indexOf("pt") + 1, "sous le point");

  const a = agent({ name: "w" });
  const c = joinedOf(p, served([a], { live: [entry({ sessionId: a.sessionId, line: "w", state: "run" })] }), [{ name: "w", state: "run", now: "x", updatedAt: nowAgo(60) }]).live[0];
  assert.match(texts(descendants(p.get("sessionCard")(c), "k-block"))[0], /^w attend depuis .* : le chef sera prévenu$/);
  const z = agent({ name: "z" });
  const other = joinedOf(p, served([z], { live: [entry({ sessionId: z.sessionId, line: "z", state: "run" })] }), [{ name: "z", state: "run", now: "x", updatedAt: nowAgo(60) }]).live[0];
  assert.equal(descendants(p.get("sessionCard")(other), "k-block").length, 0);
});

test("blocage : une ligne en retard prend l'alerte, pas pendant un traitement ni quand le chef n'écoute que les gestes", () => {
  const late = (chef) => {
    const p = backlogPage([item("a", "build")], { chef, blockers: [blk({ dueAt: nowAgo(400), startedAt: nowAgo(500) })] });
    return descendants(cardOf(p, "a"), "k-block")[0].className;
  };
  assert.equal(late(liveChef()), "k-block k-late");
  assert.equal(late(liveChef({ handlingAt: nowAgo(20), handlingUpto: 1 })), "k-block");
  assert.equal(late(liveChef({ blockersListeningAt: nowAgo(100) })), "k-block");
});

test("blocage : un battement de la vérification seul ne redessine pas le kanban, son passage au-delà de 3 minutes oui", () => {
  const send = (p, chef) => p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items: [item("a", "build")], chef }) });
  const p = backlogPage([item("a", "build")], { chef: liveChef({ blockersCheckedAt: nowAgo(30) }) });
  send(p, liveChef({ blockersCheckedAt: nowAgo(30) }));
  const before = cardOf(p, "a");
  send(p, liveChef({ blockersCheckedAt: nowAgo(20), blockersListeningAt: nowAgo(5) }));
  assert.equal(cardOf(p, "a"), before, "battement seul : même carte");
  send(p, liveChef({ blockersCheckedAt: nowAgo(200) }));
  assert.notEqual(cardOf(p, "a"), before, "au-delà de 3 minutes : redessinée");
});

test("blocage : le chef qui cesse d'écouter les blocages redessine la ligne", () => {
  const withBlocker = (chef) => ({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items: [item("a", "build")], blockers: [blk({ startedAt: nowAgo(60) })], chef });
  const p = backlogPage([item("a", "build")], withBlocker(liveChef()));
  assert.match(kBlocks(p, "a")[0], /le chef sera prévenu$/);
  p.board.on.board({ data: JSON.stringify(withBlocker(liveChef({ blockersListeningAt: nowAgo(100) }))) });
  assert.match(kBlocks(p, "a")[0], /le chef le verra à sa passe/);
});

test("prête : en pause", () => {
  for (const pause of ["start", "full"]) assert.equal(ready_(gboard(hearing({ pause }))), "en pause");
});

test("prête : limite de sessions atteinte, après la pause, avant tout geste", () => {
  const full = { sessionLimit: 3, sessionsActive: ["a", "b", "c", "d"] };
  assert.equal(ready_(gboard(hearing(full))), "limite atteinte (4/3 sessions)");
  assert.equal(ready_(gboard(hearing(full), [gesture_(1, "validate")])), "limite atteinte (4/3 sessions)");
  assert.equal(ready_(gboard({ ...full })), "limite atteinte (4/3 sessions)");
  assert.equal(ready_(gboard(hearing({ ...full, pause: "start" }))), "en pause");
  assert.match(ready_(gboard(hearing({ sessionLimit: 3, sessionsActive: ["a", "b"] }))), /prochain réveil/);
});

test("prête : le chef n'écoute pas", () => {
  assert.equal(ready_(gboard({})), "le chef n'écoute pas : dis-le-lui dans le chat");
  assert.equal(ready_(gboard({ listeningAt: gago(100), gesturesListeningAt: gago(100) })), "le chef n'écoute pas : dis-le-lui dans le chat");
});

test("prête : geste rendu → le chef la démarre", () => {
  const chef = hearing({ handlingAt: gago(20), handlingUpto: 1 });
  assert.equal(ready_(gboard(chef, [gesture_(1, "validate")])), "le chef la démarre");
});

test("prête : geste rendu, une carte la précède → après « … »", () => {
  const items = [item("a", "ready", { rank: 1 }), item("b", "ready", { rank: 2 })];
  const chef = hearing({ handlingAt: gago(20), handlingUpto: 2 });
  const b = gboard(chef, [gesture_(1, "validate", { item: "b" }), gesture_(2, "validate")], items);
  assert.equal(ready_(b, items[1]), "le chef la démarre, après « Carte a »");
  assert.equal(ready_(b, items[0]), "le chef la démarre");
});

test("prête : la carte qui précède n'est pas une carte en attente", () => {
  const items = [item("w", "ready", { rank: 1, waiting: "x" }), item("b", "ready", { rank: 2 })];
  const chef = hearing({ handlingAt: gago(20), handlingUpto: 1 });
  assert.equal(ready_(gboard(chef, [gesture_(1, "validate", { item: "b" })], items), items[1]), "le chef la démarre");
});

test("prête : geste non rendu → bientôt (ton geste de 9 h 31)", () => {
  assert.equal(ready_(gboard(hearing(), [gesture_(1, "validate")])), "le chef la démarre bientôt (ton geste de 9 h 31)");
});

test("prête : un geste traité ou d'une autre carte ne compte pas", () => {
  const done = gesture_(1, "validate", { handledAt: gago(60) });
  assert.match(ready_(gboard(hearing(), [done])), /prochain réveil/);
  assert.match(ready_(gboard(hearing(), [gesture_(1, "validate", { item: "z" })])), /prochain réveil/);
});

test("prête : sans geste → prochain réveil ou passe", () => {
  assert.equal(ready_(gboard(hearing())), "le chef la démarre à son prochain réveil ou à sa passe (h13, h43)");
});

test("prête : traitement de plus de 15 minutes sans battement → le chef n'écoute pas", () => {
  const chef = { handlingAt: gago(15 * 60 + 1), handlingUpto: 1 };
  assert.equal(ready_(gboard(chef, [gesture_(1, "validate")])), "le chef n'écoute pas : dis-le-lui dans le chat");
  const recent = { handlingAt: gago(14 * 60), handlingUpto: 1 };
  assert.equal(ready_(gboard(recent, [gesture_(1, "validate")])), "le chef la démarre");
});

test("prête : une carte qui n'est pas prête, ou en attente, n'a pas de ligne", () => {
  assert.equal(ready_(gboard(hearing(), [], [item("a", "build")])), "");
  assert.equal(ready_(gboard(hearing(), [], [item("a", "ready", { waiting: "x" })])), "");
});

// sent : une carte en construction dont le renvoi, par by, est le dernier passage en construction.
const sent = (id, by = "gabriel", over = {}) => item(id, "build", { note: "n", noteBy: by, noteSendback: true, noteAt: "2026-12-05T08:00:00Z", ...over });
const back_ = (b, it = sent("a")) => gfn("sendbackLine", it, b, GNOW);
const sb = (id = 1, over = {}) => gesture_(id, "sendback", over);

test("renvoi : Held → retenu", () => {
  assert.equal(back_(gboard(hearing(), [sb(1, { handledAt: gago(30), held: true })])), "renvoi retenu pendant la pause complète");
});

test("renvoi : pause complète et non traité → retenu", () => {
  assert.equal(back_(gboard(hearing({ pause: "full" }), [sb()])), "renvoi retenu pendant la pause complète");
});

test("renvoi : chef sourd aux gestes → à sa passe", () => {
  assert.equal(back_(gboard({ listeningAt: gago(10) }, [sb()])), "le chef prendra le renvoi à sa passe (h13, h43)");
});

test("renvoi : rendu → le chef s'en occupe", () => {
  assert.equal(back_(gboard(hearing({ handlingAt: gago(20), handlingUpto: 1 }), [sb()])), "le chef s'en occupe");
});

test("renvoi : non rendu → en attente depuis 9 h 31", () => {
  assert.equal(back_(gboard(hearing(), [sb()])), "renvoi en attente du chef depuis 9 h 31");
});

test("renvoi : traité → pris à 9 h 32", () => {
  assert.equal(back_(gboard(hearing(), [sb(1, { handledAt: "2026-12-06T08:32:10Z" })])), "renvoi pris par le chef à 9 h 32");
});

test("renvoi : nouvel état écrit après → plus de ligne", () => {
  const it = sent("a", "gabriel", { statusAt: "2026-12-06T08:35:00Z" });
  assert.equal(back_(gboard(hearing(), [sb(1, { handledAt: "2026-12-06T08:32:10Z" })]), it), "");
});

test("renvoi : le geste de plus grand id, et seulement pour une carte en construction", () => {
  const b = gboard(hearing(), [sb(1, { handledAt: "2026-12-06T08:32:10Z" }), sb(2, { at: "2026-12-06T08:38:00Z" })]);
  assert.equal(back_(b), "renvoi en attente du chef depuis 9 h 38");
  assert.equal(back_(b, item("a", "trial")), "");
  assert.equal(back_(gboard(hearing(), []), item("a", "build")), "");
});

const bandeau_ = (b) => gfn("pauseGestureLine", b, GNOW);
const pg = (id = 1, over = {}) => ({ id, at: "2026-12-05T22:10:00Z", kind: "pause", pauseFrom: "", pauseTo: "full", ...over });

test("bandeau : geste pause non rendu → pas encore pris (depuis 23:10, le format du bandeau)", () => {
  assert.equal(bandeau_(gboard(hearing({ pause: "full" }), [pg()])), "le chef n'a pas encore pris la pause (depuis hier 23:10)");
  assert.equal(bandeau_(gboard(hearing({ pause: "full" }), [pg(1, { at: "2026-12-06T08:10:00Z" })])), "le chef n'a pas encore pris la pause (depuis 09:10)");
});

test("bandeau : rendu → le chef prend la pause en compte", () => {
  assert.equal(bandeau_(gboard(hearing({ pause: "full", handlingAt: gago(20), handlingUpto: 1 }), [pg()])), "le chef prend la pause en compte");
});

test("bandeau : sourd aux gestes → à sa passe", () => {
  assert.equal(bandeau_(gboard({ pause: "full" }, [pg()])), "le chef prendra la pause à sa passe (h13, h43)");
});

test("bandeau : geste traité → texte d'avant", () => {
  assert.equal(bandeau_(gboard(hearing({ pause: "full" }), [pg(1, { handledAt: gago(30) })])), "");
  assert.equal(bandeau_(gboard(hearing({ pause: "full" }), [])), "");
  assert.equal(bandeau_(null), "");
});

test("bandeau : la ligne du geste s'ajoute au texte, seulement s'il n'est pas vide", () => {
  const b = gboard(hearing({ pause: "start", pauseAt: PAUSE_AT }), [pg(1, { at: PAUSE_AT, pauseTo: "start" })]);
  const p = frozenAt("2026-12-05T22:30:00Z", () => {
    const pageP = page([ok("[]")]);
    pageP.board.on.board({ data: JSON.stringify({ ...sampleBoard(), ...b }) });
    pageP.get("renderPause")(NIGHT);
    return pageP;
  });
  const text = p.byId["board-pause"].textContent;
  assert.match(text, /^Pause démarrage depuis 23:10 : le chef ne démarre aucune carte\./);
  assert.match(text, /le chef n'a pas encore pris la pause \(depuis 23:10\)$/);
  // Sur sa propre ligne : un enfant du bandeau avec sa classe, sans tiret, et la règle qui le dit.
  const line = p.byId["board-pause"].children[1];
  assert.ok(line.className.includes("pause-gesture"));
  assert.equal(line.textContent, "le chef n'a pas encore pris la pause (depuis 23:10)");
  assert.match(html, /\.pause-banner > span\.pause-gesture \{[^}]*flex: 1 1 100%/);
  const normal = frozenAt("2026-12-05T22:30:00Z", () => {
    const pageP = page([ok("[]")]);
    pageP.board.on.board({ data: JSON.stringify({ ...sampleBoard(), ...gboard(hearing(), [pg(1, { at: PAUSE_AT, pauseTo: "" })]) }) });
    pageP.get("renderPause")(NIGHT);
    return pageP;
  });
  assert.equal(normal.byId["board-pause"].textContent, "");
});

const lateG = (g, b) => gfn("lateGesture", g, b, GNOW);
const lateR = (r, b) => gfn("lateReply", r, b, GNOW);
// Le calme de la dernière écriture de la page est fini depuis `s` secondes à GNOW.
const quietEnded = (s, over = {}) => hearing({ pageWriteAt: gago(15 + s), ...over });

test("retard : pendant un traitement, aucune alerte de geste ni de réponse", () => {
  const chef = quietEnded(3600, { handlingAt: gago(60), handlingUpto: 0 });
  assert.equal(lateG(gesture_(1, "validate"), gboard(chef)), false);
  assert.equal(lateR({ at: gago(7200) }, gboard(chef)), false);
});

test("retard : écoute, calme fini il y a 5 min 1 s → alerte", () => {
  assert.equal(lateG(gesture_(1, "validate"), gboard(quietEnded(301))), true);
  assert.equal(lateG(gesture_(1, "validate"), gboard(quietEnded(299))), false);
  assert.equal(lateR({ at: gago(400) }, gboard(quietEnded(301))), true);
});

test("retard : calme fini il y a 6 min mais wait board relancée il y a 4 min → pas d'alerte", () => {
  const chef = quietEnded(360, { gesturesListeningSince: gago(240) });
  assert.equal(lateG(gesture_(1, "validate"), gboard(chef)), false);
  assert.equal(lateR({ at: gago(400) }, gboard(chef)), false);
  assert.equal(lateG(gesture_(1, "validate"), gboard({ ...chef, gesturesListeningSince: gago(301) })), true);
});

test("retard : un geste traité n'est jamais en retard, une réponse transmise non plus", () => {
  assert.equal(lateG(gesture_(1, "validate", { handledAt: gago(10) }), gboard(quietEnded(3600))), false);
  assert.equal(lateR({ at: gago(7200), forwardedAt: gago(10) }, gboard(quietEnded(3600))), false);
});

test("retard : sourd aux gestes → pas d'alerte de geste, réponse mesurée depuis son heure", () => {
  const chef = { listeningAt: gago(10), pageWriteAt: gago(3600) };
  assert.equal(lateG(gesture_(1, "validate"), gboard(chef)), false);
  assert.equal(lateR({ at: gago(301) }, gboard(chef)), true);
  assert.equal(lateR({ at: gago(299) }, gboard(chef)), false);
});

test("redessin : hearsGestures qui bascule après 90 s sans battement change lateKey", () => {
  const p = frozenAt("2026-12-06T08:40:00Z", () => backlogPage([item("a", "ready")], { chef: hearing({ listeningAt: gago(0), gesturesListeningAt: gago(0) }) }));
  const before = p.get("lateKey")();
  p.setClock("2026-12-06T08:41:31Z");
  assert.notEqual(p.get("lateKey")(), before);
});

test("redessin : handlingOn qui bascule après 15 minutes change lateKey", () => {
  const p = frozenAt("2026-12-06T08:40:00Z", () => backlogPage([item("a", "ready")], { chef: { handlingAt: gago(0), handlingUpto: 1 } }));
  const before = p.get("lateKey")();
  p.setClock("2026-12-06T08:55:01Z");
  assert.notEqual(p.get("lateKey")(), before);
});

test("redessin : un battement des gestes seul ne reconstruit pas le tableau", () => {
  const p = frozenAt("2026-12-06T08:40:00Z", () => backlogPage([item("a", "ready")], { chef: hearing() }));
  const area = descendants(p.byId["backlog-body"], "kcard")[0];
  p.setClock("2026-12-06T08:40:30Z");
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }, { id: "kobo", title: "Liseuse" }], items: [item("a", "ready")], chef: hearing({ gesturesListeningAt: gago(-20), listeningAt: gago(-20) }) }) });
  assert.equal(descendants(p.byId["backlog-body"], "kcard")[0], area);
});

test("carte : la ligne de la carte prête et du renvoi s'affiche, en alerte quand le geste est en retard", () => {
  const items = [item("a", "ready"), sent("c", "gabriel", { rank: 2 })];
  const b = { items, wakeQuietMs: 15000, chef: quietEnded(301), gestures: [gesture_(1, "validate"), gesture_(2, "sendback", { item: "c" })] };
  const p = frozenAt("2026-12-06T08:40:00Z", () => backlogPage(items, b));
  const why = (id) => descendants(cardOf(p, id), "k-why");
  assert.deepEqual(texts(why("a")), ["le chef la démarre bientôt (ton geste de 9 h 31)"]);
  assert.deepEqual(texts(why("c")), ["renvoi en attente du chef depuis 9 h 31"]);
  assert.ok(why("a")[0].className.includes("k-late"));
  assert.ok(why("c")[0].className.includes("k-late"));
});

// Les battements dans le futur gardent le chef « à l'écoute » (listeningAt) : seule la bascule testée
// change lateKey, sans que chefDeaf bascule en même temps.
const lateKeyAfter = (chef, from, to) => {
  const p = frozenAt(from, () => backlogPage([item("a", "ready")], { chef }));
  const before = p.get("lateKey")();
  p.setClock(to);
  return [before, p.get("lateKey")()];
};

test("redessin : hearsGestures seul change lateKey, listeningAt restant frais", () => {
  const [before, after] = lateKeyAfter({ listeningAt: "2026-12-06T08:42:00Z", gesturesListeningAt: "2026-12-06T08:40:00Z" }, "2026-12-06T08:40:00Z", "2026-12-06T08:41:31Z");
  assert.notEqual(before, after);
  assert.doesNotMatch(before + after, /sourd;/);
});

test("redessin : handlingOn seul change lateKey, les deux battements restant frais", () => {
  const beat = "2026-12-06T08:56:00Z";
  const [before, after] = lateKeyAfter({ listeningAt: beat, gesturesListeningAt: beat, handlingAt: "2026-12-06T08:40:00Z", handlingUpto: 1 }, "2026-12-06T08:40:00Z", "2026-12-06T08:55:01Z");
  assert.notEqual(before, after);
  assert.doesNotMatch(before + after, /sourd;/);
  assert.match(before, /traite;/);
  assert.doesNotMatch(after, /traite;/);
});

test("carte prête : en pause avec un geste en retard, la ligne dit lequel sans passer en alerte", () => {
  const items = [item("a", "ready")];
  const b = { items, wakeQuietMs: 15000, chef: quietEnded(301, { pause: "start" }), gestures: [gesture_(1, "validate")] };
  const p = frozenAt("2026-12-06T08:40:00Z", () => backlogPage(items, b));
  const why = descendants(cardOf(p, "a"), "k-why");
  assert.deepEqual(texts(why), ["en pause — ton geste de 9 h 31 n'est pas encore pris"]);
  assert.ok(!why[0].className.includes("k-late"));
});

test("carte prête : en pause sans geste en retard, la ligne reste « en pause »", () => {
  const items = [item("a", "ready")];
  const b = { items, wakeQuietMs: 15000, chef: quietEnded(299, { pause: "start" }), gestures: [gesture_(1, "validate")] };
  const p = frozenAt("2026-12-06T08:40:00Z", () => backlogPage(items, b));
  assert.deepEqual(texts(descendants(cardOf(p, "a"), "k-why")), ["en pause"]);
});

test("renvoi en pause démarrage en retard → k-late", () => {
  const items = [sent("c", "gabriel", { rank: 2 })];
  const b = { items, wakeQuietMs: 15000, chef: quietEnded(301, { pause: "start" }), gestures: [gesture_(2, "sendback", { item: "c" })] };
  const p = frozenAt("2026-12-06T08:40:00Z", () => backlogPage(items, b));
  const why = descendants(cardOf(p, "c"), "k-why");
  assert.deepEqual(texts(why), ["renvoi en attente du chef depuis 9 h 31"]);
  assert.ok(why[0].className.includes("k-late"));
});

test("carte : la note dit de qui elle est", () => {
  const at = { noteAt: "2026-12-05T08:00:00Z" };
  const items = [
    item("a", "trial", { note: "Sur la page", noteBy: "chef", ...at }),
    sent("b", "gabriel", { rank: 2, note: "envoyé depuis la page" }),
    sent("c", "chef", { rank: 3, note: "le bouton déborde" }),
    sent("d", "worker-a", { rank: 4, note: "vu dans la session" }),
    item("e", "ready", { rank: 5, note: "pas pour tout de suite", noteBy: "gabriel", ...at }),
    item("f", "build", { rank: 6, note: "reprise", noteBy: "worker-a", ...at }),
    item("g", "build", { rank: 7, note: "x", noteBy: "chef", ...at }),
    item("h", "build", { rank: 8, note: "d'avant" }),
  ];
  const p = backlogPage(items, { items, chef: {}, gestures: [] });
  const label = (id) => descendants(cardOf(p, id), "k-note")[0].textContent;
  assert.equal(label("a"), "À tester : Sur la page");
  assert.equal(label("b"), "Ta note : envoyé depuis la page");
  assert.equal(label("c"), "Ton retour (chat, relayé par le chef) : le bouton déborde");
  assert.equal(label("d"), "Ton retour (relayé par worker-a) : vu dans la session");
  assert.equal(label("e"), "Ta note : pas pour tout de suite");
  assert.equal(label("f"), "Note de worker-a : reprise");
  assert.equal(label("g"), "Note du chef : x");
  assert.equal(label("h"), "Note du chef : d'avant");
});

// Reproducteur : le tableau ne garde les gestes traités qu'une heure ; la note d'un renvoi de
// Gabriel doit rester la sienne, et sur la face, au-delà.
test("carte : un renvoi de Gabriel dont le geste a quitté le tableau garde « Ta note », sur la face", () => {
  const items = [sent("b", "gabriel", { note: "envoyé depuis la page", stateAt: "2026-12-05T08:00:00Z", status: "je reprends", statusAt: "2026-12-05T09:00:00Z" })];
  const p = backlogPage(items, { items, chef: {}, gestures: [] });
  assert.deepEqual(texts(descendants(cardOf(p, "b"), "k-note")), ["Ta note : envoyé depuis la page"]);
});

// Reproducteur : repassée en construction par la relecture, la carte n'est plus un renvoi en cours,
// même quand le geste est encore dans le tableau.
test("carte : un renvoi qui n'est plus le dernier passage en construction quitte la face", () => {
  const items = [sent("b", "gabriel", { note: "envoyé depuis la page", noteAt: "2026-12-06T08:00:00Z", stateAt: "2026-12-06T08:20:00Z", status: "relue, je corrige", statusAt: "2026-12-06T08:25:00Z" })];
  const b = { items, wakeQuietMs: 15000, chef: hearing(), gestures: [gesture_(1, "sendback", { item: "b", at: "2026-12-06T08:00:00Z", handledAt: "2026-12-06T08:30:00Z" })] };
  const p = frozenAt("2026-12-06T08:40:00Z", () => backlogPage(items, b));
  const card = cardOf(p, "b");
  assert.deepEqual(texts(descendants(card, "k-why")), []);
  assert.deepEqual(texts(descendants(card, "k-note")), []);
  assert.ok(texts(descendants(card, "k-head")).includes("Ta note"));
});

test("renvoi relayé : la ligne dit qui et quand, jamais en alerte", () => {
  const at = { noteAt: "2026-12-06T08:31:00Z", stateAt: "2026-12-06T08:31:00Z" };
  assert.equal(back_(gboard(hearing(), []), sent("a", "chef", at)), "renvoyée par le chef à 9 h 31");
  assert.equal(back_(gboard(hearing(), []), sent("a", "worker-a", at)), "renvoyée par worker-a à 9 h 31");
  assert.equal(back_(gboard(hearing(), []), sent("a", "chef", { ...at, statusAt: "2026-12-06T08:35:00Z" })), "");
  assert.equal(back_(gboard(hearing(), []), sent("a", "chef", { ...at, stateAt: "2026-12-06T08:33:00Z" })), "");
  const items = [sent("c", "chef", at)];
  const p = frozenAt("2026-12-06T08:40:00Z", () => backlogPage(items, { items, wakeQuietMs: 15000, chef: hearing(), gestures: [] }));
  const why = descendants(cardOf(p, "c"), "k-why");
  assert.deepEqual(texts(why), ["renvoyée par le chef à 9 h 31"]);
  assert.ok(!why[0].className.includes("k-late"));
});

test("renvoi relayé en pause complète : retenu pour le chef, pas pour la session", () => {
  const at = { noteAt: "2026-12-06T08:31:00Z", stateAt: "2026-12-06T08:31:00Z" };
  const full = gboard(hearing({ pause: "full" }), []);
  assert.equal(back_(full, sent("a", "chef", at)), "renvoyée par le chef à 9 h 31, retenue pendant la pause complète");
  assert.equal(back_(full, sent("a", "worker-a", at)), "renvoyée par worker-a à 9 h 31");
});

test("renvoi : une carte sans les champs de la note n'a ni ligne de renvoi ni « Ta note »", () => {
  const items = [item("c", "build", { note: "d'avant" })];
  const b = { items, wakeQuietMs: 15000, chef: hearing(), gestures: [gesture_(1, "sendback", { item: "c" })] };
  const p = frozenAt("2026-12-06T08:40:00Z", () => backlogPage(items, b));
  assert.deepEqual(texts(descendants(cardOf(p, "c"), "k-why")), []);
  assert.deepEqual(texts(descendants(cardOf(p, "c"), "k-note")), ["Note du chef : d'avant"]);
});

test("carte : la note du chef cède la face à un état écrit après elle, et reste dans le Détail", () => {
  const items = [
    item("a", "trial", { note: "Sur la page", status: "À tester : fait", stateAt: "2026-12-06T10:00:00Z", statusAt: "2026-12-06T11:00:00Z" }),
    item("b", "trial", { rank: 2, note: "Sur la page", status: "ancien", stateAt: "2026-12-06T10:00:00Z", statusAt: "2026-12-06T09:00:00Z" }),
  ];
  const p = backlogPage(items, { items, chef: {}, gestures: [] });
  assert.equal(descendants(cardOf(p, "a"), "k-note").length, 0);
  assert.equal(descendants(cardOf(p, "a"), "k-detailnote")[0].textContent, "Sur la page");
  assert.equal(descendants(cardOf(p, "b"), "k-note").length, 1);
});

// Limite de sessions en cours
const limitBox = (p) => p.byId["board-limit"];
const limitCount = (p) => descendants(limitBox(p), "limit-count")[0];
const limitBtns = (p) => descendants(limitBox(p), "limit-btn");

test("limite : « n/limite sessions », les sessions comptées en infobulle", async () => {
  const p = await pausedBoard({ sessionLimit: 3, sessionsActive: ["impl-a", "impl-b"] });
  assert.equal(limitCount(p).textContent, "2/3 sessions");
  assert.equal(limitCount(p).attrs.title, "impl-a, impl-b");
  assert.doesNotMatch(limitBox(p).className, /at-limit/);
  assert.doesNotMatch(colHead(columns(p)[1]), /limite atteinte/);
});

test("limite : sans valeur du serveur, le défaut 3 et aucune session", async () => {
  const p = await pausedBoard({});
  assert.equal(limitCount(p).textContent, "0/3 sessions");
  assert.equal(limitCount(p).attrs.title, "aucune session en cours");
});

test("limite : atteinte, le compteur du haut et la carte prête le disent, pas l'en-tête de « Prêt »", async () => {
  const p = await pausedBoard({ sessionLimit: 3, sessionsActive: ["a", "b", "c"] });
  assert.match(limitBox(p).className, /at-limit/);
  assert.doesNotMatch(colHead(columns(p)[1]), /limite/);
  assert.deepEqual(texts(descendants(cardOf(p, "r1"), "k-why")), ["limite atteinte (3/3 sessions)"]);
});

test("limite : en pause, « Prêt » dit la pause", async () => {
  const p = await pausedBoard({ pause: "start", pauseAt: PAUSE_AT, sessionLimit: 3, sessionsActive: ["a", "b", "c"] });
  assert.match(colHead(columns(p)[1]), /en pause/);
  assert.doesNotMatch(colHead(columns(p)[1]), /limite/);
});

test("limite : − et + postent la limite voisine", async () => {
  const p = await pausedBoard({ sessionLimit: 3, sessionsActive: [] });
  assert.deepEqual(plain(limitBtns(p).map((b) => b.attrs["aria-label"])), ["Baisser la limite de sessions", "Monter la limite de sessions"]);
  limitBtns(p)[1].listeners.click();
  await p.tick();
  limitBtns(p)[0].listeners.click();
  await p.tick();
  assert.deepEqual(plain(p.posts.map((x) => [x.url, x.body])), [["/api/board/session-limit", { limit: 4 }], ["/api/board/session-limit", { limit: 2 }]]);
});

test("limite : aux bornes, le bouton est aria-disabled et ne poste rien", async () => {
  for (const [limit, i] of [[1, 0], [20, 1]]) {
    const p = await pausedBoard({ sessionLimit: limit, sessionsActive: [] });
    const btn = limitBtns(p)[i];
    assert.equal(btn.attrs["aria-disabled"], "true");
    btn.listeners.click();
    await p.tick();
    assert.equal(p.posts.length, 0);
  }
});

test("limite : un refus du serveur reste affiché à côté du compteur", async () => {
  const p = await pausedBoard({ sessionLimit: 3, sessionsActive: [] });
  p.replies.push({ status: 400, body: JSON.stringify({ error: "limite hors bornes" }) });
  limitBtns(p)[1].listeners.click();
  await p.tick();
  assert.match(limitBox(p).textContent, /limite hors bornes/);
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [], items: [], chef: { checkedAt: CHECKED, sessionLimit: 5, sessionsActive: [] }, readAt: "2026-12-05T12:02:00Z" }) });
  p.get("renderBoard")(NIGHT);
  assert.doesNotMatch(limitBox(p).textContent, /limite hors bornes/);
  assert.equal(limitCount(p).textContent, "0/5 sessions");
});

test("en-tête : les contrôles partagent la classe ctl", () => {
  for (const id of ["board-pause-select", "board-limit", "backlog-project", "backlog-new-project"]) {
    assert.match(html, new RegExp(`id="${id}"[^>]*class="[^"]*\\bctl\\b`), id);
  }
  // Le JS réécrit la classe de la limite : elle garde ctl.
  assert.match(script, /box\.className = "limit-ctl ctl/);
});

test("en-tête : ctl a la hauteur, la bordure et le rayon communs", () => {
  assert.match(html.match(/\n:root \{([^}]*)\}/)[1], /--ctl-h:\s*36px/);
  const rule = html.match(/\n\.ctl \{([^}]*)\}/)[1];
  assert.match(rule, /min-height:\s*var\(--ctl-h\)/);
  assert.match(rule, /border:\s*1px solid var\(--line\)/);
  assert.match(rule, /border-radius:\s*10px/);
  assert.match(rule, /box-sizing:\s*border-box/);
});

test("en-tête : le sélecteur de projet n'a pas la flèche du système", () => {
  const rule = html.match(/\n#backlog-project \{([^}]*)\}/)[1];
  assert.match(rule, /appearance:\s*none/);
  assert.doesNotMatch(rule, /url\(/);
});

test("en-tête : « Nouveau projet » est un bouton « + »", async () => {
  assert.match(html, /<button id="backlog-new-project"[^>]*aria-label="Nouveau projet"[^>]*title="Nouveau projet"[^>]*>\+<\/button>/);
  const p = backlogPage([item("v", "validate")]);
  assert.equal(p.byId["backlog-new-project"].attrs["aria-expanded"], "false");
  await click(p, p.byId["backlog-new-project"]);
  assert.equal(p.byId["backlog-new-project"].attrs["aria-expanded"], "true");
  assert.equal(p.doc.activeElement, descendants(p.byId["backlog-body"], "k-np-id")[0]);
});

// Points dans le kanban
const pointsOf = (n) => texts(descendants(n, "k-pts"));
const foldOf = (col) => descendants(col, "k-fold")[0];
const colOf = (p, state) => columns(p).find((c) => c.className.includes(state));

test("plis : le groupe « En attente » replié dit ses points sans réponse", () => {
  const items = [waitingNew("w1", { rank: 1 }), waitingNew("w2", { rank: 2 })];
  const points = [
    ask("a", { item: "w1" }), ask("b", { item: "w1" }), ask("c", { item: "w2", replies: [{ pos: 1, at: T, text: "bleu" }] }),
  ];
  const p = backlogPage(items, { points });
  assert.deepEqual(pointsOf(foldOf(colOf(p, "ready"))), ["2 points"]);
  // Après la pastille « nouvelles ».
  assert.deepEqual(foldOf(colOf(p, "ready")).children.map((c) => c.className).filter(Boolean), ["k-new", "k-pts"]);
  const open = backlogPage(items, { points }, "#backlog", false, { storage: { kanban_waiting_open: '{"ready":true}' } });
  assert.equal(descendants(foldOf(colOf(open, "ready")), "k-pts").length, 0);
});

test("plis : un projet replié dit, dans chaque colonne, les points de ses cartes cachées", () => {
  const items = [item("r", "ready"), item("d", "build", { rank: 2 })];
  const points = [ask("a", { item: "r" })];
  const p = backlogPage(items, { points }, "#backlog", false, { storage: { kanban_projects_closed: '{"web":true}' } });
  const head = (state) => descendants(colOf(p, state), "k-pfold")[0];
  assert.deepEqual(pointsOf(head("ready")), ["1 point"]);
  assert.equal(descendants(head("doing"), "k-pts").length, 0);
  // Projet déplié : la carte porte son point, le pli n'a rien à dire.
  const open = backlogPage(items, { points });
  for (const h of descendants(open.byId["backlog-body"], "k-pfold")) assert.equal(descendants(h, "k-pts").length, 0);
});

test("plis : un point fermé ou répondu ne compte pas sur le pli", () => {
  const items = [item("r", "ready")];
  const points = [ask("a", { item: "r", open: false }), ask("b", { item: "r", replies: [{ pos: 1, at: T, text: "bleu" }] })];
  const p = backlogPage(items, { points }, "#backlog", false, { storage: { kanban_projects_closed: '{"web":true}' } });
  assert.equal(descendants(colOf(p, "ready"), "k-pts").length, 0);
});

const offcard = (p) => descendants(p.byId["backlog-body"], "offcard")[0];
const bodyKids = (p) => p.byId["backlog-body"].children.map((c) => c.className.split(" ")[0]);

test("hors carte : un point sans carte ou sur une carte inconnue s'affiche au-dessus du kanban", () => {
  const points = [
    ask("sans", { priority: 3 }), ask("inconnue", { item: "nulle-part", priority: 1 }), ask("connue", { item: "r" }),
  ];
  const p = backlogPage([item("r", "ready")], { points });
  const block = offcard(p);
  assert.equal(block.id, "offcard");
  assert.equal(block.children[0].textContent, "Hors carte");
  assert.deepEqual(descendants(block, "pt").map((pt) => descendants(pt, "prio")[0].textContent), ["P1", "P3"]);
  assert.deepEqual(bodyKids(p), ["offcard", "kanban"]);
});

test("hors carte : absent sans point hors carte", () => {
  const p = backlogPage([item("r", "ready")], { points: [ask("a", { item: "r" }), ask("fermé", { open: false })] });
  assert.equal(offcard(p), undefined);
});

test("hors carte : affiché quel que soit le projet choisi", () => {
  const p = backlogPage([item("r", "ready")], { points: [ask("libre")] });
  p.byId["backlog-project"].value = "web";
  p.byId["backlog-project"].listeners.change();
  assert.ok(offcard(p));
});

test("hors carte : le formulaire « Nouveau projet » vient après le bloc", async () => {
  const p = backlogPage([item("r", "ready")], { points: [ask("libre")] });
  await click(p, p.byId["backlog-new-project"]);
  assert.deepEqual(bodyKids(p), ["offcard", "k-newproj", "kanban"]);
});

test("hors carte : une réponse en cours garde le focus et le curseur quand un tableau arrive", () => {
  const p = backlogPage([item("r", "ready")], { points: [ask("libre")] });
  const area = descendants(offcard(p), "rp-text")[0];
  area.value = "bleu ciel";
  area.listeners.input();
  area.focus();
  area.setSelectionRange(3, 5);
  boardOf(p, { items: [item("r", "ready")], points: [ask("libre"), ask("autre", { title: "Autre ?" })] });
  const again = descendants(offcard(p), "rp-text")[0];
  assert.notEqual(again, area);
  assert.equal(again.value, "bleu ciel");
  assert.equal(p.doc.activeElement, again);
  assert.deepEqual([again.selectionStart, again.selectionEnd], [3, 5]);
});

test("hors carte : le bloc se redessine quand un point change", () => {
  const p = backlogPage([item("r", "ready")], { points: [ask("libre")] });
  assert.equal(descendants(offcard(p), "pt").length, 1);
  boardOf(p, { items: [item("r", "ready")], points: [ask("libre", { open: false })] });
  assert.equal(offcard(p), undefined);
  boardOf(p, { items: [item("r", "ready")], points: [ask("libre", { open: false }), ask("neuf")] });
  assert.equal(descendants(offcard(p), "pt").length, 1);
});

test("hors carte : un point sur une carte écartée y figure", () => {
  const p = backlogPage([item("r", "ready")], { points: [ask("a", { item: "ecartee" })] });
  assert.equal(descendants(offcard(p), "pt").length, 1);
});

test("hors carte : borné à 40vh avec défilement", () => {
  const rule = html.match(/\n\.offcard \{([^}]*)\}/)[1];
  assert.match(rule, /max-height:\s*40vh/);
  assert.match(rule, /overflow-y:\s*auto/);
});

test("autres projets : le lien compte les points des autres projets et remet « Tous les projets »", async () => {
  const items = [item("w", "ready"), item("c1", "ready", { project: "kobo", rank: 2 }), item("c2", "build", { project: "kobo" })];
  const points = [ask("a", { item: "c1" }), ask("b", { item: "c2" }), ask("c", { item: "w" }), ask("libre")];
  const p = backlogPage(items, { points });
  const link = p.byId["backlog-elsewhere"];
  assert.equal(link.hidden, true);
  p.byId["backlog-project"].value = "web";
  p.byId["backlog-project"].listeners.change();
  assert.equal(link.textContent, "2 dans d'autres projets");
  assert.equal(link.hidden, false);
  link.focus();
  await click(p, link);
  assert.equal(p.byId["backlog-project"].value, "");
  assert.equal(link.hidden, true);
  assert.equal(p.doc.activeElement, p.byId["backlog-project"]);
});

test("autres projets : le lien ne compte pas un point déjà répondu", () => {
  const items = [item("w", "ready"), item("c1", "ready", { project: "kobo", rank: 2 }), item("c2", "build", { project: "kobo" })];
  const points = [ask("a", { item: "c1" }), ask("b", { item: "c2", replies: [{ pos: 1, text: "ok", at: "2026-12-05T09:30:00Z" }] })];
  const p = backlogPage(items, { points });
  p.byId["backlog-project"].value = "web";
  p.byId["backlog-project"].listeners.change();
  assert.equal(p.byId["backlog-elsewhere"].textContent, "1 dans d'autres projets");
});

test("autres projets : un seul se dit au singulier ; caché sans point ailleurs", () => {
  const items = [item("w", "ready"), item("c1", "ready", { project: "kobo", rank: 2 })];
  const p = backlogPage(items, { points: [ask("a", { item: "c1" })] });
  p.byId["backlog-project"].value = "web";
  p.byId["backlog-project"].listeners.change();
  assert.equal(p.byId["backlog-elsewhere"].textContent, "1 dans d'autres projets");
  boardOf(p, { items, points: [ask("a", { item: "c1", open: false })] });
  assert.equal(p.byId["backlog-elsewhere"].hidden, true);
});

test("autres projets : un tableau qui cache le lien sous le focus rend le focus au sélecteur", () => {
  const items = [item("w", "ready"), item("c1", "ready", { project: "kobo", rank: 2 })];
  const p = backlogPage(items, { points: [ask("a", { item: "c1" })] });
  p.byId["backlog-project"].value = "web";
  p.byId["backlog-project"].listeners.change();
  p.byId["backlog-elsewhere"].focus();
  boardOf(p, { items, points: [ask("a", { item: "c1", open: false })], projects: [{ id: "web", title: "Vue web" }, { id: "kobo", title: "Liseuse" }] });
  assert.equal(p.byId["backlog-elsewhere"].hidden, true);
  assert.equal(p.doc.activeElement, p.byId["backlog-project"]);
});

test("en-tête : un conteneur de contrôle encore vide ne montre pas sa bordure", () => {
  assert.match(html, /\n\.ctl:empty \{\s*display:\s*none/);
});

// Bandeau et tiroir
const LONG_WORD = "Mon contexte est long : je propose de passer la main à un chef frais, dis-moi oui dans le chat.";
const stripOf = (p, cls) => descendants(p.byId.strip, cls);
const withWord = (extra = {}) => ({ chef: { word: LONG_WORD, wordAt: "2026-12-05T13:52:00Z", checkedAt: CHECKED }, ...extra });
const res = (id, extra = {}) => ({ id, name: "Ressource " + id, ...extra });
const wire = (p) => { for (const id of ["drawer-tabs", "drawer-body", "drawer-close"]) p.byId.drawer.append(p.get("$")(id)); };
const drawerPage = (extra = {}, ...rest) => {
  const p = backlogPage([item("a", "ready")], withWord({ rules: [], notes: [{ id: "n1", title: "N1", text: "t" }, { id: "n2", title: "N2" }, { id: "n3", title: "N3" }], frictions: [], resources: [], ...extra }), ...rest);
  wire(p);
  return p;
};
const detailsIn = (n) => [n, ...(n.children || []).flatMap(detailsIn)].filter((x) => x.tagName === "details");
const tabBtn = (p, label) => p.byId["drawer-tabs"].children.find((b) => b.textContent === label);

test("bandeau : mot du chef à gauche, coupé, entier au survol", () => {
  const p = backlogPage([item("a", "ready")], withWord());
  const [w] = stripOf(p, "strip-word");
  assert.equal(w.attrs.title, LONG_WORD);
  assert.match(w.textContent, /le chef, \d\d:\d\d$/);
  const rule = html.match(/\n\.strip-word \{([^}]*)\}/)[1];
  assert.match(rule, /text-overflow:\s*ellipsis/);
  assert.match(rule, /white-space:\s*nowrap/);
});

test("bandeau : une ressource prise donne son nom et son détenteur ; deux se résument", () => {
  const h = p => p.get("heldLabel");
  const p = backlogPage([item("a", "ready")], withWord({ resources: [] }));
  assert.equal(h(p)([]), "");
  assert.equal(h(p)([{ id: "x", name: "Libre" }]), "");
  assert.equal(h(p)([{ id: "s", name: "Stack reader-hub locale", holder: "xteink-build" }, { id: "l" }]), "Stack reader-hub locale · xteink-build");
  assert.equal(h(p)([1, 2, 3].map((i) => ({ id: "r" + i, holder: "h" }))), "3 ressources prises");
  assert.equal(stripOf(p, "strip-held").length, 0);
  boardOf(p, { items: [item("a", "ready")], ...withWord({ resources: [{ id: "s", name: "Stack", holder: "xteink-build" }] }) });
  assert.deepEqual(texts(stripOf(p, "strip-held")), ["Stack · xteink-build"]);
});

test("bandeau : un bouton par liste non vide, Rappels sans nombre", () => {
  const p = backlogPage([item("a", "ready")], withWord());
  const b = { chef: { reminders: "- a\n- b" }, rules: [], notes: [1, 2, 3].map((i) => ({ id: "n" + i })), frictions: [{ id: "f" }] };
  assert.deepEqual(plain(p.get("stripButtons")(b)), [["reminders", "Rappels"], ["notes", "Notes 3"], ["frictions", "Frictions 1"]]);
});

test("bandeau : absent sans mot, sans ressource prise et sans liste", () => {
  const p = backlogPage([item("a", "ready")], { chef: { checkedAt: CHECKED }, rules: [], notes: [], frictions: [], resources: [{ id: "r", name: "Libre" }] });
  assert.equal(p.byId.strip.hidden, true);
  boardOf(p, { items: [item("a", "ready")], ...withWord(), rules: [], notes: [], frictions: [] });
  assert.equal(p.byId.strip.hidden, false);
});

test("bandeau : seuil de deux lignes", () => {
  const p = backlogPage([item("a", "ready")], withWord());
  const w = p.get("stripWraps");
  assert.equal(w(900, 600, true), false);
  assert.equal(w(780, 600, true), true);
  assert.equal(w(500, 600, false), false);
});

test("bandeau : le focus reste sur son bouton quand un tableau arrive", () => {
  const p = drawerPage();
  const notes = stripOf(p, "strip-btn").find((b) => b.textContent === "Notes 3");
  assert.equal(notes.dataset.field, "strip:notes");
  notes.focus();
  boardOf(p, { items: [item("a", "ready")], ...withWord(), notes: [1, 2, 3, 4].map((i) => ({ id: "n" + i, title: "N" + i })), rules: [], frictions: [], resources: [] });
  const again = stripOf(p, "strip-btn").find((b) => b.textContent === "Notes 4");
  assert.ok(again);
  assert.equal(p.doc.activeElement, again);
});

test("tiroir : un bouton du bandeau l'ouvre sur son onglet, le reclic le ferme", async () => {
  const p = drawerPage();
  const notes = () => stripOf(p, "strip-btn").find((b) => b.textContent === "Notes 3");
  assert.equal(p.byId.drawer.hidden, true);
  await click(p, notes());
  assert.equal(p.byId.drawer.hidden, false);
  assert.equal(tabBtn(p, "Notes").attrs["aria-pressed"], "true");
  assert.deepEqual([notes().attrs["aria-expanded"], notes().attrs["aria-controls"]], ["true", "drawer"]);
  await click(p, notes());
  assert.equal(p.byId.drawer.hidden, true);
  assert.equal(notes().attrs["aria-expanded"], "false");
});

test("tiroir : la ressource prise ouvre « Ressources »", async () => {
  const p = drawerPage({ resources: [res("s", { holder: "xteink-build" }), res("l")] });
  await click(p, stripOf(p, "strip-held")[0]);
  assert.equal(tabBtn(p, "Ressources").attrs["aria-pressed"], "true");
  // Toutes les ressources, libres comprises.
  assert.deepEqual(descendants(p.byId["drawer-body"], "chip").map((c) => c.textContent), ["xteink-build", "libre"]);
});

test("tiroir : le mot du chef ouvre « Rappels », mot entier en tête puis les rappels", async () => {
  const p = drawerPage({ chef: { word: "Mot https://exemple.org/x fin", wordAt: "2026-12-05T13:52:00Z", reminders: "Penser à X", checkedAt: CHECKED } });
  await click(p, stripOf(p, "strip-word")[0]);
  const body = p.byId["drawer-body"];
  assert.equal(tabBtn(p, "Rappels").attrs["aria-pressed"], "true");
  assert.match(texts(descendants(body, "word"))[0], /^Mot https:\/\/exemple\.org\/x fin.*le chef, /);
  assert.equal(descendants(body, "word")[0].children.some((c) => c.tagName === "a"), true);
  assert.match(body.textContent, /Penser à X/);
  boardOf(p, { items: [item("a", "ready")], chef: { word: "Mot", wordAt: "2026-12-05T13:52:00Z", checkedAt: CHECKED }, notes: [], rules: [], frictions: [], resources: [] });
  assert.match(p.byId["drawer-body"].textContent, /Aucun rappel\./);
});

test("tiroir : cinq onglets, toujours", async () => {
  const p = drawerPage();
  await click(p, stripOf(p, "strip-btn")[0]);
  assert.deepEqual(texts(p.byId["drawer-tabs"].children), ["Ressources", "Rappels", "Consignes", "Notes", "Frictions", "Chef"]);
  const empty = {};
  for (const [label, msg] of [["Ressources", "Aucune ressource suivie."], ["Consignes", "Aucune consigne."], ["Frictions", "Aucune friction."]]) {
    await click(p, tabBtn(p, label));
    empty[label] = p.byId["drawer-body"].textContent;
    assert.equal(p.byId["drawer-title"].textContent, label);
  }
  assert.deepEqual(empty, { Ressources: "Aucune ressource suivie.", Consignes: "Aucune consigne.", Frictions: "Aucune friction." });
  boardOf(p, { items: [item("a", "ready")], ...withWord(), notes: [], rules: [], frictions: [], resources: [] });
  await click(p, tabBtn(p, "Notes"));
  assert.equal(p.byId["drawer-body"].textContent, "Aucune note.");
});

test("tiroir : ouvert, il reste sur son onglet quand un tableau arrive ; rien n'est reconstruit si sa clé ne change pas", async () => {
  const p = frozenAt(NOON, () => drawerPage());
  await click(p, stripOf(p, "strip-btn").find((b) => b.textContent === "Notes 3"));
  const content = p.byId["drawer-body"].children[0];
  p.byId["drawer-body"].scrollTop = 40;
  const base = { ...withWord(), rules: [], frictions: [], resources: [] };
  boardOf(p, { items: [item("a", "ready"), item("b", "ready", { rank: 2 })], ...base, notes: [{ id: "n1", title: "N1", text: "t" }, { id: "n2", title: "N2" }, { id: "n3", title: "N3" }] });
  assert.equal(p.byId["drawer-body"].children[0], content);
  // Une note de plus : l'onglet est redessiné, son défilement et un déplié restent.
  const details = detailsIn(p.byId["drawer-body"])[0];
  details.open = true;
  details.listeners.toggle();
  boardOf(p, { items: [item("a", "ready")], ...base, notes: [1, 2, 3, 4].map((i) => ({ id: "n" + i, title: "N" + i, text: i === 1 ? "t" : "" })) });
  assert.notEqual(p.byId["drawer-body"].children[0], content);
  assert.equal(tabBtn(p, "Notes").attrs["aria-pressed"], "true");
  assert.equal(p.byId["drawer-body"].scrollTop, 40);
  assert.equal(detailsIn(p.byId["drawer-body"])[0].open, true);
});

test("tiroir : le jour de Paris entre dans sa clé", () => {
  const p = drawerPage();
  const k = p.get("drawerKeyOf");
  const b = sampleBoard();
  assert.notEqual(k(b, Date.parse("2026-12-05T22:30:00Z")), k(b, Date.parse("2026-12-05T23:30:00Z")));
  assert.equal(k(b, Date.parse("2026-12-05T10:00:00Z")), k(b, Date.parse("2026-12-05T11:00:00Z")));
});

test("tiroir : à l'ouverture le focus y entre, à la fermeture il revient au bouton", async () => {
  const p = drawerPage();
  const notes = () => stripOf(p, "strip-btn").find((b) => b.textContent === "Notes 3");
  await click(p, notes());
  assert.equal(p.doc.activeElement, p.byId["drawer-close"]);
  await click(p, p.byId["drawer-close"]);
  assert.equal(p.doc.activeElement, notes());
});

test("tiroir : le bouton ouvreur a disparu, le focus va au titre", async () => {
  const p = drawerPage({ rules: [{ id: "c1", title: "C" }] });
  await click(p, stripOf(p, "strip-btn").find((b) => b.textContent === "Consignes 1"));
  boardOf(p, { items: [item("a", "ready")], ...withWord(), rules: [], notes: [], frictions: [], resources: [] });
  await click(p, p.byId["drawer-close"]);
  assert.equal(p.doc.activeElement, p.byId["board-title"]);
});

test("tiroir : Échap le ferme depuis le tiroir ou le bandeau, pas depuis un champ", async () => {
  const p = drawerPage();
  const open = () => click(p, stripOf(p, "strip-btn").find((b) => b.textContent === "Notes 3"));
  await open();
  p.doc.activeElement = p.byId["drawer-close"];
  p.docListeners.keydown({ key: "Escape" });
  assert.equal(p.byId.drawer.hidden, true);
  await open();
  p.doc.activeElement = stripOf(p, "strip-btn")[0];
  p.docListeners.keydown({ key: "Escape" });
  assert.equal(p.byId.drawer.hidden, true);
  // Depuis un champ du kanban : le tiroir reste.
  await open();
  const field = descendants(descendants(p.byId["backlog-body"], "k-idea")[0], "k-idea-title")[0];
  field.focus();
  p.docListeners.keydown({ key: "Escape" });
  assert.equal(p.byId.drawer.hidden, false);
  p.docListeners.keydown({ key: "Enter" });
  assert.equal(p.byId.drawer.hidden, false);
});

test("tiroir : Échap le ferme aussi depuis la page ou un bouton du kanban, sans voler le focus", async () => {
  const p = drawerPage();
  const open = () => click(p, stripOf(p, "strip-btn").find((b) => b.textContent === "Notes 3"));
  await open();
  p.doc.activeElement = null;
  p.docListeners.keydown({ key: "Escape" });
  assert.equal(p.byId.drawer.hidden, true);
  await open();
  const btn = descendants(p.byId["backlog-body"], "k-pfold")[0] || descendants(p.byId["backlog-body"], "k-fold")[0] || descendants(p.byId["backlog-body"], "k-act")[0];
  btn.focus();
  p.docListeners.keydown({ key: "Escape" });
  assert.equal(p.byId.drawer.hidden, true);
  assert.equal(p.doc.activeElement, btn);
  // Une zone de texte en cours de saisie garde son Échap.
  await open();
  const area = p.get("document").createElement("textarea");
  area.focus();
  p.docListeners.keydown({ key: "Escape" });
  assert.equal(p.byId.drawer.hidden, false);
});

test("tiroir : son haut suit --drawer-top ; sous l'en-tête quand le bandeau est caché", async () => {
  assert.match(html.match(/\n\.drawer \{([^}]*)\}/)[1], /top:\s*var\(--drawer-top/);
  const p = drawerPage();
  await click(p, stripOf(p, "strip-btn")[0]);
  p.byId.strip.rect = { bottom: 0 };
  p.byId["board-figs"].rect = { bottom: 150 };
  p.byId.drawer.parentNode = { getBoundingClientRect: () => ({ top: 10 }) };
  boardOf(p, { items: [item("a", "ready")], chef: { checkedAt: CHECKED }, rules: [], notes: [], frictions: [], resources: [] });
  assert.equal(p.byId.strip.hidden, true);
  assert.equal(p.byId.drawer.style["--drawer-top"], "140px");
});

test("tiroir : quitter la vue le ferme", async () => {
  const p = drawerPage();
  await click(p, stripOf(p, "strip-btn")[0]);
  p.get("location").hash = "#" + ID;
  p.get("select")();
  assert.equal(p.byId.drawer.hidden, true);
  p.get("location").hash = "#backlog";
  p.get("select")();
  assert.equal(p.byId.drawer.hidden, true);
});

test("tiroir : rôle de dialogue non modal, hors de la section en verre", () => {
  assert.match(html, /id="drawer"[^>]*role="dialog"[^>]*aria-modal="false"[^>]*aria-labelledby="drawer-title"[^>]*hidden/);
  assert.match(html, /id="drawer-close"[^>]*aria-label="Fermer"/);
  assert.match(html, /id="drawer-tabs"[^>]*role="group"/);
  assert.match(html, /id="board-title"[^>]*tabindex="-1"/);
  const afterLastSection = html.slice(html.lastIndexOf("</section>"));
  assert.match(afterLastSection, /^<\/section>\s*<div id="drawer"[\s\S]*<\/div>\s*<\/main>/);
});

test("tiroir : sa position suit le bas du bandeau sans passer au-dessus de la vue", () => {
  const p = drawerPage();
  assert.equal(p.get("drawerTop")(180, 60), 120);
  assert.equal(p.get("drawerTop")(20, 60), 0);
});

test("tiroir : la page derrière ne défile pas sur téléphone", async () => {
  const p = drawerPage();
  await click(p, stripOf(p, "strip-btn")[0]);
  assert.equal(p.doc.body.classes.has("drawer-open"), true);
  await click(p, p.byId["drawer-close"]);
  assert.equal(p.doc.body.classes.has("drawer-open"), false);
});

// Vue unique
test("vue unique : une seule entrée dans la barre", () => {
  assert.doesNotMatch(html, /nav-backlog|backlog-badge/);
  const p = backlogPage([item("a", "validate")], { points: [ask("q1", { item: "a" }), ask("q2", { item: "ghost" })] }, "");
  p.get("backlogProject = 'web'");
  p.get("renderBoard")(NOW5);
  assert.equal(p.byId["board-badge"].textContent, "2");
  assert.equal(p.byId["board-badge"].hidden, false);
});

test("vue unique : #backlog devient #tableau sans entrée d'historique", () => {
  const p = backlogPage([item("a", "validate")]);
  assert.deepEqual(plain(p.replaced), ["#tableau"]);
  assert.equal(p.get("location.hash"), "#tableau");
  assert.equal(p.byId["board-view"].hidden, false);
  assert.equal(backlogPage([], {}, "#tableau").replaced.length, 0);
});

test("vue unique : le titre compte tous les points ouverts, quel que soit le projet", () => {
  const items = [item("a", "build"), item("b", "build", { project: "kobo" })];
  const p = backlogPage(items, { points: [ask("q1", { item: "a" }), ask("q2", { item: "b" }), ask("q3", { item: "ghost" })] }, "");
  p.byId["backlog-project"].value = "web";
  p.byId["backlog-project"].listeners.change();
  assert.equal(p.byId["board-title"].textContent, "3 points t'attendent");
  assert.match(html, /<h1 id="board-title" tabindex="-1">Tableau<\/h1>/);
});

test("vue unique : les chiffres", async () => {
  const sessions = [{ name: "jardin", state: "run", now: "a", updatedAt: "2026-12-05T09:00:00Z" }];
  const items = [item("a", "validate"), item("b", "trial"), item("c", "build"), item("d", "build", { rank: 2, project: "kobo" })];
  const p = backlogPage(items, { sessions }, "", false, { responses: [raw(served([], { live: [entry({ line: "jardin", state: "run" })] }))] });
  p.byId["backlog-project"].value = "web";
  p.byId["backlog-project"].listeners.change();
  assert.equal(p.byId["board-figs"].textContent, "1 à valider1 à tester1 en cours");
  await p.tick();
  assert.equal(p.byId["board-figs"].textContent, "1 à valider1 à tester1 en cours1 session1 travaille0 attendent");
  assert.doesNotMatch(p.byId["board-figs"].textContent, /fait/);
  assert.deepEqual(plain([...new Set(p.byId["board-figs"].children.map((c) => c.tagName))]), ["span"]);
  p.byId["backlog-project"].value = "kobo";
  p.byId["backlog-project"].listeners.change();
  assert.match(p.byId["board-figs"].textContent, /^0 à valider0 à tester1 en cours/);
  const empty = backlogPage([], {}, "");
  assert.doesNotMatch(empty.byId["board-figs"].textContent, /valider|tester|en cours/);
  const noCard = backlogPage([item("a", "validate")], {}, "");
  noCard.byId["backlog-project"].value = "kobo";
  noCard.byId["backlog-project"].listeners.change();
  assert.match(noCard.byId["board-figs"].textContent, /^0 à valider0 à tester0 en cours/);
});

test("vue unique : « sessions vues » est dans l'en-tête, absent sans date lisible", () => {
  assert.match(html, /<span id="board-checked"><\/span><\/div>\s*<div id="board-figs"/);
  assert.equal(backlogPage([], {}, "").byId["board-checked"].textContent, "sessions vues il y a 4 min");
  assert.equal(backlogPage([], { chef: { checkedAt: "??" } }, "").byId["board-checked"].textContent, "");
});

test("vue unique : le conteneur qui défile contient le kanban (le grisé du périmé : test du tableau)", () => {
  assert.match(html, /<div id="board">[\s\S]*<div id="backlog-body">/);
  assert.doesNotMatch(html, /id="backlog"/);
});

test("vue unique : le glisser vise le nouveau conteneur", () => {
  const p = backlogPage([item("a", "validate")], {}, "");
  p.byId.board.scrollTop = 40;
  assert.equal(p.get("scrolled")({ ul: { scrollTop: 5 } }), 45);
});

test("vue unique : le script ne lit plus #backlog", () => {
  assert.doesNotMatch(script, /(\$|getElementById)\(\s*(["']backlog["']|BACKLOG_VIEW)\s*\)/);
  assert.doesNotMatch(html, /id="backlog"/);
});

test("vue unique : « autres projets » remet les chiffres sur tous les projets, sans attendre", () => {
  const p = backlogPage([item("a", "validate"), item("b", "validate", { project: "kobo", rank: 2 })], { points: [ask("q", { item: "b" })] }, "");
  p.byId["backlog-project"].value = "web";
  p.byId["backlog-project"].listeners.change();
  assert.match(p.byId["board-figs"].textContent, /^1 à valider/);
  p.byId["backlog-elsewhere"].listeners.click();
  assert.match(p.byId["board-figs"].textContent, /^2 à valider/);
});

// Les listes du tiroir : lignes de ressource, de consigne, de note et de friction.
const openTab = (p, tab) => { p.get("openDrawer")(tab, "x"); return p.byId["drawer-body"]; };

test("tiroir : une ressource tient sur une ligne, sa file et sa note se déplient", () => {
  const p = drawerPage({ resources: sampleBoard().resources });
  const body = openTab(p, "resources");
  const rows = descendants(body, "res");
  assert.deepEqual(texts(rows), ["Banc d'essaiatelier", "Imprimantelibre"]);
  assert.equal(rows[0].tagName, "summary");
  const d = descendants(body, "res-item")[0];
  assert.equal(d.tagName, "details");
  assert.equal(d.open, false);
  assert.match(descendants(d, "res-note")[0].textContent, /^Puis : jardin\. Voir https:\/\/exemple\.org\/banc\.$/);
  assert.equal(rows[1].tagName, "div");
  assert.deepEqual(plain(descendants(body, "chip").map((c) => c.className)), ["chip hold", "chip done"]);
  assert.deepEqual(plain(rows.map((r) => [r.children[0].attrs.title, r.children[1].attrs.title])),
    [["Banc d'essai", "atelier"], ["Imprimante", "libre"]]);
  d.open = true;
  d.listeners.toggle();
  boardOf(p, { items: [item("a", "ready")], ...withWord({ resources: sampleBoard().resources, rules: [], notes: [], frictions: [] }) });
  assert.equal(descendants(p.byId["drawer-body"], "res-item")[0].open, true);
});

test("tiroir : consignes et notes, une ligne dépliable chacune", () => {
  const p = drawerPage({ rules: sampleBoard().rules });
  const rules = descendants(openTab(p, "rules"), "entry");
  assert.equal(rules.length, 1);
  assert.match(rules[0].textContent, /Une consigne.*le 01\/12/);
  const notes = descendants(openTab(p, "notes"), "entry");
  assert.deepEqual(notes.map((n) => n.textContent.slice(0, 2)), ["N1", "N2", "N3"]);
});

test("tiroir : les frictions, la plus récente d'abord, liens cliquables", () => {
  const p = drawerPage({
    frictions: [
      { id: "f-tard", at: "2026-12-04T23:30:00Z", author: "atelier", text: "Voir https://exemple.org/x <b>brut</b>" },
      { id: "fm-2026-12-01-02", at: "2026-12-01T11:00:00Z", author: "gabriel", text: "(soir) Même jour" },
      { id: "fm-2026-12-01-01", at: "2026-12-01T11:00:00Z", author: "gabriel", text: "Ancienne" },
    ],
  });
  const rows = descendants(openTab(p, "frictions"), "friction");
  assert.deepEqual(rows.map((r) => plain(r.children.map((c) => c.textContent))), [
    ["sam. 05/12", "atelier", "Voir https://exemple.org/x <b>brut</b>"],
    ["mar. 01/12", "gabriel", "(soir) Même jour"],
    ["mar. 01/12", "gabriel", "Ancienne"],
  ]);
  const [link] = descendants(rows[0], "").filter((n) => n.tagName === "a");
  assert.equal(link.attrs.href, "https://exemple.org/x");
});

// Terminal d'une session (WebSocket vers claude attach, xterm.js).
const termLive = `{"sessionId":"${ID}","name":"x","cwd":"/","live":true,"terminal":true,"startedAt":"2026-01-01T00:00:00Z"}`;
const KEYED = () => ({ storage: { chef_key: "K1" } });

async function termPage(hash = "#" + ID + "/terminal", opts = {}, body = `[${termLive}]`) {
  const p = page([ok(body)], hash, undefined, false, { ...KEYED(), ...opts });
  await p.tick();
  return p;
}

const connected = (p) => { p.sockets.at(-1).onmessage({ data: new Uint8Array([104, 105]).buffer }); };
const closeWith = (p, code) => p.sockets.at(-1).onclose({ code });

test("terminal : le fragment #id/terminal ouvre le WebSocket de la session, avec la taille et la clé", async () => {
  const p = await termPage();
  assert.equal(p.sockets.length, 1);
  assert.equal(p.sockets[0].url, `wss://chef.test/api/sessions/${ID}/terminal?cols=80&rows=24&k=K1`);
  assert.equal(p.sockets[0].binaryType, "arraybuffer");
  assert.equal(p.terms[0].focused, true);
  assert.equal(p.terms[0].options.fontFamily, '"Codelia", monospace');
  assert.equal(p.byId.transcript.hidden, true);
  assert.equal(p.byId["terminal-wrap"].hidden, false);
  assert.equal(p.tx, undefined, "pas de flux de transcript derrière le terminal");
  assert.equal(p.byId.conn.textContent, "connexion…");
  assert.equal(p.byId["view-tabs"].hidden, false);
  assert.equal(p.byId["tab-terminal"].attrs["aria-current"], "true");
  assert.equal(p.byId["tab-transcript"].attrs["aria-current"], "false");
});

test("terminal : sans clé de page ni TLS, ws:// sans k", async () => {
  const p = page([ok(`[${termLive}]`)], "#" + ID + "/terminal");
  p.location.protocol = "http:";
  await p.tick();
  assert.equal(p.sockets[0].url, `ws://chef.test/api/sessions/${ID}/terminal?cols=80&rows=24`);
});

test("terminal : « connecté » seulement à la première sortie, jamais à l'ouverture du WebSocket", async () => {
  const p = await termPage();
  p.sockets[0].onopen();
  assert.equal(p.byId.conn.textContent, "connexion…");
  connected(p);
  assert.equal(p.byId.conn.textContent, "connecté");
  assert.equal(p.byId.conn.dataset.state, "live");
  assert.deepEqual([...p.terms[0].written[0]], [104, 105]);
});

test("terminal : la frappe part en binaire, la taille en JSON", async () => {
  const p = await termPage();
  const ws = p.sockets[0];
  ws.readyState = 1;
  p.terms[0].on.data("é");
  assert.deepEqual([...ws.sent[0]], [0xc3, 0xa9]);
  p.terms[0].on.binary("\x1b\xff");
  assert.deepEqual([...ws.sent[1]], [0x1b, 0xff]);
  p.terms[0].on.resize({ cols: 100, rows: 30 });
  assert.equal(ws.sent[2], '{"resize":{"cols":100,"rows":30}}');
  ws.readyState = 0;
  p.terms[0].on.data("x");
  assert.equal(ws.sent.length, 3, "rien n'est envoyé tant que le WebSocket n'est pas ouvert");
});

// Ctrl+W ferme l'onglet sans que la page le voie : Ctrl+Retour arrière envoie ^W à sa place.
const keyEv = (key, mods = {}) => {
  const e = { type: "keydown", key, ctrlKey: false, altKey: false, metaKey: false, shiftKey: false, prevented: false, ...mods };
  e.preventDefault = () => { e.prevented = true; };
  return e;
};

test("terminal : Ctrl+Retour arrière envoie ^W (effacer le mot) au lieu de ^H", async () => {
  const p = await termPage();
  const ws = p.sockets[0];
  ws.readyState = 1;
  const down = keyEv("Backspace", { ctrlKey: true });
  assert.equal(p.terms[0].on.key(down), false, "xterm ne traite pas la touche");
  assert.equal(down.prevented, true);
  assert.equal(p.terms[0].on.key(keyEv("Backspace", { ctrlKey: true, type: "keyup" })), false);
  assert.deepEqual(ws.sent.map(dec), ["\x17"], "un seul ^W, à l'appui");
});

test("terminal : les autres touches restent à xterm", async () => {
  const p = await termPage();
  p.sockets[0].readyState = 1;
  for (const e of [keyEv("Backspace"), keyEv("Backspace", { altKey: true }), keyEv("Backspace", { ctrlKey: true, altKey: true }),
    keyEv("Backspace", { ctrlKey: true, metaKey: true }),
    keyEv("Backspace", { ctrlKey: true, shiftKey: true }), keyEv("w", { ctrlKey: true }), keyEv("c", { ctrlKey: true })]) {
    assert.equal(p.terms[0].on.key(e), true, JSON.stringify(e));
    assert.equal(e.prevented, false);
  }
  assert.equal(p.sockets[0].sent.length, 0);
});

// xterm envoie \r pour Entrée avec ou sans Maj : claude envoyait le message. Alt+Entrée (ESC CR)
// est le retour à la ligne de claude ; Maj+Entrée l'envoie aussi.
test("terminal : Maj+Entrée envoie un retour à la ligne (ESC CR), comme Alt+Entrée", async () => {
  const p = await termPage();
  const ws = p.sockets[0];
  ws.readyState = 1;
  const down = keyEv("Enter", { shiftKey: true });
  assert.equal(p.terms[0].on.key(down), false, "xterm ne traite pas la touche");
  assert.equal(down.prevented, true);
  for (const type of ["keypress", "keyup"]) assert.equal(p.terms[0].on.key(keyEv("Enter", { shiftKey: true, type })), false, type);
  assert.deepEqual(ws.sent.map(dec), ["\x1b\r"], "un seul retour à la ligne, à l'appui");
  for (const e of [keyEv("Enter"), keyEv("Enter", { altKey: true }), keyEv("Enter", { shiftKey: true, ctrlKey: true })]) {
    assert.equal(p.terms[0].on.key(e), true, "reste à xterm : " + JSON.stringify(e));
  }
  assert.equal(ws.sent.length, 1);
});

// Firefox sous Linux (journal relevé avec 161) : ^ mort puis e donne deux keydown « Dead » (le
// second déjà en composition) puis deux keydown « e » en composition, avec leur vrai keyCode ;
// le caractère composé arrive après compositionend, par un keydown « Process » (229) et un input
// insertText « ê ». xterm 5.5 prenait chacune des touches en composition pour une fin de
// composition : il envoyait le contenu de son champ caché (borne périmée : espaces et caractères
// déjà tapés) puis la lettre de base, d'où « tê » → « teê ».
test("terminal : les touches de composition (touche morte, Firefox) ne passent pas à xterm", async () => {
  const p = await termPage();
  p.sockets[0].readyState = 1;
  const seq = [keyEv("Dead", { keyCode: 0 }), keyEv("Dead", { keyCode: 0, isComposing: true }), keyEv("Dead", { type: "keyup", keyCode: 0, isComposing: true }),
    keyEv("e", { keyCode: 69, isComposing: true }), keyEv("e", { keyCode: 69, isComposing: true })];
  for (const e of seq) {
    assert.equal(p.terms[0].on.key(e), false, JSON.stringify(e));
    assert.equal(e.prevented, false, "le navigateur compose toujours le caractère");
  }
  for (const e of [keyEv("Process", { keyCode: 229 }), keyEv("e", { type: "keyup", keyCode: 69 }), keyEv("t", { keyCode: 84 })]) {
    assert.equal(p.terms[0].on.key(e), true, "après la composition, xterm reprend la main : " + JSON.stringify(e));
  }
  assert.equal(p.sockets[0].sent.length, 0);
});

// Même suite, vue du conteneur du terminal : la composition finit sans texte et le caractère composé
// arrive par un input insertText séparé. xterm 5.5 relit son champ caché un tour de boucle après
// compositionend ; quand ce tour passe avant l'input (journal relevé avec Firefox 161), il n'émet
// rien. xterm2 : ce qu'xterm émet entre l'input et le tour suivant.
async function deadKeyCommit({ xterm2 = [], end = "" } = {}) {
  const p = await termPage();
  p.sockets[0].readyState = 1;
  const box = p.byId.terminal;
  const ev = (type, o = {}) => box.listeners[type]?.({ type, isComposing: false, ...o });
  ev("keydown", { key: "Dead" });
  ev("compositionstart", { data: "" });
  ev("keydown", { key: "Dead", isComposing: true });
  ev("input", { inputType: "insertCompositionText", data: "^", isComposing: true });
  ev("keydown", { key: "e", isComposing: true });
  ev("compositionend", { data: end });
  ev("keydown", { key: "Process" });
  ev("input", { inputType: "insertText", data: "ê" });
  for (const d of xterm2) p.terms[0].on.data(d);
  for (const t of p.delayed.filter((t) => !t.delay)) t.f();
  return p.sockets[0].sent.map(dec);
}

test("terminal : le caractère d'une touche morte part quand xterm le perd (Firefox)", async () => {
  assert.deepEqual(await deadKeyCommit(), ["ê"]);
});

test("terminal : le caractère d'une touche morte émis par xterm ne part pas deux fois", async () => {
  assert.deepEqual(await deadKeyCommit({ xterm2: ["ê"] }), ["ê"]);
  assert.deepEqual(await deadKeyCommit({ xterm2: ["\x1b[<35;1;1M", " ê"] }), ["\x1b[<35;1;1M", " ê"], "un mouvement de souris n'est pas le caractère");
});

test("terminal : une composition qui finit avec son texte reste à xterm", async () => {
  assert.deepEqual(await deadKeyCommit({ end: "ê" }), []);
});

test("terminal : une saisie ordinaire après une composition reste à xterm", async () => {
  const p = await termPage();
  p.sockets[0].readyState = 1;
  const box = p.byId.terminal;
  const ev = (type, o = {}) => box.listeners[type]?.({ type, isComposing: false, ...o });
  ev("compositionstart", { data: "" });
  ev("compositionend", { data: "" });
  ev("keydown", { key: " " });
  ev("input", { inputType: "insertText", data: " " });
  for (const t of p.delayed.filter((t) => !t.delay)) t.f();
  assert.deepEqual(p.sockets[0].sent, [], "xterm a déjà envoyé l'espace à l'appui");
});

// Un Ctrl+W par réflexe : le navigateur demande avant de fermer un terminal connecté.
const unload = (p) => {
  const e = { prevented: false, returnValue: undefined };
  e.preventDefault = () => { e.prevented = true; };
  p.winListeners.beforeunload(e);
  return e;
};

test("terminal : quitter la page demande confirmation tant que le terminal est connecté", async () => {
  const p = await termPage();
  assert.equal(unload(p).prevented, false, "pas encore connecté");
  p.sockets[0].readyState = 1;
  const e = unload(p);
  assert.equal(e.prevented, true);
  assert.equal(e.returnValue, "");
  closeWith(p, 4001);
  p.sockets[0].readyState = 3;
  assert.equal(unload(p).prevented, false, "session terminée : rien à perdre");
});

test("terminal : pas de confirmation sur le transcript", async () => {
  const p = await termPage("#" + ID);
  assert.equal(unload(p).prevented, false);
});

// Une image collée : claude ne lit pas le presse-papiers du poste de la page. La page l'envoie au
// serveur, qui la dépose sur la machine de claude et rend son chemin, collé dans le terminal.
const imageFile = { type: "image/png", size: 4 };
const pasteEv = ({ text = "", files = [imageFile] } = {}) => {
  const e = {
    clipboardData: { getData: (t) => (t === "text/plain" ? text : ""), items: files.map((f) => ({ kind: "file", type: f.type, getAsFile: () => f })) },
    prevented: false, stopped: false,
  };
  e.preventDefault = () => { e.prevented = true; };
  e.stopPropagation = () => { e.stopped = true; };
  return e;
};

test("terminal : Ctrl+V n'envoie pas ^V, le navigateur colle", async () => {
  const p = await termPage();
  p.sockets[0].readyState = 1;
  for (const e of [keyEv("v", { ctrlKey: true }), keyEv("V", { ctrlKey: true })]) {
    assert.equal(p.terms[0].on.key(e), false, "xterm n'envoie pas ^V");
    assert.equal(e.prevented, false, "le navigateur déclenche le collage");
  }
  assert.equal(p.sockets[0].sent.length, 0);
  for (const e of [keyEv("v", { ctrlKey: true, shiftKey: true }), keyEv("v", { ctrlKey: true, altKey: true }), keyEv("v")]) {
    assert.equal(p.terms[0].on.key(e), true, JSON.stringify(e));
  }
});

test("terminal : une image collée part au serveur, son chemin est collé dans le terminal", async () => {
  const p = await termPage();
  connected(p);
  p.replies.push({ status: 200, body: '{"path":"/tmp/claude-chef-ui-images-1000/image-1.png"}' });
  const e = pasteEv();
  p.byId.terminal.listeners.paste(e);
  assert.equal(e.prevented, true);
  assert.equal(e.stopped, true, "xterm ne colle pas un texte vide");
  assert.equal(p.byId.conn.textContent, "connecté · envoi de l'image…");
  await p.tick();
  await p.tick();
  assert.equal(p.posts.length, 1);
  assert.equal(p.posts[0].url, "/api/terminal/images");
  assert.equal(p.posts[0].body, imageFile);
  assert.deepEqual({ ...p.posts[0].headers }, { "Content-Type": "image/png", "X-Chef-Key": "K1" });
  assert.deepEqual(p.terms[0].pasted, ["/tmp/claude-chef-ui-images-1000/image-1.png"]);
  assert.equal(p.byId.conn.textContent, "connecté");
});

test("terminal : un collage avec du texte reste à xterm, même avec une image", async () => {
  const p = await termPage();
  connected(p);
  for (const e of [pasteEv({ text: "bonjour" }), pasteEv({ files: [] }), pasteEv({ files: [{ type: "text/uri-list" }] })]) {
    p.byId.terminal.listeners.paste(e);
    assert.equal(e.prevented, false);
    assert.equal(e.stopped, false);
  }
  await p.tick();
  assert.equal(p.posts.length, 0);
});

test("terminal : une image refusée par le serveur le dit dans l'état du terminal, rien n'est collé", async () => {
  const p = await termPage();
  connected(p);
  p.replies.push({ status: 415, body: '{"error":"pas une image PNG, JPEG, GIF ou WebP"}' });
  p.byId.terminal.listeners.paste(pasteEv());
  await p.tick();
  await p.tick();
  assert.equal(p.terms[0].pasted, undefined);
  assert.equal(p.byId.conn.textContent, "connecté · image refusée : pas une image PNG, JPEG, GIF ou WebP");
  assert.equal(p.byId.conn.dataset.state, "live");
  p.replies.push({ throws: "réseau coupé" });
  p.byId.terminal.listeners.paste(pasteEv());
  await p.tick();
  await p.tick();
  assert.equal(p.byId.conn.textContent, "connecté · image refusée : réseau coupé");
});

test("terminal : sans terminal connecté, une image collée n'est pas envoyée", async () => {
  const p = await termPage();
  const e = pasteEv();
  p.byId.terminal.listeners.paste(e);
  await p.tick();
  assert.equal(p.posts.length, 0);
  assert.equal(e.prevented, true, "rien ne part, pas même un collage vide");
  assert.equal(p.byId.conn.textContent, "image non envoyée : terminal déconnecté");
});

test("terminal : la connexion tombe pendant l'envoi de l'image, rien n'est collé et le terminal le dit", async () => {
  const p = await termPage();
  connected(p);
  p.replies.push({ status: 200, body: '{"path":"/tmp/claude-chef-ui-images-1000/image-1.png"}' });
  p.byId.terminal.listeners.paste(pasteEv());
  closeWith(p, 1006);
  await p.tick();
  await p.tick();
  assert.equal(p.terms[0].pasted, undefined);
  assert.equal(p.byId.conn.textContent, "image non envoyée : terminal déconnecté");
  assert.equal(p.byId.conn.dataset.state, "retry");
});

// Sur un serveur distant, claude n'a pas de presse-papiers natif (wl-copy, xclip) : il copie par
// OSC 52 (ESC ] 52 ; c ; <base64> BEL), que xterm.js ignore sans gestionnaire.
const b64 = (s) => Buffer.from(s, "utf8").toString("base64");

test("terminal : une copie OSC 52 de la session va dans le presse-papiers du navigateur, en UTF-8", async () => {
  const p = await termPage();
  connected(p);
  assert.equal(typeof p.terms[0].osc[52], "function", "gestionnaire OSC 52 enregistré");
  assert.equal(p.terms[0].osc[52]("c;" + b64("héllo ✓\nligne 2")), true);
  await p.tick();
  assert.deepEqual(p.copied, ["héllo ✓\nligne 2"]);
  assert.equal(p.byId.conn.textContent, "connecté");
});

for (const [what, data] of [["une lecture du presse-papiers (?)", "c;?"], ["du base64 illisible", "c;@@@"], ["une séquence sans paramètre", "nope"]]) {
  test(`terminal : OSC 52 avec ${what} ne copie rien`, async () => {
    const p = await termPage();
    p.terms[0].osc[52](data);
    await p.tick();
    assert.deepEqual(p.copied, []);
  });
}

test("terminal : copie OSC 52 refusée par le navigateur → l'état le dit, sans fermer le terminal", async () => {
  const clipboard = { refuses: true };
  const p = await termPage("#" + ID + "/terminal", { clipboard });
  connected(p);
  p.terms[0].osc[52]("c;" + b64("x"));
  await p.tick();
  assert.deepEqual(p.copied, []);
  assert.equal(p.byId.conn.textContent, "connecté · copie refusée par le navigateur");
  assert.equal(p.byId.conn.dataset.state, "live");
  assert.equal(p.warned.length, 1);
  assert.equal(p.sockets[0].closed, null);

  clipboard.refuses = false;
  p.terms[0].osc[52]("c;" + b64("y"));
  await p.tick();
  assert.deepEqual(p.copied, ["y"]);
  assert.equal(p.byId.conn.textContent, "connecté", "la copie suivante réussie efface le refus");
  assert.equal(p.byId.conn.dataset.state, "live");
});

test("terminal : une copie OSC 52 réussie ne touche pas un état autre que le refus", async () => {
  const p = await termPage();
  connected(p);
  closeWith(p, 1006);
  p.terms[0].osc[52]("c;" + b64("z"));
  await p.tick();
  assert.deepEqual(p.copied, ["z"]);
  assert.equal(p.byId.conn.textContent, "déconnecté, reconnexion…");
});

test("terminal : une copie OSC 52 garde un U+FEFF en tête", async () => {
  const p = await termPage();
  p.terms[0].osc[52]("c;" + b64("﻿x"));
  await p.tick();
  assert.deepEqual(p.copied, ["﻿x"]);
});

for (const [code, text, action] of [
  [4001, "la session s'est terminée", undefined],
  [4002, "terminal fermé, la session continue", "Rouvrir"],
  [4003, "session inconnue", undefined],
  [4004, "session arrêtée", undefined],
  [4005, "pas une session d'arrière-plan : pas de terminal", undefined],
  [1009, "message trop gros pour le terminal", "Réessayer"],
  [4007, "session de page plus valide", "Recharger"],
  [4008, "trop de terminaux ouverts", "Réessayer"],
  [4009, "erreur de la page (taille ou message refusé)", "Réessayer"],
  [4010, "erreur du serveur", "Réessayer"],
]) {
  test(`terminal : fermeture ${code} → « ${text} », sans nouvelle tentative`, async () => {
    const p = await termPage();
    connected(p);
    closeWith(p, code);
    assert.equal(p.byId.conn.textContent, text);
    assert.notEqual(p.byId.conn.dataset.state, "live");
    assert.equal(p.byId["term-action"].hidden, !action);
    if (action) assert.equal(p.byId["term-action"].textContent, action);
    assert.equal(p.delayed.length, 0, "aucune reprise automatique");
    assert.equal(p.assigned.length, 0);
    assert.equal(p.sockets.length, 1);
  });
}

test("terminal : un collage de plus de 64 Kio part en morceaux de 32 Kio, dans l'ordre", async () => {
  const p = await termPage();
  const ws = p.sockets[0];
  ws.readyState = 1;
  p.terms[0].on.data("a".repeat(32768) + "b".repeat(32768) + "c".repeat(4464));
  assert.deepEqual(ws.sent.map((m) => m.length), [32768, 32768, 4464]);
  assert.deepEqual(ws.sent.map((m) => String.fromCharCode(m[0])), ["a", "b", "c"]);
});

for (const code of [4001, 4003, 4004, 4005, 4008]) {
  test(`terminal : l'arrière-plan ne touche pas l'état final ${code} et ne reconnecte pas au retour`, async () => {
    const p = await termPage();
    connected(p);
    closeWith(p, code);
    const text = p.byId.conn.textContent;
    p.doc.visibilityState = "hidden";
    p.docListeners.visibilitychange();
    p.delayed.find((d) => d.delay === 30000).f();
    assert.equal(p.byId.conn.textContent, text);
    p.doc.visibilityState = "visible";
    p.docListeners.visibilitychange();
    assert.equal(p.sockets.length, 1);
  });
}

test("terminal : en arrière-plan pendant une reprise, la reprise est annulée et reprend au retour", async () => {
  const p = await termPage();
  connected(p);
  closeWith(p, 1006);
  p.doc.visibilityState = "hidden";
  p.docListeners.visibilitychange();
  p.delayed.find((d) => d.delay === 30000).f();
  assert.equal(p.byId.conn.textContent, "terminal fermé, page en arrière-plan");
  p.doc.visibilityState = "visible";
  p.docListeners.visibilitychange();
  assert.equal(p.sockets.length, 2);
});

test("terminal : « Rouvrir » ouvre un nouveau WebSocket, « Recharger » recharge la page", async () => {
  const p = await termPage();
  connected(p);
  closeWith(p, 4002);
  p.byId["term-action"].listeners.click();
  assert.equal(p.sockets.length, 2);
  assert.equal(p.byId.conn.textContent, "connexion…");
  assert.equal(p.byId["term-action"].hidden, true);
  assert.equal(p.terms.length, 1, "le même terminal xterm sert à la réouverture");
});

test("terminal : coupure réseau → reconnexion, délai croissant plafonné à 30 s, état jamais « connecté »", async () => {
  const p = await termPage();
  connected(p);
  const delays = [];
  for (let i = 0; i < 7; i++) {
    closeWith(p, 1006);
    assert.equal(p.byId.conn.textContent, "déconnecté, reconnexion…");
    assert.equal(p.byId.conn.dataset.state, "retry");
    const d = p.delayed.pop();
    delays.push(d.delay);
    d.f();
    assert.equal(p.sockets.length, i + 2);
  }
  assert.deepEqual(delays, [1000, 2000, 4000, 8000, 16000, 30000, 30000]);
  connected(p);
  closeWith(p, 1006);
  assert.equal(p.delayed.pop().delay, 1000, "une sortie reçue remet le délai à 1 s");
});

test("terminal : 4006 après une demande de Gabriel → départ vers Authelia, voie du terminal, retour sur la vue terminal", async () => {
  const p = await termPage("#" + ID + "/terminal", { pathname: "/", search: "" });
  closeWith(p, 4006);
  assert.deepEqual(p.assigned, [`/auth/login?next=${encodeURIComponent("/#" + ID + "/terminal")}&terminal=1`]);
  assert.ok(p.session.chef_term_login_at);
});

test("terminal : 4006 deux fois en moins de 2 min → la page s'arrête sur l'état et son bouton (anti-boucle)", async () => {
  const session = { chef_term_login_at: String(Date.now() - 60000) };
  const p = await termPage("#" + ID + "/terminal", { session });
  closeWith(p, 4006);
  assert.deepEqual(p.assigned, []);
  assert.equal(p.byId.conn.textContent, "reconnexion Authelia requise (la reconnexion n'a pas suffi)");
  assert.equal(p.byId["term-action"].textContent, "Reconnexion Authelia");
  p.byId["term-action"].listeners.click();
  assert.equal(p.assigned.length, 1, "le bouton, lui, part chez Authelia");
});

test("terminal : 4006 après 2 min → nouveau départ automatique", async () => {
  const session = { chef_term_login_at: String(Date.now() - 3 * 60000) };
  const p = await termPage("#" + ID + "/terminal", { session });
  closeWith(p, 4006);
  assert.equal(p.assigned.length, 1);
});

test("terminal : 4006 sur une réouverture automatique (coupure puis expiration) → état et bouton, jamais de redirection", async () => {
  const p = await termPage();
  connected(p);
  closeWith(p, 4006); // le verrou expire pendant que le terminal est ouvert
  assert.deepEqual(p.assigned, []);
  assert.equal(p.byId.conn.textContent, "reconnexion Authelia requise");
  assert.equal(p.byId["term-action"].hidden, false);
  p.byId["term-action"].listeners.click();
  assert.equal(p.assigned.length, 1);
  const q = await termPage();
  connected(q);
  closeWith(q, 1006);
  q.delayed.pop().f();
  closeWith(q, 4006);
  assert.deepEqual(q.assigned, [], "une reconnexion après coupure ne redirige pas");
});

test("terminal : sans mémoire de session du navigateur, pas de départ automatique", async () => {
  const p = await termPage("#" + ID + "/terminal", { session: {} });
  p.get("sessionStorage").setItem = () => { throw new Error("SecurityError"); };
  closeWith(p, 4006);
  assert.deepEqual(p.assigned, []);
  assert.equal(p.byId["term-action"].hidden, false);
});

test("terminal : page en arrière-plan → fermé au bout de 30 s, rouvert au retour ; revenue avant, rien ne se ferme", async () => {
  const p = await termPage();
  connected(p);
  p.doc.visibilityState = "hidden";
  p.docListeners.visibilitychange();
  const t = p.delayed.find((d) => d.delay === 30000);
  assert.ok(t);
  t.f();
  assert.equal(p.sockets[0].closed, 1000);
  assert.equal(p.byId.conn.textContent, "terminal fermé, page en arrière-plan");
  p.doc.visibilityState = "visible";
  p.docListeners.visibilitychange();
  assert.equal(p.sockets.length, 2);
  assert.equal(p.byId.conn.textContent, "connexion…");

  const q = await termPage();
  connected(q);
  q.doc.visibilityState = "hidden";
  q.docListeners.visibilitychange();
  const pending = q.delayed.find((d) => d.delay === 30000);
  q.doc.visibilityState = "visible";
  q.docListeners.visibilitychange();
  // Revenue au premier plan, la page annule la fermeture ; et si elle partait quand même, elle ne ferme rien.
  assert.equal(q.delayed.some((d) => d.delay === 30000), false);
  pending.f();
  assert.equal(q.sockets[0].closed, null);
});

test("terminal : quitter la vue ferme le terminal tout de suite", async () => {
  const p = await termPage();
  connected(p);
  p.location.hash = "#tableau";
  p.winListeners.hashchange();
  assert.equal(p.sockets[0].closed, 1000);
  assert.equal(p.terms[0].disposed, true);
  assert.equal(p.byId["view-tabs"].hidden, true);
  p.location.hash = "#" + ID + "/terminal";
  p.winListeners.hashchange();
  assert.equal(p.sockets.length, 2, "revenir sur la vue terminal en ouvre un autre");
  p.byId["tab-transcript"].listeners.click();
  p.location.hash = "#" + ID;
  p.winListeners.hashchange();
  assert.equal(p.sockets[1].closed, 1000, "« Transcript » le ferme");
  assert.equal(p.byId.transcript.hidden, false);
  assert.equal(p.byId["terminal-wrap"].hidden, true);
  assert.ok(p.tx, "le transcript reprend son flux");
});

test("terminal : les onglets mènent aux deux fragments, et ne se montrent que pour une session qui a un terminal", async () => {
  const p = await termPage("#" + ID);
  assert.equal(p.byId["view-tabs"].hidden, false);
  assert.equal(p.sockets.length, 0, "l'onglet Transcript n'ouvre aucun terminal");
  assert.equal(p.byId["tab-transcript"].attrs["aria-current"], "true");
  p.byId["tab-terminal"].listeners.click();
  assert.equal(p.location.hash, ID + "/terminal");
  p.byId["tab-transcript"].listeners.click();
  assert.equal(p.location.hash, ID);
  for (const body of [`[${live}]`, `[${termLive.replace('"terminal":true', '"terminal":false')}]`, "[]"]) {
    const q = await termPage("#" + ID, {}, body);
    assert.equal(q.byId["view-tabs"].hidden, true, body);
  }
});

test("terminal : fragment terminal d'une session sans terminal → retour au transcript", async () => {
  const p = await termPage("#" + ID + "/terminal", {}, `[${live}]`);
  assert.equal(p.sockets.length, 0);
  assert.equal(p.location.hash, "#" + ID);
  assert.equal(p.byId.transcript.hidden, false);
  assert.ok(p.tx);
});

test("terminal : la liste pas encore chargée, rien ne s'ouvre ; la session qui finit ne coupe pas le terminal ouvert", async () => {
  const ended = termLive.replace('"terminal":true', '"terminal":false').replace('"live":true', '"live":false');
  const p = page([ok(`[${termLive}]`), ok(`[${ended}]`)], "#" + ID + "/terminal", undefined, false, KEYED());
  assert.equal(p.sockets.length, 0);
  await p.tick();
  assert.equal(p.sockets.length, 1);
  connected(p);
  await p.refresh();
  assert.equal(p.sockets.length, 1);
  assert.equal(p.sockets[0].closed, null);
  assert.equal(p.byId["view-tabs"].hidden, false, "l'onglet reste pour lire l'état du terminal");
});

test("terminal : navigateur sans xterm ni WebSocket → l'état le dit", async () => {
  const p = await termPage("#" + ID + "/terminal", { noTerminal: true });
  assert.equal(p.byId.conn.textContent, "terminal indisponible dans ce navigateur");
});

test("terminal : viewOf ignore le suffixe /terminal (la vue d'une session reste celle de son id)", async () => {
  const p = page([ok("[]")], "#" + ID + "/terminal");
  assert.equal(p.get("selected"), ID);
  assert.equal(page([ok("[]")], "#tableau/terminal").get("selected"), "");
});

test("terminal : index.html charge xterm avant app.js, feuille de style servie par le serveur", () => {
  const order = [...html.matchAll(/<script src="([^"]+)"/g)].map((m) => m[1]);
  assert.deepEqual(order, ["/vendor/xterm-5.5.0.js", "/vendor/xterm-addon-fit-0.10.0.js", "/app.js"]);
  assert.match(html, /<link rel="stylesheet" href="\/vendor\/xterm-5\.5\.0\.css">/);
});

// Thème et police du terminal.
const cssVars = (vars) => () => ({ getPropertyValue: (n) => ` ${vars[n] ?? ""} ` });

test("terminal : le thème vient des variables CSS de la page (fond, encre, curseur, sélection, 16 couleurs ANSI)", async () => {
  const vars = { "--term-bg": "#111", "--term-fg": "#eee", "--term-cursor": "#fa0", "--term-sel": "rgb(1 2 3 / .3)" };
  for (let i = 0; i < 16; i++) vars["--ansi-" + i] = "#00" + i.toString(16) + "000";
  const p = await termPage("#" + ID + "/terminal", { computedStyle: cssVars(vars) });
  const th = p.terms[0].options.theme;
  assert.equal(th.background, "#111");
  assert.equal(th.cursorAccent, "#111");
  assert.equal(th.foreground, "#eee");
  assert.equal(th.cursor, "#fa0");
  assert.equal(th.selectionBackground, "rgb(1 2 3 / .3)");
  assert.equal(th.black, "#000000");
  assert.equal(th.red, "#001000");
  assert.equal(th.brightWhite, "#00f000");
  assert.equal(Object.keys(th).length, 5 + 16);
});

test("terminal : sans variables lisibles, le thème par défaut de xterm reste", async () => {
  assert.equal(JSON.stringify((await termPage()).terms[0].options.theme), "{}");
  const p = await termPage("#" + ID + "/terminal", { computedStyle: cssVars({ "--term-bg": "#111" }) });
  assert.equal(JSON.stringify(p.terms[0].options.theme), '{"background":"#111","cursorAccent":"#111"}');
});

test("terminal : un changement de prefers-color-scheme change le thème du terminal ouvert, sans rechargement", async () => {
  const mediaListeners = [];
  let dark = false;
  const computedStyle = () => ({ getPropertyValue: (n) => (n === "--term-bg" ? (dark ? "#1c1d24" : "#fdfbfc") : "") });
  const p = await termPage("#" + ID + "/terminal", { computedStyle, mediaListeners });
  assert.equal(p.terms[0].options.theme.background, "#fdfbfc");
  dark = true;
  for (const [type, f] of mediaListeners) if (type === "change") f();
  assert.equal(p.terms[0].options.theme.background, "#1c1d24");
  assert.equal(p.sockets.length, 1, "la connexion ne bouge pas");
  p.location.hash = "#tableau";
  p.winListeners.hashchange();
  for (const [type, f] of mediaListeners) if (type === "change") f(); // sans terminal ouvert : sans effet
});

test("terminal : la taille se recalcule quand la police est prête", async () => {
  const ready = [];
  const p = await termPage("#" + ID + "/terminal", { fonts: { ready: { then: (f) => ready.push(f) } } });
  const before = p.fits.n;
  ready.forEach((f) => f());
  assert.equal(p.fits.n, before + 1);
});

test("terminal : index.html définit fond, encre et 16 couleurs ANSI en clair et en sombre", () => {
  const [light, dark] = html.split("@media (prefers-color-scheme: dark)");
  for (const [name, css] of [["clair", light], ["sombre", dark.split("* { box-sizing")[0]]]) {
    for (const v of ["--term-bg", "--term-fg", "--term-cursor", "--term-sel", ...Array.from({ length: 16 }, (_, i) => "--ansi-" + i)]) {
      assert.match(css, new RegExp(v + ":"), `${v} (${name})`);
    }
  }
  assert.notEqual(light.match(/--term-bg: (#\w+)/)[1], dark.match(/--term-bg: (#\w+)/)[1]);
});

// Téléphone : rangée de touches et champ de saisie.
const dec = (m) => new TextDecoder().decode(m);

test("téléphone : chaque touche envoie sa séquence, sans prendre le focus", async () => {
  const p = await termPage();
  const ws = p.sockets[0];
  ws.readyState = 1;
  const keys = p.byId["term-keys"].children;
  assert.deepEqual(keys.map((k) => k.textContent), ["Échap", "↑", "↓", "Entrée", "Tab", "⇧Tab", "Ctrl C", "Ctrl W", "1", "2", "3"]);
  keys.forEach((k) => {
    let prevented = false;
    k.listeners.mousedown({ preventDefault: () => { prevented = true; } });
    assert.equal(prevented, true, k.textContent);
    k.listeners.click();
  });
  assert.deepEqual(ws.sent.map(dec), ["\x1b", "\x1b[A", "\x1b[B", "\r", "\t", "\x1b[Z", "\x03", "\x17", "1", "2", "3"]);
  assert.ok(keys.every((k) => k.attrs.type === "button"));
});

test("téléphone : une touche sans WebSocket ouvert n'envoie rien", async () => {
  const p = await termPage();
  p.byId["term-keys"].children[0].listeners.click();
  assert.equal(p.sockets[0].sent.length, 0);
});

test("téléphone : « Envoyer » colle le texte puis envoie Entrée, et vide le champ", async () => {
  const p = await termPage();
  p.sockets[0].readyState = 1;
  p.doc.getElementById("term-text").value = "oui, vas-y\ndeuxième ligne";
  let prevented = false;
  p.byId["term-compose"].listeners.submit({ preventDefault: () => { prevented = true; } });
  assert.equal(prevented, true);
  assert.deepEqual([...p.terms[0].pasted], ["oui, vas-y\ndeuxième ligne"]);
  assert.deepEqual(p.sockets[0].sent.map(dec), ["oui, vas-y\ndeuxième ligne", "\r"]);
  assert.equal(p.doc.getElementById("term-text").value, "");
});

test("téléphone : champ vide, ou terminal pas connecté → rien ne part, le texte reste", async () => {
  const p = await termPage();
  const submit = () => p.byId["term-compose"].listeners.submit({ preventDefault() {} });
  p.sockets[0].readyState = 1;
  p.doc.getElementById("term-text").value = "";
  submit();
  assert.equal(p.sockets[0].sent.length, 0);
  p.sockets[0].readyState = 0;
  p.doc.getElementById("term-text").value = "garde-moi";
  submit();
  assert.equal(p.sockets[0].sent.length, 0);
  assert.equal(p.doc.getElementById("term-text").value, "garde-moi");
});

test("téléphone : les outils ne se montrent que dans la vue terminal ; au doigt le champ est là, au poste il est replié derrière « Saisie »", async () => {
  const p = await termPage("#" + ID);
  assert.equal(p.byId["term-tools"].hidden, true);
  const touch = page([ok(`[${termLive}]`)], "#" + ID + "/terminal", undefined, true, KEYED());
  await touch.tick();
  assert.equal(touch.byId["term-tools"].hidden, false);
  assert.equal(touch.byId["term-compose"].hidden, false);
  assert.equal(touch.byId["term-compose-toggle"].hidden, true);
  const desk = await termPage();
  assert.equal(desk.byId["term-tools"].hidden, false);
  assert.equal(desk.byId["term-compose"].hidden, true);
  assert.equal(desk.byId["term-compose-toggle"].hidden, false);
  desk.byId["term-compose-toggle"].listeners.click();
  assert.equal(desk.byId["term-compose"].hidden, false);
  assert.equal(desk.byId["term-compose-toggle"].attrs["aria-expanded"], "true");
  assert.equal(doc_active(desk), desk.doc.getElementById("term-text"));
  desk.byId["term-compose-toggle"].listeners.click();
  assert.equal(desk.byId["term-compose"].hidden, true);
  desk.location.hash = "#tableau";
  desk.winListeners.hashchange();
  assert.equal(desk.byId["term-tools"].hidden, true);
});
const doc_active = (p) => p.doc.activeElement;

test("téléphone : la rangée de touches n'est visible que sur un écran tactile (CSS), le champ fait 16 px (pas de zoom iOS)", () => {
  assert.match(html, /@media \(pointer: coarse\) \{ #term-keys \{ display: flex; \} \}/);
  assert.match(html, /#term-keys \{ display: none;/);
  assert.match(html, /#term-text \{[^}]*font: 16px/);
});

test("téléphone : les flèches suivent le mode des touches de curseur de la session (DECCKM)", async () => {
  const p = await termPage();
  const ws = p.sockets[0];
  ws.readyState = 1;
  const [up, down] = p.byId["term-keys"].children.slice(1, 3);
  up.listeners.click();
  p.terms[0].modes.applicationCursorKeysMode = true;
  up.listeners.click();
  down.listeners.click();
  assert.deepEqual(ws.sent.map(dec), ["\x1b[A", "\x1bOA", "\x1bOB"]);
});

test("téléphone : le texte du champ ne passe pas d'un terminal à l'autre", async () => {
  const p = await termPage();
  p.doc.getElementById("term-text").value = "pour A";
  p.location.hash = "#22222222-2222-4222-8222-222222222222/terminal";
  p.winListeners.hashchange();
  // La liste ne connaît pas B : retour au transcript ; le terminal de A est fermé, son texte reste dans le champ caché.
  p.location.hash = "#" + ID + "/terminal";
  p.winListeners.hashchange();
  assert.equal(p.sockets.length, 2);
  assert.equal(p.doc.getElementById("term-text").value, "", "un nouveau terminal ouvre un champ vide");
});

test("téléphone : « Envoyer » refuse aussi mousedown ; un envoi refusé souligne le champ jusqu'à la prochaine frappe", async () => {
  const p = await termPage();
  let prevented = false;
  p.byId["term-send"].listeners.mousedown({ preventDefault: () => { prevented = true; } });
  assert.equal(prevented, true);
  const input = p.doc.getElementById("term-text");
  input.value = "texte";
  p.byId["term-compose"].listeners.submit({ preventDefault() {} });
  assert.equal(input.attrs["aria-invalid"], "true");
  input.listeners.input();
  assert.equal(input.attrs["aria-invalid"], "false");
  p.sockets[0].readyState = 1;
  p.byId["term-compose"].listeners.submit({ preventDefault() {} });
  assert.equal(input.attrs["aria-invalid"], "false");
  assert.equal(input.value, "");
});

const TERM_ID = "abcd1234-0000-4000-8000-000000000001";
const termButtons = async (sess, pt) => {
  const p = page([ok(JSON.stringify(sess))]);
  await p.tick();
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), points: [pt] }) });
  p.get("renderBoard")(NOW5);
  return inBoard(p, "copy").filter((b) => b.textContent === "Ouvrir le terminal");
};
const termPoint = (extra = {}) => ask("q1", { sessionId: "abcd1234", where: "claude attach abcd1234", ...extra });

test("point : « Ouvrir le terminal » mène au terminal de la session par son id long", async () => {
  const [b] = await termButtons([agent({ sessionId: TERM_ID, shortId: "abcd1234", terminal: true })], termPoint());
  assert.equal(b.tagName, "a");
  assert.equal(b.attrs.href, "#" + TERM_ID + "/terminal");
});

test("point sans sessionId : la ligne de sa session donne « claude attach » et le terminal", async () => {
  const p = page([ok(JSON.stringify([agent({ sessionId: TERM_ID, shortId: "abcd1234", terminal: true })]))]);
  await p.tick();
  const pt = ask("ap", { kind: "approval", session: "paperless" });
  const sessions = [{ name: "paperless", sessionId: "abcd1234", state: "you", role: "worker", updatedAt: T }];
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), points: [pt], sessions }) });
  p.get("renderBoard")(NOW5);
  const reply = descendants(p.byId["backlog-body"], "reply")[0];
  assert.match(reply.textContent, /claude attach abcd1234/);
  assert.equal(descendants(reply, "copy").map((b) => b.textContent).join(), "Copier,Ouvrir le terminal");
});

test("point sans sessionId : la ligne de session ne sert ni à un point fermé ni à un où répondre libre", async () => {
  const sessions = [{ name: "paperless", sessionId: "abcd1234", state: "you", role: "worker", updatedAt: T }];
  for (const extra of [{ open: false }, { where: "sur la forge" }]) {
    const p = page([ok("[]")]);
    await p.tick();
    p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), points: [ask("ap", { session: "paperless", ...extra })], sessions }) });
    p.get("renderBoard")(NOW5);
    assert.doesNotMatch(p.byId["backlog-body"].textContent, /claude attach/, JSON.stringify(extra));
  }
});

test("point : pas de bouton sans terminal possible (sans sessionId, session absente, terminal faux, interactive, point fermé)", async () => {
  const live = agent({ sessionId: TERM_ID, shortId: "abcd1234", terminal: true });
  const cases = [
    [[live], termPoint({ sessionId: undefined })],
    [[], termPoint()],
    [[agent({ sessionId: TERM_ID, shortId: "abcd1234", terminal: false })], termPoint()],
    [[agent({ sessionId: TERM_ID, shortId: "abcd1234" })], termPoint()],
    [[agent({ sessionId: "abcd1234-0000-4000-8000-000000000002", shortId: "", terminal: true })], termPoint()],
    [[live], termPoint({ open: false })],
  ];
  for (const [i, [sess, pt]] of cases.entries()) {
    const n = (await termButtons(sess, pt)).length;
    assert.equal(n, 0, "cas " + i);
  }
});

test("point : le bouton suit la liste des sessions, qu'elle arrive après le tableau ou qu'elle retire le terminal", async () => {
  const live = [agent({ sessionId: TERM_ID, shortId: "abcd1234", terminal: true })];
  const p = page([ok("[]"), ok(JSON.stringify(live)), ok(JSON.stringify([{ ...live[0], terminal: false }]))]);
  await p.tick();
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), points: [termPoint()] }) });
  p.get("renderBoard")(NOW5);
  const buttons = () => inBoard(p, "copy").filter((b) => b.textContent === "Ouvrir le terminal").length;
  assert.equal(buttons(), 0);
  await p.refresh();
  assert.equal(buttons(), 1);
  await p.refresh();
  assert.equal(buttons(), 0);
});

// Onglet mémorisé par session : choisir la session dans la liste rouvre la vue quittée en dernier.
// Retour, un lien ou un poll ouvrent le fragment tel quel.
const TAB_KEY = "chef_session_tab";
const goTo = (p, hash) => { p.location.hash = hash; p.winListeners.hashchange(); };
const fromList = (p) => { p.byId.live.children[0].listeners.click(); if (!p.location.hash.startsWith("#")) p.location.hash = "#" + p.location.hash; p.winListeners.hashchange(); };

test("onglet mémorisé : choisir la session dans la liste après le tableau rouvre le terminal", async () => {
  const p = await termPage();
  goTo(p, "#tableau");
  fromList(p);
  assert.equal(p.location.hash, "#" + ID + "/terminal");
  assert.equal(p.sockets.length, 2, "le terminal se rouvre");
  assert.equal(p.byId["tab-terminal"].attrs["aria-current"], "true");
});

test("onglet mémorisé : Retour, un lien direct ou un poll n'appliquent pas la mémoire", async () => {
  const p = await termPage();
  goTo(p, "#" + ID);
  assert.equal(p.location.hash, "#" + ID, "Retour vers #id reste sur le transcript");
  assert.equal(p.byId["terminal-wrap"].hidden, true);
  await p.refresh();
  assert.equal(p.location.hash, "#" + ID, "un poll ne déplace rien");
  const q = await termPage("#" + ID, { storage: { chef_key: "K1", [TAB_KEY]: JSON.stringify({ [ID]: { terminal: true, at: Date.now() } }) } });
  assert.equal(q.location.hash, "#" + ID, "lien direct");
  assert.equal(q.sockets.length, 0);
});

test("onglet mémorisé : l'onglet Transcript choisi à la main se mémorise", async () => {
  const p = await termPage();
  p.byId["tab-transcript"].listeners.click();
  goTo(p, "#" + ID);
  goTo(p, "#tableau");
  fromList(p);
  assert.equal(p.location.hash, "#" + ID);
  assert.equal(p.byId["terminal-wrap"].hidden, true);
});

test("onglet mémorisé : au-delà de 6 h la mémoire est oubliée", async () => {
  const mem = () => ({ chef_key: "K1", [TAB_KEY]: JSON.stringify({ [ID]: { terminal: true, at: Date.parse("2030-01-15T00:00:00Z") } }) });
  const p = await frozenAt("2030-01-15T06:00:01Z", () => termPage("#tableau", { storage: mem() }));
  frozenAt("2030-01-15T06:00:01Z", () => fromList(p));
  assert.equal(p.location.hash, "#" + ID);
  const q = await frozenAt("2030-01-15T05:59:00Z", () => termPage("#tableau", { storage: mem() }));
  frozenAt("2030-01-15T05:59:00Z", () => fromList(q));
  assert.equal(q.location.hash, "#" + ID + "/terminal");
});

test("onglet mémorisé : une session sans terminal ouvre son transcript, sans boucle", async () => {
  const storage = { chef_key: "K1", [TAB_KEY]: JSON.stringify({ [ID]: { terminal: true, at: Date.now() } }) };
  const p = await termPage("#tableau", { storage }, `[${termLive.replace('"terminal":true', '"terminal":false')}]`);
  fromList(p);
  assert.equal(p.location.hash, "#" + ID);
  assert.equal(p.sockets.length, 0);
});

test("onglet mémorisé : le repli d'un terminal indisponible efface la mémoire terminal", async () => {
  const storage = { chef_key: "K1" };
  const p = await termPage("#" + ID + "/terminal", { storage }, `[${termLive.replace('"terminal":true', '"terminal":false')}]`);
  assert.equal(p.location.hash, "#" + ID);
  assert.notEqual(JSON.parse(storage[TAB_KEY] ?? "{}")[ID]?.terminal, true);
});

test("onglet mémorisé : localStorage refusé, la page fonctionne sans mémoire", async () => {
  const p = await termPage("#" + ID + "/terminal", { refuseWrites: true });
  goTo(p, "#tableau");
  fromList(p);
  assert.equal(p.location.hash, "#" + ID);
});

test("onglet mémorisé : Retour ou un lien direct sur un transcript gardent la mémoire terminal", async () => {
  const storage = { chef_key: "K1" };
  const p = await termPage("#" + ID + "/terminal", { storage });
  goTo(p, "#" + ID);
  assert.equal(JSON.parse(storage[TAB_KEY])[ID].terminal, true, "Retour");
  const direct = { chef_key: "K1", [TAB_KEY]: JSON.stringify({ [ID]: { terminal: true, at: Date.now() } }) };
  await termPage("#" + ID, { storage: direct });
  assert.equal(JSON.parse(direct[TAB_KEY])[ID].terminal, true, "lien direct");
});

test("onglet mémorisé : le repli d'un terminal indisponible laisse l'entrée absente", async () => {
  const storage = { chef_key: "K1", [TAB_KEY]: JSON.stringify({ [ID]: { terminal: true, at: Date.now() } }) };
  await termPage("#" + ID + "/terminal", { storage }, `[${termLive.replace('"terminal":true', '"terminal":false')}]`);
  assert.equal(JSON.parse(storage[TAB_KEY])[ID], undefined);
});

test("onglet mémorisé : un id invalide ne laisse aucune entrée", async () => {
  const storage = { chef_key: "K1" };
  await termPage("#zzz/terminal", { storage });
  assert.equal(storage[TAB_KEY], undefined);
});

// Relève du chef : bloc « Chef » du tiroir, bouton « Lancer un chef » et bandeau.
const relay = (state, extra = {}) => ({ id: 3, trigger: "launch", state, createdAt: "2026-12-05T12:00:00Z", updatedAt: "2026-12-05T13:45:00Z", ...extra });
const chefPage = (handover, live = []) => {
  const p = drawerPage(handover === undefined ? {} : { handover: { name: "chef", ...handover } });
  p.get("sessions").push(...live);
  p.get("renderBoard")(NOW5);
  return p;
};
const liveChefSession = (kind = "background") => ({ shortId: "abcd1234", name: "chef", kind, live: true, startedAt: "2026-12-05T11:00:00Z" });
const launchBtn = (body, label) => descendants(body, "chef-go").find((b) => b.textContent === label);

test("chef : sans chef vivant, le bloc propose « Lancer un chef », confirmé avant l'envoi", async () => {
  const p = chefPage({ requestTimeoutMs: 600000 });
  const body = openTab(p, "chef");
  assert.match(body.textContent, /Aucun chef ne vit\./);
  await click(p, launchBtn(body, "Lancer un chef"));
  assert.deepEqual(plain(p.posts), [], "rien n'est envoyé avant la confirmation");
  const confirm = launchBtn(p.byId["drawer-body"], "Confirmer");
  assert.ok(confirm);
  await click(p, confirm);
  assert.deepEqual(plain(p.posts.map((x) => [x.url, x.body])), [["/api/chef/launch", {}]]);
});

test("chef : Annuler ne lance rien et rend le bouton", async () => {
  const p = chefPage({});
  await click(p, launchBtn(openTab(p, "chef"), "Lancer un chef"));
  await click(p, descendants(p.byId["drawer-body"], "chef-cancel")[0]);
  assert.deepEqual(plain(p.posts), []);
  assert.ok(launchBtn(p.byId["drawer-body"], "Lancer un chef"));
});

test("chef : un chef vivant en arrière-plan : son id et son âge, pas de bouton", () => {
  const p = chefPage({}, [liveChefSession()]);
  const body = openTab(p, "chef");
  assert.match(body.textContent, /Chef abcd1234 · depuis /);
  assert.deepEqual(labelsOf(body), ["Nouveau chef"], "pas de « Lancer un chef » avec un chef vivant");
});

const dueOf = (over = {}) => ({ due: false, canGo: false, reasons: [], ageMinutes: 43, contextTokens: 213652, compactions: 0,
  quietNeededMinutes: 30, quietMinutes: 29, blockedBy: [], contextThreshold: 250000, contextCeiling: 340000, ...over });
const dueLines = (due) => {
  const p = chefPage({ due }, [liveChefSession()]);
  return descendants(openTab(p, "chef"), "chef-due").map((n) => n.textContent);
};

test("chef : la taille du contexte et le seuil, quand la relève n'est pas due", () => {
  assert.deepEqual(dueLines(dueOf()), ["Contexte 213k, relève à 250k (calme nul à 340k)"]);
  assert.deepEqual(dueLines(dueOf({ contextTokens: null })), ["Contexte inconnu, relève à 250k (calme nul à 340k)"]);
});

test("chef : relève due par le contexte, retenue par le calme : ses chiffres", () => {
  assert.deepEqual(dueLines(dueOf({ due: true, reasons: ["context"], contextTokens: 281003, quietNeededMinutes: 19, quietMinutes: 7,
    blockedBy: ["quiet"] })), ["Relève due (contexte 281k) : retenue, calme 7 min sur 19 exigées"]);
});

test("chef : relève due qui peut partir, par l'âge et par la compaction", () => {
  assert.deepEqual(dueLines(dueOf({ due: true, canGo: true, reasons: ["age"], ageMinutes: 9 * 60 + 5 })), ["Relève due (âge 9 h 05, contexte 213k) : peut partir"]);
  assert.deepEqual(dueLines(dueOf({ due: true, canGo: true, reasons: ["compaction"], compactions: 2, contextTokens: 67000 })),
    ["Relève due (compaction automatique, contexte 67k) : peut partir"]);
});

test("chef : relève due retenue par la pause, une relève échouée ou ouverte", () => {
  assert.deepEqual(dueLines(dueOf({ due: true, reasons: ["context"], contextTokens: 345000, quietNeededMinutes: 0, quietMinutes: 0,
    blockedBy: ["pause-full", "failed-handover", "open-handover"] })),
  ["Relève due (contexte 345k) : retenue, pause complète, relève échouée, relève ouverte"]);
});

test("chef : sans verdict du serveur, aucune ligne de contexte ; un chef interactif n'en a pas non plus", () => {
  assert.deepEqual(dueLines(undefined), []);
  const p = chefPage({ due: dueOf() }, [liveChefSession("interactive")]);
  assert.deepEqual(descendants(openTab(p, "chef"), "chef-due").map((n) => n.textContent), []);
});

test("chef : un chef interactif : message sans bouton", () => {
  const p = chefPage({}, [liveChefSession("interactive")]);
  const body = openTab(p, "chef");
  assert.match(body.textContent, /[Uu]n chef tourne dans un terminal : relève impossible depuis la page/);
  assert.equal(descendants(body, "chef-go").length, 0);
});

test("chef : pendant stopping ou launching, ni bouton ni second lancement", () => {
  for (const state of ["stopping", "launching"]) {
    const p = chefPage({ current: relay(state) });
    const body = openTab(p, "chef");
    assert.match(body.textContent, /Relève en cours/);
    assert.equal(descendants(body, "chef-go").length, 0, state);
  }
});

test("chef : sans relève activée, ni bouton « Chef » du bandeau ni bouton de lancement", () => {
  const p = chefPage(undefined);
  assert.ok(!stripOf(p, "strip-btn").some((b) => b.textContent === "Chef"));
  const body = openTab(p, "chef");
  assert.match(body.textContent, /pas activée/);
  assert.equal(descendants(body, "chef-go").length, 0);
});

test("chef : la dernière passation s'affiche en texte, jamais en HTML, avec sa reprise", () => {
  const text = "## Passation\n<img src=x onerror=alert(1)> faire X";
  const p = chefPage({ lastPassation: { text, textAt: "2026-12-05T12:00:00Z", stale: true } });
  const body = openTab(p, "chef");
  const pre = descendants(body, "chef-text")[0];
  assert.equal(pre.tagName, "pre");
  assert.equal(pre.textContent, text);
  assert.equal(pre.children.length, 1, "un seul nœud texte");
  assert.match(descendants(body, "chef-stale")[0].textContent, /reprise d'une relève précédente/);
  assert.equal(detailsIn(body)[0].open, false, "repliée");
});

test("chef : bandeau de la relève, un texte par état", () => {
  const cases = [
    [relay("requested"), /^Passation demandée : le chef l'écrit \(10 min au plus\)$/],
    [relay("ready"), /^Passation remise/],
    [relay("stopping"), /^Arrêt de l'ancien chef/],
    [relay("launching"), /^Lancement du nouveau chef/],
    [relay("done"), /^Nouveau chef lancé à \d\d h \d\d$/],
    [relay("failed", { reason: "l'ancien chef ne s'arrête pas" }), /^Relève échouée : l'ancien chef ne s'arrête pas$/],
  ];
  for (const [current, want] of cases) {
    const p = chefPage({ current, requestTimeoutMs: 600000 });
    assert.match(p.byId["board-handover"].textContent, want, current.state);
    assert.equal(p.byId["board-handover"].hidden, false);
  }
  const none = chefPage({});
  assert.equal(none.byId["board-handover"].hidden, true);
  assert.equal(chefPage(undefined).byId["board-handover"].hidden, true);
});

const agoISO = (ms) => new Date(NOW5 - ms).toISOString();
// livePage : comme chefPage, mais les sessions vivantes survivent aux rafraîchissements de la liste
// que les clics laissent passer (la liste du faux serveur est vide).
const livePage = async (handover, live) => {
  const p = chefPage(handover);
  await p.tick();
  await p.tick();
  p.get("sessions = " + JSON.stringify(live));
  p.get("renderBoard")(NOW5);
  return p;
};
const labelsOf = (body) => descendants(body, "chef-go").map((b) => b.textContent);

test("chef : un chef vivant sans relève offre « Nouveau chef », confirmé avant l'envoi", async () => {
  const p = await livePage({ requestTimeoutMs: 600000 }, [liveChefSession()]);
  const body = openTab(p, "chef");
  assert.deepEqual(labelsOf(body), ["Nouveau chef"]);
  await click(p, launchBtn(body, "Nouveau chef"));
  assert.deepEqual(plain(p.posts), [], "rien n'est envoyé avant la confirmation");
  assert.match(descendants(p.byId["drawer-body"], "chef-ask")[0].textContent, /passation au chef/);
  await click(p, launchBtn(p.byId["drawer-body"], "Confirmer"));
  assert.deepEqual(plain(p.posts.map((x) => [x.url, x.body])), [["/api/chef/handover", {}]]);
});

test("chef : une demande récente n'offre aucun bouton, la demande trop vieille offre « Arrêter et relancer »", async () => {
  const live = [liveChefSession()];
  const recent = chefPage({ requestTimeoutMs: 600000, current: relay("requested", { trigger: "page", createdAt: agoISO(9 * 60000) }) }, live);
  assert.deepEqual(labelsOf(openTab(recent, "chef")), []);
  const old = await livePage({ requestTimeoutMs: 600000, current: relay("requested", { trigger: "page", createdAt: agoISO(11 * 60000) }) }, live);
  const body = openTab(old, "chef");
  assert.deepEqual(labelsOf(body), ["Arrêter et relancer"]);
  await click(old, launchBtn(body, "Arrêter et relancer"));
  const ask = descendants(old.byId["drawer-body"], "chef-ask")[0].textContent;
  assert.match(ask, /savait sans l'avoir écrit est perdu/);
  assert.deepEqual(plain(old.posts), []);
  await click(old, launchBtn(old.byId["drawer-body"], "Confirmer"));
  assert.deepEqual(plain(old.posts.map((x) => [x.url, x.body])), [["/api/chef/restart", {}]]);
});

test("chef : après un échec dont l'ancien vit, seulement « Arrêter et relancer », avec la raison", () => {
  const failed = relay("failed", { reason: "x", newId: "" });
  const p = chefPage({ current: failed }, [liveChefSession()]);
  const body = openTab(p, "chef");
  assert.deepEqual(labelsOf(body), ["Arrêter et relancer"]);
  assert.match(body.textContent, /L'ancien chef vit mais n'écoute plus la page/);
  // Le chef vivant est le nouveau, démarré en retard : rien à relancer.
  const late = chefPage({ current: relay("failed", { newId: "abcd1234" }) }, [liveChefSession()]);
  assert.deepEqual(labelsOf(openTab(late, "chef")), ["Nouveau chef"]);
});

test("chef : restartReason ne vaut que pour un chef en arrière-plan", () => {
  const h = { requestTimeoutMs: 600000, current: relay("requested", { createdAt: agoISO(11 * 60000) }) };
  const p = chefPage({});
  const reason = p.get("restartReason");
  assert.notEqual(reason(h, { shortId: "a", kind: "background" }, NOW5), "");
  assert.equal(reason(h, { shortId: "a", kind: "interactive" }, NOW5), "");
  assert.equal(reason(h, null, NOW5), "");
});

test("chef : le tiroir se redessine quand seul le temps franchit le délai de la demande", () => {
  const h = { name: "chef", requestTimeoutMs: 600000, current: relay("requested", { createdAt: agoISO(9 * 60000) }) };
  const p = chefPage(h, [liveChefSession()]);
  const key = p.get("drawerKeyOf");
  assert.notEqual(key(p.get("board"), NOW5), key(p.get("board"), NOW5 + 2 * 60000));
});

test("chef : pendant ready, stopping ou launching avec l'ancien vivant, aucun bouton", () => {
  for (const state of ["ready", "stopping", "launching"]) {
    const p = chefPage({ current: relay(state, { createdAt: agoISO(60 * 60000) }) }, [liveChefSession()]);
    assert.deepEqual(labelsOf(openTab(p, "chef")), [], state);
  }
});

test("chef : le tick fait apparaître « Arrêter et relancer » quand la demande passe le délai", () => {
  const real = (ms) => new Date(Date.now() - ms).toISOString();
  const p = drawerPage({ handover: { name: "chef", requestTimeoutMs: 600000, current: relay("requested", { trigger: "page", createdAt: real(60000) }) } });
  p.get("sessions").push(liveChefSession());
  // Rendu au jour d'aujourd'hui : seul le tick peut redessiner le tiroir (pas le changement de jour).
  p.get("renderBoard")(Date.now());
  assert.deepEqual(labelsOf(openTab(p, "chef")), []);
  p.get("board").handover.current.createdAt = real(11 * 60000);
  p.get("updateAges")();
  assert.deepEqual(labelsOf(p.byId["drawer-body"]), ["Arrêter et relancer"]);
});

test("chef : le tick efface « Nouveau chef lancé » passé l'heure", () => {
  const real = (ms) => new Date(Date.now() - ms).toISOString();
  const p = drawerPage({ handover: { name: "chef", current: relay("done", { updatedAt: real(30 * 60000) }) } });
  p.get("renderBoard")(Date.now());
  assert.equal(p.byId["board-handover"].hidden, false);
  p.get("board").handover.current.updatedAt = real(61 * 60000);
  p.get("updateAges")();
  assert.equal(p.byId["board-handover"].hidden, true);
});

test("chef : un refus du serveur reste affiché sous le bouton", async () => {
  const p = chefPage({});
  await click(p, launchBtn(openTab(p, "chef"), "Lancer un chef"));
  p.replies.push({ status: 409, body: JSON.stringify({ error: "un chef vit déjà (abcd1234)" }) });
  await click(p, launchBtn(p.byId["drawer-body"], "Confirmer"));
  assert.match(descendants(p.byId["drawer-body"], "chef-err")[0].textContent, /un chef vit déjà/);
  assert.ok(launchBtn(p.byId["drawer-body"], "Lancer un chef"));
});

test("chef : reauth envoie vers Authelia par la voie datée, une seule fois en 2 minutes", async () => {
  const p = chefPage({});
  const reauth = { status: 403, body: JSON.stringify({ error: "reconnexion Authelia requise", reauth: true }) };
  const launch = async () => {
    await click(p, launchBtn(p.byId["drawer-body"], "Lancer un chef") || launchBtn(openTab(p, "chef"), "Lancer un chef"));
    p.replies.push(reauth);
    await click(p, launchBtn(p.byId["drawer-body"], "Confirmer"));
  };
  openTab(p, "chef");
  await launch();
  assert.equal(p.assigned.length, 1);
  assert.match(p.assigned[0], /^\/auth\/login\?next=.*&terminal=1$/);
  await launch();
  assert.equal(p.assigned.length, 1, "pas de seconde redirection");
  assert.match(descendants(p.byId["drawer-body"], "chef-err")[0].textContent, /n'a pas suffi/);
});

test("chef : le nom de la session du chef vient du serveur, pas de la page", () => {
  const other = { ...liveChefSession(), name: "review214-fake" };
  const p = chefPage({ name: "review214-fake" }, [{ ...liveChefSession(), shortId: "ffff0000" }, other]);
  const body = openTab(p, "chef");
  assert.match(body.textContent, /Chef abcd1234/);
  assert.ok(!labelsOf(body).includes("Lancer un chef"));
  const none = chefPage({ name: "autre" }, [liveChefSession()]);
  assert.ok(launchBtn(openTab(none, "chef"), "Lancer un chef"), "le chef nommé « chef » n'est pas celui de ce serveur");
});

test("chef : « Nouveau chef lancé » disparaît après une heure même si le tableau ne bouge pas", () => {
  const p = chefPage({ current: relay("done") });
  assert.notEqual(p.byId["board-handover"].textContent, "");
  const h = p.get("board").handover;
  const at = Date.parse(h.current.updatedAt);
  assert.equal(p.get("handoverBanner")(h, at + 59 * 60000) !== "", true);
  assert.equal(p.get("handoverBanner")(h, at + 61 * 60000), "");
  p.get("renderHandover")(at + 61 * 60000);
  assert.equal(p.byId["board-handover"].hidden, true);
});

test("chef : le bandeau de relève n'a pas le pictogramme de pause", () => {
  assert.match(html, /\.handover-banner::before \{ content: none; \}/);
});

test("backlog : colonnes ouvertes ou fermées gardées d'un chargement au suivant, par navigateur", () => {
  const items = [item("a", "validate"), item("b", "build"), item("c", "trial")];
  const p = backlogPage(items, {}, "#backlog", true);
  // Téléphone : À valider fermée, En cours ouverte (l'inverse du défaut).
  const [validate, build] = columns(p);
  validate.open = false; validate.listeners.toggle();
  build.open = true; build.listeners.toggle();
  const again = backlogPage(items, {}, "#backlog", true, { storage: p.storage });
  assert.deepEqual(columns(again).map((c) => c.open), [false, true, false, true, false]);
  // Un navigateur sans mémoire garde les défauts.
  assert.deepEqual(columns(backlogPage(items, {}, "#backlog", true)).map((c) => c.open), [true, false, false, true, false]);
});

test("backlog : le toggle livré pour l'ouverture par défaut n'est pas un choix et ne s'enregistre pas", () => {
  const items = [item("a", "validate"), item("b", "build")];
  const p = backlogPage(items, {}, "#backlog", true);
  for (const c of columns(p)) c.listeners.toggle();
  assert.equal(p.storage.kanban_columns_open, undefined);
  // Un vrai clic, même vers la valeur par défaut après un autre choix, s'enregistre.
  const build = columns(p)[1];
  build.open = true; build.listeners.toggle();
  build.open = false; build.listeners.toggle();
  assert.equal(p.storage.kanban_columns_open, '{"ready":false}');
});

test("backlog : mémoire des colonnes illisible ou stockage refusé, les défauts valent et le choix tient pour la page", () => {
  const items = [item("a", "validate"), item("b", "build")];
  for (const opts of [{ refuseWrites: true }, { storage: { kanban_columns_open: "5" } }, { storage: { kanban_columns_open: '{"build":"x"}' } }]) {
    const p = backlogPage(items, {}, "#backlog", true, opts);
    assert.deepEqual(columns(p).map((c) => c.open), [true, false, false, true, false], JSON.stringify(opts));
    columns(p)[1].open = true; columns(p)[1].listeners.toggle();
    p.get("renderBoard")(NOW5);
    assert.equal(columns(p)[1].open, true, JSON.stringify(opts));
  }
});

// La réponse de /api/sessions est un objet : la vue, puis le rattachement.
const sessionIn = (name) => agent({ sessionId: "cccccccc-0000-4000-8000-00000000000" + name.length, name, status: "busy" });
const listError = (p) => p.byId["list-error"].textContent;
const cardsIn = (p) => descendants(p.byId.live, "card");

test("liste : une réponse qui n'est pas un objet avec sessions → réponse inattendue", async () => {
  const p = page([raw([sessionIn("a")])]);
  await p.tick();
  assert.equal(listError(p), "Liste indisponible : réponse inattendue");
  assert.equal(cardsIn(p).length, 0);
});

test("liste : une vue périmée s'affiche avec son erreur", async () => {
  const p = page([raw(served([sessionIn("a")], { error: "panne" }))]);
  await p.tick();
  assert.equal(cardsIn(p).length, 1);
  assert.equal(listError(p), "Liste indisponible : panne");
  assert.equal(p.byId["list-error"].title, "Liste indisponible : panne");
});

test("liste : une vue inconnue ne remplace pas une liste connue", async () => {
  const p = page([raw(served([sessionIn("a")])), raw(served([], { known: false, error: "panne" }))]);
  await p.tick();
  assert.equal(cardsIn(p).length, 1);
  await p.refresh();
  assert.equal(cardsIn(p).length, 1);
  assert.equal(p.byId["side-toggle"].textContent, "Sessions (1)");
  assert.equal(listError(p), "Liste indisponible : panne");
});

test("liste : une vue inconnue avant toute liste laisse la page non chargée", async () => {
  const p = page([raw(served([], { known: false, error: "panne" }))]);
  await p.tick();
  assert.equal(p.byId["side-toggle"].textContent, "Sessions");
  assert.equal(p.byId.empty.hidden, true);
  assert.equal(listError(p), "Liste indisponible : panne");
});

// Le rattachement vient du serveur : la page range les cartes comme il les donne.
test("rattachement reçu : la carte montre l'état, le groupe et « sa ligne dit » du serveur", async () => {
  const a = agent({ sessionId: A1, name: "w", status: "busy" });
  const b = agent({ sessionId: A2, name: "fini", status: "", live: false, state: "done" });
  const resp = served([a, b], {
    live: [entryOf(a, "run", { line: "w", lineSays: "you" })],
    ended: [entryOf(b, "done")],
  });
  const p = page([raw(resp)]);
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), sessions: [{ name: "w", sessionId: "abcd1234", role: "reviewer", state: "you", now: "relit" }] }) });
  await p.tick();
  const [live] = p.byId.live.children;
  assert.equal(live.className, "card run");
  assert.match(live.textContent, /sa ligne dit « t.attend »/);
  assert.match(live.textContent, /reviewer/);
  assert.match(live.textContent, /relit/);
  assert.equal(p.byId.done.children[0].className, "card done");
  assert.equal(p.byId["done-summary"].textContent, "Terminées (1)");
});

test("avant la première réponse : colonne des sessions vide, ni puce d'assignée ni pastille de relecteur", async () => {
  const p = page([{ status: 502, body: "Bad Gateway" }]);
  const lines = [{ name: "w", sessionId: "aaaaaaaa", state: "run", role: "worker", item: "a" }, revLine("review-1", "run")];
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), projects: [{ id: "web", title: "Vue web" }], items: [item("a", "review", { assignee: "w", assigneeId: "aaaaaaaa" })], sessions: lines }) });
  await p.tick();
  p.get("renderBoard")(NOW5);
  assert.deepEqual(plain(joinedOf(p, null, lines)), { chef: null, live: [], ended: [] });
  assert.equal(p.byId.live.children.length, 0);
  assert.deepEqual(whoOf(p, "a"), ["w"]);
  assert.equal(descendants(cardOf(p, "a"), "chip").length, 0);
});

test("rattachement reçu : une ligne supprimée avant la réponse ; l'entrée sans session disparaît, celle avec session perd sa ligne ; une ligne neuve n'a pas de carte avant la réponse suivante", async () => {
  const a = agent({ sessionId: A1, name: "s", status: "busy" });
  const resp = served([a], { live: [entryOf(a, "run", { line: "w" }), entry({ line: "x", state: "hold" })] });
  const p = page([raw(resp)]);
  // Le tableau change avant que la réponse n'arrive : « w » et « x » n'existent plus, « neuve » est apparue.
  p.board.on.board({ data: JSON.stringify({ ...sampleBoard(), sessions: [{ name: "neuve", state: "run", now: "n", updatedAt: "2026-12-05T09:00:00Z" }] }) });
  await p.tick();
  const cards = p.byId.live.children;
  assert.equal(cards.length, 1);
  assert.match(cards[0].textContent, /^s/);
  assert.equal(p.byId.live.children.some((c) => c.textContent.includes("neuve") || c.textContent.includes("x")), false);
  assert.equal(descendants(cards[0], "now").length, 0);
});

const T0 = "2026-12-08T10:00:00Z";
const secondsAfter = (n) => new Date(Date.parse(T0) + n * 1000).toISOString();
const boardWith = (n) => ({ data: JSON.stringify({ ...sampleBoard(), points: [{ id: "p" + n, open: true }] }) });

test("liste : un changement du tableau relit la liste tout de suite si la dernière lecture a plus d'une seconde", async () => {
  const p = frozenAt(T0, () => page([ok("[]")]));
  await p.tick();
  assert.equal(listFetches(p).length, 1);
  p.setClock(secondsAfter(2));
  p.board.on.board(boardWith(1));
  await p.tick();
  assert.equal(listFetches(p).length, 2);
});

test("liste : trois changements du tableau en 200 ms pendant une lecture → une seule lecture de plus, à la fin de la seconde", async () => {
  let p;
  const during = () => {
    p.board.on.board(boardWith(1));
    p.setClock(secondsAfter(0.1));
    p.board.on.board(boardWith(2));
    p.setClock(secondsAfter(0.2));
    p.board.on.board(boardWith(3));
  };
  p = frozenAt(T0, () => page([ok("[]"), { ...ok("[]"), during }, ok("[]")]));
  await p.tick();
  p.setClock(secondsAfter(3));
  await p.refresh();
  // Une lecture en vol, trois changements : une lecture prévue, pas encore partie.
  assert.equal(listFetches(p).length, 2);
  assert.equal(p.soon.length, 1);
  await p.flushSoon();
  assert.equal(listFetches(p).length, 3);
  assert.equal(p.soon.length, 0);
});

test("liste : la relecture des 3 s passe par le même plafond", async () => {
  const p = frozenAt(T0, () => page([ok("[]")]));
  await p.tick();
  p.setClock(secondsAfter(2));
  p.board.on.board(boardWith(1));
  await p.tick();
  assert.equal(listFetches(p).length, 2);
  // La relecture des 3 s tombe moins d'une seconde après la lecture du tableau : elle attend.
  p.setClock(secondsAfter(2.5));
  await p.firePoll();
  assert.equal(listFetches(p).length, 2);
  assert.equal(p.soon.length, 1);
  await p.flushSoon();
  assert.equal(listFetches(p).length, 3);
});

test("liste : un battement seul (clé du tableau inchangée) ne relit pas la liste", async () => {
  const p = frozenAt(T0, () => page([ok("[]")]));
  await p.tick();
  const beat = (at) => ({ data: JSON.stringify({ ...sampleBoard(), chef: { listeningAt: at } }) });
  p.setClock(secondsAfter(2));
  p.board.on.board(beat(secondsAfter(-10)));
  await p.tick();
  assert.equal(listFetches(p).length, 2);
  p.setClock(secondsAfter(4));
  p.board.on.board(beat(secondsAfter(-5)));
  await p.tick();
  assert.equal(listFetches(p).length, 2);
});

test("liste : une demande arrivée pendant une lecture, relancée tout de suite, ne double pas la relecture des 3 s", async () => {
  let p;
  // La lecture dure plus d'une seconde : la demande en attente repart aussitôt, dans un runList imbriqué.
  const during = () => {
    p.board.on.board(boardWith(1));
    p.setClock(secondsAfter(5));
  };
  p = frozenAt(T0, () => page([ok("[]"), { ...ok("[]"), during }, ok("[]")]));
  await p.tick();
  p.setClock(secondsAfter(3));
  await p.refresh();
  assert.equal(listFetches(p).length, 3);
  assert.equal(p.polls.length, 1, "une seule relecture de 3 s armée");
});

test("liste : une horloge qui recule ne retarde pas la lecture de plus d'une seconde", async () => {
  const p = frozenAt(T0, () => page([ok("[]")]));
  await p.tick();
  p.setClock(secondsAfter(-3600));
  p.board.on.board(boardWith(1));
  await p.tick();
  assert.equal(p.soon.length, 1);
  assert.equal(p.soon[0].delay <= 1000, true);
});
