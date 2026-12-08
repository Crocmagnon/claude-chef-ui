"use strict";

const $ = (id) => document.getElementById(id);
const el = (tag, cls, text) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
};

const KIND = { user: "Utilisateur", command: "Utilisateur", assistant: "Claude", tool: "Outil" };

// Fragment de la vue du tableau ; tout autre fragment désigne une session.
const BOARD_VIEW = "tableau";
const BACKLOG_VIEW = "backlog";
// Fragment de la vue terminal d'une session : #<sessionId>/terminal.
const TERMINAL_SUFFIX = "/terminal";
const viewOf = (hash) => {
  const h = hash.slice(1).replace(/\/terminal$/, "");
  return h === BOARD_VIEW || h === BACKLOG_VIEW ? "" : h;
};
const terminalViewOf = (hash) => Boolean(viewOf(hash)) && hash.endsWith(TERMINAL_SUFFIX);

let sessions = [];
let board = null;
// Contradictions des cartes, par id de carte : [{ kind, text }], calculées par le serveur.
let contradictions = {};
let joined = { chef: null, live: [], ended: [] };
// La dernière réponse de /api/sessions acceptée : la vue, le rattachement, l'assignée et les
// relecteurs de chaque carte (items) ; null avant la première.
let served = null;
// Les cartes de joined par leur clé, pour retrouver l'assignée et les relecteurs d'une carte.
let cardByKey = new Map();
let listText = null;
let loaded = false;
let selected = viewOf(location.hash);
// Connexion : le serveur, quand il gère des sessions, exige avec le cookie une clé de page rangée
// ici par sa page de retour. Elle est relue à chaque requête : un autre onglet a pu se reconnecter.
const KEY_STORAGE = "chef_key";
const LOGIN_MARK = "chef_login_at";
const LOGIN_RETRY_MS = 60000;
let redirecting = false;
let loginFailed = false; // l'erreur anti-boucle est affichée

const pageKey = () => localStorage.getItem(KEY_STORAGE) || "";

// withKey ajoute la clé en paramètre k : un EventSource ne peut pas poser d'en-tête.
function withKey(url) {
  const key = pageKey();
  if (!key) return url;
  return url + (url.includes("?") ? "&" : "?") + "k=" + encodeURIComponent(key);
}

async function api(url) {
  const key = pageKey();
  const r = await fetch(url, key ? { headers: { "X-Chef-Key": key } } : undefined);
  const login = r.status === 401 && r.headers.get("X-Chef-Login");
  if (login) loginRequired(login, key);
  // Un autre onglet s'est reconnecté : l'erreur n'a plus lieu d'être, la page reprend la main.
  if (r.ok && loginFailed) {
    loginFailed = redirecting = false;
    $("login-error").hidden = true;
  }
  return r;
}

// loginRequired : le 401 porte X-Chef-Login quand le serveur sait ouvrir une session ; sans lui
// (basic auth seule), le navigateur gère le mot de passe et la page n'a rien à faire.
function loginRequired(loginPath, sentKey) {
  if (redirecting) return;
  if (sentKey) {
    // Une autre clé que celle envoyée : un autre onglet vient de se reconnecter, la prochaine
    // interrogation l'enverra.
    if (pageKey() !== sentKey) return;
    localStorage.removeItem(KEY_STORAGE);
  }
  redirecting = true;
  const next = encodeURIComponent(location.pathname + location.search + location.hash);
  const last = Number(sessionStorage.getItem(LOGIN_MARK));
  // Sans ce garde-fou, un navigateur qui refuse de garder le cookie ferait boucler la connexion.
  if (last && Date.now() - last < LOGIN_RETRY_MS) {
    const a = document.createElement("a");
    a.setAttribute("href", "/auth/basic?next=" + next);
    a.textContent = "/auth/basic";
    $("login-error").replaceChildren("La connexion ne tient pas : essaie avec le mot de passe, ", a, ".");
    $("login-error").hidden = false;
    loginFailed = true;
    return;
  }
  sessionStorage.setItem(LOGIN_MARK, String(Date.now()));
  location.assign(loginPath + "?next=" + next);
}

const SESSION_ID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

function age(iso, now = Date.now()) {
  const s = Math.max(0, (now - Date.parse(iso)) / 1000);
  if (!isFinite(s)) return "";
  if (s < 60) return "à l'instant";
  if (s < 3600) return Math.floor(s / 60) + " min";
  if (s < 86400) return Math.floor(s / 3600) + " h";
  return Math.floor(s / 86400) + " j";
}

// Quotas d'usage : la statusline écrit le fichier à chaque message, il vieillit sans session active.
const STALE_AFTER_MS = 30 * 60 * 1000;
const PARIS_DAY = new Intl.DateTimeFormat("fr-FR", { timeZone: "Europe/Paris", year: "numeric", month: "numeric", day: "numeric" });
const PARIS_TIME = new Intl.DateTimeFormat("fr-FR", { timeZone: "Europe/Paris", hour: "2-digit", minute: "2-digit" });
const PARIS_DATE = new Intl.DateTimeFormat("fr-FR", { timeZone: "Europe/Paris", weekday: "short", day: "2-digit", month: "2-digit" });
const PARIS_WEEKDAY = new Intl.DateTimeFormat("fr-FR", { timeZone: "Europe/Paris", weekday: "short", day: "numeric" });
const PARIS_PARTS = new Intl.DateTimeFormat("en-GB", {
  timeZone: "Europe/Paris", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
});

// Heure de Paris avec les secondes, pour le transcript : « 23:15:30 ».
const PARIS_CLOCK = new Intl.DateTimeFormat("en-GB", {
  timeZone: "Europe/Paris", hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23",
});
const parisClock = (iso) => (validDate(iso) ? PARIS_CLOCK.format(new Date(iso)) : "");

function parisParts(iso) {
  return Object.fromEntries(PARIS_PARTS.formatToParts(new Date(iso)).map((p) => [p.type, p.value]));
}

const validDate = (iso) => Number.isFinite(Date.parse(iso));

// Jour civil de Paris, "AAAA-MM-JJ" : celui de « Fait aujourd'hui », pas le jour UTC. "" pour une
// date illisible.
function parisDay(iso) {
  if (!validDate(iso)) return "";
  const p = parisParts(iso);
  return p.year + "-" + p.month + "-" + p.day;
}

function parisTime(iso) {
  if (!validDate(iso)) return "";
  const p = parisParts(iso);
  return p.hour + ":" + p.minute;
}

function formatPercent(p) {
  return Math.round(p) + " %";
}

// Heure de remise à zéro en heure de Paris ; le jour et la date s'ajoutent s'ils diffèrent d'aujourd'hui.
function formatReset(iso, now = Date.now()) {
  const d = new Date(iso);
  const time = PARIS_TIME.format(d);
  if (PARIS_DAY.format(d) === PARIS_DAY.format(now)) return time;
  return PARIS_DATE.format(d) + " " + time;
}

// « à l'instant », « il y a 5 min », ou "" pour une date illisible.
function ago(iso, now = Date.now()) {
  const a = age(iso, now);
  return a === "" || a === "à l'instant" ? a : "il y a " + a;
}

function usageAge(iso, now = Date.now()) {
  return "mis à jour " + ago(iso, now);
}

const usageStale = (iso, now = Date.now()) => now - Date.parse(iso) > STALE_AFTER_MS;

const WEEK_DAYS = 7;
const DAY_MS = 24 * 3600 * 1000;

// Heures travaillées (heure de Paris) qui décident du nom d'un cran.
const WORK_START = 8;
const WORK_END = 18;

// L'instant (ms) où il est h heures à Paris le jour civil y-m-d (m de 1 à 12), heure d'été comprise.
function parisInstant(y, m, d, h) {
  const target = Date.UTC(y, m - 1, d, h);
  let t = target;
  for (let i = 0; i < 2; i++) {
    const p = parisParts(t);
    t += target - Date.UTC(+p.year, +p.month - 1, +p.day, +p.hour, +p.minute);
  }
  return t;
}

// Le jour civil de Paris [année, mois, jour] qui contient le plus d'heures travaillées dans la
// fenêtre [from, to[ ; à égalité, celui où elle finit.
function workedDay(from, to) {
  const first = parisParts(from);
  const last = parisParts(to - 1);
  const lastDay = Date.UTC(+last.year, +last.month - 1, +last.day);
  let best = null;
  let bestMs = -Infinity;
  // Tous les jours civils touchés : un cran de 24 h en touche trois la nuit d'un changement d'heure.
  for (let k = 0; ; k++) {
    const day = new Date(Date.UTC(+first.year, +first.month - 1, +first.day + k));
    if (day.getTime() > lastDay) break;
    const [y, m, d] = [day.getUTCFullYear(), day.getUTCMonth() + 1, day.getUTCDate()];
    const ms = Math.min(to, parisInstant(y, m, d, WORK_END)) - Math.max(from, parisInstant(y, m, d, WORK_START));
    if (ms >= bestMs) [best, bestMs] = [[y, m, d], ms];
  }
  return best;
}

// Légende des crans : le jour qui contient le plus de leurs heures travaillées (8 h à 18 h, Paris),
// donc, avec une remise à zéro à 21 h, le lendemain du jour où le cran commence. L'infobulle donne
// ses deux bornes : les crans vont de l'heure de remise à zéro à la même heure, pas de minuit à
// minuit, et cette heure vient de resetsAt, pas d'une constante.
function weekLegend(resetsAt, days, current) {
  const end = Date.parse(resetsAt);
  const row = el("div", "week-days");
  for (let i = 0; i < days; i++) {
    const from = new Date(end - (days - i) * DAY_MS);
    const to = new Date(end - (days - i - 1) * DAY_MS);
    const [y, m, d] = workedDay(+from, +to);
    const cell = el("span", i + 1 === current ? "cur" : "", PARIS_WEEKDAY.format(parisInstant(y, m, d, 12)));
    cell.setAttribute("title", PARIS_WEEKDAY.format(from) + " " + PARIS_TIME.format(from) + " → " + PARIS_WEEKDAY.format(to) + " " + PARIS_TIME.format(to));
    row.append(cell);
  }
  return row;
}

// days > 0 découpe la jauge en autant de jours : un repère par jour, et la part de la fenêtre déjà
// écoulée, pour voir si la consommation prend sur les jours suivants.
function quota(label, w, now, days = 0) {
  const q = el("div", "quota");
  const head = el("div", "quota-head");
  head.append(el("span", "", label), el("span", "pct", formatPercent(w.usedPercent)));
  const shown = Math.round(w.usedPercent);
  const bar = el("div", "bar" + (shown >= 100 ? " full" : shown >= 80 ? " high" : ""));
  const fill = el("span");
  fill.style.width = Math.min(100, Math.max(0, w.usedPercent)) + "%";
  bar.append(fill);
  let reset = "remise à zéro " + formatReset(w.resetsAt, now);
  let legend = null;
  if (days > 0) {
    const mark = (cls, part) => {
      const i = el("i", cls);
      i.style.left = part * 100 + "%";
      return i;
    };
    for (let d = 1; d < days; d++) bar.append(mark("tick", d / days));
    const left = (Date.parse(w.resetsAt) - now) / (days * DAY_MS);
    const elapsed = Math.min(1, Math.max(0, 1 - left));
    const day = Math.min(days, Math.floor(elapsed * days) + 1);
    // Part « permise » : jusqu'à la fin du jour en cours, en zone claire derrière le remplissage.
    // Un trait au bout se lisait comme une limite déjà franchie ; l'avance ne se signale que si
    // elle est réelle, et seul le dépassement passe à l'orange (pas tout, comme à 80 %).
    const part = day / days;
    const allowed = el("i", "allowed");
    allowed.dataset.part = String(part);
    allowed.style.width = part * 100 + "%";
    bar.append(allowed);
    // Moins d'un point de dépassement ferait un orange de quelques pixels : pas d'avance.
    if (shown < 80 && w.usedPercent - part * 100 >= 1) {
      bar.className += " ahead";
      const split = (part * 100 * 100) / w.usedPercent + "%";
      fill.style.background = "linear-gradient(to right, var(--run) " + split + ", var(--you) " + split + ")";
    }
    reset += " · jour " + day + "/" + days;
    legend = weekLegend(w.resetsAt, days, day);
  }
  q.append(head, bar);
  if (legend) q.append(legend);
  q.append(el("div", "quota-reset", reset));
  return q;
}

// Une date illisible n'afficherait que « Invalid Date » et une remise à zéro passée ne dit plus rien
// (comme côté serveur) : la fenêtre est écartée, et le bloc entier si l'horodatage de l'écriture
// est illisible.
const validWindow = (w, now) => w && Date.parse(w.resetsAt) > now;

function renderUsage(u, now = Date.now()) {
  if (!Number.isFinite(Date.parse(u.writtenAt))) {
    $("usage").hidden = true;
    return;
  }
  const bars = [];
  if (validWindow(u.fiveHour, now)) bars.push(quota("Session (5 h)", u.fiveHour, now));
  if (validWindow(u.sevenDay, now)) bars.push(quota("Semaine", u.sevenDay, now, WEEK_DAYS));
  $("usage-bars").replaceChildren(...bars);
  $("usage-age").textContent = usageAge(u.writtenAt, now);
  $("usage").classList.toggle("stale", usageStale(u.writtenAt, now));
  $("usage").hidden = bars.length === 0;
}

// Sur erreur réseau ou serveur, le dernier snapshot est re-rendu : l'âge et le grisé avancent, sans
// bruit pour une donnée accessoire.
let lastUsage = null;
async function refreshUsage() {
  try {
    const r = await api("/api/usage");
    if (r.status === 204) {
      lastUsage = null;
      $("usage").hidden = true;
    } else if (r.ok) {
      lastUsage = await r.json();
      renderUsage(lastUsage);
    } else if (lastUsage) {
      renderUsage(lastUsage);
    }
  } catch (_) {
    if (lastUsage) renderUsage(lastUsage);
  } finally {
    setTimeout(refreshUsage, 60000);
  }
}

// L'état d'une session (arrêtée, finie, bloquée, t'attend, travaille, attend, au repos) est calculé
// par le serveur (board.Join) : la page n'en montre que le libellé.
const STATES = { you: "t'attend", run: "travaille", hold: "attend", done: "finie", idle: "au repos", stopped: "arrêtée", blocked: "bloquée" };
const stateNamed = (key) => ({ key, label: STATES[key] });

const lastPart = (path) => (path || "").replace(/\/+$/, "").split("/").pop();

// Dépôt et worktree : derniers éléments du dossier et du worktree (celui de la ligne du tableau,
// sinon celui du dossier s'il est sous .claude/worktrees) ; wt vide s'il n'y en a pas.
function repoParts(cwd, worktree) {
  const m = /^(.*)\/\.claude\/worktrees\/([^/]+)/.exec(cwd || "");
  const repo = lastPart(m ? m[1] : cwd);
  const wt = lastPart(worktree) || (m ? m[2] : "");
  return { repo, wt: wt === repo ? "" : wt };
}

// « dépôt · worktree ».
function repoAndWorktree(cwd, worktree) {
  const { repo, wt } = repoParts(cwd, worktree);
  return wt ? repo + " · " + wt : repo;
}

// Les cartes des sessions, rangées comme le serveur les a rattachées : celle du chef, les vivantes,
// les terminées. resp est la dernière réponse de /api/sessions (null avant la première : rien à
// montrer). Les sessions viennent de la réponse ; la ligne d'une entrée est relue par son nom dans
// le tableau du moment, qui a pu changer depuis la réponse : une ligne supprimée ou renommée est
// perdue (l'entrée disparaît si elle n'avait pas de session), une ligne neuve n'a pas d'entrée avant
// la réponse suivante.
function joinedFrom(resp, lines, chef) {
  const out = { chef: null, live: [], ended: [] };
  if (!resp) return out;
  const bySession = new Map(resp.sessions.map((x) => [x.sessionId, x]));
  const byName = new Map(lines.map((x) => [x.name, x]));
  const card = (e) => {
    const a = (e.sessionId && bySession.get(e.sessionId)) || null;
    const l = (e.line && byName.get(e.line)) || null;
    if (!a && !l) return null;
    const { repo, wt } = repoParts(a ? a.cwd : l.repo, l && l.worktree);
    return {
      key: e.key,
      name: a ? a.name || "(sans nom)" : l.name,
      session: a,
      line: l,
      state: stateNamed(e.state),
      role: (l && l.role) || "",
      // Ce que dit la ligne quand claude agents la contredit.
      lineSays: e.lineSays || "",
      repo,
      wt,
      where: wt ? repo + " · " + wt : repo,
      now: (l && l.now) || "",
      nowAt: (l && l.updatedAt) || "",
      pr: (l && l.pr) || "",
      offView: !a,
    };
  };
  const cards = (es) => (es || []).map(card).filter(Boolean);
  out.live = cards(resp.live);
  out.ended = cards(resp.ended);
  const c = resp.chef ? card(resp.chef) : null;
  if (c) {
    // La ligne du chef vit dans meta/chef : son mot tient lieu de « now ».
    if (!c.now && chef && chef.word) Object.assign(c, { now: chef.word, nowAt: chef.wordAt || "" });
    out.chef = c;
  }
  return out;
}

// Cartes des sessions non terminées : les vivantes et le chef s'il n'est ni fini ni arrêté. Le
// bouton des sessions et « N sessions » de l'en-tête comptent les mêmes.
function unfinished({ chef, live }) {
  const chefRuns = chef && chef.state.key !== "done" && chef.state.key !== "stopped";
  return chefRuns ? [chef, ...live] : live;
}

const chip = (state) => el("span", "chip " + state.key, state.label);

function ageSpan(iso) {
  const a = el("span", "age", age(iso));
  a.dataset.at = iso;
  return a;
}

// Bitbucket Server (Stash), éventuellement sous un chemin de contexte, puis GitHub (/pull/) et
// Forgejo (Codeberg, /pulls/) : dépôt et numéro.
const PR_URLS = [
  /^[^?#]*\/(?:projects|users)\/[^/]+\/repos\/([^/?#]+)\/pull-requests\/(\d+)(?:[/?#]|$)/,
  /^https?:\/\/[^/]+\/[^/]+\/([^/?#]+)\/pulls?\/(\d+)(?:[/?#]|$)/,
];

// Un encodage invalide reste tel quel.
function decoded(s) {
  try { return decodeURIComponent(s); } catch { return s; }
}

// « PR dépôt#n » : le numéro seul serait ambigu entre dépôts. URL non reconnue : entière.
function prLabel(pr) {
  const m = PR_URLS.map((re) => re.exec(pr)).find(Boolean);
  // Espace insécable : « PR » et son numéro ne se séparent pas en fin de ligne.
  return "PR\u00a0" + (m ? decoded(m[1]) + "#" + m[2] : pr);
}

// Carte : nom et état ; dépôt · worktree ; now et son âge, PR, waitingFor ; sous-agents en cours.
// Une ligne sans session n'a pas de transcript : la carte n'est pas cliquable.
function sessionCard(c) {
  const id = c.session && c.session.sessionId;
  const b = el(id ? "button" : "div", "card " + c.state.key);
  if (id) {
    b.type = "button";
    b.setAttribute("aria-current", String(id === selected));
    b.addEventListener("click", () => { location.hash = hashFor(id); });
  }
  const l1 = el("span", "l1");
  l1.append(el("span", "n", c.name));
  if (c.role) l1.append(el("span", "role", c.role));
  l1.append(chip(c.state));
  b.append(l1);
  if (c.repo || c.wt) {
    const where = el("span", "where");
    where.append(document.createTextNode(c.wt ? c.repo + " · " : c.repo));
    if (c.wt) where.append(el("span", "wt", c.wt));
    b.append(where);
  }

  // Séparés par un vrai espace : collés par une simple marge, ils formeraient un seul mot
  // qu'overflow-wrap couperait n'importe où (« PR #2 » / « 9 »).
  const parts = [];
  if (c.now) parts.push(el("span", "", c.now));
  if (c.now && c.nowAt) parts.push(ageSpan(c.nowAt));
  if (c.pr) {
    const pr = el("span", "pr", prLabel(c.pr));
    pr.setAttribute("title", c.pr);
    parts.push(pr);
  }
  if (c.session && c.session.waitingFor) parts.push(el("span", "waiting-for", c.session.waitingFor));
  if (c.lineSays) parts.push(el("span", "line-says", "sa ligne dit «\u00a0" + STATES[c.lineSays] + "\u00a0»"));
  if (c.offView) parts.push(el("span", "off", "hors de la vue agents"));
  if (parts.length) {
    const now = el("span", "now");
    parts.forEach((n, i) => {
      if (i > 0) now.append(document.createTextNode(" "));
      now.append(n);
    });
    b.append(now);
  }

  // Une session bloquée sans carte : le blocage (règle 3) est sur sa carte de session.
  for (const bl of looseBlockers("session-waiting", c.name)) b.append(blockerNode(bl));

  const subs = (c.session && c.session.subagents) || [];
  if (subs.length) {
    const box = el("span", "subs");
    for (const s of subs) {
      const row = el("span", "sub");
      row.append(el("b", "", s.unknown ? "format inconnu" : s.description || s.type || "sous-agent"), ageSpan(s.startedAt));
      box.append(row);
    }
    b.append(box);
  }
  return b;
}

// Ce qui attend Gabriel d'abord, pour que le rail défilant ne le cache pas : le chef reste en tête,
// puis les sessions qui t'attendent ou bloquées, puis les autres ; l'ordre est gardé dans chaque groupe.
function railOrder(cards, chef) {
  const rank = (c) => (c === chef ? 0 : c.state.key === "you" || c.state.key === "blocked" ? 1 : 2);
  return cards.map((c, i) => ({ c, r: rank(c), i })).sort((a, b) => a.r - b.r || a.i - b.i).map((x) => x.c);
}

// Le texte est coupé ici par « … » : text-overflow ne montre pas toujours l'ellipse sur un texte
// vertical, et un nom coupé sans signe se lirait comme un autre nom. Le nom entier reste en infobulle.
const RAIL_NAME_MAX = 18;
function railName(name) {
  const g = Array.from(name ?? "");
  return g.length > RAIL_NAME_MAX ? g.slice(0, RAIL_NAME_MAX - 1).join("") + "…" : name;
}

// Un nom de moins de RAIL_NAME_MAX caractères peut encore dépasser la pastille (« WWWW… », emoji) et
// Firefox le coupe alors sans « … » : on retire des caractères jusqu'à tenir. Chaque lecture force
// une mise en page : on part d'une estimation proportionnelle, puis on ajuste.
function fitRailName(nm) {
  const g = Array.from(nm.dataset.full ?? "");
  const over = () => nm.scrollHeight > nm.clientHeight + 1;
  if (!over()) return;
  let n = Math.min(g.length, RAIL_NAME_MAX);
  n = Math.max(1, Math.min(n - 1, Math.floor((n * (nm.clientHeight + 1)) / nm.scrollHeight)));
  nm.textContent = g.slice(0, n).join("") + "…";
  while (n > 1 && over()) {
    n--;
    nm.textContent = g.slice(0, n).join("") + "…";
  }
}
// Hors rail (colonne dépliée, écran étroit), #rail est en display:none et toute mesure vaut 0 : on ne
// mesure rien, et on retaille quand le rail apparaît, quand la largeur d'écran change ou que les
// polices arrivent. Les lectures de toutes les pastilles viennent avant toute écriture.
function fitRail() {
  if (!railOn) return;
  const nms = Array.from($("rail").children, (d) => d.children[1]);
  for (const nm of nms) {
    const t = railName(nm.dataset.full);
    if (nm.textContent !== t) nm.textContent = t;
  }
  nms.filter((nm) => nm.scrollHeight > nm.clientHeight + 1).forEach(fitRailName);
}

// Tuile de la colonne réduite : point d'état et nom ; nom et état en infobulle. Comme la carte,
// une ligne sans session n'est pas cliquable.
function railDot(c) {
  const id = c.session && c.session.sessionId;
  const label = c.name + " · " + c.state.label;
  const b = el(id ? "button" : "div", "dot " + c.state.key);
  const nm = el("span", "nm", railName(c.name));
  nm.dataset.full = c.name;
  b.append(el("span", "pt"), nm);
  b.setAttribute("title", label);
  b.setAttribute("aria-label", label);
  if (id) {
    b.type = "button";
    b.setAttribute("aria-current", String(id === selected));
    b.addEventListener("click", () => { location.hash = hashFor(id); });
  } else {
    b.setAttribute("role", "img");
  }
  return b;
}

// Les cartes ne sont reconstruites que si ce qu'elles montrent a changé : un événement du tableau
// qui ne touche que les points ne doit pas faire perdre le focus clavier.
let shown = null;

function renderList() {
  joined = joinedFrom(served, board ? board.sessions : [], board ? board.chef : {});
  cardByKey = new Map([joined.chef, ...joined.live, ...joined.ended].filter(Boolean).map((c) => [c.key, c]));
  // Les compteurs dépendent aussi des faits du tableau, absents de la clé : avant la garde.
  renderFigs();
  renderPause();
  if (drawer.tab === "chef") renderDrawer(renderedAt);
  const key = JSON.stringify([selected, loaded, joined, joined && [joined.chef, ...joined.live, ...joined.ended].filter(Boolean)
    .map((c) => looseBlockers("session-waiting", c.name).map((bl) => [bl.id, blockerLine(bl), lateBlocker(bl)]))]);
  if (key === shown) {
    updateAges();
    return;
  }
  shown = key;
  const { chef, live, ended } = joined;
  $("chef").replaceChildren(...(chef ? [sessionCard(chef)] : []));
  $("pin").hidden = !chef || live.length === 0;
  $("live").replaceChildren(...live.map(sessionCard));
  $("done").replaceChildren(...ended.map(sessionCard));
  $("done-summary").textContent = "Terminées (" + ended.length + ")";
  $("done-group").hidden = ended.length === 0;
  $("rail").replaceChildren(...railOrder(unfinished(joined), chef).map(railDot));
  fitRail();
  $("empty").hidden = !loaded || live.length + ended.length > 0 || chef !== null;
  // Avant la première liste, un compte serait faux (lignes du tableau prises pour orphelines).
  $("side-toggle").textContent = loaded ? "Sessions (" + unfinished(joined).length + ")" : "Sessions";
  renderBacklog();
  updateTitle();
}

function updateAges() {
  for (const a of document.querySelectorAll(".age")) a.textContent = age(a.dataset.at);
  for (const a of document.querySelectorAll(".ago")) a.textContent = a.dataset.prefix + ago(a.dataset.at);
  // Minuit à Paris : « Fait aujourd'hui » change de jour sans que le serveur envoie rien.
  renderHandover(Date.now());
  // « Arrêter et relancer » apparaît quand la demande passe le délai du chef, sans rien du serveur.
  if (board && board.handover) renderDrawer(Date.now());
  if (board && boardDay !== parisDay(new Date().toISOString())) renderBoard();
  // Une réponse ou un geste qui vient de passer les 5 minutes sans transmission passe en alerte, et
  // le chef qui cesse d'écouter change les lignes des gestes.
  else if (board && lateKey() !== drawnLate) {
    renderBoard();
    // Les lignes de blocage des cartes de session suivent les mêmes seuils.
    renderList();
  }
}

// Lecture de /api/sessions. La liste n'est reconstruite que si elle a changé : la reconstruire
// perdrait un clic en cours et le focus clavier.
async function readList() {
  try {
    const r = await api("/api/sessions");
    const text = await r.text();
    let body = null;
    try { body = JSON.parse(text); } catch (_) { /* corps non JSON (502 de Caddy) */ }
    if (!r.ok) throw new Error((body && body.error) || "HTTP " + r.status);
    if (!body || typeof body !== "object" || !Array.isArray(body.sessions)) throw new Error("réponse inattendue");
    // Une panne de claude agents : le serveur rend la dernière liste réussie (périmée) ou, sans elle,
    // une vue inconnue qui ne remplace pas une liste connue.
    const msg = body.error ? "Liste indisponible : " + body.error : "";
    $("list-error").textContent = msg;
    $("list-error").title = msg;
    if (!body.known && loaded) return;
    if (text !== listText) {
      sessions = body.sessions;
      served = body;
      loaded = loaded || body.known;
      renderList();
      syncTerminal();
      listText = text;
    }
  } catch (e) {
    $("list-error").textContent = "Liste indisponible : " + e.message;
    $("list-error").title = $("list-error").textContent;
  }
}

let listInFlight = false; // une lecture de /api/sessions est en cours
let listAgain = false; // une demande est arrivée pendant cette lecture
let listTimer = null; // la lecture prévue à la fin de la seconde
let pollTimer = null; // la relecture des 3 s
let listAt = -Infinity; // début de la dernière lecture (Date.now())

// Une lecture en vol au plus, et au plus une par seconde, toutes causes confondues : les demandes
// qui arrivent pendant une lecture, ou moins d'une seconde après la précédente, se regroupent en
// une seule. Le tableau change souvent, et chaque lecture rend le rattachement des sessions.
function requestList() {
  if (listInFlight) { listAgain = true; return; }
  if (listTimer) return;
  const wait = listAt + 1000 - Date.now();
  if (wait <= 0) runList();
  // Bornée : une horloge qui recule ne doit pas suspendre les lectures.
  else listTimer = setTimeout(runList, Math.min(wait, 1000));
}

async function runList() {
  clearTimeout(listTimer);
  listTimer = null;
  clearTimeout(pollTimer);
  pollTimer = null;
  listInFlight = true;
  listAt = Date.now();
  try {
    await readList();
  } finally {
    listInFlight = false;
    // La liste sert d'horloge aux âges, ceux du tableau compris, même serveur injoignable.
    updateAges();
    const again = listAgain;
    listAgain = false;
    if (again) requestList();
    // requestList peut avoir lancé un runList imbriqué, qui a déjà armé son pollTimer.
    clearTimeout(pollTimer);
    pollTimer = setTimeout(requestList, 3000);
  }
}

function updateTitle() {
  if (!selected) return;
  const all = [joined.chef, ...joined.live, ...joined.ended];
  const c = all.find((x) => x && x.session && x.session.sessionId === selected);
  $("title-name").textContent = c ? c.name : selected;
  $("title-state").replaceChildren(...(c ? [chip(c.state)] : []));
  $("title-cwd").textContent = c ? c.where : "";
}

// Tableau du chef : poussé en entier par /api/board/stream, reconstruit à chaque envoi.
const cmp = (a, b) => (a < b ? -1 : a > b ? 1 : 0);
// Instant d'une date, ou fallback pour une date absente ou illisible.
const timeOr = (iso, fallback) => {
  const t = Date.parse(iso);
  return Number.isFinite(t) ? t : fallback;
};
const PRIORITIES = new Set([1, 2, 3]);
const prioRank = (p) => (PRIORITIES.has(p.priority) ? p.priority : 4);

// Priorité 1, 2, 3 puis non triés ; à égalité, le plus ancien d'abord, sans date en dernier.
function sortPoints(points) {
  return [...points].sort((a, b) => prioRank(a) - prioRank(b) || cmp(timeOr(a.createdAt, Infinity), timeOr(b.createdAt, Infinity)));
}

// Un point ouvert auquel Gabriel a déjà répondu n'attend plus que la session.
const unanswered = (p) => p.open && !(p.replies && p.replies.length);

function headline(openCount) {
  if (openCount === 0) return "Rien ne t'attend";
  if (openCount === 1) return "1 point t'attend";
  return openCount + " points t'attendent";
}

// Compteurs de l'en-tête ; cards : les cartes des sessions non terminées (unfinished).
function counters(cards) {
  const inState = (key) => cards.filter((c) => c.state.key === key).length;
  return {
    sessions: cards.length,
    travaillent: inState("run"),
    attendent: inState("hold"),
  };
}

// Dépliés et « Voir les N autres » ouverts, gardés d'un tableau reçu au suivant.
const boardOpen = new Set();
const setOpen = (key, on) => (on ? boardOpen.add(key) : boardOpen.delete(key));

function remembered(details, key) {
  details.open = boardOpen.has(key);
  details.addEventListener("toggle", () => setOpen(key, details.open));
  return details;
}

function agoSpan(prefix, iso) {
  const s = el("span", "ago", prefix + ago(iso));
  s.dataset.at = iso;
  s.dataset.prefix = prefix;
  return s;
}

function linkified(tag, cls, text) {
  const e = el(tag, cls);
  linkify(e, text);
  return e;
}

// Une ligne de liste : titre et repères sur une ligne, texte dépliable s'il y en a un.
function entry(key, title, meta, text) {
  const li = el("li");
  const head = el(text ? "summary" : "div", "entry");
  head.append(el("span", "title", title || "(sans titre)"), ...meta.filter(Boolean));
  if (!text) {
    li.append(head);
    return li;
  }
  const d = remembered(el("details"), key);
  d.append(head, linkified("div", "entry-text", text));
  li.append(d);
  return li;
}

const when = (text) => (text ? el("span", "when", text) : null);
const DUE = /^(\d{4})-(\d{2})-(\d{2})$/;
// Échéance « AAAA-MM-JJ », date sans heure : « JJ/MM », sans passer par le fuseau.
function dueChip(due) {
  if (!due) return null;
  const m = DUE.exec(due);
  return el("span", "due", m ? m[3] + "/" + m[2] : due);
}

// « ven. 04/12 14:20 » à Paris, "" pour une date absente ou illisible.
const parisWhen = (iso) => (validDate(iso) ? PARIS_DATE.format(new Date(iso)) + " " + parisTime(iso) : "");

const KINDS = new Map([["question", "question"], ["decision", "décision"], ["approval", "accord"], ["pr", "PR"], ["trial", "essai"]]);

function copyButton(text) {
  const b = el("button", "copy", "Copier");
  b.type = "button";
  b.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(text);
      b.textContent = "Copié";
    } catch (_) {
      b.textContent = "Copie impossible";
    }
  });
  return b;
}

// Nouveau pour Gabriel : même règle qu'Item.IsNew, sur newAt et readAt du serveur.
const isNew = (it) => !!it.newAt && timeOr(it.newAt, 0) > timeOr(it.readAt, 0);
const newLabel = (n) => (n === 1 ? "1 nouvelle" : n + " nouvelles");
const plural = (n, one, many) => n + " " + (n === 1 ? one : many);

// Une icône du sprite en tête de page. Pas d'image data: : le CSP (img-src 'self') la bloquerait.
function spriteIcon(id, cls) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("class", cls);
  svg.setAttribute("aria-hidden", "true");
  const use = document.createElementNS(ns, "use");
  use.setAttribute("href", "#" + id);
  svg.append(use);
  return svg;
}

// Une réponse ou un geste dus mais pas transmis depuis plus de 5 minutes : le chef ne les relaie pas.
const REPLY_LATE_MS = 5 * 60 * 1000;
const GESTURE_LATE_MS = REPLY_LATE_MS;
// Au-delà, un traitement sans battement est celui d'un chef bloqué ou arrêté.
const HANDLING_MAX_MS = 15 * 60 * 1000;
// `chef-board wait board` écrit un battement toutes les 30 s (chef.listeningAt et
// chef.gesturesListeningAt) ; sans battement depuis trois intervalles, ou jamais, le chef n'écoute pas.
const LISTENING_TIMEOUT_MS = 90 * 1000;
const deafAt = (listeningAt, now = Date.now()) => now - timeOr(listeningAt, 0) > LISTENING_TIMEOUT_MS;
// Le chef s'occupe de ce que `wait board` lui a rendu : son battement est alors arrêté.
const handlingOn = (chef, now = Date.now()) => !!chef && validDate(chef.handlingAt) && now - Date.parse(chef.handlingAt) < HANDLING_MAX_MS;
const chefDeaf = (chef = board && board.chef, now = Date.now()) => deafAt(chef && chef.listeningAt, now) && !handlingOn(chef, now);
// Il écoute les gestes : battement de `wait board` récent, ou traitement en cours.
const hearsGestures = (chef, now = Date.now()) => (!!chef && !deafAt(chef.gesturesListeningAt, now)) || handlingOn(chef, now);
// Le geste fait partie de ce que `wait board` a rendu au chef.
const renderedGesture = (g, chef) => !!chef && validDate(chef.handlingAt) && g.id <= (chef.handlingUpto || 0);

const gestureList = (b) => (b && b.gestures) || [];
// Le geste du genre kind de plus grand id (sur la carte item, si donnée), traité ou non.
const lastGesture = (b, kind, item, pendingOnly = false) => gestureList(b)
  .filter((g) => g.kind === kind && (item === undefined || g.item === item) && (!pendingOnly || !validDate(g.handledAt)))
  .reduce((best, g) => (!best || g.id > best.id ? g : best), null);
// « 9 h 31 », précédé de « hier » ou de la date hors d'aujourd'hui.
const gestureWhen = (iso, now) => wordWhen(iso, now).replace(/\b0?(\d{1,2}):(\d{2})$/, "$1 h $2");
const PASS = "(h13, h43)";

// Pourquoi une carte prête sans attente ne part pas encore, au premier cas qui s'applique.
function readyReason(it, b, now = Date.now()) {
  if (!b || it.state !== "ready" || it.waiting) return "";
  const chef = b.chef || {};
  if (pauseOf(chef)) {
    const g = lastGesture(b, "validate", it.id, true);
    return g && lateGesture(g, b, now) ? "en pause — ton geste de " + gestureWhen(g.at, now) + " n'est pas encore pris" : "en pause";
  }
  // La limite atteinte retient la carte quoi que fasse le chef : elle passe avant son écoute.
  if (limitReached(chef)) return "limite atteinte (" + limitLabel(chef) + ")";
  if (chefDeaf(chef, now)) return "le chef n'écoute pas : dis-le-lui dans le chat";
  const g = lastGesture(b, "validate", it.id, true);
  if (g && renderedGesture(g, chef)) {
    const ahead = (b.items || []).filter((x) => x.state === "ready" && !x.waiting).sort(inColumn);
    const before = ahead[ahead.findIndex((x) => x.id === it.id) - 1];
    return "le chef la démarre" + (before ? ", après « " + before.title + " »" : "");
  }
  if (g) return "le chef la démarre bientôt (ton geste de " + gestureWhen(g.at, now) + ")";
  return "le chef la démarre à son prochain réveil ou à sa passe " + PASS;
}

// Le renvoi en cours : la carte est en construction par un renvoi (à tester → construction), et
// c'est son dernier passage en construction (la note est posée au même instant que l'état).
const sendingBack = (it) => it.state === "build" && !!it.noteSendback && !!it.noteAt && it.noteAt === it.stateAt;
const relayer = (by) => (by === "chef" ? "le chef" : by);

// Où en est le renvoi en cours, au premier cas qui s'applique ; "" sans ligne. Un renvoi de la page
// se suit par son geste ; un renvoi relayé par le chef ou la session n'en a pas : rien à prendre.
function sendbackLine(it, b, now = Date.now()) {
  if (!b || !sendingBack(it)) return "";
  if (it.noteBy !== "gabriel") {
    if (timeOr(it.statusAt, 0) > timeOr(it.noteAt, 0)) return "";
    const line = "renvoyée par " + relayer(it.noteBy) + " à " + gestureWhen(it.noteAt, now);
    // Sans geste, la page ne sait pas quand le chef transmet le retour à la reprise.
    return it.noteBy === "chef" && pauseOf(b.chef || {}) === "full" ? line + ", retenue pendant la pause complète" : line;
  }
  const g = lastGesture(b, "sendback", it.id);
  if (!g) return "";
  const chef = b.chef || {};
  const handled = validDate(g.handledAt);
  if (g.held || (pauseOf(chef) === "full" && !handled)) return "renvoi retenu pendant la pause complète";
  if (!handled) {
    if (!hearsGestures(chef, now)) return "le chef prendra le renvoi à sa passe " + PASS;
    if (renderedGesture(g, chef)) return "le chef s'en occupe";
    return "renvoi en attente du chef depuis " + gestureWhen(g.at, now);
  }
  // Un nouvel état écrit sur la carte après la prise en compte : le renvoi est de l'histoire.
  if (timeOr(it.statusAt, 0) > timeOr(g.handledAt, 0)) return "";
  return "renvoi pris par le chef à " + gestureWhen(g.handledAt, now);
}

// Le geste de pause que le chef n'a pas encore traité.
const pendingPauseGesture = (b) => lastGesture(b, "pause", undefined, true);

// Ce que le bandeau de pause ajoute tant que le geste de pause n'est pas traité ; "" sans lui.
function pauseGestureLine(b, now = Date.now()) {
  const g = pendingPauseGesture(b);
  if (!g) return "";
  const chef = b.chef || {};
  if (!hearsGestures(chef, now)) return "le chef prendra la pause à sa passe " + PASS;
  if (renderedGesture(g, chef)) return "le chef prend la pause en compte";
  return "le chef n'a pas encore pris la pause (depuis " + wordWhen(g.at, now) + ")";
}

// Une écriture de la page à l'heure at, pas encore rendue au chef : `wait board` aurait dû sortir
// 5 minutes après la plus tardive de la fin du calme et de sa reprise d'écoute. Pendant un
// traitement, seule compte l'alerte des 15 minutes (le chef sourd) ; sans écoute des gestes, la
// ligne du geste dit déjà « à sa passe ».
function gestureOverdue(at, b, now) {
  const chef = b && b.chef;
  if (!chef || handlingOn(chef, now) || !hearsGestures(chef, now)) return false;
  const calmEnd = Math.max(timeOr(chef.pageWriteAt, 0), timeOr(at, 0)) + (b.wakeQuietMs || 0);
  return now - Math.max(calmEnd, timeOr(chef.gesturesListeningSince, 0)) > GESTURE_LATE_MS;
}
const lateGesture = (g, b = board, now = Date.now()) => !validDate(g.handledAt) && gestureOverdue(g.at, b, now);
function lateReply(r, b = board, now = Date.now()) {
  if (r.forwardedAt) return false;
  const chef = b && b.chef;
  if (handlingOn(chef, now)) return false;
  // Sans écoute des gestes, aucun calme n'est attendu : la réponse se mesure à son âge seul.
  if (!hearsGestures(chef, now)) return now - timeOr(r.at, now) > REPLY_LATE_MS;
  return gestureOverdue(r.at, b, now);
}
// Les blocages (§ 5 de la conception) : la vérification du serveur bat toutes les minutes ; sans
// battement depuis trois minutes, elle ne tourne plus.
const BLOCKERS_STALE_MS = 3 * 60 * 1000;
const blockersStale = (chef, now = Date.now()) => now - timeOr(chef && chef.blockersCheckedAt, 0) > BLOCKERS_STALE_MS;
// Le chef écoute les blocages : battement de `wait board` récent, ou traitement en cours.
const hearsBlockers = (chef, now = Date.now()) => (!!chef && !deafAt(chef.blockersListeningAt, now)) || handlingOn(chef, now);
const blockerList = (b) => (b && b.blockers) || [];

// Où en est l'épisode bl, au premier cas qui s'applique ; "" : rien à dire (fermé sans que le chef
// l'ait su).
function blockerLine(bl, b = board, now = Date.now()) {
  const chef = (b && b.chef) || {};
  const when = (iso) => gestureWhen(iso, now);
  if (bl.endedAt) return bl.notifiedAt ? "réglé à " + when(bl.endedAt) + " : " + bl.situation : "";
  if (bl.handledAt) {
    return bl.note ? "vu par le chef à " + when(bl.handledAt) + " : " + bl.note
      : "chef prévenu à " + when(bl.notifiedAt || bl.handledAt) + " : " + bl.situation;
  }
  if (blockersStale(chef, now)) {
    return bl.situation + (validDate(chef.blockersCheckedAt) ? ", vu à " + when(chef.blockersCheckedAt) : "") + " : la vérification ne tourne plus";
  }
  if (chefDeaf(chef, now)) return bl.situation + " : aucun chef pour le voir";
  if (!hearsBlockers(chef, now)) return bl.situation + " : le chef le verra à sa passe " + PASS;
  if (bl.notifiedAt) return bl.situation + " : le chef s'en occupe";
  return bl.situation + " depuis " + when(bl.startedAt) + " : le chef sera prévenu";
}

// Un épisode dû que le chef, qui écoute les blocages, n'a toujours pas reçu 5 minutes après l'heure
// où il était dû (ou après qu'il a repris l'écoute).
function lateBlocker(bl, b = board, now = Date.now()) {
  const chef = b && b.chef;
  if (bl.endedAt || bl.notifiedAt || bl.handledAt || !validDate(bl.dueAt) || !hearsBlockers(chef, now) || handlingOn(chef, now)) return false;
  return now - Math.max(timeOr(bl.dueAt, 0), timeOr(chef.gesturesListeningSince, 0)) > GESTURE_LATE_MS;
}

// Les épisodes à montrer sur la carte it : ceux de la carte, ouverts ou réglés, qui ont une ligne.
const blockersOf = (it, b = board, now = Date.now()) => blockerList(b).filter((bl) => bl.item === it.id && blockerLine(bl, b, now));
// Ce que l'épisode remplace dans les contradictions de la carte.
const BLOCKER_MASKS = { unattended: ["session-ended"], "prs-closed": ["pr-merged", "all-merged", "all-closed"] };
// La ligne d'un épisode, en alerte quand il est en retard.
const blockerNode = (bl, b = board, now = Date.now()) => el("span", lateBlocker(bl, b, now) ? "k-block k-late" : "k-block", blockerLine(bl, b, now));
// Les épisodes sans carte d'une règle : règle 3 (sujet : le nom de la ligne de session), règle 4 (le point).
const looseBlockers = (rule, subject, b = board, now = Date.now()) => blockerList(b)
  .filter((bl) => bl.rule === rule && bl.subject === subject && !bl.item && blockerLine(bl, b, now));

// Les alertes des points ouverts et des gestes : chef sourd, écoute des gestes, traitement en cours,
// réponses et gestes en retard ; change quand l'une apparaît ou disparaît.
const lateKey = (now = Date.now()) => {
  const chef = board && board.chef;
  return (chefDeaf(chef, now) ? "sourd;" : "") + (hearsGestures(chef, now) ? "ecoute;" : "") + (handlingOn(chef, now) ? "traite;" : "")
    + (blockersStale(chef, now) ? "bloque-perime;" : "") + (hearsBlockers(chef, now) ? "ecoute-blocages;" : "")
    + blockerList(board).filter((bl) => lateBlocker(bl, board, now)).map((bl) => "b" + bl.id).join(",") + ";"
    + gestureList(board).filter((g) => lateGesture(g, board, now)).map((g) => "g" + g.id).join(",") + ";"
    + (board ? board.points : []).filter((p) => p.open)
      .flatMap((p) => (p.replies || []).filter((r) => lateReply(r, board, now)).map((r) => p.id + ":" + r.pos)).join(",");
};
// Dernier jeu d'alertes dessiné : updateAges redessine le tableau quand il change.
let drawnLate = "";

const openPointsOf = (it) => sortPoints((board.points || []).filter((p) => p.open && p.item === it.id));

// Les réponses déjà envoyées à un point, et où elles en sont.
function replyList(p) {
  const box = el("div", "rp");
  for (const r of p.replies || []) {
    const row = el("div", "rp-item");
    const sent = r.forwardedAt
      ? "transmise à " + (p.session || "la session") + ", " + parisTime(r.forwardedAt).replace(":", " h ")
      : "en attente de transmission";
    row.append(linkified("span", "rp-sent", r.text), el("span", lateReply(r, board) ? "rp-status rp-late" : "rp-status", sent));
    box.append(row);
  }
  return box;
}

const REPLY_MAX = 2000;

// La zone de réponse d'un point : le brouillon vit dans gestures.forms, gardé d'un rendu au suivant.
function replyForm(p) {
  const key = "reply:" + p.id;
  const busy = gestures.pending.has(key);
  const box = el("div", "rp-form");
  const area = el("textarea", "rp-text");
  area.dataset.field = key;
  area.value = (gestures.forms.get(key) || { text: "" }).text;
  area.readOnly = busy;
  area.setAttribute("rows", "2");
  area.setAttribute("maxlength", String(REPLY_MAX));
  area.setAttribute("aria-label", "Ta réponse");
  area.setAttribute("placeholder", "Ta réponse");
  area.addEventListener("input", () => { gestures.forms.set(key, { text: area.value }); });
  const send = () => {
    const text = area.value.trim();
    if (!text) {
      gestures.errors.set(key, "Écris ta réponse.");
      renderBoard();
      return;
    }
    gesture(key, "/api/board/points/" + encodeURIComponent(p.id) + "/reply", { text }, () => gestures.forms.delete(key));
  };
  area.addEventListener("keydown", (e) => { if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) send(); });
  if (chefDeaf()) box.append(el("div", "rp-deaf", "Le chef n'écoute pas les réponses : ta réponse ne lui parviendra pas, dis-le-lui dans le chat."));
  box.append(area);
  actButton(box, "Envoyer", busy, send);
  if (gestures.errors.has(key)) box.append(errorLine(gestures.errors.get(key)));
  return box;
}

// Un point : priorité, sorte, session, âge, titre ; déplié : contexte, où répondre, commande à copier,
// réponses et zone de réponse. onCard : le point s'affiche dans sa carte, qui n'est pas à rappeler.
function pointCard(p, onCard = false) {
  const d = remembered(el("details", "pt"), (onCard ? "ptc:" : "pt:") + p.id);
  const s = el("summary");
  const top = el("span", "top");
  const prio = PRIORITIES.has(p.priority) ? p.priority : 0;
  top.append(el("span", "prio p" + prio, prio ? "P" + prio : "à trier"));
  if (p.kind) top.append(el("span", "kind", KINDS.get(p.kind) || p.kind));
  // Sur la carte, la session est déjà dans sa ligne grise et son Détail : l'en-tête garde le badge, le genre et l'âge.
  if (p.session && !onCard) top.append(el("span", "sess", p.session));
  if (validDate(p.createdAt)) top.append(ageSpan(p.createdAt));
  s.append(top, el("span", "t", p.title || "(sans titre)"));
  const card = onCard ? null : (board.items || []).find((it) => it.id === p.item);
  if (card) s.append(el("span", "pt-card", card.title));
  d.append(s);

  const body = el("div", "pt-body");
  if (p.context) body.append(linkified("div", "ctx", p.context));
  // Seul claude attach se copie : un « où répondre » libre (« sur la forge ») n'est pas une commande.
  // Un point ouvert, sans --session-id ni où répondre, prend l'id de la ligne de sa session au tableau.
  const sid = p.sessionId || (p.open && !p.where ? ((board.sessions || []).find((x) => x.name === p.session) || {}).sessionId : "");
  const cmd = sid ? "claude attach " + sid : "";
  const term = p.open && sid ? sessions.find((x) => x.terminal && x.shortId === sid) : null;
  if (p.where || cmd) {
    const reply = el("div", "reply");
    reply.append(el("span", "", "Où répondre :"));
    if (p.where && p.where !== cmd) reply.append(linkified("span", "", p.where));
    if (cmd) reply.append(el("code", "", cmd), copyButton(cmd));
    if (term) {
      const a = el("a", "copy", "Ouvrir le terminal");
      a.setAttribute("href", "#" + term.sessionId + TERMINAL_SUFFIX);
      reply.append(a);
    }
    body.append(reply);
  }
  if (p.replies && p.replies.length) body.append(replyList(p));
  // Un accord se donne dans la session du point, pas ici.
  if (p.open && p.kind !== "approval") body.append(replyForm(p));
  if (body.hasChildNodes()) d.append(body);
  return d;
}

// Une ligne par ressource, nom et pastille ; la file et la note se déplient au clic, comme sur
// la page artifact d'avant la bascule.
function resourceRow(r) {
  const li = el("li");
  const queue = r.queue && r.queue.length ? "Puis : " + r.queue.join(", ") + "." : "";
  const more = [queue, r.note || ""].filter(Boolean).join(" ");
  const row = el(more ? "summary" : "div", "res");
  const name = el("b", "", r.name || r.id);
  const chip = el("span", "chip " + (r.holder ? "hold" : "done"), r.holder || "libre");
  name.setAttribute("title", name.textContent);
  chip.setAttribute("title", chip.textContent);
  row.append(name, chip);
  if (!more) {
    li.append(row);
    return li;
  }
  const d = remembered(el("details", "res-item"), "res:" + r.id);
  d.append(row, linkified("p", "res-note", more));
  li.append(d);
  return li;
}

// Une friction : jour de Paris, auteur, texte. Le serveur les envoie la plus récente d'abord.
function frictionRow(f) {
  const li = el("li");
  const row = el("div", "entry friction");
  row.append(el("span", "when", validDate(f.at) ? PARIS_DATE.format(new Date(f.at)) : ""), el("span", "who", f.author),
    linkified("span", "title", f.text));
  li.append(row);
  return li;
}

// Backlog : une colonne par état, les cartes d'un projet ou de tous (groupées par projet). Les trois
// états que mène le chef partagent la colonne « En cours », l'étape de chaque carte dans sa frise.
// Dans l'ordre du flux, celui des colonnes empilées ; sur deux rangées, le CSS met les deux colonnes
// de Gabriel (À valider, À tester) en haut.
const KANBAN_COLUMNS = [
  ["validate", "À valider"], ["ready", "Prêt"], ["doing", "En cours"], ["trial", "À tester"], ["done", "Fait"],
];
const STEPS = [["design", "Conception"], ["build", "Implémentation"], ["review", "Relecture"]];
const IN_PROGRESS = new Set(STEPS.map(([s]) => s));
const columnOf = (state) => (IN_PROGRESS.has(state) ? "doing" : state);
const stepIndex = (state) => STEPS.findIndex(([s]) => s === state);
const byRank = (a, b) => a.rank - b.rank || cmp(timeOr(a.createdAt, 0), timeOr(b.createdAt, 0)) || cmp(a.id, b.id);
// L'ordre de « À valider », « Prêt » et des étapes d'« En cours », celui de
// board.CompareItemsInColumn (list items du chef) : à lancer avant en attente, les datées d'abord
// par échéance, puis le rang.
const inColumn = (a, b) => !!a.waiting - !!b.waiting || !a.due - !b.due || cmp(a.due || "", b.due || "") || byRank(a, b);
// Une carte que Gabriel range (par la poignée) : l'ordre commun place les autres.
const rankable = (it) => !it.waiting && !it.due;
const mineOf = (items) => ({
  validate: (items || []).filter((it) => it.state === "validate").length,
  trial: (items || []).filter((it) => it.state === "trial").length,
});

// Projet affiché ("" : tous) et colonnes dépliées ou repliées par l'utilisateur, gardés d'un
// tableau reçu au suivant.
let backlogProject = "";
// Le projet affiché au dernier dessin du kanban : ses colonnes ne reprennent leur défilement que
// pour ce même projet.
let drawnProject = "";

// Gestes de Gabriel en cours, refusés, et notes en cours de saisie, par carte ; l'idée en cours de
// saisie. Gardés d'un rendu au suivant : un nouveau tableau ne les efface pas.
const gestures = { pending: new Set(), errors: new Map(), forms: new Map() };
const idea = { project: "", title: "" };
const IDEA = "idea";
// Le formulaire « Nouveau projet », et le projet créé à choisir en haut quand le tableau l'apporte
// (le flux peut arriver après la réponse du serveur).
const newProject = { open: false, id: "", title: "", repo: "" };
const NEW_PROJECT = "+projet";
let createdProject = "";
// Colonnes que Gabriel range, par le glisser-déposer.
const RANKED = new Set(["validate", "ready", "trial"]);
// Les cartes rangeables de ces colonnes : { project, state, pos, up, down }, pos sa position dans
// toute la colonne du projet par rang (celle que RankItem attend), up et down celles de ses
// voisines rangeables (0 sans voisine).
let columnRank = new Map();
// Le glisser en cours : un nouveau tableau attend le dépôt, pour ne pas reconstruire la carte sous
// le doigt.
let drag = null;
// Clé du dernier kanban construit : un rendu qui ne la change pas garde les nœuds, donc le champ
// en cours de saisie et son focus.
let backlogKey = "";

// postJSON écrit un geste, avec la clé de page et la redirection de connexion d'api().
async function postJSON(url, body) {
  return postBody(url, "application/json", JSON.stringify(body));
}

async function postBody(url, type, body) {
  const key = pageKey();
  const headers = { "Content-Type": type };
  if (key) headers["X-Chef-Key"] = key;
  const r = await fetch(url, { method: "POST", headers, body });
  const login = r.status === 401 && r.headers && r.headers.get("X-Chef-Login");
  if (login) loginRequired(login, key);
  return r;
}

// gesture envoie un geste au nom de id (une carte, ou l'idée) ; refusé, son message reste affiché
// jusqu'au geste suivant. La carte reste où le serveur la dit : le flux du tableau la déplace.
async function gesture(id, url, body, onOk) {
  // Un champ garde le focus et son texte jusqu'à la réponse : une seconde Entrée n'envoie rien.
  if (gestures.pending.has(id)) return;
  gestures.pending.add(id);
  gestures.errors.delete(id);
  renderBoard();
  let error = "";
  try {
    const r = await postJSON(url, body);
    if (!r.ok) error = (await r.json().then((j) => j.error, () => "")) || "Refusé (" + r.status + ")";
  } catch (err) {
    error = "Échec réseau : " + err.message;
  }
  gestures.pending.delete(id);
  if (error) gestures.errors.set(id, error);
  else if (onOk) onOk();
  renderBoard();
}

const itemURL = (id, what) => "/api/board/items/" + encodeURIComponent(id) + "/" + what;

function actButton(box, label, busy, onClick) {
  const b = el("button", "k-act", label);
  b.type = "button";
  b.disabled = busy;
  b.addEventListener("click", onClick);
  box.append(b);
}

// Les boutons d'une carte : Valider et Écarter à valider, Reprendre prête, Vu et Renvoyer à tester.
// Écarter (note facultative) et Renvoyer (note obligatoire) ouvrent d'abord un champ.
function cardActions(it) {
  const box = el("div", "k-acts");
  const busy = gestures.pending.has(it.id);
  const btn = (label, fn) => actButton(box, label, busy, fn);
  const move = (to, note) => gesture(it.id, itemURL(it.id, "move"), note ? { to, note } : { to }, () => gestures.forms.delete(it.id));
  const form = gestures.forms.get(it.id);
  if (form) {
    const send = form.kind === "send";
    const input = el("input", "k-note-input");
    input.dataset.field = "note:" + it.id;
    input.type = "text";
    input.value = form.text;
    input.setAttribute("aria-label", send ? "Ce qui ne va pas" : "Pourquoi l'écarter (facultatif)");
    input.setAttribute("placeholder", send ? "Ce qui ne va pas" : "Pourquoi (facultatif)");
    const submit = () => {
      const note = form.text.trim();
      if (send && !note) {
        gestures.errors.set(it.id, "Dis ce qui ne va pas.");
        renderBacklog();
        return;
      }
      move(send ? "build" : "dropped", note);
    };
    input.addEventListener("input", () => { form.text = input.value; });
    input.addEventListener("keydown", (e) => { if (e.key === "Enter") submit(); });
    box.append(input);
    btn(send ? "Renvoyer" : "Écarter", submit);
    btn("Annuler", () => {
      gestures.forms.delete(it.id);
      gestures.errors.delete(it.id);
      renderBacklog();
    });
    return box;
  }
  const openForm = (kind) => () => {
    gestures.forms.set(it.id, { kind, text: "" });
    gestures.errors.delete(it.id);
    renderBacklog();
  };
  if (it.state === "validate") {
    btn("Valider", () => move("ready"));
    btn("Écarter", openForm("drop"));
  } else if (it.state === "ready") {
    btn("Reprendre", () => move("validate"));
  } else if (it.state === "trial") {
    btn("Vu", () => move("done"));
    // Un renvoi revient à l'assigné : sans lui (une carte migrée), le domaine le refuse.
    if (it.assignee) btn("Renvoyer", openForm("send"));
  }
  return box.children.length ? box : null;
}

// openEdit ouvre « Modifier » sur la carte, rempli de son titre et de son texte, le titre au focus.
function openEdit(it) {
  if (gestures.forms.has(it.id)) return;
  gestures.forms.set(it.id, { kind: "edit", title: it.title || "", text: it.text || "" });
  gestures.errors.delete(it.id);
  renderBacklog();
  refocus($("backlog-body"), "edit-title:" + it.id);
}

// editForm : le titre et le texte de la carte. Enregistrer envoie les deux ; sans changement, le
// formulaire se referme sans rien envoyer. Entrée dans le titre ou Ctrl+Entrée dans le texte
// enregistrent, Échap annule.
function editForm(it, form) {
  const box = el("div", "k-acts k-editing");
  const busy = gestures.pending.has(it.id);
  const close = () => {
    gestures.forms.delete(it.id);
    gestures.errors.delete(it.id);
    renderBacklog();
  };
  const save = () => {
    const title = form.title.trim(), text = form.text.trim();
    if (!title) {
      gestures.errors.set(it.id, "Il faut un titre.");
      renderBacklog();
      return;
    }
    if (title === it.title && text === (it.text || "").trim()) return close();
    gesture(it.id, itemURL(it.id, "edit"), { title, text }, () => gestures.forms.delete(it.id));
  };
  const keys = (submit) => (e) => {
    if (submit(e)) save();
    else if (e.key === "Escape" && !gestures.pending.has(it.id)) close();
  };
  const title = el("input", "k-edit-title");
  title.dataset.field = "edit-title:" + it.id;
  title.type = "text";
  title.value = form.title;
  // Pendant l'envoi, une saisie serait perdue : le formulaire se ferme au 204.
  title.readOnly = busy;
  title.setAttribute("aria-label", "Titre de la carte");
  title.addEventListener("input", () => { form.title = title.value; });
  title.addEventListener("keydown", keys((e) => e.key === "Enter"));
  const text = el("textarea", "k-edit-text");
  text.dataset.field = "edit-text:" + it.id;
  text.value = form.text;
  text.readOnly = busy;
  text.setAttribute("aria-label", "Détail de la carte");
  text.setAttribute("placeholder", "Détails, questions…");
  text.addEventListener("input", () => { form.text = text.value; });
  text.addEventListener("keydown", keys((e) => e.key === "Enter" && (e.ctrlKey || e.metaKey)));
  box.append(title, text);
  actButton(box, "Enregistrer", busy, save);
  actButton(box, "Annuler", busy, close);
  return box;
}

// Nouvelle idée : une carte à valider dans le projet affiché, ou celui choisi ici sous « Tous ».
function ideaForm() {
  const box = el("div", "k-idea");
  const projects = board.projects.map((p) => [p.id, p.title || p.id]);
  if (!projects.some(([id]) => id === idea.project)) idea.project = projects.length ? projects[0][0] : "";
  const project = () => backlogProject || idea.project;
  const title = el("input", "k-idea-title");
  title.dataset.field = "idea-title";
  title.type = "text";
  title.value = idea.title;
  title.setAttribute("aria-label", "Nouvelle idée");
  title.setAttribute("placeholder", "Nouvelle idée");
  const add = () => {
    const t = idea.title.trim();
    if (!t || !project()) return;
    gesture(IDEA, "/api/board/items", { project: project(), title: t }, () => { idea.title = ""; });
  };
  title.addEventListener("input", () => { idea.title = title.value; });
  title.addEventListener("keydown", (e) => { if (e.key === "Enter") add(); });
  box.append(title);
  if (!backlogProject) {
    const sel = el("select", "k-idea-project");
    sel.dataset.field = "idea-project";
    sel.setAttribute("aria-label", "Projet de l'idée");
    sel.append(...projects.map(([id, text]) => {
      const o = el("option", "", text);
      o.setAttribute("value", id);
      return o;
    }));
    sel.value = idea.project;
    sel.addEventListener("change", () => { idea.project = sel.value; });
    box.append(sel);
  }
  actButton(box, "Ajouter", gestures.pending.has(IDEA), add);
  if (gestures.errors.has(IDEA)) box.append(errorLine(gestures.errors.get(IDEA)));
  return box;
}

// Nouveau projet : identifiant et titre, dépôt facultatif. Le domaine refuse un identifiant pris.
// closeProjectForm vide et referme le formulaire, et rend le focus au bouton qui l'ouvre.
function closeProjectForm() {
  Object.assign(newProject, { open: false, id: "", title: "", repo: "" });
  gestures.errors.delete(NEW_PROJECT);
  // Après une création, le bouton porte encore disabled (posé pendant l'envoi) : il refuserait le focus.
  const np = $("backlog-new-project");
  np.disabled = gestures.pending.has(NEW_PROJECT);
  np.focus();
}

function projectForm() {
  if (!newProject.open) return null;
  const box = el("div", "k-newproj");
  const create = () => {
    const id = newProject.id.trim();
    const title = newProject.title.trim();
    if (!id || !title) {
      gestures.errors.set(NEW_PROJECT, "Il faut un identifiant et un titre.");
      renderBacklog();
      return;
    }
    const repo = newProject.repo.trim();
    gesture(NEW_PROJECT, "/api/board/projects", repo ? { id, title, repo } : { id, title }, () => {
      closeProjectForm();
      createdProject = id;
    });
  };
  for (const [key, cls, label] of [
    ["id", "k-np-id", "Identifiant (ex. liseuses)"],
    ["title", "k-np-title", "Titre"],
    ["repo", "k-np-repo", "Dépôt (facultatif, ex. Crocmagnon/reader-hub)"],
  ]) {
    const input = el("input", cls);
    input.dataset.field = "new-project-" + key;
    input.type = "text";
    input.value = newProject[key];
    input.setAttribute("aria-label", label);
    input.setAttribute("placeholder", label);
    input.addEventListener("input", () => { newProject[key] = input.value; });
    input.addEventListener("keydown", (e) => {
      if (e.key === "Enter") create();
      else if (e.key === "Escape" && !gestures.pending.has(NEW_PROJECT)) { closeProjectForm(); renderBacklog(); }
    });
    box.append(input);
  }
  const busy = gestures.pending.has(NEW_PROJECT);
  actButton(box, "Créer", busy, create);
  actButton(box, "Annuler", busy, () => { closeProjectForm(); renderBacklog(); });
  if (gestures.errors.has(NEW_PROJECT)) box.append(errorLine(gestures.errors.get(NEW_PROJECT)));
  return box;
}

function errorLine(msg) {
  const e = el("div", "k-error", msg);
  e.setAttribute("role", "alert");
  return e;
}

// L'assignée et les relecteurs d'une carte, retrouvés par le serveur (par id, jamais par nom : une
// passation reprend le nom).
const itemJoin = (it) => (served && served.items && Object.hasOwn(served.items, it.id) ? served.items[it.id] : {});

function assigneeCard(it) {
  return cardByKey.get(itemJoin(it).assignee) || null;
}

// Libellé d'un rôle de session sur une carte ; un rôle inconnu s'affiche tel quel.
const ROLE_LABELS = { reviewer: "relecture" };

// Les sessions non assignées qui ont une pastille sur la carte : les relecteurs que le serveur
// donne (lignes de rôle reviewer qui la citent, ni finies ni arrêtées, dont la ligne n'est pas
// done), par nom de carte.
function reviewersOf(it) {
  return (itemJoin(it).reviewers || []).map((k) => cardByKey.get(k)).filter(Boolean);
}

// La frise d'une carte en cours : un segment par étape (passée, la sienne, à venir), puis le nom de
// la sienne ; tient sur une ligne même en colonne étroite.
function stepsOf(it) {
  const at = stepIndex(it.state);
  const box = el("div", "k-steps");
  STEPS.forEach((_, i) => {
    box.append(el("span", i < at ? "k-step past" : i === at ? "k-step on" : "k-step"));
  });
  box.append(el("span", "k-step-label", STEPS[at][1]));
  box.setAttribute("role", "img");
  box.setAttribute("aria-label", "Étape " + (at + 1) + " sur " + STEPS.length + " : " + STEPS[at][1]);
  return box;
}

// dropIndex rend la place, parmi les autres cartes (leurs rects, de haut en bas), où tombe une carte
// dont le milieu est à la hauteur y : le nombre de celles dont le milieu est au-dessus.
const dropIndex = (y, rects) => rects.filter((r) => r.top + r.height / 2 < y).length;

// Les autres cartes du même projet dans la colonne de la carte glissée, dans l'ordre affiché.
const dragSiblings = (d) => [...d.ul.children].filter((n) => n !== d.li && n.dataset && n.dataset.drag === d.li.dataset.drag);

// Ce qui peut défiler sous la carte glissée : sa colonne (grand écran), la vue Backlog, la page
// (téléphone). Leur défilement depuis le départ s'ajoute au déplacement du pointeur.
const scrolled = (d) => (d.ul.scrollTop || 0) + ($("board").scrollTop || 0) + (window.scrollY || 0);

function autoScroll(d, y) {
  const step = (top, bottom) => (y < top + 40 ? -12 : y > bottom - 40 ? 12 : 0);
  if (d.ul.scrollHeight > d.ul.clientHeight) {
    const box = d.ul.getBoundingClientRect();
    d.ul.scrollTop += step(box.top, box.bottom);
  }
  const view = window.innerHeight;
  if (view) {
    const dy = step(0, view);
    if (dy && window.scrollBy) window.scrollBy(0, dy);
    const b = $("board");
    if (dy && b.scrollHeight > b.clientHeight) b.scrollTop += dy;
  }
}

// dropPos rend le rang (de 1) de la carte lâchée à la place at parmi others, les cartes affichées
// au début du glisser. Le tableau a pu changer depuis (une idée arrivée en tête) : la place se
// relit à partir de la voisine, dans l'ordre que le serveur connaît maintenant.
function dropPos(id, others, at) {
  const r = columnRank.get(id);
  const now = (board.items || []).filter((x) => r && x.id !== id && x.project === r.project && x.state === r.state).sort(byRank);
  const before = at < others.length;
  const i = now.findIndex((x) => x.id === others[before ? at : others.length - 1].dataset.id);
  // Une voisine partie, datée ou mise en attente depuis : la place ne se relit plus, rien ne part.
  if (i < 0 || !rankable(now[i])) return 0;
  return before ? i + 1 : i + 2;
}

const isCard = (n) => n && /\bkcard\b/.test(n.className);
const translate = (n, dy) => { n.style.transform = dy ? "translateY(" + dy + "px)" : ""; };

function showDrop(d, y) {
  autoScroll(d, y);
  const scroll = scrolled(d) - d.startScroll;
  translate(d.li, y - d.startY + scroll);
  const others = dragSiblings(d);
  // Le milieu de la carte glissée, là où elle est affichée, décide de sa place. Les voisines se
  // lisent à leur position de départ, défilement compris : décalées, elles ne changent pas la place.
  const rects = d.rects.map((r) => ({ top: r.top - scroll, height: r.height }));
  const at = dropIndex(d.startMid + y - d.startY, rects);
  // k : où la carte s'insère parmi les autres éléments de la liste. Tout ce qui est entre sa place
  // de départ et k, cartes datées comprises (« À tester » ne les met pas à part), glisse d'un cran
  // pour ouvrir le vide.
  const rest = [...d.ul.children].filter((n) => n !== d.li);
  const s = [...d.ul.children].indexOf(d.li);
  const k = at === d.startAt ? s : at < others.length ? rest.indexOf(others[at]) : rest.indexOf(others.at(-1)) + 1;
  // La place se dessine au-dessus de la carte qui la suit, sinon sous celle qui la précède.
  const below = isCard(rest[k]) ? rest[k] : null;
  rest.forEach((n, j) => {
    translate(n, j < s ? (j >= k ? d.step : 0) : (j < k ? -d.step : 0));
    n.classList.toggle("drop-before", n === below);
    n.classList.toggle("drop-after", !below && j === k - 1);
  });
  return at;
}

function endDrag() {
  const d = drag;
  drag = null;
  for (const n of d.ul.children) {
    n.classList.toggle("dragging", false);
    n.classList.toggle("drop-before", false);
    n.classList.toggle("drop-after", false);
    translate(n, 0);
  }
  d.ul.style.setProperty("--slot", "");
  d.ul.style.setProperty("--slot-gap", "");
  return d;
}

function cancelDrag() {
  if (!drag) return;
  endDrag();
  renderBacklog();
}
// Une fenêtre quittée en plein glisser (Alt-Tab) ne laisse pas le kanban figé.
window.addEventListener("blur", cancelDrag);

// grip : la poignée qui range la carte à la souris comme au doigt (Pointer Events). Lâchée ailleurs
// qu'à sa place, la carte part à sa nouvelle position par la route du rang.
function grip(it, li) {
  const g = el("span", "k-grip", "⠿");
  g.setAttribute("aria-hidden", "true");
  g.setAttribute("title", "Glisser pour ranger");
  // Seul le pointeur qui a pris la carte la mène : le pointerup d'un autre pointeur est ignoré (un
  // second doigt posé ailleurs, lui, fait envoyer pointercancel par le navigateur : glisser annulé).
  const mine = (e) => drag && drag.li === li && drag.pointerId === e.pointerId;
  g.addEventListener("pointerdown", (e) => {
    if (e.button !== 0 || drag || gestures.pending.has(it.id)) return;
    e.preventDefault();
    g.setPointerCapture(e.pointerId);
    const r = li.getBoundingClientRect();
    drag = { li, ul: li.parentNode, pointerId: e.pointerId, startY: e.clientY, startMid: r.top + r.height / 2, startScroll: 0 };
    drag.startScroll = scrolled(drag);
    // Sa place de départ parmi les voisines : lâchée là, elle n'a pas bougé. dropPos ne peut pas le
    // dire, une carte datée ou en attente pouvant la séparer par rang de sa voisine libre.
    drag.startAt = [...drag.ul.children].filter((n) => n === li || dragSiblings(drag).includes(n)).indexOf(li);
    drag.rects = dragSiblings(drag).map((n) => n.getBoundingClientRect());
    // Le cran dont s'écartent les voisines : la carte et l'écart avec la carte d'à côté (une voisine
    // de son projet, au moins d'un côté), mesurés plutôt que lus dans le CSS.
    const next = li.nextElementSibling, prev = li.previousElementSibling;
    drag.step = r.height + (isCard(next)
      ? next.getBoundingClientRect().top - r.bottom : r.top - prev.getBoundingClientRect().bottom);
    drag.ul.style.setProperty("--slot", r.height + "px");
    drag.ul.style.setProperty("--slot-gap", drag.step - r.height + "px");
    li.classList.toggle("dragging", true);
  });
  g.addEventListener("pointermove", (e) => {
    if (mine(e)) showDrop(drag, e.clientY);
  });
  g.addEventListener("pointerup", (e) => {
    if (!mine(e)) return;
    const at = showDrop(drag, e.clientY);
    const others = dragSiblings(drag);
    const moved = at !== drag.startAt;
    endDrag();
    // La carte a pu changer de colonne pendant le glisser (le tableau attendait) : son rang
    // d'avant ne vaut plus.
    const now = (board.items || []).find((x) => x.id === it.id);
    renderBacklog();
    const pos = dropPos(it.id, others, at);
    if (moved && now && now.state === it.state && pos && pos !== columnRank.get(it.id).pos) gesture(it.id, itemURL(it.id, "rank"), { rank: pos });
  });
  const cancel = (e) => { if (mine(e)) cancelDrag(); };
  g.addEventListener("pointercancel", cancel);
  g.addEventListener("lostpointercapture", cancel);
  return g;
}

// De qui sont les mots de la note : un renvoi porte le retour de Gabriel, posé par lui ou relayé.
// Une note sans auteur (d'avant noteBy) est celle du chef, comme avant.
function noteLabel(it) {
  if (it.state === "trial") return "À tester";
  if (it.noteBy === "gabriel") return "Ta note";
  if (it.noteSendback && it.noteBy === "chef") return "Ton retour (chat, relayé par le chef)";
  if (it.noteSendback && it.noteBy) return "Ton retour (relayé par " + it.noteBy + ")";
  if (it.noteBy && it.noteBy !== "chef") return "Note de " + it.noteBy;
  return "Note du chef";
}
// La note du renvoi en cours reste sur la face ; une autre note s'efface devant un état écrit après
// le dernier changement d'état.
const noteOnFace = (it) => !!it.note && (sendingBack(it) || !(it.status && timeOr(it.statusAt, 0) > timeOr(it.stateAt, 0)));

// project : le nom du projet à rappeler sur la carte, vide quand l'en-tête de projet est au-dessus.
function itemCard(it, project = "") {
  const li = el("li", it.waiting ? "kcard waiting" : "kcard");
  const r = columnRank.get(it.id);
  if (RANKED.has(it.state) && r && (r.up || r.down)) {
    li.dataset.drag = it.project + "\n" + it.state;
    li.dataset.id = it.id;
    li.append(grip(it, li));
  }
  // La frise d'étape, et à côté d'elle « nouveau » : la pastille se clique pour marquer lu.
  // Sans frise, il se met à droite du titre : il ne prend pas une ligne à lui.
  const steps = IN_PROGRESS.has(it.state);
  if (steps) {
    const top = el("div", "k-top");
    if (isNew(it)) top.append(newPill(it));
    top.append(stepsOf(it));
    li.append(top);
  }
  if (project) li.append(el("div", "k-proj", project));
  const title = el("div", "k-title");
  if (!steps && isNew(it)) title.append(newPill(it));
  title.append(document.createTextNode(it.title));
  li.append(title);
  const status = statusBlock(it);
  if (status) li.append(status);
  // Un point ouvert de la carte reste sur la face, déplié au clic pour y répondre.
  for (const p of openPointsOf(it)) li.append(pointCard(p, true));
  const why = readyReason(it, board) || sendbackLine(it, board);
  if (why) {
    const g = it.state === "ready" ? lastGesture(board, "validate", it.id, true) : it.noteBy === "gabriel" ? lastGesture(board, "sendback", it.id, true) : null;
    // Sur une carte prête en pause, la ligne dit déjà quel geste est en retard : la pause explique
    // l'attente, pas d'alerte rouge. Un renvoi, lui, reste à prendre.
    const paused = it.state === "ready" && pauseOf(board.chef);
    li.append(el("div", g && lateGesture(g, board) && !paused ? "k-why k-late" : "k-why", why));
  }
  const due = dueChip(it.due);
  if (due) {
    const reached = it.state !== "done" && it.due <= parisDay(new Date().toISOString());
    if (reached) due.className = "due reached";
    const row = el("div", "k-due", reached ? "Échéance atteinte " : "Échéance ");
    row.append(due);
    li.append(row);
  }
  if (it.waiting) li.append(el("div", "k-wait", "En attente : " + it.waiting));
  if (it.morePrs) li.append(el("div", "k-wait", "D'autres PR à venir"));
  // Les contradictions (session arrêtée, PR fusionnée…) tiennent sur une seule ligne d'alerte.
  // Un épisode de blocage remplace celles de même sens (§ 5), une ligne chacun.
  const blocks = blockersOf(it);
  const masked = new Set(blocks.filter((bl) => !bl.endedAt).flatMap((bl) => BLOCKER_MASKS[bl.rule] || []));
  const alerts = (contradictions[it.id] || []).filter((c) => !masked.has(c.kind)).map((c) => c.text);
  if (alerts.length) li.append(el("div", "k-contra", alerts.join(" · ")));
  for (const bl of blocks) li.append(blockerNode(bl));
  // La note du dernier déplacement dit de qui elle est (sans cela elle se lit comme un second état) ;
  // un état écrit depuis la remplace sur la face, elle reste dans le Détail.
  if (noteOnFace(it)) {
    const n = el("div", "k-note");
    n.append(el("b", "k-note-label", noteLabel(it) + " : "));
    linkify(n, it.note);
    li.append(n);
  }
  const who = it.assignee ? assigneeCard(it) : null;
  // Une ligne grise : les sessions (l'assignée, puis chaque relecteur avec son rôle), depuis quand
  // la carte est dans cet état, ses PR.
  const foot = el("div", "k-foot");
  if (it.assignee) {
    const row = el("span", "k-who");
    row.append(el("span", "n", it.assignee));
    if (who) row.append(chip(who.state));
    foot.append(row);
  }
  for (const c of reviewersOf(it)) {
    const row = el("span", "k-who");
    row.append(el("span", "k-role", ROLE_LABELS[c.role] || c.role), el("span", "n", c.name), chip(c.state));
    foot.append(row);
  }
  if (validDate(it.stateAt)) {
    const since = el("span", "k-since", "depuis ");
    since.append(ageSpan(it.stateAt));
    foot.append(since);
  }
  const prs = (it.prs || []).filter((u) => /^https?:\/\//.test(u));
  if (prs.length) {
    const box = el("span", "k-prs");
    for (const u of prs) {
      const a = el("a", "", prLabel(u));
      a.setAttribute("href", u);
      a.setAttribute("title", u);
      a.setAttribute("target", "_blank");
      a.setAttribute("rel", "noopener noreferrer");
      box.append(a);
    }
    foot.append(box);
  }
  if (foot.hasChildNodes()) li.append(foot);
  // Le dernier état dit tout : la phrase de la session ne s'y ajoute pas.
  if (who && who.now && !it.status) {
    const now = el("div", "k-now", who.now);
    if (who.nowAt) now.append(document.createTextNode(" "), ageSpan(who.nowAt));
    li.append(now);
  }
  const form = gestures.forms.get(it.id);
  if (form && form.kind === "edit") {
    li.append(editForm(it, form));
  } else {
    const d = remembered(el("details", "k-detail"), "item:" + it.id);
    d.append(el("summary", "", "Détail"), ...detailBody(it));
    const b = el("button", "k-edit", "Modifier");
    b.type = "button";
    // Une note d'Écarter ou de Renvoyer ouverte serait perdue.
    b.disabled = gestures.pending.has(it.id) || !!form;
    b.addEventListener("click", () => openEdit(it));
    d.append(b);
    li.append(d);
    const acts = cardActions(it);
    if (acts) li.append(acts);
  }
  if (gestures.errors.has(it.id)) li.append(errorLine(gestures.errors.get(it.id)));
  if (gestures.errors.has("read:" + it.id)) li.append(errorLine(gestures.errors.get("read:" + it.id)));
  return li;
}

// Onglet ouvert du détail, par carte : « state » (le dernier état) ou « text » (la demande ou la carte).
const detailTabs = new Map();

// Le détail d'une carte : le dernier état et la demande en deux onglets (un seul s'il n'y a qu'eux),
// chacun sous son en-tête qui dit d'où il vient.
function detailBody(it) {
  const tabs = [];
  if (it.status) tabs.push(["state", "État"]);
  if (it.text || it.requested) tabs.push(["text", it.requested ? "Demande" : "Carte"]);
  if (!tabs.length) return [];
  const on = (tabs.find(([k]) => k === detailTabs.get(it.id)) || tabs[0])[0];
  const out = [];
  if (tabs.length > 1) {
    const bar = el("div", "k-tabs");
    bar.setAttribute("role", "tablist");
    for (const [k, label] of tabs) {
      const b = el("button", k === on ? "k-tab on" : "k-tab", label);
      b.type = "button";
      b.setAttribute("role", "tab");
      b.setAttribute("aria-selected", String(k === on));
      // Le kanban reconstruit rend le focus au bouton.
      b.dataset.field = "tab:" + it.id + ":" + k;
      b.addEventListener("click", () => {
        detailTabs.set(it.id, k);
        renderBacklog();
      });
      bar.append(b);
    }
    out.push(bar);
  }
  if (on === "state") {
    const head = el("div", "k-head", "Dernier état");
    if (it.statusBy) head.append(" · " + it.statusBy);
    if (validDate(it.statusAt)) head.append(" · ", ageSpan(it.statusAt));
    out.push(head, linkified("div", "k-text k-fullstatus", it.status));
    if (it.note && !noteOnFace(it)) out.push(el("div", "k-head", noteLabel(it)), linkified("div", "k-text k-detailnote", it.note));
  } else {
    // « requested » : Gabriel a demandé la carte dans le chat ; la base ne garde pas d'autre auteur.
    out.push(el("div", "k-head", it.requested ? "Demande de Gabriel" : "Carte"));
    if (it.requested) out.push(el("div", "k-requested", "Demandée par Gabriel : " + it.requested));
    if (it.text) out.push(linkified("div", "k-text k-cardtext", it.text));
  }
  return out;
}

// « nouveau » : la pastille est le bouton qui marque la carte lue, tant que Gabriel ne l'a pas lue.
function newPill(it) {
  const key = "read:" + it.id;
  const pill = el("button", "k-new k-read");
  pill.type = "button";
  pill.setAttribute("title", "Nouveau : marquer lu");
  pill.setAttribute("aria-label", "nouveau, marquer lu");
  pill.disabled = gestures.pending.has(key);
  // L'heure de l'état affiché : un état écrit depuis, que la page n'a pas reçu, reste nouveau.
  pill.addEventListener("click", () => gesture(key, itemURL(it.id, "read"), { newAt: it.newAt }));
  return pill;
}

// Le dernier état de la carte : sa première ligne. Sans état, une carte nouvelle (créée par le chef ou
// une session, mise en attente ou sortie d'attente) dit pourquoi.
function statusBlock(it) {
  if (!it.status && !isNew(it)) return null;
  const box = el("div", "k-status");
  const born = it.createdBy && it.newAt === it.createdAt;
  // Une attente, même posée à la création, en dit plus que « nouvelle carte ».
  const first = it.status ? it.status.split("\n")[0] : it.waiting ? "en attente de " + it.waiting : born ? "nouvelle carte" : "plus en attente";
  box.append(linkified("span", "k-status-line", first));
  return box;
}

// Un repli du kanban : une table clé → ouvert, tenue en mémoire, chargée du navigateur et recopiée
// dedans quand il l'accepte (navigation privée : pour cette page seulement).
function foldStore(storageKey) {
  let state = null;
  const load = () => {
    if (state) return state;
    let stored = {};
    try {
      stored = JSON.parse(localStorage.getItem(storageKey) || "{}");
    } catch {
      // Valeur illisible ou stockage refusé : tout dans l'état par défaut.
    }
    // Sans prototype : un projet nommé constructor ou __proto__ n'hérite de rien.
    state = Object.assign(Object.create(null), stored && typeof stored === "object" && !Array.isArray(stored) ? stored : {});
    return state;
  };
  const set = (key, value) => {
    load()[key] = value;
    try {
      localStorage.setItem(storageKey, JSON.stringify(state));
    } catch {
      // Stockage refusé : l'état en mémoire suffit à cette page.
    }
  };
  return { load, set };
}
// Sous-groupe « En attente », par colonne : replié par défaut. Groupe d'un projet sous « Tous les
// projets », dans toutes les colonnes : déplié par défaut, la table garde les projets repliés.
const waitingFold = foldStore("kanban_waiting_open");
const projectFold = foldStore("kanban_projects_closed");
// Colonnes du kanban ouvertes ou fermées par le choix de Gabriel ; sans choix, le défaut (selon
// l'écran) vaut.
const columnFold = foldStore("kanban_columns_open");
const waitingOpen = waitingFold.load;
const setWaitingOpen = waitingFold.set;

// Les cartes d'une colonne, partagées entre celles qui restent visibles et celles du sous-groupe
// « En attente » (sauf dans « Fait ») ; une carte en attente dont l'échéance est atteinte n'y entre
// pas : elle passe en tête, avec son alerte.
function splitWaiting(state, list) {
  if (state === "done") return { shown: list, waiting: [] };
  const today = parisDay(new Date().toISOString());
  const reached = (it) => it.waiting && it.due && it.due <= today;
  return {
    shown: [...list.filter(reached), ...list.filter((it) => !it.waiting)],
    waiting: list.filter((it) => it.waiting && !reached(it)),
  };
}

// Les points ouverts sans réponse de Gabriel sur ces cartes : ce qui l'attend encore.
function asksOn(items) {
  const ids = new Set(items.map((it) => it.id));
  return (board.points || []).filter((p) => unanswered(p) && ids.has(p.item)).length;
}

// La pastille d'un pli replié qui cache des cartes portant des points ; rien à zéro.
function pointsPill(n) {
  if (!n) return null;
  const pill = el("span", "k-pts");
  pill.append(spriteIcon("i-ask", "kc-ico"), plural(n, "point", "points"));
  return pill;
}

// Les points ouverts que le kanban n'affiche sur aucune carte : sans carte, ou carte inconnue de la
// page (le serveur n'envoie pas les cartes écartées).
function offCardPoints(b) {
  const known = new Set((b.items || []).map((it) => it.id));
  return sortPoints((b.points || []).filter((p) => p.open && !(p.item && known.has(p.item))));
}

// Les points ouverts des cartes d'un autre projet que celui choisi ; 0 sans projet choisi.
function pointsElsewhere(b, project) {
  if (!project) return 0;
  const home = new Map((b.items || []).map((it) => [it.id, it.project]));
  return (b.points || []).filter((p) => unanswered(p) && home.has(p.item) && home.get(p.item) !== project).length;
}

// Le sous-groupe « En attente (N) » en bas d'une colonne, replié par défaut. Sous « Tous les
// projets », l'en-tête de projet n'est plus au-dessus : chaque carte rappelle le sien.
function waitingGroup(state, waiting, withProject) {
  if (!waiting.length) return [];
  const open = !!waitingOpen()[state];
  const btn = el("button", "k-fold", "En attente (" + waiting.length + ") " + (open ? "▾" : "▸"));
  btn.setAttribute("type", "button");
  btn.setAttribute("aria-expanded", String(open));
  // Le kanban reconstruit rend le focus au bouton (au clavier, il partirait sur la page).
  btn.dataset.field = "fold:" + state;
  // Replié, le groupe cache ses cartes nouvelles : la pastille les rappelle.
  const news = waiting.filter(isNew).length;
  if (!open && news) btn.append(el("span", "k-new", newLabel(news)));
  const pts = open ? null : pointsPill(asksOn(waiting));
  if (pts) btn.append(pts);
  btn.addEventListener("click", () => {
    setWaitingOpen(state, !open);
    renderBacklog();
  });
  const sub = el("li", "ksub");
  sub.append(btn);
  if (!open) return [sub];
  const projectOf = (it) => {
    const pr = board.projects.find((p) => p.id === it.project);
    return (pr && pr.title) || it.project;
  };
  return [sub, ...waiting.map((it) => itemCard(it, withProject ? projectOf(it) : ""))];
}

// « 6 », ou « 6 + 2 en attente » quand des cartes sont parties dans le groupe « En attente ».
function countLabel(shown, waiting) {
  return waiting ? shown + " + " + waiting + " en attente" : String(shown);
}

// L'en-tête d'un projet sous « Tous les projets » : un clic replie ses cartes dans toutes les
// colonnes, les autres projets restent visibles. Son compte met à part les cartes parties dans le
// groupe « En attente » du bas ; replié, il dit encore ce qu'il cache.
function projectHead(state, id, title, shown, waiting, closed, mine) {
  const btn = el("button", "k-pfold", title + " (" + countLabel(shown, waiting) + ") " + (closed ? "▸" : "▾"));
  // Replié, un projet cache ses cartes de la colonne, nouvelles comprises (mine : les siennes ici).
  const news = closed ? mine.filter(isNew).length : 0;
  if (news) btn.append(el("span", "k-new", newLabel(news)));
  const pts = closed ? pointsPill(asksOn(mine)) : null;
  if (pts) btn.append(pts);
  btn.setAttribute("type", "button");
  btn.setAttribute("aria-expanded", String(!closed));
  btn.dataset.field = "pfold:" + state + ":" + id;
  btn.addEventListener("click", () => {
    projectFold.set(id, !closed);
    renderBacklog();
  });
  const li = el("li", "kproj");
  li.append(btn);
  return li;
}

function kanbanColumn(state, label, list, grouped) {
  const col = el("details", "kcol " + state);
  const chosen = columnFold.load()[state];
  col.open = typeof chosen === "boolean" ? chosen : narrow() ? state === "validate" || state === "trial" : state !== "done";
  // Le navigateur livre aussi « toggle » pour l'ouverture posée ci-dessus : seul un changement
  // venu de toi est un choix à garder.
  let applied = col.open;
  col.addEventListener("toggle", () => {
    if (col.open === applied) return;
    applied = col.open;
    columnFold.set(state, col.open);
  });
  const head = el("summary", "", label);
  // Comme l'en-tête d'un projet : les cartes à lancer, puis à part celles en attente.
  const all = splitWaiting(state, list);
  if (state === "ready" && pauseOf(board.chef)) head.append(el("span", "kcol-pause pause-" + pauseOf(board.chef), "en pause"));
  // Des chiffres seuls, en un bloc qui passe sous le titre d'un coup : le pictogramme dit ce qu'une
  // pastille compte, l'infobulle et l'aria-label le disent en toutes lettres.
  const counts = el("span", "kcol-counts");
  const total = el("span", "kcol-count", String(all.shown.length));
  total.setAttribute("title", plural(all.shown.length, "carte", "cartes") + (all.waiting.length ? " hors attente" : ""));
  counts.append(total);
  const badge = (cls, icon, n, one, many) => {
    if (!n) return;
    const b = el("span", cls);
    b.append(spriteIcon(icon, "kc-ico"), String(n));
    b.setAttribute("role", "img");
    b.setAttribute("title", plural(n, one, many));
    b.setAttribute("aria-label", plural(n, one, many));
    counts.append(b);
  };
  badge("kcol-wait", "i-wait", all.waiting.length, "carte en attente", "cartes en attente");
  // Ce qui attend Gabriel dans la colonne, même replié : cartes nouvelles, points sans sa réponse.
  badge("kcol-new", "i-new", list.filter(isNew).length, "carte nouvelle", "cartes nouvelles");
  badge("kcol-pts", "i-ask", asksOn(list), "point sans ta réponse", "points sans ta réponse");
  head.append(counts);
  col.append(head);
  if (state === "validate" && board.projects.length) col.append(ideaForm());
  const ul = el("ul", "klist");
  if (!list.length) ul.append(el("li", "empty-note", "Rien."));
  else if (!grouped) {
    const { shown, waiting } = splitWaiting(state, list);
    ul.append(...shown.map((it) => itemCard(it)), ...waitingGroup(state, waiting, false));
  } else {
    // Un seul « En attente » en bas de la colonne, après tous les projets ; un projet replié n'y
    // met rien.
    const waitingAll = [];
    const order = [...new Set([...board.projects.map((p) => p.id), ...list.map((it) => it.project)])];
    for (const id of order) {
      const mine = list.filter((it) => it.project === id);
      if (!mine.length) continue;
      const pr = board.projects.find((p) => p.id === id);
      const closed = !!projectFold.load()[id];
      const { shown, waiting } = splitWaiting(state, mine);
      ul.append(projectHead(state, id, (pr && pr.title) || id, shown.length, waiting.length, closed, mine));
      if (closed) continue;
      ul.append(...shown.map((it) => itemCard(it)));
      waitingAll.push(...waiting);
    }
    // Comme dans une colonne : les datées d'abord par échéance ; à égalité, le tri stable garde
    // l'ordre des projets puis celui de chaque projet.
    waitingAll.sort((a, b) => !a.due - !b.due || cmp(a.due || "", b.due || ""));
    ul.append(...waitingGroup(state, waitingAll, true));
  }
  col.append(ul);
  return col;
}

// Le bloc « Hors carte », ou null sans point à y mettre.
function offCardBlock() {
  const points = offCardPoints(board);
  if (!points.length) return null;
  const block = el("section", "offcard");
  block.id = "offcard";
  block.append(el("h2", "", "Hors carte"), ...points.flatMap((p) => [pointCard(p), ...looseBlockers("point-untriaged", p.id).map((bl) => blockerNode(bl))]));
  return block;
}

function renderBacklog() {
  const all = board ? board.items || [] : [];
  if (!board) return;
  const np = $("backlog-new-project");
  np.setAttribute("aria-expanded", String(newProject.open));
  // Refermé pendant l'envoi, le formulaire perdrait le refus du serveur.
  np.disabled = gestures.pending.has(NEW_PROJECT);

  const known = new Map(board.projects.map((p) => [p.id, p.title || p.id]));
  for (const it of all) if (!known.has(it.project)) known.set(it.project, it.project);
  if (createdProject && known.has(createdProject)) {
    backlogProject = createdProject;
    createdProject = "";
  }
  if (backlogProject && !known.has(backlogProject)) backlogProject = "";
  const sel = $("backlog-project");
  const options = [["", "Tous les projets"], ...known];
  const optionsKey = JSON.stringify(options);
  if (sel.dataset.options !== optionsKey) {
    sel.dataset.options = optionsKey;
    sel.replaceChildren(...options.map(([value, text]) => {
      const o = el("option", "", text);
      o.setAttribute("value", value);
      return o;
    }));
  }
  sel.value = backlogProject;

  const items = all.filter((it) => !backlogProject || it.project === backlogProject);
  const elsewhere = pointsElsewhere(board, backlogProject);
  const link = $("backlog-elsewhere");
  link.textContent = elsewhere ? elsewhere + " dans d'autres projets" : "";
  link.hidden = !elsewhere;
  // Le lien est hors du kanban : le focus qu'il perd en disparaissant revient au sélecteur.
  if (!elsewhere && document.activeElement === link) sel.focus();
  if (drag) return;
  // Le rang d'une carte rangeable dans toute la colonne du projet, et celui de ses voisines
  // rangeables : la poignée n'apparaît que s'il y en a une.
  columnRank = new Map();
  for (const id of new Set(items.map((it) => it.project))) {
    for (const state of RANKED) {
      const col = items.filter((it) => it.project === id && it.state === state).sort(byRank);
      const pos = new Map(col.map((it, i) => [it.id, i + 1]));
      const free = col.filter(rankable);
      free.forEach((it, i) => columnRank.set(it.id, {
        project: id, state, pos: pos.get(it.id),
        up: i > 0 ? pos.get(free[i - 1].id) : 0, down: i < free.length - 1 ? pos.get(free[i + 1].id) : 0,
      }));
    }
  }
  const key = JSON.stringify([
    items, backlogProject, board.projects, narrow(), parisDay(new Date().toISOString()),
    items.map((it) => { const w = assigneeCard(it); return w && [w.role, w.state, w.now, w.nowAt]; }),
    items.map((it) => contradictions[it.id] || null),
    items.map((it) => reviewersOf(it).map((c) => [c.name, c.role, c.state.key])),
    [...gestures.pending], [...gestures.errors], [...gestures.forms].map(([id, f]) => [id, f.kind]),
    newProject.open, waitingOpen(), projectFold.load(), pauseOf(board.chef), [...detailTabs],
    // Un point ouvert vit dans sa carte ou dans « Hors carte » ; le seuil des 5 minutes change leur rendu.
    (board.points || []).filter((p) => p.open), lateKey(),
    // Le bouton « Ouvrir le terminal » d'un point suit la liste des sessions, qui arrive après le tableau.
    sessions.filter((x) => x.terminal && x.shortId).map((x) => [x.shortId, x.sessionId]),
    // Les lignes « pourquoi elle ne part pas » : le journal et ce que le chef en a pris (hors battements).
    board.gestures, board.chef && [board.chef.handlingAt, board.chef.handlingUpto, board.chef.pageWriteAt, board.chef.gesturesListeningSince],
    // Les lignes de blocage : les épisodes et ce que le chef en voit (hors battements, dont lateKey garde les seuils).
    board.blockers,
  ]);
  if (key === backlogKey) return;
  backlogKey = key;
  const body = el("div", "kanban");
  const order = {
    done: (a, b) => cmp(timeOr(b.stateAt, 0), timeOr(a.stateAt, 0)),
    doing: (a, b) => stepIndex(a.state) - stepIndex(b.state) || inColumn(a, b),
    trial: byRank,
  };
  const cols = el("div", "kcols");
  let done = null;
  for (const [column, label] of KANBAN_COLUMNS) {
    const list = items.filter((it) => columnOf(it.state) === column).sort(order[column] || inColumn);
    const col = kanbanColumn(column, label, list, !backlogProject);
    if (column === "done") done = col;
    else cols.append(col);
  }
  body.append(cols, done);
  const focused = document.activeElement;
  // Le champ d'« T'attend » qui a le focus n'est pas à rendre au kanban.
  const field = focused && focused.dataset && within($("backlog-body"), focused) && focused.dataset.field;
  const caret = field && typeof focused.selectionStart === "number" && [focused.selectionStart, focused.selectionEnd];
  // Le texte de Modifier défile et s'agrandit à la main : reconstruit, il repartirait en haut et à
  // sa hauteur d'origine.
  const fieldView = field && { scrollTop: focused.scrollTop, height: focused.style.height };
  const form = projectForm();
  // Un projet sans carte montre le kanban vide : « Nouvelle idée » y crée la première.
  const empty = !all.length && !board.projects.length;
  // Reconstruites, les listes repartiraient en haut : chaque colonne reprend son défilement, la vue
  // et la page le leur (un tableau ou une session reçus par SSE redessinent pendant la lecture).
  const lists = (root) => new Map(byClass(root, "kcol").map((c) => [c.className, byClass(c, "klist")[0]]));
  const tops = [...lists($("backlog-body"))].map(([k, ul]) => [k, ul ? ul.scrollTop : 0]);
  const view = $("board"), viewTop = view.scrollTop, pageTop = window.scrollY;
  const oldOff = byClass($("backlog-body"), "offcard")[0], offTop = oldOff ? oldOff.scrollTop : 0;
  const off = offCardBlock();
  $("backlog-body").replaceChildren(...(off ? [off] : []), ...(form ? [form] : []), empty ? el("p", "placeholder", "Aucune carte pour l'instant.") : body);
  // Après le rattachement : un élément détaché ignore scrollTop.
  if (off) off.scrollTop = offTop;
  const now = lists(body);
  if (backlogProject === drawnProject) for (const [k, top] of tops) if (top && now.get(k)) now.get(k).scrollTop = top;
  drawnProject = backlogProject;
  if (view.scrollTop !== viewTop) view.scrollTop = viewTop;
  if (window.scrollY !== pageTop && window.scrollTo) window.scrollTo(window.scrollX, pageTop);
  if (field) refocus($("backlog-body"), field, caret, fieldView);
}

// within dit si n est sous root, ou root lui-même.
function within(root, n) {
  for (; n; n = n.parentNode) if (n === root) return true;
  return false;
}

// byClass rend les descendants de root qui portent la classe cls, dans l'ordre du document.
const byClass = (root, cls) => [...(root.children || [])].flatMap((n) => [
  ...(typeof n.className === "string" && n.className.split(" ").includes(cls) ? [n] : []), ...byClass(n, cls),
]);

// refocus rend le focus, et le curseur, au champ du kanban reconstruit qui remplace celui où
// Gabriel écrivait : la liste des sessions ou un geste reconstruisent le kanban sous ses doigts.
function refocus(root, field, caret, view) {
  const find = (n) => (n.dataset && n.dataset.field === field ? n : (n.children ? [...n.children].map(find).find(Boolean) : null));
  const target = find(root);
  if (!target) return;
  if (view && view.height) target.style.height = view.height;
  // Sans défiler : un tableau reçu redessine pendant que Gabriel lit ailleurs dans la page.
  target.focus({ preventScroll: true });
  if (caret && target.setSelectionRange) target.setSelectionRange(caret[0], caret[1]);
  if (view) target.scrollTop = view.scrollTop;
}

$("backlog-new-project").addEventListener("click", () => {
  if (newProject.open) {
    closeProjectForm();
    renderBacklog();
    return;
  }
  newProject.open = true;
  gestures.errors.delete(NEW_PROJECT);
  renderBacklog();
  refocus($("backlog-body"), "new-project-id");
});

$("backlog-elsewhere").addEventListener("click", () => {
  backlogProject = "";
  renderBacklog();
  renderFigs();
  $("backlog-project").focus();
});

$("backlog-project").addEventListener("change", () => {
  backlogProject = $("backlog-project").value;
  // Un choix de Gabriel l'emporte sur le projet créé que le tableau n'a pas encore apporté.
  createdProject = "";
  renderBacklog();
  renderFigs();
});

const fig = (cls, n, one, many) => {
  const s = el("span", cls);
  s.append(el("b", "", String(n)), document.createTextNode(" " + (n === 1 ? one : many)));
  return s;
};

function renderFigs() {
  if (!board) {
    $("board-figs").replaceChildren();
    return;
  }
  const c = counters(unfinished(joined));
  const all = board.items || [];
  const items = all.filter((it) => !backlogProject || it.project === backlogProject);
  const mine = mineOf(items);
  const inProgress = items.filter((it) => IN_PROGRESS.has(it.state)).length;
  // Les trois premiers suivent le projet choisi, les trois suivants toutes les sessions. Avant la
  // première liste, les lignes du tableau passeraient toutes pour des orphelines : pas de compte de
  // sessions, comme le bouton des sessions.
  $("board-figs").replaceChildren(
    ...(all.length ? [fig("you", mine.validate, "à valider", "à valider"), fig("you", mine.trial, "à tester", "à tester"), fig("run", inProgress, "en cours", "en cours")] : []),
    ...(loaded ? [
      fig("", c.sessions, "session", "sessions"),
      fig("run", c.travaillent, "travaille", "travaillent"),
      fig("hold", c.attendent, "attend", "attendent"),
    ] : []),
  );
}

// Jour de Paris précédant le jour « AAAA-MM-JJ » (calcul sur le calendrier, pas sur 24 h : un
// changement d'heure fausserait le résultat).
function dayBefore(day) {
  const [y, m, d] = day.split("-").map(Number);
  return new Date(Date.UTC(y, m - 1, d - 1)).toISOString().slice(0, 10);
}

// Date d'un mot relative à now : « 09:05 » aujourd'hui, « hier 09:05 », sinon « mer. 02/12 09:05 ».
// "" pour une date absente ou illisible.
function wordWhen(iso, now) {
  if (!validDate(iso)) return "";
  const today = parisDay(new Date(now).toISOString());
  const day = parisDay(iso);
  if (day === today) return parisTime(iso);
  if (day === dayBefore(today)) return "hier " + parisTime(iso);
  return parisWhen(iso);
}

// Pause du chef : le niveau posé par chef-board ou par le sélecteur ("", "start" ou "full").
const PAUSE_LEVELS = [["", "Normal"], ["start", "Pause démarrage"], ["full", "Pause complète"]];
const pauseOf = (chef) => (chef && (chef.pause === "start" || chef.pause === "full") ? chef.pause : "");
const PAUSED_LABEL = "en pause";

// Les cartes de l'équipe visée par la pause : lignes worker ou reviewer avec un sessionId, dont la
// session vit. Une session de Gabriel sans ligne n'en fait pas partie.
function pauseTeam({ live }) {
  return live.filter((c) => c.session && c.session.live && c.line && c.line.sessionId && (c.line.role === "worker" || c.line.role === "reviewer"));
}

// Texte du bandeau, "" en normal. team : pauseTeam ; viewKnown : la liste de claude agents est
// chargée. Une session au repos n'est pas comptée ; busy se lit dans claude agents (session.status), pas dans l'état de la carte.
function pauseBanner(chef, team, viewKnown, now) {
  const level = pauseOf(chef);
  if (!level) return "";
  const since = wordWhen(chef.pauseAt, now);
  const head = (level === "full" ? "Pause complète" : "Pause démarrage") + (since ? " depuis " + since : "");
  if (level === "start") return head + " : le chef ne démarre aucune carte.";
  const lead = head + " : les sessions finissent leur étape — ";
  if (!viewKnown) return lead + "état des sessions en cours de chargement.";
  const blocked = team.filter((c) => c.session.waitingFor === "permission prompt" && c.line.label !== PAUSED_LABEL);
  const busy = team.filter((c) => c.session.status === "busy" && !blocked.includes(c));
  const parts = [];
  if (busy.length) parts.push(busy.length + (busy.length > 1 ? " travaillent" : " travaille") + " encore");
  if (blocked.length) parts.push(blocked.length + (blocked.length > 1 ? " bloquées" : " bloquée") + " sur une permission");
  return lead + (parts.length ? parts.join(", ") : "plus aucune session ne travaille") + ".";
}

let pausePending = false;
let shownPause = "";
let pauseError = "";

async function setPause(level) {
  if (pausePending) return;
  pausePending = true;
  pauseError = "";
  renderPause();
  try {
    const r = await postJSON("/api/board/pause", { pause: level });
    if (!r.ok) pauseError = (await r.json().then((j) => j.error, () => "")) || "Refusé (" + r.status + ")";
  } catch (err) {
    pauseError = "Échec réseau : " + err.message;
  }
  pausePending = false;
  renderPause();
}

// Sélecteur, bandeau et icône de navigation. Les boutons sont créés une fois et mis
// à jour sur place : le flux du tableau qui suit un clic ne leur fait pas perdre le focus.
function renderPause(now = Date.now()) {
  const level = pauseOf(board && board.chef);
  // Un refus ne vaut que pour l'état où il est tombé : un autre niveau reçu l'efface.
  if (level !== shownPause) pauseError = "";
  shownPause = level;
  const text = pauseBanner(board && board.chef, pauseTeam(joined), loaded, now);
  // La ligne du geste de pause ne s'ajoute qu'à un bandeau : en normal, il n'y en a pas.
  const gestureLine = text ? pauseGestureLine(board, now) : "";
  const pauseGesture = gestureLine && pendingPauseGesture(board);
  const gestureLate = !!pauseGesture && lateGesture(pauseGesture, board, now);
  const select = $("board-pause-select");
  if (!select.children.length) {
    select.append(...PAUSE_LEVELS.map(([value, label]) => {
      const b = el("button", "pause-opt", label);
      b.type = "button";
      b.addEventListener("click", () => setPause(value));
      return b;
    }));
  }
  [...select.children].forEach((b, i) => {
    b.setAttribute("aria-pressed", String(PAUSE_LEVELS[i][0] === level));
    // aria-disabled et non disabled : un bouton désactivé perd le focus clavier.
    b.setAttribute("aria-disabled", String(pausePending));
  });
  const box = $("board-pause");
  box.className = "pause-banner" + (level ? " pause-" + level : "");
  box.replaceChildren(...(text ? [el("span", "", text)] : []), ...(gestureLine ? [el("span", gestureLate ? "pause-gesture k-late" : "pause-gesture", gestureLine)] : []), ...(pauseError ? [el("p", "pause-err", pauseError)] : []));
  box.hidden = !text && !pauseError;
  $("nav-board").setAttribute("title", level ? "Tableau — " + PAUSE_LEVELS.find(([v]) => v === level)[1].toLowerCase() : "Tableau");
}

// Relève du chef : le bloc « Chef » du tiroir et le bandeau de la relève. Le serveur sert
// board.handover (absent quand la relève n'est pas activée) ; la page ne décide de rien.
// Le nom de la session du chef vient du serveur (-chef-name).
const liveChef = () => {
  const name = board && board.handover && board.handover.name;
  const c = name && sessions.find((x) => x.name === name && x.live);
  return c ? { shortId: c.shortId, kind: c.kind, startedAt: c.startedAt } : null;
};

// confirming : le geste qui attend sa confirmation ("launch", "handover" ou "restart", "" sans) ;
// pending : envoyé ; error : le refus.
const chefLaunch = { confirming: "", pending: false, error: "" };

// Les gestes du bloc « Chef » : l'adresse, la question posée et le texte du bouton qui confirme.
const CHEF_ACTIONS = {
  launch: { url: "/api/chef/launch", label: "Lancer un chef", ask: "Lancer un chef maintenant ?" },
  handover: {
    url: "/api/chef/handover", label: "Nouveau chef",
    ask: "Demander sa passation au chef, puis lancer un nouveau chef ?",
  },
  restart: {
    url: "/api/chef/restart", label: "Arrêter et relancer",
    ask: "Arrêter le chef sans nouvelle passation et en lancer un nouveau ? Ce que l'ancien chef savait sans l'avoir écrit est perdu.",
  },
};

// "" sans relève à dire : en cours, échouée (jusqu'à la suivante) ou terminée depuis moins d'une heure
// (le serveur ne l'envoie plus passé ce délai).
// Combien de temps « Nouveau chef lancé » reste affiché : le serveur le filtre à chaque envoi, la page
// aussi, car le tableau peut ne plus bouger.
const HANDOVER_DONE_MS = 3600 * 1000;

function handoverBanner(handover, now) {
  const cur = handover && handover.current;
  if (!cur) return "";
  switch (cur.state) {
    case "requested": {
      const minutes = Math.round((handover.requestTimeoutMs || 0) / 60000);
      return "Passation demandée : le chef l'écrit" + (minutes ? " (" + minutes + " min au plus)" : "");
    }
    case "ready": return "Passation remise : arrêt de l'ancien chef…";
    case "stopping": return "Arrêt de l'ancien chef…";
    case "launching": return "Lancement du nouveau chef…";
    case "done": return Date.parse(cur.updatedAt) + HANDOVER_DONE_MS <= now ? "" : "Nouveau chef lancé à " + parisTime(cur.updatedAt).replace(":", " h ");
    case "failed": return "Relève échouée : " + (cur.reason || "raison inconnue");
    default: return "";
  }
}

function renderHandover(now = renderedAt) {
  const box = $("board-handover");
  const handover = board && board.handover;
  const text = handoverBanner(handover, now);
  const failed = !!handover && !!handover.current && handover.current.state === "failed";
  box.className = "pause-banner handover-banner" + (failed ? " failed" : "");
  box.replaceChildren(...(text ? [el("span", "", text)] : []));
  box.hidden = !text;
}

function refreshChef() {
  renderHandover();
  renderDrawer(renderedAt);
}

// Une relève ouverte qui mène elle-même le lancement (stopping, launching) : le bouton en lancerait un second.
const handoverBusy = (handover) => {
  const cur = handover && handover.current;
  return !!cur && (cur.state === "stopping" || cur.state === "launching");
};

// « Arrêter et relancer » : une demande restée sans passation au-delà du délai du chef, ou une
// relève échouée dont l'ancien chef vit encore (il n'écoute plus la page). Rend la raison à dire,
// "" quand le geste n'est pas offert.
function restartReason(handover, live, now) {
  const cur = handover && handover.current;
  if (!cur || !live || live.kind !== "background") return "";
  if (cur.state === "requested" && Date.parse(cur.createdAt) + (handover.requestTimeoutMs || 0) <= now) {
    return "Le chef n'a pas remis sa passation dans le délai.";
  }
  if (cur.state === "failed" && live.shortId !== cur.newId) return "L'ancien chef vit mais n'écoute plus la page.";
  return "";
}

async function sendChefAction(action) {
  if (chefLaunch.pending) return;
  Object.assign(chefLaunch, { confirming: "", pending: true, error: "" });
  refreshChef();
  try {
    const r = await postJSON(CHEF_ACTIONS[action].url, {});
    if (!r.ok) {
      const j = await r.json().catch(() => ({}));
      if (r.status === 403 && j.reauth) chefReauth();
      else chefLaunch.error = j.error || "Refusé (" + r.status + ")";
    }
  } catch (err) {
    chefLaunch.error = "Échec réseau : " + err.message;
  }
  chefLaunch.pending = false;
  refreshChef();
}

// Le lancement exige une connexion Authelia récente : la page y envoie Gabriel une fois, et pas
// deux fois en moins de 2 minutes (un retour refusé ferait boucler). Il revient sur la page et
// reclique.
function chefReauth() {
  if (!termLoginMark()) {
    chefLaunch.error = "Reconnexion Authelia requise, et la dernière n'a pas suffi.";
    return;
  }
  chefLaunch.error = "Reconnexion Authelia requise : redirection…";
  location.assign(reauthURL(location.hash));
}

// launchControl : les boutons offerts, chacun suivi de sa confirmation ; actions : leurs clés.
function launchControl(actions) {
  const box = el("div", "chef-launch");
  const button = (cls, text, fn) => {
    const b = el("button", cls, text);
    b.type = "button";
    // aria-disabled et non disabled : un bouton désactivé perd le focus clavier.
    b.setAttribute("aria-disabled", String(chefLaunch.pending));
    b.addEventListener("click", fn);
    return b;
  };
  const asked = actions.includes(chefLaunch.confirming) ? chefLaunch.confirming : "";
  if (asked) {
    box.append(el("span", "chef-ask", CHEF_ACTIONS[asked].ask),
      button("chef-go", "Confirmer", () => sendChefAction(asked)),
      button("chef-cancel", "Annuler", () => { chefLaunch.confirming = ""; refreshChef(); }));
  } else {
    for (const a of actions) {
      box.append(button("chef-go", CHEF_ACTIONS[a].label, () => { if (!chefLaunch.pending) { chefLaunch.confirming = a; refreshChef(); } }));
    }
  }
  if (chefLaunch.error) box.append(el("p", "chef-err", chefLaunch.error));
  return box;
}

// Le verdict de relève due que le serveur calcule (handover.due) : la page en dit les chiffres, elle
// ne les recalcule pas. Un plafond mal réglé se voit à la taille affichée près du seuil.
const kTokens = (n) => Math.floor(n / 1000) + "k";
const DUE_BLOCKS = { "pause-full": "pause complète", "failed-handover": "relève échouée", "open-handover": "relève ouverte" };
const hoursMinutes = (min) => (min < 60 ? min + " min" : Math.floor(min / 60) + " h " + String(min % 60).padStart(2, "0"));

function dueText(d) {
  const ctx = d.contextTokens == null ? "Contexte inconnu" : "Contexte " + kTokens(d.contextTokens);
  if (!d.due) return ctx + ", relève à " + kTokens(d.contextThreshold) + " (calme nul à " + kTokens(d.contextCeiling) + ")";
  const why = d.reasons.map((r) => (r === "age" ? "âge " + hoursMinutes(d.ageMinutes) : r === "context" ? "contexte " + kTokens(d.contextTokens) : r === "compaction" ? "compaction automatique" : r));
  if (!d.reasons.includes("context")) why.push(ctx.toLowerCase());
  if (d.canGo) return "Relève due (" + why.join(", ") + ") : peut partir";
  const held = d.blockedBy.map((b) => (b === "quiet" ? "calme " + d.quietMinutes + " min sur " + d.quietNeededMinutes + " exigées" : DUE_BLOCKS[b] || b));
  return "Relève due (" + why.join(", ") + ") : retenue, " + held.join(", ");
}

function chefBlock(now) {
  const handover = board && board.handover;
  if (!handover) return [el("p", "empty-note", "La relève du chef n'est pas activée sur ce serveur.")];
  const live = liveChef();
  const out = [];
  if (live && live.kind !== "background") {
    out.push(el("p", "chef-line", "Un chef tourne dans un terminal : relève impossible depuis la page."));
  } else if (live) {
    const since = age(live.startedAt, now);
    out.push(el("p", "chef-line", "Chef " + live.shortId + (since ? " · depuis " + since : "")));
    if (handover.due) out.push(el("p", "chef-line chef-due", dueText(handover.due)));
    const reason = restartReason(handover, live, now);
    const cur = handover.current;
    const actions = [];
    // Une demande ou une relève en cours mène déjà à un nouveau chef : seul « Arrêter et relancer »
    // reste offert, et seulement quand elle ne mène plus à rien.
    // Après un échec, l'ancien chef n'écoute plus la page : un geste handover ne serait reçu par personne,
    // sauf si le chef vivant est le nouveau, démarré en retard.
    if (!cur || cur.state === "done" || (cur.state === "failed" && live.shortId === cur.newId)) actions.push("handover");
    if (reason) actions.push("restart");
    if (reason) out.push(el("p", "chef-line", reason));
    if (actions.length) out.push(launchControl(actions));
  } else if (handoverBusy(handover)) {
    out.push(el("p", "chef-line", "Relève en cours : " + handoverBanner(handover, now)));
  } else {
    out.push(el("p", "chef-line", "Aucun chef ne vit."), launchControl(["launch"]));
  }
  const last = handover.lastPassation;
  if (last && last.text) {
    const d = el("details", "chef-passation");
    const when = wordWhen(last.textAt, now);
    d.append(el("summary", "", "Dernière passation" + (when ? ", " + when : "")));
    if (last.stale) d.append(el("p", "chef-stale", "reprise d'une relève précédente"));
    d.append(el("pre", "chef-text", last.text));
    out.push(d);
  }
  return out;
}

// Limite de sessions en cours : le serveur sert la limite effective et les sessions qu'elle compte
// (chef.sessionLimit, chef.sessionsActive) ; la page ne refait pas le calcul du domaine.
const LIMIT_MIN = 1;
const LIMIT_MAX = 20;
const LIMIT_DEFAULT = 3;
const sessionLimitOf = (chef) => (chef && chef.sessionLimit) || LIMIT_DEFAULT;
const activeSessionsOf = (chef) => (chef && chef.sessionsActive) || [];
const limitReached = (chef) => activeSessionsOf(chef).length >= sessionLimitOf(chef);
const limitLabel = (chef) => activeSessionsOf(chef).length + "/" + sessionLimitOf(chef) + " sessions";

let limitPending = false;
let limitError = "";
let shownLimit = 0;

async function setSessionLimit(limit) {
  if (limitPending || limit < LIMIT_MIN || limit > LIMIT_MAX) return;
  limitPending = true;
  limitError = "";
  renderLimit();
  try {
    const r = await postJSON("/api/board/session-limit", { limit });
    if (!r.ok) limitError = (await r.json().then((j) => j.error, () => "")) || "Refusé (" + r.status + ")";
  } catch (err) {
    limitError = "Échec réseau : " + err.message;
  }
  limitPending = false;
  renderLimit();
}

// Compteur et boutons, créés une fois et mis à jour sur place, comme la pause.
function renderLimit() {
  const chef = board && board.chef;
  const limit = sessionLimitOf(chef);
  const active = activeSessionsOf(chef);
  // Un refus ne vaut que pour la limite où il est tombé : une autre limite reçue l'efface.
  if (limit !== shownLimit) limitError = "";
  shownLimit = limit;
  const box = $("board-limit");
  box.hidden = !board;
  if (!box.children.length) {
    const btn = (text, label, step) => {
      const b = el("button", "limit-btn", text);
      b.type = "button";
      b.setAttribute("aria-label", label);
      b.addEventListener("click", () => setSessionLimit(sessionLimitOf(board && board.chef) + step));
      return b;
    };
    box.append(btn("−", "Baisser la limite de sessions", -1), el("span", "limit-count", ""), btn("+", "Monter la limite de sessions", 1));
  }
  const [minus, count, plus] = box.children;
  count.textContent = limitLabel(chef);
  count.setAttribute("title", active.length ? active.join(", ") : "aucune session en cours");
  // aria-disabled et non disabled : un bouton désactivé perd le focus clavier.
  minus.setAttribute("aria-disabled", String(limitPending || limit <= LIMIT_MIN));
  plus.setAttribute("aria-disabled", String(limitPending || limit >= LIMIT_MAX));
  box.className = "limit-ctl ctl" + (limitReached(chef) ? " at-limit" : "");
  box.replaceChildren(minus, count, plus, ...(limitError ? [el("span", "limit-err", limitError)] : []));
}

let faviconHref = "/favicon.svg";

// Jour de Paris du dernier rendu du tableau.
let boardDay = "";

// Bandeau sous l'en-tête du backlog : le mot du chef et les ressources prises d'un coup d'œil, des
// boutons qui ouvrent le tiroir sur leur liste.
const DRAWER_TABS = [["resources", "Ressources"], ["reminders", "Rappels"], ["rules", "Consignes"], ["notes", "Notes"], ["frictions", "Frictions"], ["chef", "Chef"]];
// Place minimale du mot du chef avant que le bandeau passe sur deux lignes.
const STRIP_WORD_MIN = 200;

// "" sans ressource prise ; une seule se nomme, plusieurs se comptent.
function heldLabel(resources) {
  const held = resources.filter((r) => r.holder);
  if (!held.length) return "";
  return held.length === 1 ? (held[0].name || held[0].id) + " · " + held[0].holder : held.length + " ressources prises";
}

// Les boutons de listes non vides : « Rappels » sans nombre (texte libre), les autres avec le leur.
function stripButtons(b) {
  const lists = [["rules", "Consignes", b.rules], ["notes", "Notes", b.notes], ["frictions", "Frictions", b.frictions]];
  return [
    ...(b.handover ? [["chef", "Chef"]] : []),
    ...(b.chef && b.chef.reminders && b.chef.reminders.trim() ? [["reminders", "Rappels"]] : []),
    ...lists.filter(([, , l]) => l && l.length).map(([tab, label, l]) => [tab, label + " " + l.length]),
  ];
}

// rightWidth est la largeur naturelle de la partie droite, indépendante de la classe wrap : poser
// ou ôter wrap ne change pas l'entrée du calcul. Sans mot, rien à mettre sur sa ligne.
const stripWraps = (stripWidth, rightWidth, hasWord) => hasWord && stripWidth - rightWidth < STRIP_WORD_MIN;
const drawerTop = (stripBottom, mainTop) => Math.max(0, stripBottom - mainTop);

// Ce que le tiroir montre, et le jour de Paris pour que « hier 21:58 » se mette à jour après minuit.
const drawerKeyOf = (b, now) => JSON.stringify([
  b.chef && b.chef.word, b.chef && b.chef.wordAt, b.chef && b.chef.reminders, b.resources, b.rules, b.notes, b.frictions,
  b.handover, liveChef(), chefLaunch, restartReason(b.handover, liveChef(), now), parisDay(new Date(now).toISOString()),
]);

// tab : l'onglet ouvert, "" fermé ; opener : le data-field du bouton qui l'a ouvert.
const drawer = { tab: "", opener: "" };
let drawerKey = "";
let drawnTab = "";
let stripKey = "";
let renderedAt = Date.now();

function measureStrip() {
  const s = $("strip");
  const right = s.querySelector && s.querySelector(".strip-right");
  if (!right || typeof getComputedStyle !== "function") return;
  const kids = [...right.children];
  const gap = parseFloat(getComputedStyle(right).columnGap) || 0;
  const natural = kids.reduce((w, c) => w + c.getBoundingClientRect().width, 0) + gap * Math.max(0, kids.length - 1);
  s.classList.toggle("wrap", stripWraps(s.clientWidth, natural, !!s.querySelector(".strip-word")));
}

function updateDrawerTop() {
  const d = $("drawer");
  if (!drawer.tab || !d.parentNode) return;
  // Bandeau caché (liste vidée) : le tiroir reste sous l'en-tête, pas dessus.
  const ref = $("strip").hidden ? $("board-figs") : $("strip");
  d.style.setProperty("--drawer-top", drawerTop(ref.getBoundingClientRect().bottom, d.parentNode.getBoundingClientRect().top) + "px");
}

function renderStrip(now) {
  const s = $("strip");
  const chef = (board && board.chef) || {};
  const word = chef.word || "";
  const held = board ? heldLabel(board.resources) : "";
  const buttons = board ? stripButtons(board) : [];
  s.hidden = !(word || held || buttons.length);
  const key = JSON.stringify([word, chef.wordAt, parisDay(new Date(now).toISOString()), held, buttons, drawer.tab]);
  if (key === stripKey) return;
  stripKey = key;
  const focused = document.activeElement;
  const field = focused && focused.dataset && within(s, focused) && focused.dataset.field;
  const button = (cls, text, tab, opener) => {
    const b = el("button", cls, text);
    b.type = "button";
    b.dataset.field = opener;
    b.setAttribute("aria-expanded", String(drawer.tab === tab));
    b.setAttribute("aria-controls", "drawer");
    b.addEventListener("click", () => openDrawer(tab, opener));
    return b;
  };
  const parts = [];
  if (word) {
    const w = button("strip-word", word, "reminders", "strip:word");
    const t = wordWhen(chef.wordAt, now);
    w.setAttribute("title", word);
    w.append(el("small", "", t ? "le chef, " + t : "le chef"));
    parts.push(w);
  }
  const right = el("div", "strip-right");
  if (held) right.append(button("strip-held", held, "resources", "strip:held"));
  right.append(...buttons.map(([tab, label]) => button("strip-btn", label, tab, "strip:" + tab)));
  parts.push(right);
  s.replaceChildren(...parts);
  if (field) refocus(s, field);
  measureStrip();
}

function openDrawer(tab, opener) {
  if (drawer.tab === tab) {
    closeDrawer();
    return;
  }
  drawer.tab = tab;
  drawer.opener = opener;
  renderStrip(renderedAt);
  renderDrawer(renderedAt);
  $("drawer-close").focus();
}

function closeDrawer(returnFocus = true) {
  if (!drawer.tab) return;
  drawer.tab = "";
  renderStrip(renderedAt);
  renderDrawer(renderedAt);
  if (!returnFocus) return;
  const find = (n) => (n.dataset && n.dataset.field === drawer.opener ? n : [...(n.children || [])].map(find).find(Boolean));
  // Le bouton qui l'avait ouvert a pu disparaître (liste vidée) : le focus va au titre de la vue.
  (find($("strip")) || $("board-title")).focus();
}

function drawerContent(tab, now) {
  const chef = board.chef || {};
  const empty = (text) => [el("p", "empty-note", text)];
  const list = (items, row, none) => {
    if (!items.length) return empty(none);
    const ul = el("ul", "lst");
    ul.append(...items.map(row));
    return [ul];
  };
  switch (tab) {
    case "resources": return list(board.resources, resourceRow, "Aucune ressource suivie.");
    case "rules": return list(board.rules, (r) => entry("rule:" + r.id, r.title, [when(r.given)], r.text), "Aucune consigne.");
    case "notes": return list(board.notes, (n) => entry("note:" + n.id, n.title, [], n.text), "Aucune note.");
    case "frictions": return list(board.frictions, frictionRow, "Aucune friction.");
    case "chef": return chefBlock(now);
    default: {
      const out = [];
      if (chef.word) {
        const p = linkified("p", "word", chef.word);
        const t = wordWhen(chef.wordAt, now);
        p.append(el("small", "", t ? "le chef, " + t : "le chef"));
        out.push(p);
      }
      return [...out, ...(chef.reminders && chef.reminders.trim() ? [linkified("p", "drawer-reminders", chef.reminders)] : empty("Aucun rappel."))];
    }
  }
}

function renderDrawer(now) {
  const d = $("drawer");
  d.hidden = !drawer.tab || !board;
  document.body.classList.toggle("drawer-open", !d.hidden);
  if (d.hidden) {
    drawerKey = "";
    return;
  }
  const tabs = $("drawer-tabs");
  if (!tabs.children.length) {
    tabs.append(...DRAWER_TABS.map(([tab, label]) => {
      const b = el("button", "", label);
      b.type = "button";
      b.addEventListener("click", () => {
        drawer.tab = tab;
        renderStrip(renderedAt);
        renderDrawer(renderedAt);
      });
      return b;
    }));
  }
  DRAWER_TABS.forEach(([tab], i) => tabs.children[i].setAttribute("aria-pressed", String(tab === drawer.tab)));
  $("drawer-title").textContent = DRAWER_TABS.find(([tab]) => tab === drawer.tab)[1];
  const key = drawer.tab + drawerKeyOf(board, now);
  if (key !== drawerKey) {
    drawerKey = key;
    const body = $("drawer-body");
    const top = drawnTab === drawer.tab ? body.scrollTop : 0;
    body.replaceChildren(...drawerContent(drawer.tab, now));
    body.scrollTop = top;
    drawnTab = drawer.tab;
  }
  updateDrawerTop();
}

document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape" || !drawer.tab) return;
  const active = document.activeElement;
  // Dans un champ en cours de saisie, Échap garde son rôle (fermer le formulaire).
  if (active && (["input", "textarea", "select"].includes((active.tagName || "").toLowerCase()) || active.isContentEditable)) return;
  // Le focus ne revient au bouton que s'il était dans le tiroir ou le bandeau : ailleurs, il reste où il est.
  closeDrawer(within($("drawer"), active) || within($("strip"), active));
});
$("drawer-close").addEventListener("click", () => closeDrawer());
$("board").addEventListener("scroll", updateDrawerTop);
if (typeof ResizeObserver === "function") new ResizeObserver(() => { measureStrip(); updateDrawerTop(); }).observe($("strip"));

function renderBoard(now = Date.now()) {
  const n = board ? board.points.filter(unanswered).length : 0;
  $("board-badge").textContent = String(n);
  $("board-badge").hidden = n === 0;
  const icon = n ? "/favicon.svg?n=" + n : "/favicon.svg";
  // Réaffecter le même href refait charger l'icône à certains navigateurs ; link.href, lui, rend
  // l'URL absolue, d'où la copie.
  if (faviconHref !== icon) $("favicon").href = faviconHref = icon;
  renderPause(now);
  renderHandover();
  renderLimit();
  renderBacklog();
  renderFigs();
  renderedAt = now;
  renderStrip(now);
  renderDrawer(now);
  if (!board) return;
  boardDay = parisDay(new Date(now).toISOString());
  $("board-title").textContent = headline(n);
  const chef = board.chef || {};
  $("board-checked").replaceChildren(...(validDate(chef.checkedAt) ? [agoSpan("sessions vues ", chef.checkedAt)] : []));
  drawnLate = lateKey();
}

// Flux du tableau : boardAt est la réception du dernier tableau (pas son readAt) ; boardProblem,
// le message du bandeau tant qu'aucun tableau n'est revenu.
let boardSource = null;
let boardAt = "";
let boardProblem = "";
// Contenu du dernier tableau rendu, sans readAt, et jour de Paris du rendu : un envoi identique
// (reconnexion, écriture sans effet) ne reconstruit rien, pour garder le focus et les replis.
let boardKey = "";
// Le battement du chef (chef.listeningAt) change toutes les 30 s : il n'entre pas dans la clé, qui
// ne porte que l'état sourd ou à l'écoute (updateAges gère la bascule entre deux tableaux).
// Le battement des gestes aussi, mais le passage d'écoute à sourd reste dans la clé.
// Ceux de la vérification des blocages et de `wait board` aussi : seuls leurs seuils
// (vérification périmée, blocages entendus) entrent dans la clé.
const boardKeyOf = (b) => parisDay(new Date().toISOString()) + (deafAt(b.chef && b.chef.listeningAt) ? "sourd;" : "")
  + (hearsGestures(b.chef) ? "ecoute;" : "") + (blockersStale(b.chef) ? "bloque-perime;" : "") + (hearsBlockers(b.chef) ? "ecoute-blocages;" : "")
  + JSON.stringify({ ...b, readAt: "", chef: { ...b.chef, listeningAt: "", gesturesListeningAt: "", blockersCheckedAt: "", blockersListeningAt: "" } });

const COLLECTIONS = ["points", "sessions", "resources", "notes", "done", "rules", "projects", "frictions"];
const isObject = (v) => typeof v === "object" && v !== null && !Array.isArray(v);

// Ce qui ne va pas dans la forme d'un tableau reçu, ou "" : un objet, des collections qui sont des
// listes d'objets, chef un objet.
function boardShapeError(b) {
  if (!isObject(b)) return "le tableau n'est pas un objet JSON";
  for (const c of COLLECTIONS) {
    if (!Array.isArray(b[c])) return c + " n'est pas une liste";
    if (!b[c].every(isObject)) return c + " contient autre chose que des objets";
  }
  // items manque à un serveur plus ancien que le backlog : la page s'en passe.
  if (b.items !== undefined) {
    if (!Array.isArray(b.items)) return "items n'est pas une liste";
    if (!b.items.every(isObject)) return "items contient autre chose que des objets";
  }
  if (!isObject(b.chef)) return "chef n'est pas un objet";
  return "";
}

function renderBoardProblem() {
  // Seul le message est une région annoncée : l'âge, qui change chaque minute, reste hors d'elle.
  $("board-error-msg").textContent = boardProblem;
  $("board-error-age").replaceChildren(...(boardProblem && board && boardAt ? [agoSpan(" · dernier tableau reçu ", boardAt)] : []));
  $("board-error").classList.toggle("empty", !boardProblem);
  $("board").classList.toggle("stale", Boolean(boardProblem && board));
}

// Chaque carte porte une liste d'objets (ou de chaînes) non nuls : le rendu lit kind et text.
function contradictionsShapeOk(body) {
  if (!body || !body.items || typeof body.items !== "object" || Array.isArray(body.items)) return false;
  return Object.values(body.items).every((cs) => Array.isArray(cs) && cs.every((c) => c !== null && (typeof c === "object" || typeof c === "string")));
}

function openBoard() {
  const es = new EventSource(withKey("/api/board/stream"));
  boardSource = es;
  es.addEventListener("board", (e) => {
    if (boardSource !== es) return;
    let b;
    try { b = JSON.parse(e.data); } catch (_) { b = undefined; }
    // Hors contrat, le tableau précédent reste : le rendu, et la liste des sessions qui le lit,
    // casseraient sinon.
    const bad = boardShapeError(b);
    if (bad) {
      boardProblem = "Tableau indisponible : forme inattendue (" + bad + ")";
      renderBoardProblem();
      return;
    }
    const previousAt = boardAt;
    boardAt = new Date().toISOString();
    boardProblem = "";
    const key = boardKeyOf(b);
    if (key !== boardKey) {
      const before = { board, boardKey, boardAt: previousAt };
      try {
        board = b;
        boardKey = key;
        renderList();
        renderBoard();
        // Le rattachement des sessions dépend du tableau (lignes, assignées) : le serveur le relit.
        requestList();
      } catch (err) {
        // Un champ d'un type inattendu passe la validation de forme mais casse le rendu : le
        // tableau précédent revient, entier, avec le bandeau.
        ({ board, boardKey, boardAt } = before);
        boardProblem = "Tableau illisible : " + err.message;
        renderList();
        renderBoard();
        if (!board) {
          // Sans tableau, renderBoard remet seulement la pastille et les compteurs à zéro.
          $("board-title").textContent = "Tableau";
          $("board-checked").replaceChildren();
          $("backlog-body").replaceChildren(el("p", "placeholder", "Chargement du tableau…"));
        }
      }
    } else if (board) {
      // Seul le battement a changé : sans redessin, updateAges lit le nouveau (chefDeaf).
      board.chef = {
        ...board.chef, listeningAt: b.chef && b.chef.listeningAt, gesturesListeningAt: b.chef && b.chef.gesturesListeningAt,
        blockersCheckedAt: b.chef && b.chef.blockersCheckedAt, blockersListeningAt: b.chef && b.chef.blockersListeningAt,
      };
    }
    renderBoardProblem();
  });
  // Les contradictions des cartes (session arrêtée, PR fusionnée…) viennent du serveur, qui les
  // relit lui-même et ne pousse que ce qui change ; un flux rouvert reçoit les dernières. Un corps
  // hors contrat garde les précédentes.
  es.addEventListener("contradictions", (e) => {
    if (boardSource !== es) return;
    let body;
    try { body = JSON.parse(e.data); } catch (_) { return; }
    if (!contradictionsShapeOk(body)) return;
    if (JSON.stringify(body.items) === JSON.stringify(contradictions)) return;
    contradictions = body.items;
    renderBacklog();
  });
  // Le serveur envoie « event: error » avec un message ; une coupure déclenche aussi « error », sans
  // données : le flux est alors rouvert, comme celui du transcript.
  es.addEventListener("error", (e) => {
    if (boardSource !== es) return;
    if (e.data) {
      let msg = e.data;
      try { msg = JSON.parse(e.data).error || msg; } catch (_) { /* message brut */ }
      boardProblem = "Tableau indisponible : " + msg;
      renderBoardProblem();
      return;
    }
    boardProblem = "Flux du tableau coupé, reconnexion…";
    renderBoardProblem();
    es.close();
    boardSource = null;
    setTimeout(openBoard, 2000);
  });
}

// Écran étroit : la barre latérale, au-dessus de la page, se replie ; repliée au chargement, elle
// se replie aussi seule quand une session est choisie, pour que le transcript vienne en haut.
const NARROW = "(max-width: 720px)";
const narrow = () => Boolean(window.matchMedia && window.matchMedia(NARROW).matches);
function fold(folded) {
  $("side-toggle").setAttribute("aria-expanded", String(!folded));
  $("side").classList.toggle("folded", folded);
}
$("side-toggle").addEventListener("click", () => fold(!$("side").classList.contains("folded")));

// Grand écran : la colonne se réduit en rail, choix gardé dans le navigateur (CSS : min-width 721 px).
const railFold = foldStore("side_rail");
let railOn = false;
function setRail(on) {
  railOn = on;
  $("side").classList.toggle("rail", on);
  const t = $("rail-toggle");
  t.setAttribute("aria-expanded", String(!on));
  const label = on ? "Déplier la colonne" : "Réduire la colonne";
  t.setAttribute("aria-label", label);
  t.setAttribute("title", label);
  fitRail();
}
setRail(railFold.load().on === true);
// Une seule fois : les largeurs changent quand les polices arrivent ou que l'écran passe en rail visible.
if (document.fonts) document.fonts.ready.then(fitRail);
if (window.matchMedia) window.matchMedia("(min-width: 721px)").addEventListener("change", fitRail);
$("rail-toggle").addEventListener("click", () => {
  railFold.set("on", !railOn);
  setRail(!railOn);
});

// Flux du transcript.
const view = $("transcript");
let source = null;
let lastId = null;
let retry = null;

function setConn(text, state) {
  $("conn").textContent = text;
  $("conn").dataset.state = state || "";
}

function atBottom() {
  return view.scrollHeight - view.scrollTop - view.clientHeight < 40;
}

function append(node) {
  const stick = atBottom();
  view.append(node);
  if (stick) view.scrollTop = view.scrollHeight;
}

function note(text) {
  append(el("p", "note", text));
}

// Les événements dont l'id SSE ne désigne pas une position dans le fichier.
const NO_OFFSET = new Set(["reset", "truncated", "missing", "model"]);

// « claude-sonnet-5-5 » → « sonnet-5-5 », suivi de l'effort quand le transcript l'enregistre.
function modelLabel(ev) {
  const name = (ev.model || "").replace(/^claude-/, "");
  return ev.effort ? name + " · " + ev.effort : name;
}

// hasContent : le transcript affiche déjà des messages ; placeholder : la note « Pas encore ».
let hasContent = false;
let placeholder = null;

function clearView() {
  view.replaceChildren();
  hasContent = false;
  placeholder = null;
}

// Markdown restreint des messages user et assistant : paragraphes, titres, blocs de code, listes
// imbriquées, citations, code en ligne, gras, italique. Le reste reste du texte. Le résultat est
// construit nœud par nœud : le texte n'est jamais interprété comme du HTML.
const FENCE = /^ *```/;
const FENCE_END = /^ *```\s*$/;
const HEADING = /^#{1,6} +/;
const ITEM = /^(\s*)(?:[-*+]|(\d+)\.) (.*)$/;
const QUOTE = /^>(?: |$)/;
// Bloc de code indenté : quatre colonnes d'espaces ou de tabulation, retirées de chaque ligne.
const INDENTED = /^(?: {4}| {0,3}\t)/;
// Règle horizontale : reste du texte, ce n'est pas un élément de liste.
const RULE = /^ *([-*_])(?: *\1){2,} *$/;
const isItem = (l) => ITEM.test(l) && !RULE.test(l);
const PUNCT = /[!-/:-@[-`{-~]/;
const WORD = /[\p{L}\p{N}_]/u;
const LINK = /\[([^[\]\n]*)\]\(([^()\s]*)\)/y;
const URL_START = /https?:\/\/[^\s<>"]+/y;
const URL_TAIL = /[.,;:!?'"`*_~\u2018\u2019\u201c\u201d\u00bb\u2026\u3002\uff0c\uff1b\uff1a\uff01\uff1f\uff09\u300d\u300f]/;
// Lettre ou chiffre (Unicode) en fin de chaîne : sur deux unités, pour les caractères hors BMP.
const LETTER_BEFORE = /[\p{L}\p{N}]$/u;
const isBlockStart = (l) => FENCE.test(l) || HEADING.test(l) || isItem(l) || QUOTE.test(l);

const PIPE = /(?:^|[^\\])\|/;
const SEP_CELL = /^\s*:?-+:?\s*$/;

// Cellules d'une ligne de tableau : coupée aux | non échappés, | de bord facultatifs ; \| devient |.
function cells(line) {
  const out = [];
  let cur = "";
  const t = line.trim();
  for (let k = t.startsWith("|") ? 1 : 0; k < t.length; k++) {
    if (t[k] === "\\" && t[k + 1] === "|") {
      cur += "|";
      k++;
    } else if (t[k] === "|") {
      out.push(cur.trim());
      cur = "";
    } else {
      cur += t[k];
    }
  }
  if (cur.trim() !== "" || !t.endsWith("|") || t.endsWith("\\|")) out.push(cur.trim());
  return out;
}

// Alignements de la ligne de séparation, ou null si ce n'en est pas une du bon nombre de cellules.
function alignments(sep, n) {
  if (n === 0 || !PIPE.test(sep)) return null;
  const c = cells(sep);
  if (c.length !== n || !c.every((x) => SEP_CELL.test(x))) return null;
  return c.map((x) => (x.startsWith(":") ? (x.endsWith(":") ? "center" : "left") : x.endsWith(":") ? "right" : ""));
}

// Plafonds des tableaux d'un message : chaque ligne est complétée jusqu'au nombre de colonnes,
// donc quelques Kio de « | » feraient des millions de cellules. Au-delà, le reste s'affiche en texte.
const MAX_TABLE_COLS = 64;
const MAX_TABLE_CELLS = 5000;

// tableAt rend les alignements d'un tableau qui commence en i, si son en-tête et une première ligne
// tiennent dans budget cellules, sinon null.
const tableAt = (lines, i, budget) => {
  if (!PIPE.test(lines[i]) || i + 1 >= lines.length) return null;
  const n = cells(lines[i]).length;
  return n <= MAX_TABLE_COLS && 2 * n <= budget ? alignments(lines[i + 1], n) : null;
};

function trimEmptyTail(row) {
  let n = row.length;
  while (n > 1 && row[n - 1] === "") n--;
  return row.slice(0, n);
}

function renderTable(head, aligns, rows) {
  const wrap = el("div", "table-wrap");
  const table = el("table");
  const fill = (parent, tag, row) => {
    const tr = el("tr");
    aligns.forEach((a, k) => {
      const c = el(tag);
      if (a) c.style.textAlign = a;
      // Les cellules en trop vont dans la dernière plutôt que d'être perdues (sauf les vides de fin),
      // chacune rendue à part : un ** ouvert dans l'une ne se ferme pas dans la suivante.
      const parts = k === aligns.length - 1 && row.length > aligns.length ? trimEmptyTail(row.slice(k)) : [row[k] || ""];
      parts.forEach((part, j) => {
        if (j > 0) c.append(document.createTextNode(" | "));
        inline(c, part);
      });
      tr.append(c);
    });
    parent.append(tr);
  };
  const thead = el("thead");
  fill(thead, "th", head);
  const tbody = el("tbody");
  rows.forEach((r) => fill(tbody, "td", r));
  table.append(thead, tbody);
  wrap.append(table);
  return wrap;
}

const count = (s, c) => s.split(c).length - 1;

// urlAt rend l'URL http(s) qui commence en i, sans sa ponctuation finale, ou "". Une ) finale n'en
// fait partie que si l'URL contient une ( non fermée. Elle ne commence pas collée à une lettre ou un chiffre.
function urlAt(t, i) {
  // Les _ collés à l'URL ne comptent pas : _https://x_ est de l'italique, a_https://x est un mot.
  let j = i;
  while (j > 0 && t[j - 1] === "_") j--;
  if (j > 0 && LETTER_BEFORE.test(t.slice(Math.max(0, j - 2), j))) return "";
  URL_START.lastIndex = i;
  const m = URL_START.exec(t);
  if (!m) return "";
  const full = m[0];
  let excess = count(full, ")") - count(full, "(");
  let end = full.length;
  for (; end > 0; end--) {
    const last = full[end - 1];
    if (last === ")" && excess > 0) excess--;
    else if (!URL_TAIL.test(last)) break;
  }
  const u = full.slice(0, end);
  return /^https?:\/\/./.test(u) ? u : "";
}

// linkify ajoute à parent le texte, avec un <a> pour chaque URL http(s).
function linkify(parent, text) {
  let from = 0;
  for (let i = text.indexOf("http"); i >= 0; i = text.indexOf("http", i + 1)) {
    const u = i < from ? "" : urlAt(text, i);
    if (!u) continue;
    if (i > from) parent.append(document.createTextNode(text.slice(from, i)));
    const a = el("a", "", u);
    a.setAttribute("href", u);
    a.setAttribute("target", "_blank");
    a.setAttribute("rel", "noopener noreferrer");
    parent.append(a);
    from = i + u.length;
  }
  if (from < text.length) parent.append(document.createTextNode(text.slice(from)));
}

// Cherche le délimiteur fermant d, à partir de from (le contenu n'est jamais vide), en sautant
// échappements et code en ligne.
function findClose(t, from, d) {
  for (let k = from; k < t.length; k++) {
    if (t[k] === "\\") { k++; continue; }
    if (t[k] === "`") {
      const j = t.indexOf("`", k + 1);
      if (j > k + 1) k = j;
      continue;
    }
    // Un lien et une URL sont sautés en entier, comme dans inline : sinon le mémo de inline change le résultat.
    if (t[k] === "h") {
      const u = urlAt(t, k);
      if (u) {
        k += u.length - 1;
        continue;
      }
    }
    if (t[k] === "[" || (t[k] === "!" && t[k + 1] === "[")) {
      LINK.lastIndex = t[k] === "!" ? k + 1 : k;
      if (LINK.exec(t)) {
        k = LINK.lastIndex - 1;
        continue;
      }
    }
    if (d === "*" && t.startsWith("**", k)) { k++; continue; }
    if (!t.startsWith(d, k) || k === from || /\s/.test(t[k - 1])) continue;
    if (d === "_" && k + 1 < t.length && WORD.test(t[k + 1])) continue;
    return k;
  }
  return -1;
}

function inline(parent, t) {
  // Délimiteurs déjà cherchés sans succès : les fermants possibles ne font que diminuer, inutile de
  // relire toute la ligne pour chaque ouvrant.
  const none = {};
  let buf = "";
  const flush = () => {
    if (buf) linkify(parent, buf);
    buf = "";
  };
  let i = 0;
  while (i < t.length) {
    const c = t[i];
    if (c === "\\" && i + 1 < t.length && PUNCT.test(t[i + 1])) {
      buf += t[i + 1];
      i += 2;
      continue;
    }
    if (c === "`") {
      const j = t.indexOf("`", i + 1);
      if (j > i + 1) {
        flush();
        parent.append(el("code", "", t.slice(i + 1, j)));
        i = j + 1;
        continue;
      }
    }
    if (c === "h") {
      const u = urlAt(t, i);
      if (u) {
        flush();
        linkify(parent, u);
        i += u.length;
        continue;
      }
    }
    if (c === "_" && t[i + 1] === "_") {
      buf += "__";
      i += 2;
      continue;
    }
    if (c === "*" || c === "_") {
      const d = c === "*" && t[i + 1] === "*" ? "**" : c;
      const start = i + d.length;
      const opens = start < t.length && !/\s/.test(t[start]) && (c === "*" || i === 0 || !WORD.test(t[i - 1]));
      const j = opens && !none[d] ? findClose(t, start, d) : -1;
      if (opens && j < 0) none[d] = true;
      if (j >= 0) {
        flush();
        const e = el(d === "**" ? "strong" : "em");
        inline(e, t.slice(start, j));
        parent.append(e);
        i = j + d.length;
        continue;
      }
      if (d === "**") {
        buf += d;
        i = start;
        continue;
      }
    }
    if (c === "[" || (c === "!" && t[i + 1] === "[")) {
      const at = c === "!" ? i + 1 : i;
      LINK.lastIndex = at;
      const m = LINK.exec(t);
      if (m) {
        // Lu avant la récursion : l'appel imbriqué réutilise LINK et remet lastIndex à 0.
        const end = LINK.lastIndex;
        if (c === "!") {
          buf += t.slice(i, end);
        } else {
          flush();
          inline(parent, m[1]);
          buf += " (" + m[2] + ")";
        }
        i = end;
        continue;
      }
    }
    buf += c;
    i++;
  }
  flush();
}

// Lignes d'un même paragraphe, séparées par un <br>.
function paragraph(lines) {
  const p = el("p");
  lines.forEach((l, i) => {
    if (i > 0) p.append(el("br"));
    inline(p, l);
  });
  return p;
}

function renderMarkdown(text) {
  const out = document.createDocumentFragment();
  const lines = text.replace(/\r\n?/g, "\n").split("\n");
  let i = 0;
  // Après une liste, une ligne indentée continue souvent un élément : elle n'ouvre plus de code.
  let afterList = false;
  // Cellules encore permises pour les tableaux du message (MAX_TABLE_CELLS).
  let budget = MAX_TABLE_CELLS;
  while (i < lines.length) {
    const line = lines[i];
    if (line.trim() === "") {
      i++;
    } else if (INDENTED.test(line) && !afterList && !isItem(line) && !FENCE.test(line)) {
      const code = [];
      for (; i < lines.length && (INDENTED.test(lines[i]) || lines[i].trim() === ""); i++) code.push(lines[i].replace(INDENTED, ""));
      while (code[code.length - 1].trim() === "") code.pop();
      out.append(el("pre", "", code.join("\n")));
    } else if (FENCE.test(line)) {
      // Une clôture indentée (dans un élément de liste) retire son indentation à chaque ligne.
      const indent = new RegExp("^ {0," + line.indexOf("`") + "}");
      const info = line.replace(/^ *`+/, "").trim();
      const code = [];
      let lang = "";
      // Un bloc d'une ligne (```texte```) n'a pas de clôture plus bas.
      let closed = false;
      if (/^[^\s`]+$/.test(info)) {
        lang = info;
      } else if (info.length > 3 && info.endsWith("```") && !info.slice(0, -3).includes("```")) {
        code.push(info.slice(0, -3));
        closed = true;
      } else if (info) {
        code.push(info);
      }
      i++;
      if (!closed) {
        for (; i < lines.length && !FENCE_END.test(lines[i]); i++) code.push(lines[i].replace(indent, ""));
        i++;
      }
      const pre = el("pre", "", code.join("\n"));
      if (lang) pre.setAttribute("data-lang", lang);
      out.append(pre);
    } else if (HEADING.test(line)) {
      const h = el("h4");
      inline(h, line.replace(HEADING, ""));
      out.append(h);
      i++;
    } else if (QUOTE.test(line)) {
      const quote = el("blockquote");
      let para = [];
      for (; i < lines.length && QUOTE.test(lines[i]); i++) {
        const l = lines[i].replace(/^> ?/, "");
        if (l.trim() !== "") {
          para.push(l);
        } else if (para.length) {
          quote.append(paragraph(para));
          para = [];
        }
      }
      if (para.length) quote.append(paragraph(para));
      out.append(quote);
    } else if (isItem(line)) {
      // Une pile de niveaux : un élément plus indenté que le précédent ouvre une liste dans celui-ci,
      // un élément moins indenté referme les niveaux plus profonds.
      const levels = [];
      const open = (parent, indent, start) => {
        const list = el(start === undefined ? "ul" : "ol");
        if (start !== undefined) list.setAttribute("start", start);
        parent.append(list);
        levels.push({ indent, ordered: start !== undefined, list, item: null });
      };
      for (; i < lines.length && lines[i].trim() !== "" && !FENCE.test(lines[i]) && !HEADING.test(lines[i]) && !QUOTE.test(lines[i]); i++) {
        const m = isItem(lines[i]) ? ITEM.exec(lines[i]) : null;
        if (!m) {
          const item = levels[levels.length - 1].item;
          item.append(el("br"));
          inline(item, lines[i].trimStart());
          continue;
        }
        const indent = m[1].length;
        const ordered = m[2] !== undefined;
        while (levels.length > 1 && indent < levels[levels.length - 1].indent) levels.pop();
        let top = levels[levels.length - 1];
        if (!top) {
          open(out, indent, m[2]);
        } else if (indent > top.indent) {
          open(top.item, indent, m[2]);
        } else if (ordered !== top.ordered) {
          if (levels.length === 1) break;
          levels.pop();
          open(levels[levels.length - 1].item, indent, m[2]);
        }
        top = levels[levels.length - 1];
        top.item = el("li");
        top.list.append(top.item);
        inline(top.item, m[3]);
      }
      afterList = true;
    } else if (tableAt(lines, i, budget)) {
      const head = cells(line);
      const aligns = alignments(lines[i + 1], head.length);
      const rows = [];
      const maxRows = Math.floor(budget / head.length) - 1;
      for (i += 2; i < lines.length && rows.length < maxRows && PIPE.test(lines[i]) && !isBlockStart(lines[i]); i++) rows.push(cells(lines[i]));
      budget -= (rows.length + 1) * head.length;
      out.append(renderTable(head, aligns, rows));
    } else {
      const para = [];
      for (; i < lines.length && lines[i].trim() !== "" && (para.length === 0 || !(isBlockStart(lines[i]) || tableAt(lines, i, budget))); i++) para.push(lines[i]);
      out.append(paragraph(para));
    }
  }
  return out;
}

// Grandit un élément déjà affiché, en gardant le bas du transcript en vue si on y était.
function grow(fn) {
  const stick = atBottom();
  fn();
  if (stick) view.scrollTop = view.scrollHeight;
}

function timeOf(ev) {
  return ev.at ? el("span", "time", parisClock(ev.at)) : null;
}

// Un appel d'outil : « heure → nom · résumé » sur une ligne, dépliable sur son détail. L'heure vient
// en tête : une ligne trop longue est coupée à la fin.
function toolCall(c, ev) {
  const d = el("details", "call");
  const s = el("summary");
  const t = timeOf(ev);
  if (t) s.append(t);
  s.append(el("span", "tool-name", "→ " + c.name));
  if (c.summary) s.append(el("span", "tool-summary", " · " + c.summary));
  d.append(s);
  if (c.detail) d.append(el("pre", "detail", c.detail));
  return d;
}

// « N outils : Bash ×6, Read ×3 » : N compte les appels, les noms vont du plus au moins fréquent.
function toolCount(calls) {
  const n = new Map();
  for (const c of calls) n.set(c.name, (n.get(c.name) || 0) + 1);
  const parts = [...n].sort((a, b) => b[1] - a[1]).map(([name, k]) => name + " ×" + k);
  return calls.length + " outils : " + parts.join(", ");
}

// Suite d'appels d'outils en cours : elle grandit tant qu'elle est le dernier élément du transcript.
let toolRun = null;

function showTools(ev) {
  const continues = toolRun && view.lastChild === toolRun.box;
  if (!continues) toolRun = { box: el("div", "ev calls"), at: ev, calls: [], list: null, head: null };
  const run = toolRun;
  const nodes = ev.tools.map((c) => toolCall(c, ev));
  const add = () => {
    run.calls.push(...ev.tools);
    if (run.calls.length === 1) {
      run.box.append(...nodes);
      return;
    }
    // Un appel seul s'affiche sans groupe ; dès le deuxième, il passe dans le groupe.
    if (!run.list) {
      const s = el("summary");
      run.head = el("span", "count");
      const t = timeOf(run.at);
      if (t) s.append(t);
      s.append(run.head);
      run.list = el("div", "list");
      run.list.append(...run.box.children);
      const group = el("details", "group");
      group.append(s, run.list);
      run.box.replaceChildren(group);
    }
    run.list.append(...nodes);
    run.head.textContent = toolCount(run.calls);
  };
  if (continues) {
    grow(add);
  } else {
    add();
    append(run.box);
  }
}

// Message entre sessions : replié sur « titre · heure · résumé » ; déplié, le texte entier en
// markdown, puis les notes du harnais retirées du texte. Le texte n'est rendu qu'à la première
// ouverture.
function showPeer(ev) {
  let title;
  if (ev.handback) title = ev.peer ? "Rapport de " + ev.peer : "Rapport d'un sous-agent";
  else if (ev.kind === "peer-in") title = ev.peer ? "Message de " + ev.peer : "Message d'une autre session";
  else title = "Message à " + (ev.peer || "une autre session");
  const d = el("details", "ev peer " + ev.kind + (ev.handback ? " handback" : ""));
  const head = el("summary", "label");
  const name = el("span", "peer-title", title);
  name.setAttribute("title", title);
  head.append(name);
  const t = timeOf(ev);
  if (t) head.append(t);
  if (ev.summary) head.append(el("span", "peer-summary", ev.summary));
  d.append(head);
  let shown = false;
  d.addEventListener("toggle", () => {
    if (!d.open || shown) return;
    shown = true;
    grow(() => {
      const body = el("div", "text md");
      body.append(renderMarkdown(ev.text || ""));
      d.append(body);
      const notes = ev.notes || [];
      if (notes.length) {
        const n = el("details", "sys-note");
        n.append(el("summary", "", notes.length === 1 ? "note du système" : notes.length + " notes du système"));
        n.append(el("pre", "", notes.join("\n\n")));
        d.append(n);
      }
    });
  });
  append(d);
}

function showEvent(ev) {
  if (ev.kind === "model") {
    $("title-model").textContent = modelLabel(ev);
    return;
  }
  if (ev.kind === "reset") {
    clearView();
    $("title-model").textContent = "";
    lastId = null;
    return;
  }
  if (ev.kind === "missing") {
    clearView();
    note("Pas encore de transcript.");
    placeholder = view.lastChild;
    return;
  }
  if (placeholder) {
    placeholder.remove();
    placeholder = null;
  }
  switch (ev.kind) {
    case "truncated":
      note((ev.skipped || 0) + (hasContent ? " messages manqués pendant la coupure" : " messages non affichés"));
      return;
    case "unknown":
      hasContent = true;
      note("(format inconnu)");
      return;
  }
  hasContent = true;
  if (ev.kind === "tool" && ev.tools && ev.tools.length) {
    showTools(ev);
    return;
  }
  if (ev.kind === "peer-in" || ev.kind === "peer-out") {
    showPeer(ev);
    return;
  }
  const div = el("div", "ev " + (ev.kind === "command" ? "user command" : ev.kind));
  const label = el("div", "label");
  label.append(el("span", "", KIND[ev.kind] || ev.kind));
  if (ev.at) label.append(el("span", "time", parisClock(ev.at)));
  div.append(label);
  if (ev.kind === "user" || ev.kind === "assistant") {
    const body = el("div", "text md");
    body.append(renderMarkdown(ev.text || ""));
    div.append(body);
  } else if (ev.kind === "command") {
    const pre = el("pre", "text");
    linkify(pre, ev.text || "");
    div.append(pre);
  } else {
    div.append(el("pre", "text", ev.text || ""));
  }
  append(div);
}

function closeStream() {
  if (source) source.close();
  source = null;
  clearTimeout(retry);
  retry = null;
}

function scheduleOpen(delay, message) {
  closeStream();
  setConn(message, "retry");
  retry = setTimeout(openStream, delay);
}

function openStream() {
  closeStream();
  if (!selected) return;
  let url = "/api/sessions/" + encodeURIComponent(selected) + "/transcript";
  if (lastId !== null) url += "?from=" + encodeURIComponent(lastId);
  const es = new EventSource(withKey(url));
  source = es;
  es.onopen = () => { setConn("en direct", "live"); };
  es.onmessage = (e) => {
    if (source !== es) return;
    let ev;
    try { ev = JSON.parse(e.data); } catch (_) { return; }
    // Un événement sans id hérite de celui du précédent : seuls ceux du contenu en portent un vrai.
    if (e.lastEventId && !NO_OFFSET.has(ev.kind)) lastId = e.lastEventId;
    showEvent(ev);
    if (ev.kind === "missing") scheduleOpen(5000, "en attente du transcript…");
  };
  // Fin du flux ou erreur : EventSource reprendrait seul, mais abandonne sur une réponse non 200 ;
  // on reprend donc nous-mêmes, à partir du dernier id reçu.
  es.onerror = () => {
    if (source === es) scheduleOpen(2000, "reconnexion…");
  };
}

// Terminal d'une session : `claude attach` par WebSocket (xterm.js). Un seul à la fois, celui de la
// session affichée ; quitter la vue ou revenir sur « Transcript » le ferme.
const TERM_LOGIN_MARK = "chef_term_login_at";
const TERM_LOGIN_RETRY_MS = 120000;
const TERM_HIDDEN_CLOSE_MS = 30000;
const TERM_RETRY_MAX_MS = 30000;
const WS_OPEN = 1;
// Codes de fermeture applicatifs du serveur (terminal.go) : texte, et bouton le cas échéant.
// Aucune nouvelle tentative sur ces codes ; 4006 a son propre chemin (Authelia).
const TERM_CLOSES = {
  4001: { text: "la session s'est terminée" },
  4002: { text: "terminal fermé, la session continue", action: "Rouvrir" },
  4003: { text: "session inconnue" },
  4004: { text: "session arrêtée" },
  4005: { text: "pas une session d'arrière-plan : pas de terminal" },
  1009: { text: "message trop gros pour le terminal", action: "Réessayer" },
  4007: { text: "session de page plus valide", action: "Recharger" },
  4008: { text: "trop de terminaux ouverts", action: "Réessayer" },
  4009: { text: "erreur de la page (taille ou message refusé)", action: "Réessayer" },
  4010: { text: "erreur du serveur", action: "Réessayer" },
};
const ANSI_NAMES = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
  "brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite"];

// termTheme lit le thème du terminal dans les variables CSS de la page (clair ou sombre selon
// prefers-color-scheme) : une valeur absente laisse celle par défaut de xterm.js.
function termTheme() {
  const cs = typeof getComputedStyle === "function" ? getComputedStyle(document.documentElement) : null;
  const v = (name) => (cs ? String(cs.getPropertyValue(name)).trim() : "");
  const theme = {
    background: v("--term-bg"), foreground: v("--term-fg"), cursor: v("--term-cursor"),
    cursorAccent: v("--term-bg"), selectionBackground: v("--term-sel"),
  };
  ANSI_NAMES.forEach((name, i) => { theme[name] = v("--ansi-" + i); });
  return Object.fromEntries(Object.entries(theme).filter(([, x]) => x));
}

let tm = null; // { id, xterm, fit, ws, asked, attempt, timer, hideTimer, hiddenClosed, observer, onAction }

const terminalAvailable = (id = selected) => sessions.some((x) => x.sessionId === id && x.terminal);

function setTermState(text, state, action, onAction) {
  setConn(text, state);
  const b = $("term-action");
  b.hidden = !action;
  b.textContent = action || "";
  if (tm) tm.onAction = onAction || null;
}

// Les onglets se montrent pour une session qui a un terminal, et tant que son terminal est ouvert
// (la session peut finir sous lui : l'onglet reste pour lire l'état).
function updateTabs() {
  const terminalView = terminalViewOf(location.hash);
  $("view-tabs").hidden = !selected || !(terminalAvailable() || terminalView);
  $("tab-transcript").setAttribute("aria-current", String(!terminalView));
  $("tab-terminal").setAttribute("aria-current", String(terminalView));
}

// Onglet laissé en dernier par session, par navigateur (localStorage) : revenir sur #id rouvre le
// terminal si c'est là qu'on l'avait quitté, tant que la mémoire a moins de TAB_MEMORY_MS.
const TAB_STORAGE = "chef_session_tab";
const TAB_MEMORY_MS = 6 * 3600 * 1000;

function tabMemory() {
  try {
    const m = JSON.parse(localStorage.getItem(TAB_STORAGE) || "{}");
    return m && typeof m === "object" && !Array.isArray(m) ? m : {};
  } catch {
    return {};
  }
}

function rememberTab(id, terminal) {
  const now = Date.now();
  const m = tabMemory();
  for (const k of Object.keys(m)) if (!m[k] || !(now - m[k].at < TAB_MEMORY_MS)) delete m[k];
  m[id] = { terminal, at: now };
  try {
    localStorage.setItem(TAB_STORAGE, JSON.stringify(m));
  } catch {
    // Stockage refusé : pas de mémoire, la page s'ouvre sur le transcript.
  }
}

function forgetTab(id) {
  const m = tabMemory();
  if (!(id in m)) return;
  delete m[id];
  try {
    localStorage.setItem(TAB_STORAGE, JSON.stringify(m));
  } catch {
    // Stockage refusé : rien à oublier de plus.
  }
}

// Le fragment à ouvrir quand on choisit une session dans la liste : son terminal si c'est là qu'on
// l'avait laissée (et qu'il existe encore). Seule cette entrée applique la mémoire : Retour, un lien
// ou un favori ouvrent le fragment tel quel, et un rafraîchissement de la liste ne déplace rien.
function hashFor(id) {
  const t = tabMemory()[id];
  const fresh = t && t.terminal && Date.now() - t.at < TAB_MEMORY_MS;
  return fresh && terminalAvailable(id) ? id + TERMINAL_SUFFIX : id;
}

// syncTerminal ouvre le terminal demandé par le fragment dès que la liste dit que la session en a un.
function syncTerminal() {
  updateTabs();
  if (!selected || !terminalViewOf(location.hash) || tm || !loaded) return;
  if (terminalAvailable()) {
    rememberTab(selected, true);
    openTerminal(true);
  } else {
    // Session sans terminal (finie, interactive, serveur sans -terminal) : retour au transcript.
    forgetTab(selected);
    history.replaceState(null, "", "#" + selected);
    select();
  }
}

function openTerminal(asked) {
  if (typeof Terminal !== "function" || typeof FitAddon !== "object" || typeof WebSocket !== "function") {
    setTermState("terminal indisponible dans ce navigateur", "");
    return;
  }
  if (!tm) {
    const xterm = new Terminal({ cursorBlink: true, fontFamily: '"Codelia", monospace', theme: termTheme() });
    const fit = new FitAddon.FitAddon();
    xterm.loadAddon(fit);
    tm = { id: selected, xterm, fit, ws: null, asked, attempt: 0, timer: null, hideTimer: null, hiddenClosed: false, observer: null, onAction: null };
    // Une phrase tapée pour une session ne part pas dans une autre.
    $("term-text").value = "";
    $("term-text").setAttribute("aria-invalid", "false");
    xterm.open($("terminal"));
    fit.fit();
    xterm.onData((d) => {
      if (termCommit) termCommit.seen.push(d);
      termSend(new TextEncoder().encode(d));
    });
    xterm.onBinary((d) => termSend(Uint8Array.from(d, (c) => c.charCodeAt(0))));
    xterm.attachCustomKeyEventHandler(termKey);
    xterm.parser.registerOscHandler(52, termCopy);
    xterm.onResize(({ cols, rows }) => {
      if (tm && tm.ws && tm.ws.readyState === WS_OPEN) tm.ws.send(JSON.stringify({ resize: { cols, rows } }));
    });
    if (typeof ResizeObserver === "function") {
      tm.observer = new ResizeObserver(() => { if (tm) tm.fit.fit(); });
      tm.observer.observe($("terminal"));
    }
    xterm.focus();
  }
  connectTerminal(asked);
}

// Le navigateur garde Ctrl+W (fermer l'onglet) sans que la page le voie : Ctrl+Retour arrière,
// « effacer le mot » des champs de texte, envoie ^W à sa place (xterm enverrait ^H, un caractère).
// Une touche morte, ou une touche tapée pendant une composition, ne passe pas à xterm : Firefox
// les lui donne avec leur vrai keyCode, et xterm 5.5 y voit une fin de composition, envoie un
// morceau périmé de son champ caché puis la lettre de base (« tête » → « teê  te »). Le caractère
// composé arrive ensuite par compositionend ou l'input qui suit, qu'xterm envoie une seule fois.
// Maj+Entrée envoie ESC CR, le retour à la ligne de claude (celui d'Alt+Entrée) : xterm enverrait
// \r, qui envoie le message.
function termKey(e) {
  if (e.key === "Dead" || e.isComposing) return false;
  // Ctrl+V seul : pas de ^V (claude lirait le presse-papiers de la machine du serveur), le navigateur
  // déclenche le collage, géré par termPaste.
  if (e.ctrlKey && !e.shiftKey && !e.altKey && !e.metaKey && e.key.toLowerCase() === "v") return false;
  const seq = termKeySeq(e);
  if (seq === null) return true;
  if (e.type === "keydown") {
    e.preventDefault();
    termSend(new TextEncoder().encode(seq));
  }
  return false;
}

// Firefox (Linux) finit la composition d'une touche morte sans texte, puis dépose le caractère composé
// par un input insertText à part. xterm 5.5 relit son champ caché un tour de boucle après
// compositionend ou le keydown « Process » : quand ce tour passe avant l'input (l'ordre varie d'une
// frappe à l'autre), il n'émet rien et ignore l'input qui suit. La page attend donc un tour après
// cet input et envoie le caractère si xterm ne l'a pas émis entre-temps.
// termCommit : null, ou { armed : l'input du caractère est encore attendu, seen : ce qu'xterm a émis depuis }.
let termCommit = null;
function termCompose(e) {
  if (e.type === "compositionstart") termCommit = null;
  else if (e.type === "compositionend") termCommit = e.data ? null : { armed: true, seen: [] };
  else if (e.type === "keydown") { if (e.key !== "Process" && termCommit && termCommit.armed) termCommit = null; }
  else if (termCommit && termCommit.armed && e.inputType === "insertText" && !e.isComposing && e.data) {
    const c = termCommit, data = e.data;
    c.armed = false;
    setTimeout(() => {
      if (termCommit === c) termCommit = null;
      if (!c.seen.some((d) => d.includes(data))) termSend(new TextEncoder().encode(data));
    }, 0);
  }
}
// En capture sur le conteneur : avant les écouteurs qu'xterm pose sur son champ caché.
for (const type of ["compositionstart", "compositionend", "keydown", "input"]) $("terminal").addEventListener(type, termCompose, true);

function termKeySeq(e) {
  if (e.altKey || e.metaKey) return null;
  if (e.key === "Backspace" && e.ctrlKey && !e.shiftKey) return "\x17";
  if (e.key === "Enter" && e.shiftKey && !e.ctrlKey) return "\x1b\r";
  return null;
}

// Un Ctrl+W par réflexe ferme l'onglet : tant que le terminal est connecté, le navigateur demande d'abord.
window.addEventListener("beforeunload", (e) => {
  if (!tm || !tm.ws || tm.ws.readyState !== WS_OPEN) return;
  e.preventDefault();
  e.returnValue = "";
});

// Un collage sans texte mais avec une image : claude ne lit que le presse-papiers de la machine du
// serveur. La page envoie l'image au serveur, qui la dépose et rend son chemin, collé dans le terminal
// (claude en fait un [Image #N]). Un collage qui a du texte reste à xterm.
const TERM_IMAGE_SENDING = "connecté · envoi de l'image…";
function termPaste(e) {
  const data = e.clipboardData;
  if (!data || data.getData("text/plain")) return;
  const item = Array.from(data.items || []).find((i) => i.kind === "file" && /^image\//.test(i.type));
  const file = item && item.getAsFile();
  if (!file) return;
  e.preventDefault();
  e.stopPropagation();
  const t = tm;
  const live = () => tm === t && $("conn").dataset.state === "live";
  // L'état courant reste (reconnexion, bouton) : seul le texte dit que l'image n'est pas partie.
  const notSent = () => { if (tm === t) setConn("image non envoyée : terminal déconnecté", $("conn").dataset.state); };
  if (!live()) { notSent(); return; }
  setConn(TERM_IMAGE_SENDING, "live");
  (async () => {
    const r = await postBody("/api/terminal/images", file.type, file);
    const body = await r.json().catch(() => ({}));
    if (!r.ok || !body.path) throw new Error(body.error || "Refusé (" + r.status + ")");
    return body.path;
  })().then(
    (path) => {
      if (!live()) { notSent(); return; }
      t.xterm.paste(path);
      setConn("connecté", "live");
    },
    (err) => {
      console.warn("terminal : image collée refusée", err);
      if (live()) setConn("connecté · image refusée : " + err.message, "live");
    },
  );
}
// En capture : avant xterm, qui collerait un texte vide.
$("terminal").addEventListener("paste", termPaste, true);

// Sans presse-papiers natif (serveur distant sans affichage), claude copie par OSC 52
// (« c;<base64> »), que xterm.js ignore sans gestionnaire. Une demande de lecture (« ? ») est
// ignorée : la session ne lit pas le presse-papiers du poste. Le navigateur peut refuser l'écriture
// (Firefox exige une action récente de l'utilisateur) : l'état du terminal le dit, jusqu'à la
// copie réussie suivante.
const TERM_COPY_REFUSED = "connecté · copie refusée par le navigateur";
function termCopy(data) {
  const payload = data.slice(data.indexOf(";") + 1 || data.length);
  if (!payload || payload === "?") return true;
  let text;
  try {
    // ignoreBOM : un U+FEFF en tête fait partie du texte copié.
    text = new TextDecoder("utf-8", { ignoreBOM: true }).decode(Uint8Array.from(atob(payload), (c) => c.charCodeAt(0)));
  } catch (_) {
    return true;
  }
  const t = tm;
  const live = () => tm === t && $("conn").dataset.state === "live";
  (async () => navigator.clipboard.writeText(text))().then(
    () => { if (live() && $("conn").textContent === TERM_COPY_REFUSED) setConn("connecté", "live"); },
    (err) => {
      console.warn("terminal : copie OSC 52 refusée par le navigateur", err);
      if (live()) setConn(TERM_COPY_REFUSED, "live");
    },
  );
  return true;
}

// Le serveur ferme le WebSocket (1009) au-delà de 64 Kio par message : un gros collage part par
// morceaux.
const TERM_CHUNK = 32 * 1024;
function termSend(bytes) {
  if (!tm || !tm.ws || tm.ws.readyState !== WS_OPEN) return;
  for (let i = 0; i < bytes.length; i += TERM_CHUNK) tm.ws.send(bytes.subarray(i, i + TERM_CHUNK));
}

function connectTerminal(asked) {
  const t = tm;
  clearTimeout(t.timer);
  t.timer = null;
  t.asked = asked;
  t.hiddenClosed = false;
  const { cols, rows } = t.xterm;
  const proto = location.protocol === "https:" ? "wss:" : "ws:";
  const url = withKey(proto + "//" + location.host + "/api/sessions/" + encodeURIComponent(t.id) + "/terminal?cols=" + cols + "&rows=" + rows);
  setTermState("connexion…", "retry");
  let ws;
  try {
    ws = new WebSocket(url);
  } catch (_) {
    setTermState("terminal indisponible", "");
    return;
  }
  ws.binaryType = "arraybuffer";
  t.ws = ws;
  let seen = false;
  ws.onopen = () => { if (tm === t && t.ws === ws) t.xterm.reset(); };
  // « connecté » seulement à la première sortie de la session : un refus du serveur est une
  // fermeture qui suit la poignée de main, sans rien avoir écrit.
  ws.onmessage = (e) => {
    if (tm !== t || t.ws !== ws || typeof e.data === "string") return;
    if (!seen) {
      seen = true;
      t.attempt = 0;
      t.asked = false;
      setTermState("connecté", "live");
    }
    t.xterm.write(new Uint8Array(e.data));
  };
  ws.onclose = (e) => { if (tm === t && t.ws === ws) onTermClose(e.code); };
}

function onTermClose(code) {
  const t = tm;
  t.ws = null;
  if (code === 4006) return onReauth();
  const info = TERM_CLOSES[code];
  if (info) {
    setTermState(info.text, "", info.action, () => (info.action === "Recharger" ? location.reload() : openTerminal(true)));
    return;
  }
  // Coupure du réseau ou du serveur : nouvelle tentative, délai croissant.
  const delay = Math.min(TERM_RETRY_MAX_MS, 1000 * 2 ** t.attempt++);
  setTermState("déconnecté, reconnexion…", "retry");
  t.timer = setTimeout(() => { if (tm === t) connectTerminal(false); }, delay);
}

// Reconnexion Authelia : la page n'y part d'elle-même que si Gabriel vient de demander le terminal
// (asked), et pas deux fois en moins de 2 minutes : sinon un retour refusé ferait boucler. Une
// réouverture automatique montre l'état et son bouton.
function termLoginMark() {
  try {
    const last = Number(sessionStorage.getItem(TERM_LOGIN_MARK));
    if (last && Date.now() - last < TERM_LOGIN_RETRY_MS) return false;
    sessionStorage.setItem(TERM_LOGIN_MARK, String(Date.now()));
    return true;
  } catch (_) {
    return false; // sans mémoire du passage, pas de départ automatique
  }
}

// Connexion par la voie qui date la connexion (terminal=1) : seule elle pose auth_at, que les
// actions sensibles exigent récent. hash : où revenir.
function reauthURL(hash) {
  return "/auth/login?next=" + encodeURIComponent(location.pathname + location.search + hash) + "&terminal=1";
}

const termLoginURL = () => reauthURL("#" + tm.id + TERMINAL_SUFFIX);

function onReauth() {
  const go = () => {
    try { sessionStorage.setItem(TERM_LOGIN_MARK, String(Date.now())); } catch (_) { /* sans effet */ }
    location.assign(termLoginURL());
  };
  if (tm.asked && termLoginMark()) {
    setTermState("redirection vers Authelia…", "retry");
    location.assign(termLoginURL());
    return;
  }
  const refused = tm.asked ? " (la reconnexion n'a pas suffi)" : "";
  setTermState("reconnexion Authelia requise" + refused, "", "Reconnexion Authelia", go);
}

// closeTerminal ferme et libère le terminal (quitter la vue, revenir sur « Transcript »).
function closeTerminal() {
  if (!tm) return;
  const t = tm;
  tm = null;
  clearTimeout(t.timer);
  clearTimeout(t.hideTimer);
  if (t.observer) t.observer.disconnect();
  if (t.ws) {
    t.ws.onclose = t.ws.onmessage = t.ws.onopen = null;
    t.ws.close(1000);
  }
  t.xterm.dispose();
  $("terminal").replaceChildren();
  $("term-action").hidden = true;
}

// Le thème de la page change (jour, nuit) : le terminal ouvert le suit sans rechargement. La police
// se charge après l'ouverture : la taille se recalcule quand elle est prête.
if (window.matchMedia) {
  window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => { if (tm) tm.xterm.options.theme = termTheme(); });
}
if (document.fonts) document.fonts.ready.then(() => { if (tm) tm.fit.fit(); });

$("term-action").addEventListener("click", () => { if (tm && tm.onAction) tm.onAction(); });
$("tab-transcript").addEventListener("click", () => { if (selected) { rememberTab(selected, false); location.hash = selected; } });
$("tab-terminal").addEventListener("click", () => { if (selected) { rememberTab(selected, true); location.hash = selected + TERMINAL_SUFFIX; } });

// La page passée en arrière-plan ferme le terminal au bout de 30 s (le téléphone verrouillé ne
// garde pas la largeur de la session pour Herdr) ; revenue au premier plan, elle le rouvre.
document.addEventListener("visibilitychange", () => {
  if (!tm) return;
  if (document.visibilityState === "hidden") {
    const t = tm;
    clearTimeout(t.hideTimer);
    t.hideTimer = setTimeout(() => {
      if (tm !== t || document.visibilityState !== "hidden") return;
      // Ni connexion ni reprise en attente : un état final (session finie, refus…), rien à fermer ni à rouvrir.
      if (!t.ws && !t.timer) return;
      clearTimeout(t.timer);
      t.timer = null;
      if (t.ws) {
        t.ws.onclose = null;
        t.ws.close(1000);
        t.ws = null;
      }
      t.hiddenClosed = true;
      setTermState("terminal fermé, page en arrière-plan", "");
    }, TERM_HIDDEN_CLOSE_MS);
    return;
  }
  clearTimeout(tm.hideTimer);
  tm.hideTimer = null;
  if (tm.hiddenClosed) connectTerminal(false);
});

// Rangée de touches (écran tactile, CSS pointer: coarse) et champ de saisie : ce que le clavier d'un
// téléphone n'a pas, et la dictée. Les touches ne prennent pas le focus (mousedown refusé), pour ne
// pas fermer le clavier ouvert.
// Les flèches suivent le mode des touches de curseur de la session (DECCKM) : \x1bO… quand elle l'a demandé.
const arrow = (letter) => (app) => (app ? "\x1bO" : "\x1b[") + letter;
const TERM_KEYS = [
  ["Échap", "\x1b"], ["↑", arrow("A")], ["↓", arrow("B")], ["Entrée", "\r"], ["Tab", "\t"],
  ["⇧Tab", "\x1b[Z"], ["Ctrl C", "\x03"], ["Ctrl W", "\x17"], ["1", "1"], ["2", "2"], ["3", "3"],
];
for (const [label, seq] of TERM_KEYS) {
  const b = el("button", "", label);
  b.setAttribute("type", "button");
  b.addEventListener("mousedown", (e) => e.preventDefault());
  b.addEventListener("click", () => {
    if (!tm) return;
    const bytes = typeof seq === "function" ? seq(tm.xterm.modes.applicationCursorKeysMode) : seq;
    termSend(new TextEncoder().encode(bytes));
  });
  $("term-keys").append(b);
}

// Envoyer colle le texte comme un collage (xterm respecte le collage entre crochets de la session :
// plusieurs lignes ne partent pas ligne par ligne) puis envoie Entrée. Sans terminal ouvert, le
// texte reste dans le champ.
$("term-send").addEventListener("mousedown", (e) => e.preventDefault());
$("term-text").addEventListener("input", () => $("term-text").setAttribute("aria-invalid", "false"));
$("term-compose").addEventListener("submit", (e) => {
  e.preventDefault();
  const input = $("term-text");
  if (!input.value) return;
  // Envoi refusé : le champ se souligne (aria-invalid) et garde le texte.
  const refused = !tm || !tm.ws || tm.ws.readyState !== WS_OPEN;
  input.setAttribute("aria-invalid", String(refused));
  if (refused) return;
  tm.xterm.paste(input.value);
  termSend(new TextEncoder().encode("\r"));
  input.value = "";
});

// Sur le poste, le champ est replié derrière « Saisie » (dictée du système) ; au doigt, il est là.
const coarsePointer = () => Boolean(window.matchMedia && window.matchMedia("(pointer: coarse)").matches);
$("term-compose-toggle").addEventListener("click", () => {
  const open = $("term-compose").hidden;
  $("term-compose").hidden = !open;
  $("term-compose-toggle").setAttribute("aria-expanded", String(open));
  if (open) $("term-text").focus();
});

function showTermTools(on) {
  $("term-tools").hidden = !on;
  const touch = coarsePointer();
  $("term-compose").hidden = !touch;
  $("term-compose-toggle").hidden = !on || touch;
  $("term-compose-toggle").setAttribute("aria-expanded", "false");
}

function select() {
  closeTerminal();
  selected = viewOf(location.hash);
  closeStream();
  lastId = null;
  clearView();
  $("title-model").textContent = "";
  setConn("");
  closeDrawer(false);
  // Un ancien favori #backlog : la vue unique, sans entrée d'historique en plus.
  if (location.hash.slice(1) === BACKLOG_VIEW) history.replaceState(null, "", "#tableau");
  $("board-view").hidden = Boolean(selected);
  $("session-view").hidden = !selected;
  $("nav-board").setAttribute("aria-current", String(!selected));
  renderList();
  if (selected && narrow()) fold(true);
  const terminalView = terminalViewOf(location.hash);
  $("transcript").hidden = terminalView;
  $("terminal-wrap").hidden = !terminalView;
  showTermTools(terminalView);
  $("term-action").hidden = true;
  if (selected && !SESSION_ID.test(selected)) {
    $("transcript").hidden = false;
    $("terminal-wrap").hidden = true;
    showTermTools(false);
    updateTabs();
    note("Session inconnue.");
    return;
  }
  syncTerminal();
  if (!terminalView) openStream();
}

window.addEventListener("hashchange", select);
if (narrow()) fold(true);
renderBoard();
openBoard();
requestList();
refreshUsage();
select();
