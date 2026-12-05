# Phase 2, bascule du tableau de bord du chef vers la vue web : plan d'implémentation

> **Pour les agents qui l'exécutent :** sous-skill requis : `superpowers:subagent-driven-development`
> (recommandé) ou `superpowers:executing-plans`, tâche par tâche. Les étapes se cochent (`- [ ]`).

État : plan du 04/12 (session bascule-plan-2), relu par un sous-agent indépendant (corrections
reprises), fusionné par le chef le 04/12 (#20). D'après le chef, Gabriel a décidé que cette
fusion suffit : il n'approuve pas le plan lui-même. La construction suit ce plan.

**But :** la vue web locale remplace complètement la page artifact du chef : le tableau vit dans
une base SQLite locale, écrite par une CLI `chef-board`, lue et poussée en direct par
`claude-chef-ui` dans une page refaite (disposition B, verre dépoli, Inter).

**Architecture :** deux binaires du même module. `chef-board` écrit directement dans
`board.db` (mode WAL) par des commandes par objet qui valident, posent les dates et fusionnent ;
`claude-chef-ui` lit la base sans la créer ni la migrer, sonde `PRAGMA data_version` chaque
seconde, purge, et pousse le tableau entier par SSE. Le domaine `internal/domain/board` porte
types, règles et le port `Store` ; `internal/adapters/sqlitestore` l'implémente ;
`internal/adapters/cli` appelle le domaine ; le câblage est dans `cmd/`.

**Technique :** Go 1.27, `modernc.org/sqlite` (pur Go, sans CGO), HTML/CSS/JS sans build dans
`page/index.html`, Inter (SIL OFL 1.1) embarquée, chezmoi, systemd utilisateur.

**Spec :** `docs/plans/2026-12-04-phase2-bascule-design.md` (conception approuvée par Gabriel le
04/12). Maquettes v2 : https://claude.ai/artifact/8dAxyKA1apqSXEzsSkKeLh (référence visuelle ; son
HTML se lit par `read_artifact` ; **jamais copié dans le dépôt** : il porte des noms réels).
Agent du chef : `dot_claude/agents/chef.md` de la source chezmoi (`~/.local/share/chezmoi`).

## Contraintes globales

- Toutes celles de la phase 1 (`docs/plans/2026-12-04-web-view-phase1.md`, « Contraintes
  globales ») restent, sauf « aucune dépendance hors bibliothèque standard » : seule
  `modernc.org/sqlite` est ajoutée.
- Gabarit Go : `cmd/<nom>/` lit la configuration et câble ; `internal/domain/` n'importe aucun
  adaptateur ; `internal/adapters/` ne s'importent pas entre eux ; les ports ne prennent et ne
  rendent que des types du domaine ou des valeurs simples. Identifiants, sortes, états,
  priorité et échéance sont des types nommés construits par une fonction `Parse…` qui valide.
- Base : `${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/board.db`, dossier `0700`, fichier
  `0600`, même défaut pour les deux binaires ; option `-db` et variable `CHEF_BOARD_DB` (l'option
  l'emporte), résolues par une seule fonction (`sqlitestore.ResolvePath`). WAL, `busy_timeout`
  5000 ms, transactions d'écriture `IMMEDIATE`. Une table par collection, colonnes typées, clé
  primaire texte. Table `schema_version`. Dates stockées en UTC (RFC 3339), affichées en heure de
  Paris. Seule la CLI crée et migre la base ; le serveur ne fait que la lire et la purger.
- Valeurs fermées : `kind` d'un point `question`, `decision`, `approval`, `pr`, `trial` ; `state`
  d'une session `run`, `you`, `hold`, `done` ; `kind` de plus tard `commitment`, `idea` ; priorité
  1 à 3 ; `due` au format `AAAA-MM-JJ`. Un titre tient sur une ligne (aucun `\n` ni `\r`). Un
  identifiant : non vide, au plus 128 octets, sans `/` ni caractère de contrôle (les noms de
  session restent ceux de `claude agents`).
- Purge par le serveur, au démarrage puis toutes les heures : points fermés depuis plus de
  30 jours (`closed_at`), lignes `done` de plus de 30 jours (`at`), nombres journalisés.
- Noms des champs JSON (sortie de la CLI et API du serveur) : ceux de `chef.md` (`createdAt`,
  `sessionId`, `closedAt`…), plus `project`, `updatedAt` et `id` (chaque entrée du tableau ;
  une ligne de session porte `name`). Les deux adaptateurs écrivent chacun
  leur sérialisation (doublon accepté : ils pourront diverger) ; chacun teste ses noms contre
  cette liste.
- Page : aucune ressource externe ; texte inséré par `textContent` ; Inter servie par le binaire
  avec sa licence ; CSP gagne `font-src 'self'` ; `"Codelia", monospace` par son nom seulement ;
  `backdrop-filter` jamais animé ; lisible à 400 px ; clair ou sombre selon
  `prefers-color-scheme`.
- Couleurs d'état : orange t'attend (`you`, `waiting`), bleu travaille (`run`, `busy`), violet
  attend (`hold`), vert fini (`done`) ; `idle` : au repos (neutre).
- Dépôt public : aucune donnée réelle (noms de sessions, ids, slugs, textes du tableau, export
  de l'artifact) dans les commits, les PR et les fixtures. L'export de l'artifact vit hors dépôt.
- Une branche et une PR en brouillon par tâche ; corrections de relecture en commits séparés ;
  `CHANGELOG.md` pour tout changement visible ; le chef fusionne (squash) les PR de ce dépôt après
  relecture indépendante et CI verte ; Gabriel fusionne les PR dotfiles.
- Vérification : `mise run lint`, `mise run test` (lance d'abord `mise run test-js`).
- Captures de la page : comme en phase 1, une copie de `index.html` **hors dépôt** dont `fetch`
  et `EventSource` sont remplacés par des données inventées, rendue par `chromium --headless=new
  --screenshot` (clair et sombre, 1400 px et 400 px). Chromium ne joint pas un socket Unix, et la
  page servie montrerait des sessions réelles.

## Moments où Gabriel intervient

Regroupés (conception, « Autonomie et ordre ») ; chacun se demande **dans la session qui agit**,
jamais relayé par le chef. Tout le reste avance sans lui.

1. **Au début de la construction** (avant la première fin de tâche) : accord direct pour les
   redéploiements locaux (règle `web-view-live-deploy`), y compris l'installation de `chef-board`
   dans `~/.local/bin` et l'essai du mode auto qu'elle permet (tâche 2.2), avec une session de
   fond jetable lancée pour cet essai puis supprimée.
2. **Seulement si le mode auto refuse `chef-board`** (tâche 2.2, étape 6) : sa décision sur une
   exception du mode auto, par une PR dotfiles qu'il relit. Seules les tâches 2.7 et 2.8
   attendent ; les autres continuent.
3. **Avant la bascule, en une fois** (tâches 2.7 puis 2.8) : relire et fusionner la PR dotfiles
   (`chef.md`, consigne des workers, exception du mode auto du chef, `v0.3.0` des deux binaires),
   accord pour `chezmoi apply`, choix du moment calme ; puis un coup d'œil à la page.
4. **Une semaine après la bascule** : oui pour supprimer l'artifact et `dashboard.html`.
5. **Serveur sans Caddy** (tâche 2.12) : fusion de la PR dotfiles, exception du certificat dans
   son navigateur, puis son passage sur la page (seul il prouve le vrai mot de passe).
6. **Au bureau** (tâche 2.9, à partir du 07/12) : choix de l'accès (port NATé : après le serveur
   sans Caddy ; tunnel SSH : sans attendre) et essai avec lui.

Le dosage fin du verre dépoli se règle ensuite à l'essai avec lui, par petites PR, sans bloquer.

## Points à surveiller en relecture

Entrées que les tests nominaux ne couvrent pas et qui mordraient Gabriel, par probabilité :

1. **Écritures simultanées** (le chef et un worker, deux workers, le chef qui fusionne une ligne
   pendant que la session la met à jour) : aucune erreur « database is locked » sous 5 s
   d'attente, aucun champ perdu quand deux écritures touchent des champs différents de la même
   ligne. Test : tâche 2.1, `TestConcurrentMergesKeepBothFields`.
2. **Base absente, supprimée, recréée, plus ancienne ou plus récente que le serveur** : le serveur
   démarre quand même ; `/api/board` répond 502 avec un message qui dit quoi faire ; il se remet
   seul dès que la base apparaît ou est migrée ; une base supprimée ou remplacée est vue (inode
   comparé) au lieu d'un tableau figé sans erreur ; la page garde le dernier tableau, qui vieillit
   visiblement. Tests : tâche 2.1, `TestOpenExistingRefusesOlderAndNewer`,
   `TestLazyAppearsLater`, `TestLazySeesDeletion`.
3. **Export réel de l'artifact** : champs inconnus, titre absent, `priority` en texte, `queue`
   absente, date sans heure : rien n'est perdu sans être vu ; un titre absent est tiré de la
   première ligne du texte et signalé ; toute autre entrée invalide annule l'import en entier et
   est nommée. Non détectable : une heure de Paris écrite avec un `Z` (elle est lue comme UTC).
   Tests : tâche 2.2, `TestImportReportsUnknownFields`, `TestImportDerivesMissingTitle`,
   `TestImportIsAllOrNothing` ; essai sur une copie réelle, tâche 2.7.
4. **Sous-agents** : `meta.json` sans `finished` mais jsonl muet depuis plus de 15 min (tué),
   `meta.json` illisible ou au format changé, centaines de dossiers `subagents/` : rien de faux
   affiché, « format inconnu » journalisé une fois, seuls les dossiers des sessions vivantes lus.
   Tests : tâche 2.4, `TestRunningSubagentsSkipsStale`, `TestRunningSubagentsUnknownFormat`.
5. **Jour de Paris** : « Fait aujourd'hui » et « faits aujourd'hui » comptent le jour civil de
   Paris, pas le jour UTC ; un `due` `AAAA-MM-JJ` reste une date sans heure. Tests : tâche 2.6,
   `doneToday` aux bornes, `groupLater` avec `due`.

---

## Découpage

Une tâche = une branche `phase-2-N-<sujet>` et une PR dans ce dépôt (la 2.7 a aussi une PR
dotfiles), relisible seule. Ordre et parallélisme :

```
2.0a (liens) ──► 2.0b (outils, messages) ──► 2.0c (tableaux Markdown) ──► avant la 2.5
2.1 ──► 2.2 ─────────────────────────┐
  └───► 2.3 ──► 2.4 ──► 2.5 ──► 2.6 ─┴─► 2.7 ──► 2.8 (bascule)
                                         └─► 2.0d et retouches (après la 2.7)
2.10 ──► 2.11 ──► … ──► 2.12 (sans Caddy) ──► 2.9 (bureau, à partir du 07/12 ; sans la
                                                 dépendance si Gabriel choisit le tunnel SSH)
```

Priorité de Gabriel (04/12, relayée par le chef, décidée) : d'abord une page qui fonctionne,
proche de la maquette v2, avec le tableau migré. L'ordre est donc 2.4 → 2.5 → 2.6 → 2.7 → 2.8 ;
la 2.0d et les retouches (« Retouches après la 2.7 ») viennent après la 2.7.

La 2.0a part tout de suite, à côté de la 2.1, puis la 2.0b (même `index.html`) ; les deux sont
fusionnées avant que la 2.5 ne commence. La 2.2 vient aussitôt après la 2.1 (l'essai du mode
auto se fait tôt), en parallèle de la 2.3. La 2.4 suit la 2.3 (mêmes fichiers `httpui/server.go`
et `cmd/claude-chef-ui/main.go`, et la 2.3 change la signature de `httpui.New`). Seul
`CHANGELOG.md` peut entrer en conflit entre branches parallèles : rebaser.

| Tâche | Livre | Vérifié par | État |
|---|---|---|---|
| 2.0a | URL brutes cliquables dans le transcript | tests node | fusionnée (#22) |
| 2.0b | Appels d'outils résumés et regroupés, messages entre sessions | tests Go et node, captures | fusionnée (#24) |
| 2.0c | Tableaux Markdown dans les messages | tests node | fusionnée (#27) |
| 2.0d | Messages entre sessions repliés sur un résumé d'une ligne, notes du harnais | tests node, captures | fusionnée (#38) |
| 2.1 | Domaine `board`, adaptateur `sqlitestore` (schéma, migrations, transactions, purge, sonde, ouverture paresseuse) | tests Go sur base temporaire | fusionnée (#23) |
| 2.2 | CLI `chef-board` (commandes, import), essai du mode auto | tests de bout en bout, essai réel | fusionnée (#26) |
| 2.3 | Serveur : `/api/board`, flux, purge, `-db`, police | tests `httptest` | fusionnée (#25) |
| 2.4 | Sous-agents en cours dans `/api/sessions` | tests sur fichiers temporaires | fusionnée (#28) |
| 2.5 | Page : style, disposition B, barre latérale, carte de session | tests node, captures | fusionnée (#29) |
| 2.6 | Page : le tableau | tests node, captures | fusionnée (#30) |
| 2.7 | Essai de l'import sur une copie, `v0.3.0`, PR dotfiles | essai local, relecture de Gabriel | faite (#31, #32, tag `v0.3.0`, dotfiles#15) |
| 2.8 | Bascule à la maison | Gabriel regarde la page | étapes 1 à 5 faites ; 6 : artifact supprimé le 04/12, reste `dashboard.html` |
| 2.9 | Bureau | essai avec Gabriel | à partir du 07/12, après la 2.12 (sauf tunnel SSH) |
| 2.10 | Collection `projects`, `chef-board project`, bloc « Projets » sur la page | tests Go et node, captures, essai réel | 2.10a fusionnée (#39), déployée ; 2.10b fusionnée (#43), déployée ; faite |
| 2.11 | Étapes des projets, compteur calculé | tests Go et node, captures, essai réel | fusionnée (#51), déployée ; `project step set` en cours |
| 2.12 | Serveur sans Caddy : TLS et mot de passe dans le binaire | tests Go, essai réel, PR dotfiles | avant le bureau, qui en dépend (sauf tunnel SSH) |

Après chaque tâche fusionnée qui touche le serveur : redéploiement local (règle
`web-view-live-deploy`, accord permanent de Gabriel, paragraphe « Redéploiement » du Handoff) :
`GOBIN=$HOME/.local/bin mise exec go@1.27 -- go install ./cmd/claude-chef-ui ./cmd/chef-board`,
`chef-board list chef >/dev/null` (seule la CLI migre la base : sans cet appel, un serveur neuf sur
une base d'ancienne version répond en erreur jusqu'au prochain appel de `chef-board`),
`systemctl --user restart claude-chef-ui`, `version=` dans `journalctl --user -u claude-chef-ui`,
puis une ligne à Gabriel sur quoi regarder. Tant que la bascule n'a pas eu lieu, la base locale ne
contient que des données d'essai.

---

### Tâche 2.0a : URL brutes cliquables

Demande de Gabriel (04/12, relayée par le chef, décidée) : une URL donnée telle quelle dans un
message (l'URL d'une PR donnée par le chef, par exemple) doit s'ouvrir d'un clic, sans la
sélectionner. Petite tâche, sans dépendance, faite tôt et fusionnée avant que la 2.5 ne commence
(la 2.5 et la 2.6 refondent `index.html`) ; la 2.0b et la 2.6 réutilisent la fonction.

**Fichiers :** modifier `internal/adapters/httpui/page/index.html`, `page_test.mjs`,
`CHANGELOG.md`.

**Interfaces produites :** `linkify(parent, text)` ajoute à `parent` des nœuds texte et des
`<a>` créés par `createElement` (jamais `innerHTML`) ; `href` posé seulement pour une URL
`http://` ou `https://` ; `target="_blank"`, `rel="noopener noreferrer"`. Dans le rendu
markdown, `inline` repère une URL **avant** l'emphase et la saute en entier, comme il saute déjà
un lien `[texte](url)` (une URL qui contient `*` ou `_a_` n'est pas coupée) ; tout texte hors
code passe par `linkify`, donc aussi la partie `(url)` d'un lien `[texte](url)`, qui reste
affiché `texte (url)`. Le code en ligne et les blocs de code restent du texte. Les commandes `!`
et `/`, rendues dans un `<pre>` par `el()`, passent aussi par `linkify` dans ce `<pre>`.

Règles de découpe : une URL commence à `http://` ou `https://` et s'arrête au premier blanc, à
`<`, `>` ou `"` ; la ponctuation finale `.` `,` `;` `:` `!` `?` et les guillemets ou apostrophes
finales restent hors du lien ; une `)` finale reste hors du lien sauf si l'URL contient une `(`
non fermée.

- [x] **Étape 1 : tests node** : `https://github.com/o/r/pull/20.` → lien sans le point, point
  en texte ; `(voir https://ex.org/a)` → parenthèse hors du lien ;
  `https://fr.wikipedia.org/wiki/Go_(langage)` → parenthèse gardée ; `https://x.org/_a_*b*` →
  un seul lien entier, sans italique ; `javascript:alert(1)` et `ftp://x` → texte ; URL dans du
  code en ligne → texte ; URL dans une commande `!` → lien dans le `<pre>` ; `<a>` créé avec
  `target` et `rel`. Échec attendu.
- [x] **Étape 2 : implémenter** ; `mise run test-js` vert ; CHANGELOG (« les URL des messages
  sont cliquables »).
- [x] **Étape 3 :** `mise run lint`, `mise run test` (le test Go `TestPageHasNoUnsafeSinks` reste
  vert) ; PR en brouillon `phase-2-0-links`, relecture indépendante, corrections en commits
  séparés, PR prête, rapport au chef ; redéploiement local après fusion, avec une ligne à Gabriel
  (cliquer l'URL d'une PR dans un transcript).

### Tâche 2.0b : appels d'outils lisibles, messages entre sessions

Demandes de Gabriel (04/12, relayées par le chef, décidées ; rendu exact au choix de la
session) : aujourd'hui un appel d'outil ne montre que son nom (« → Bash »), un message envoyé par
`SendMessage` aussi, et un message reçu d'une autre session n'apparaît pas du tout. Il veut :
- pour chaque appel, une ligne qui dit ce qu'il fait, comme le terminal, et le détail complet
  repliable ;
- les messages reçus (expéditeur et texte) et envoyés (destinataire et texte), repliables s'ils
  sont longs ;
- piste qu'il a proposée, retenue : une suite d'appels entre deux messages se regroupe en une
  ligne repliée « 9 outils : Bash ×6, Read ×3 » ; dépliée, une ligne de résumé par appel, chacune
  dépliable pour le détail. Les messages entre sessions restent hors du groupe.

Faite après la 2.0a, fusionnée avant la 2.5.

**Fichiers :**
- Modifier : `internal/domain/sessions/transcript.go` (`ToolCall`, champs et sortes),
  `internal/adapters/transcripts/parse.go` (une ligne peut donner plusieurs événements, messages
  reçus), `internal/adapters/transcripts/follow.go` (appel de `parseLine`),
  `internal/adapters/httpui/server.go` (`eventJSON`), `page/index.html`, `page_test.mjs`,
  `CHANGELOG.md`.
- Créer : `internal/adapters/transcripts/tools.go` (`summarize`) ; test `tools_test.go`.
- Tests modifiés : `parse_test.go`, `follow_test.go`, `server_test.go`.

**Interfaces produites :**

```go
// sessions
const (
	KindPeerIn  EventKind = "peer-in"  // message reçu d'une autre session
	KindPeerOut EventKind = "peer-out" // message envoyé par SendMessage
)
type ToolCall struct{ Name, Summary, Detail string }
type Event struct {
	// … champs existants …
	Peer     string     // peer-in : expéditeur ; peer-out : destinataire
	Handback bool       // peer-in : retour d'un sous-agent
	Tools    []ToolCall // KindTool : un par appel ; vide pour les autres événements tool (fin de tâche, sortie de !, contexte compacté)
}
// transcripts
func parseLine(line []byte, offset int64) []sessions.Event // seul le dernier événement d'une ligne porte Offset (id SSE)
func summarize(name string, input json.RawMessage) sessions.ToolCall
```

JSON : `{"kind":"tool","tools":[{"name","summary","detail"}]}`,
`{"kind":"peer-in","peer":"chef","text":"…"}`, `{"kind":"peer-out","peer":"chef","text":"…"}`.

Résumé (`Summary`, une ligne, au plus 160 caractères, coupé par « … ») :

| Outil | Résumé |
|---|---|
| `Bash` | `description`, sinon première ligne de `command` |
| `Read`, `Write`, `Edit`, `NotebookEdit` | `file_path` |
| `Grep`, `Glob` | `pattern`, puis ` dans <path>` si donné |
| `WebFetch` / `WebSearch` | `url` / `query` |
| `Agent`, `Task` | `description`, puis ` (<subagent_type>)` si donné |
| `Skill` / `ToolSearch` | `skill` / `query` |
| `mcp__<serveur>__<outil>` | nom affiché `<serveur> · <outil>` ; résumé : jusqu'à trois arguments scalaires `clé=valeur`, valeurs coupées à 40 caractères |
| autre | premier argument texte, sinon vide |

`Detail` : pour `Bash`, la commande entière ; sinon l'entrée JSON indentée ; coupé à 4 Kio avec
« … (tronqué) » (avec 300 événements de reprise, le flux d'ouverture reste de l'ordre du Mo).
`SendMessage` ne donne pas d'appel d'outil mais un événement `peer-out` (`Peer` = `to` tel quel,
nom de session ou identifiant d'agent ; `Text` = `message`, le texte entier). Une ligne
`assistant` donne ses événements dans l'ordre de ses blocs : le texte (`assistant`), puis un
`tool` par suite d'appels, un `peer-out` par `SendMessage` ; « → nom » ne va plus dans `Text`.
Seul le dernier événement d'une ligne porte l'`Offset` : un client coupé entre deux événements
d'une même ligne reçoit le premier en double à la reprise (accepté, rare : le relevé du 04/12 ne
trouve qu'un `tool_use` par ligne).

Messages reçus (relevé du 04/12 sur les transcripts locaux, fait par la relecture : 1 032 lignes
`user` à `isMeta: true` et 216 pièces jointes `queued_command`, toutes avec `origin.kind` =
`peer`, aucun doublon entre les deux formes) : `Peer` = `origin.name` (à défaut `origin.from`) ;
`Text` = `origin.body`, toujours présent et contenu dans le texte ; à défaut, le contenu de la
balise cherchée **dans** le texte (`strings.Cut` sur l'ouvrante puis la fermante : la balise
suit une phrase d'introduction). Environ 60 % de ces messages sont des **retours de sous-agents**
(`origin.handback` présent, balise `<agent-message …>`) : même événement `peer-in`, avec
`Handback bool` à vrai dans l'`Event` (`"handback":true` en JSON), affiché « Rapport de
<nom> ». Les autres lignes `isMeta` restent masquées.

Page : les événements `tool` consécutifs **dont `tools` n'est pas vide** (rien d'autre entre
eux) forment un groupe ; un `tool` sans `tools` (fin de tâche, sortie de `!`, contexte compacté)
coupe le groupe et s'affiche comme aujourd'hui. Le groupe est une ligne repliée « N outils :
Bash ×6, Read ×3 » (N compte les appels, pas les événements ; décompte par nom, du plus fréquent
au moins fréquent), qui se met à jour en direct ; dépliée, une ligne `→ <nom> · <résumé>` par appel, chacune
dépliable sur son détail dans un `<pre>`. Un appel seul s'affiche sans groupe, sur sa ligne
dépliable. `peer-in` (« Message de <expéditeur> ») et `peer-out` (« Message à <destinataire> »)
et « Rapport de <nom> » (`handback`) sont des blocs à part, texte rendu en markdown (avec `linkify`), repliés au-delà de 12 lignes ou
1 200 caractères (6 premières lignes puis « Voir tout »). Tout passe par `textContent` et
`createElement`.

- [x] **Étape 1 : tests Go** (fixtures inventées) : `TestSummarize` (une ligne par outil du
  tableau, dont MCP et un outil inconnu), `TestSummarizeDetailTruncated`,
  `TestParseSendMessageIsPeerOut`, `TestParseMixedToolsAndSendMessage` (Bash, SendMessage, Read
  dans une ligne → `tool`, `peer-out`, `tool`, seul le dernier porte `Offset`),
  `TestParseTextThenToolOrder`, `TestParsePeerInUserLine` (balise après une phrase
  d'introduction), `TestParsePeerInQueuedAttachment`, `TestParsePeerInHandback`,
  `TestParseOtherMetaHidden`,
  `TestFollowResumeAfterMultiEventLine` (reprise à l'`Offset` sans doublon) ;
  `TestTranscriptEventJSON` (`tools`, `peer`, `handback`). Échec attendu.
- [x] **Étape 2 : implémenter** ; tests verts.
- [x] **Étape 3 : tests node** : trois `tool` de suite → un groupe « 3 outils : Bash ×2, Read
  ×1 » replié ; un quatrième arrive → « 4 outils » ; un `tool` sans `tools` (fin de tâche) coupe
  le groupe et n'est pas compté ; un `peer-in` coupe le groupe et s'affiche avec son expéditeur ;
  un `handback` s'affiche « Rapport de … » ; un appel seul sans groupe ; `peer-out` long replié
  avec « Voir tout ». Implémenter ; `mise run test-js` vert.
- [x] **Étape 4 :** capture (méthode des contraintes globales) ; lint et tests ; CHANGELOG ;
  PR en brouillon `phase-2-0b-tools-messages`, relecture indépendante, corrections en commits
  séparés, PR prête, rapport au chef ; redéploiement local après fusion, avec une ligne à Gabriel
  (ouvrir le transcript du chef : groupes d'outils, messages reçus et envoyés).

### Tâche 2.0c : tableaux Markdown (faite, #27)

Les tableaux Markdown des messages sont rendus (alignements, formatage dans les cellules) ; un
tableau large défile horizontalement. Ses suites sont dans « Retouches après la 2.7 ».

### Tâche 2.0d : messages entre sessions repliés, notes du harnais (faite, #38)

Demandes de Gabriel (04/12) : un message entre sessions se replie sur un résumé d'une ligne ;
les notes du harnais sont retirées ou discrètes. Faite après la 2.7 (voir « Retouches après la
2.7 »).

### Tâche 2.1 : domaine `board` et adaptateur `sqlitestore`

**Fichiers :**
- Créer : `internal/domain/board/types.go` (identifiants, valeurs fermées, entités, `Snapshot`),
  `internal/domain/board/ports.go` (`Store`, `Tx`), `internal/domain/board/service.go` (règles
  d'écriture) ; tests `types_test.go`, `service_test.go` (avec un faux `Store` en mémoire dans le
  fichier de test).
- Créer : `internal/adapters/sqlitestore/store.go` (ouvertures, `Read`, `Update`, `Purge`),
  `schema.go` (migrations), `watch.go` (sonde), `lazy.go` (ouverture paresseuse pour le serveur),
  `path.go` (`ResolvePath`) ; tests `store_test.go`, `watch_test.go`, `lazy_test.go`,
  `path_test.go`.
- Modifier : `go.mod`, `go.sum` (`modernc.org/sqlite`, dernière version publiée) ; `CLAUDE.md`
  (plan de la phase 2, adaptateurs `sqlitestore` et `cli`, dépendance SQLite).

**Interfaces produites** (package `board`) :

```go
type ID string               // ParseID : non vide, ≤ 128 octets, sans '/' ni contrôle
type PointKind string        // ParsePointKind
type SessionState string     // ParseSessionState
type LaterKind string        // ParseLaterKind
type Priority int            // ParsePriority : 1 à 3 ; 0 = pas encore triée
type Title string            // ParseTitle : non vide, une seule ligne
type Due string              // ParseDue : "AAAA-MM-JJ" (date valide) ou vide

type Point struct {
	ID ID; Author, Session string; SessionID sessions.ShortID
	Kind PointKind; Title Title; Context, Where string; Priority Priority
	Open bool; CreatedAt, ClosedAt time.Time; Outcome string; UpdatedAt time.Time
}
type SessionLine struct {
	Name ID; SessionID sessions.ShortID; Repo, Worktree, PR string; State SessionState
	Label, Now string; UpdatedAt time.Time // depuis quand l'état tient
}
type Resource struct { ID ID; Name, Holder string; Queue []string; Note string; UpdatedAt time.Time }
type LaterItem struct {
	ID ID; Kind LaterKind; Title Title; Text, When string; Due Due
	Project string; CreatedAt, UpdatedAt time.Time
}
type Note struct { ID ID; Title Title; Text string; UpdatedAt time.Time }
type DoneItem struct { ID ID; Title Title; Text string; At time.Time; UpdatedAt time.Time }
type Rule struct { ID ID; Title Title; Text, Given string; UpdatedAt time.Time }
type ChefMeta struct {
	Word string; WordAt, CheckedAt time.Time; ChefSessionID sessions.ShortID; Reminders string
	UpdatedAt time.Time
}
type Snapshot struct {
	Points []Point; Sessions []SessionLine; Resources []Resource; Later []LaterItem
	Notes []Note; Done []DoneItem; Rules []Rule; Chef ChefMeta
}

var ErrExists, ErrNotFound, ErrNotAuthor, ErrClosed, ErrNotEmpty, ErrSchemaTooNew error

type Store interface {
	Read(ctx context.Context) (Snapshot, error)             // tout, dans une transaction de lecture
	Update(ctx context.Context, fn func(Tx) error) error    // une transaction d'écriture IMMEDIATE
}
type Tx interface {
	// Get rend (valeur, trouvé, erreur) ; Put crée ou remplace la ligne entière ;
	// Delete rend trouvé. Une famille par collection :
	Point(ID) (Point, bool, error);            PutPoint(Point) error
	Session(ID) (SessionLine, bool, error);    PutSession(SessionLine) error; DeleteSession(ID) (bool, error)
	Resource(ID) (Resource, bool, error);      PutResource(Resource) error;   DeleteResource(ID) (bool, error)
	Later(ID) (LaterItem, bool, error);        PutLater(LaterItem) error;     DeleteLater(ID) (bool, error)
	Note(ID) (Note, bool, error);              PutNote(Note) error;           DeleteNote(ID) (bool, error)
	Done(ID) (DoneItem, bool, error);          PutDone(DoneItem) error
	Rule(ID) (Rule, bool, error);              PutRule(Rule) error;           DeleteRule(ID) (bool, error)
	Chef() (ChefMeta, error);                  PutChef(ChefMeta) error
	Empty() (bool, error)                      // aucune ligne dans aucune collection
}
```

`board` importe `internal/domain/sessions` pour `ShortID` (domaine vers domaine). Le `Service`
(`board.New(store Store, now func() time.Time) *Service`) porte les règles de la CLI ; les champs
optionnels des correctifs sont des pointeurs (`nil` = inchangé) :

```go
func (s *Service) OpenPoint(ctx, as string, p Point) error            // ErrExists ; Author = as ; Session = p.Session, ou as s'il est vide ; Session ≠ as permis seulement si as == "chef" ; CreatedAt, UpdatedAt, Open=true ; Where vide et SessionID donné ⇒ "claude attach <SessionID>"
func (s *Service) ClosePoint(ctx, id ID, as, outcome string) error    // ErrNotAuthor si as ∉ {Author, "chef"} ; ErrClosed s'il l'est déjà ; ClosedAt
func (s *Service) SetPriority(ctx, id ID, p Priority) error
func (s *Service) EditPoint(ctx, id ID, as string, e PointEdit) error // as ∈ {Author, "chef"} ; ErrClosed sur un point fermé
func (s *Service) SetSession(ctx, name ID, p SessionPatch) error      // crée ou fusionne ; UpdatedAt posé à la création ou si State change
func (s *Service) RemoveSession(ctx, name ID) error
func (s *Service) SetResource(ctx, id ID, p ResourcePatch) error;  RemoveResource(ctx, id ID) error
func (s *Service) AddLater(ctx, l LaterItem) error /* ErrExists */; EditLater(ctx, id ID, p LaterPatch) error; RemoveLater(ctx, id ID) error
func (s *Service) SetNote(ctx, id ID, p NotePatch) error;  RemoveNote(ctx, id ID) error
func (s *Service) AddDone(ctx, d DoneItem) error                       // ErrExists ; At par défaut maintenant
func (s *Service) SetRule(ctx, id ID, p RulePatch) error;  RemoveRule(ctx, id ID) error
func (s *Service) SetChef(ctx, p ChefPatch) error                     // Word posé ⇒ WordAt ; Checked ⇒ CheckedAt = maintenant
func (s *Service) Snapshot(ctx) (Snapshot, error)
func (s *Service) Import(ctx, snap Snapshot) error                    // ErrNotEmpty si la base a une ligne ; tout en une transaction
```

Le chef « reprend » le point d'une session arrêtée ou renommée en le traitant avec `--as chef`
(fermer, corriger) : aucune commande de plus.

**Adaptateur `sqlitestore` :**

```go
func ResolvePath(flag string, getenv func(string) string, home string) string // -db > CHEF_BOARD_DB > XDG_STATE_HOME > ~/.local/state
func Open(path string) (*Store, error)          // CLI : crée dossier (0700) et fichier (0600), migre
func OpenExisting(path string) (*Store, error)  // serveur : ni création ni migration
func (s *Store) Read(ctx) (board.Snapshot, error)
func (s *Store) Update(ctx, fn func(board.Tx) error) error
func (s *Store) Purge(ctx, before time.Time) (points, done int, err error)
func (s *Store) Watch(ctx, interval time.Duration, changed func()) error
func (s *Store) Close() error
func NewLazy(path string, interval time.Duration) *Lazy  // pour le serveur
func (l *Lazy) Read(ctx) (board.Snapshot, error)
func (l *Lazy) Watch(ctx, changed func()) error
func (l *Lazy) Purge(ctx, before time.Time) (points, done int, err error)
```

- Connexion : DSN modernc `file:<chemin>?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate`
  (les pragmas valent pour chaque connexion du pool, et `BeginTx` ouvre en `IMMEDIATE` : sans
  cela, une écriture qui suit une lecture échoue aussitôt en `SQLITE_BUSY`). Pas de
  `SetMaxOpenConns(1)` (la sonde garde une connexion). `Read` lit les huit tables dans une seule
  transaction ; avec `_txlock=immediate`, elle prend aussi le verrou d'écriture (accepté : elle
  est courte et `busy_timeout` absorbe l'attente).
- `Open` refuse un dossier existant plus ouvert que `0700`. Migration : dans une transaction
  `IMMEDIATE`, relire `schema_version`, puis migrer si besoin (deux `Open` simultanés sur une
  base neuve ne se gênent pas). Base plus récente : erreur qui enveloppe `board.ErrSchemaTooNew`,
  message `base en version N, ce binaire connaît M : mets à jour claude-chef-ui`.
- `OpenExisting` : DSN avec `mode=rw` (SQLite ne crée jamais le fichier, même s'il disparaît
  entre le `Stat` et la connexion) ; fichier absent → erreur qui enveloppe `fs.ErrNotExist` ; base plus ancienne →
  `base en version N, ce serveur attend M : elle migre au prochain appel de chef-board` ; plus
  récente → comme `Open`.
- `Watch` sonde `PRAGMA data_version` **sur une connexion dédiée** (`db.Conn`) à l'intervalle
  donné (1 s en production) : la valeur est propre à la connexion, donc la purge faite par une
  autre connexion du pool est vue.
- `Lazy` porte la logique du serveur, testée ici sur une vraie base : il ouvre par
  `OpenExisting` à la demande ; tant qu'elle échoue, `Read` rend l'erreur (message pour une base
  absente : `base absente (<chemin>) : elle naît au premier appel de chef-board`) et `Watch`
  retente chaque intervalle, le premier succès comptant comme un changement ; à chaque sonde, il
  compare l'inode du fichier (`os.Stat` + `os.SameFile`) : fichier disparu ou remplacé → il
  ferme, signale un changement (le `Read` suivant rend l'erreur ou la nouvelle base) et rouvre.
  Une base plus ancienne est retentée à chaque intervalle (elle se migre au prochain appel de la
  CLI). Le `Store` courant est protégé par un mutex : `Read` (requêtes HTTP) et `Purge` (horaire)
  tournent pendant que `Watch` ferme et rouvre.

- [x] **Étape 1 : tests du domaine.** `TestParseIDRejects` (`""`, `a/b`, `a\nb`, 129 octets),
  `TestParseTitleRejectsNewline`, `TestParsePriorityRange` (0 et 4 refusés), `TestParseDue`
  (`2026-12-04` accepté ; `12/04`, `2026-02-30` refusés), et sur le faux `Store` :
  `TestOpenPointRefusesExisting` (`ErrExists`), `TestOpenPointDefaultWhere` (`claude attach
  1a2b3c4d` ; sans `SessionID`, `Where` vide), `TestOpenPointForOtherSessionOnlyChef`,
  `TestClosePointOnlyAuthorOrChef` (`ErrNotAuthor` pour un tiers ; `chef` passe),
  `TestClosePointTwiceRefused` (`ErrClosed`), `TestEditPointRefusesClosed`,
  `TestSetSessionUpdatedAtOnlyOnStateChange` (`Now` seul ne bouge pas `UpdatedAt`),
  `TestSetChefWordSetsWordAt`, `TestSetChefEmptyWordClears`, `TestImportRefusesNonEmpty`. Les
  lancer : échec (paquet absent).
- [x] **Étape 2 : implémenter le domaine** ; tests verts.
- [x] **Étape 3 : tests de l'adaptateur** (base dans `t.TempDir()`, intervalle de sonde 20 ms) :
  - `TestResolvePath` (les quatre niveaux de priorité) ;
  - `TestOpenCreatesPrivateFiles` : dossier `0700`, `board.db`, et `-wal`, `-shm` en `0600`
    vérifiés **pendant que le `Store` est ouvert**, après une écriture ;
  - `TestOpenRefusesNewerSchema` : `schema_version` mise à `99` à la main → `errors.Is(err,
    board.ErrSchemaTooNew)` et le message cité ;
  - `TestConcurrentOpenMigratesOnce` : deux `Open` en parallèle sur un chemin neuf, aucune erreur ;
  - `TestOpenExistingRefusesOlderAndNewer` : absent → `fs.ErrNotExist`, rien créé ; version
    plus ancienne et plus récente → messages cités ;
  - `TestRoundTripAllCollections` : chaque entité écrite par `Update` revient identique par
    `Read` (dates en UTC, `Queue` dans l'ordre) ;
  - `TestConcurrentMergesKeepBothFields` : deux `*Store` ouverts sur le même fichier, 50
    goroutines chacun appellent `board.Service.SetSession` sur la même ligne, l'un avec `Label`,
    l'autre avec `Now` ; aucune erreur, les deux derniers champs présents ;
  - `TestPurge` : point fermé il y a 31 jours et `done` de 31 jours supprimés, point fermé il y a
    29 jours, point ouvert ancien et `done` de 29 jours gardés ; compte rendu `1, 1` ;
  - `TestWatchSeesOtherConnection` : un `Watch` sur un `Store`, une écriture par un second
    `Store` → `changed` appelé en moins d'une seconde ; une `Purge` du même `Store` aussi ;
  - `TestLazyAppearsLater` : `Lazy` sur un chemin absent → `Read` rend l'erreur citée ; `Open`
    par la CLI puis une écriture → `changed` appelé, `Read` rend le tableau ;
  - `TestLazySeesDeletion` : base supprimée pendant `Watch` → `changed` appelé, `Read` rend
    l'erreur ; base recréée → `changed` puis tableau neuf.
- [x] **Étape 4 : implémenter `sqlitestore`** ; tests verts ; `mise run lint`, `mise run test`.
- [x] **Étape 5 :** PR en brouillon `phase-2-1-board-store` (pas d'entrée CHANGELOG : rien de
  visible), relecture indépendante, corrections en commits séparés, PR prête, rapport au chef.

### Tâche 2.2 : CLI `chef-board`

**Fichiers :**
- Créer : `internal/adapters/cli/parse.go` (`Parse`), `internal/adapters/cli/run.go`
  (`Execute`, sorties texte et JSON), `internal/adapters/cli/import.go` (lecture et conversion de
  l'export) ; tests `parse_test.go`, `import_test.go`.
- Créer : `cmd/chef-board/main.go` (`sqlitestore.ResolvePath`, `sqlitestore.Open`, `board.New`,
  `cli.Execute`) ; test `cmd/chef-board/main_test.go` (de bout en bout sur base temporaire).
- Modifier : `README.md` (la CLI), `CHANGELOG.md`.

**Interfaces :**
- Consomme : `board.Service` et ses types, `sqlitestore.ResolvePath`, `sqlitestore.Open` (2.1).
- Produit :
  ```go
  // cli
  type Command struct { /* collection, verbe, id, champs donnés, --as, --json, --open, --today */ }
  func Parse(args []string) (Command, error)
  func Execute(ctx context.Context, c Command, svc *board.Service, stdin io.Reader, stdout io.Writer) error
  type ImportReport struct {
  	Counts map[string]int  // par collection de l'export
  	Unknown []string        // "later/x.foo", champs non versés
  	Derived []string        // "notes/y.title", champs tirés d'un autre champ (titre depuis le texte, deployed versé dans la note)
  	Invalid []string        // "later/z : titre et texte absents" ; non vide ⇒ rien d'importé
  }
  func ReadExport(r io.Reader) (board.Snapshot, ImportReport, error)
  ```
  `cmd/chef-board` : `run(args []string, getenv func(string) string, now func() time.Time,
  stdin io.Reader, stdout, stderr io.Writer) int` (horloge passée à `board.New`, fixée par les
  tests) ; `import _ "time/tzdata"` (le jour, minuit et midi de Paris ne dépendent pas de la base
  de fuseaux de l'hôte) ; code 0 en succès, 1 sur toute erreur, message en français sur stderr
  qui dit quoi corriger.

Commandes et options : la table « La CLI `chef-board` » de la conception, plus :
- l'option globale `-db` (avant la commande) ;
- `point open … [--session <nom>]` : session concernée, `--as` par défaut ; autre valeur
  permise seulement avec `--as chef` (point écrit par le chef pour un worker bloqué ou sans
  accès) ;
- `point edit` et `point close` acceptent `--as chef` pour tout point ;
- `done add --at` : RFC 3339 ou `AAAA-MM-JJ` (midi, heure de Paris) ;
- `list done --today` : seulement le jour de Paris en cours.

Les textes passent par l'argument ou par `-` (entrée standard, un seul champ par commande).
`list <collection> [--open] [--today] [--json]` et `get <collection> <id> [--json]` :
collections `points`, `sessions`, `resources`, `later`, `notes`, `done`, `rules`, `chef` ; la
sortie JSON suit les noms de champs des contraintes globales, la sortie texte une ligne par
entrée (forme au choix).

Import (`import <fichier.json>`) : `cli.ReadExport` convertit l'export de l'artifact
(`{"<collection>": [{"id","data"}…]}`, collections `points`, `sessions`, `resources`, `later`,
`notes`, `done`, `rules`, `meta` dont seul `meta/chef` est lu) en `board.Snapshot` ; puis
`Service.Import` l'écrit en une transaction, base vide exigée. Conversion : champs de `chef.md`
versés ; champs inconnus (dont `pageSha256`) listés dans `Unknown` ; `priority` nombre ou texte
`"1"`–`"3"` ; `queue` liste ou texte (virgules) ; `reminders` texte ou liste (jointe par `\n`) ;
une date est RFC 3339 ou `AAAA-MM-JJ` (minuit Paris) ; un titre absent est tiré de la première
ligne non vide de `text` (coupée à 60 caractères) et listé dans `Derived` ; le `deployed` d'une ressource, s'il est non vide, est versé dans `note` (« déployé : <valeur> », après la note et un saut de ligne si elle existe) et listé dans `Derived` aussi ; un `deployed` qui n'est pas un texte rend l'entrée invalide. **Tout ou rien** :
toute autre entrée invalide (titre et texte absents, titre multiligne, valeur fermée inconnue,
date illisible) est listée dans `Invalid` et rien n'est écrit, pour corriger l'export à la main.
Le rapport imprime le compte par collection et les trois listes.

- [x] **Étape 1 : tests unitaires** : `parse_test.go` : `TestParsePointOpen` (tous les champs),
  `TestParseRejectsUnknownFlag`, `TestParseRejectsMissingID`, `TestParseQueueSplitsCommas`
  (`a,b` → `["a","b"]`), `TestParseStdinDash` (`--context -`), `TestParseWordEmptyClears`
  (`--word ""` distinct d'absent) ; `import_test.go` (fixtures inventées) :
  `TestImportReportsUnknownFields` (`foo` et `meta/chef.pageSha256` listés),
  `TestImportDerivesMissingTitle`, `TestImportInvalidListsAll` (deux entrées invalides → deux
  lignes dans `Invalid`), `TestImportPriorityAsText`. Échec attendu.
- [x] **Étape 2 : implémenter `Parse` et `ReadExport`** ; tests verts.
- [x] **Étape 3 : tests de bout en bout** (`cmd/chef-board/main_test.go`, `-db` dans
  `t.TempDir()`) :
  - `TestPointLifecycle` : `point open` → `list points --open --json` le montre avec
    `createdAt` ; `point close --as <autre>` → code 1 et message qui nomme l'auteur ;
    `point close --as chef` → fermé, `closedAt` posé ; second `close` → code 1 ;
  - `TestPointOpenExistingSuggestsAnotherTopic` : code 1, message « choisis un autre sujet » ;
  - `TestPointOpenForOtherSession` : `--session w --as chef` passe, `--session w --as x` refusé ;
  - `TestRejectsBadValues` : `--kind demande`, `point priority x 4`, `--title $'a\nb'`,
    `later add --due 12/04` → code 1, rien d'écrit ;
  - `TestSessionSetMerges` : deux `session set` de champs différents → les deux présents ;
  - `TestListDoneToday` : `now` fixé au `2026-12-05T08:00:00+01:00` ; un fait à
    `2026-12-04T23:30:00Z` (00 h 30 Paris) listé, un à `2026-12-04T22:00:00Z` non ;
  - `TestDbFlagAndEnv` : `CHEF_BOARD_DB` utilisé, `-db` l'emporte ;
  - `TestJSONFieldNames` : `get … --json` de chaque collection n'a que des noms de la liste ;
  - `TestImportIsAllOrNothing` : une entrée invalide → code 1, base toujours vide, l'entrée
    nommée ;
  - `TestImportRefusesNonEmptyBase`.
- [x] **Étape 4 : implémenter** `Execute` et `cmd/chef-board` ; tests verts ; `mise run lint`,
  `mise run test` ; README et CHANGELOG.
- [x] **Étape 5 :** PR en brouillon `phase-2-2-chef-board`, relecture indépendante, corrections
  en commits séparés, PR prête, rapport au chef.
- [x] **Étape 6 : essai du mode auto**, dès la fusion (accord du moment 1) : installer
  `chef-board` (`GOBIN=$HOME/.local/bin mise exec go@1.27 -- go install ./cmd/chef-board`) ;
  puis lancer depuis ce dépôt **une vraie session de fond en mode auto**, jetable :
  `claude --bg -w essai-chef-board -n essai-chef-board "<brief>"`, dont le brief lui fait faire,
  sur le chemin par défaut, `chef-board point open essai-chef-board-essai --as essai-chef-board
  --kind question --title "Essai du mode auto" --context "<quelques lignes réalistes, avec une
  URL et des guillemets>"`, `chef-board session set essai-chef-board --state run --now "essai"`,
  `chef-board point close essai-chef-board-essai --as essai-chef-board --outcome "essai"` et
  `chef-board session rm essai-chef-board`, puis rapporter chaque résultat. La session qui
  construit refait les mêmes commandes elle-même. Ensuite `claude rm` de la session d'essai
  (couvert par l'accord du moment 1). Résultat noté dans la PR et au chef.
  Fait le 04/12 : la session de fond `essai-chef-board`, en mode auto, a lancé les quatre
  commandes sans refus (code 0), la session qui construit aussi ; session supprimée. Pas
  d'exception du mode auto à demander. Résultat en commentaire sur #26.
  **Si le mode auto refuse** : ouvrir un point `decision` pour Gabriel **dans la base de
  l'artifact du chef** (`db_write`, la bascule n'a pas eu lieu) : exception du mode auto pour
  `chef-board`, par une PR dotfiles qu'il relit ; repli sur l'approche socket seulement s'il
  refuse. Seules les 2.7 et 2.8 attendent sa décision.

### Tâche 2.3 : serveur, tableau en direct

**Fichiers :**
- Modifier : `internal/adapters/httpui/server.go` (dépendances, routes, CSP, cache des polices),
  `internal/adapters/httpui/server_test.go` (appels de `New` adaptés), `cmd/claude-chef-ui/main.go`
  (`-db`, `sqlitestore.NewLazy`, purge, câblage), `CHANGELOG.md`, `README.md`.
- Créer : `internal/adapters/httpui/board.go` (JSON, diffuseur), `internal/adapters/httpui/fonts/`
  (`InterVariable.woff2`, `LICENSE.txt` d'Inter, dernière version publiée par rsms/inter ;
  empreinte SHA-256 du woff2 dans le message de commit) ; test `board_test.go`.

**Interfaces :**
- Consomme : `board.Snapshot` (2.1) ; `sqlitestore.NewLazy`, `sqlitestore.ResolvePath` dans `cmd`.
- Produit :
  ```go
  // httpui : New prend un contexte (durée de vie du diffuseur) et ses dépendances
  type Deps struct {
  	Lister sessions.Lister; Transcripts sessions.Transcripts; Usage usage.Reader
  	Board BoardSource // nil : routes du tableau absentes (404), pour les tests existants
  	Backlog int
  }
  type BoardSource interface {
  	Read(ctx context.Context) (board.Snapshot, error)
  	Watch(ctx context.Context, changed func()) error
  }
  func New(ctx context.Context, d Deps) http.Handler
  ```
  JSON de `GET /api/board` (noms des contraintes globales, dates RFC 3339 UTC, champs vides
  omis) : `{"points":[…ouverts…],"sessions":[…],"resources":[…],"later":[…],"notes":[…],
  "done":[…],"rules":[…],"chef":{…},"readAt":"…"}` ; `points[].priority` absent si 0.

Comportement :
- Un diffuseur (lancé par `New` si `Board` n'est pas nil) relit le tableau à l'ouverture et à
  chaque `changed`, garde le dernier résultat (instantané ou erreur) et le diffuse ; chaque abonné
  a un canal de taille 1 où le plus récent remplace l'ancien (un client lent ne bloque personne).
- `GET /api/board` : 200 et le JSON, ou 502 `{"error": "<message>"}`.
- `GET /api/board/stream` : SSE ; `: ouvert` d'abord, puis `event: board` avec le JSON entier,
  ou `event: error` avec `{"error": …}` ; à chaque changement le dernier état ; `: ping` toutes les
  15 s (réutiliser `stream` et `pingEvery`).
- `GET /fonts/inter.woff2` (`font/woff2`), `GET /fonts/LICENSE.txt` (`text/plain`) ; ces deux
  routes ont `Cache-Control: public, max-age=86400` au lieu de `no-store`.
- CSP : `font-src 'self'` ajouté, le reste inchangé.
- `cmd` : chemin par `ResolvePath` (`-db`, `CHEF_BOARD_DB`, XDG) ; `Lazy` avec intervalle 1 s ;
  purge `Purge(now - 30 jours)` au démarrage puis toutes les heures, sans erreur si la base
  manque ; journal `purge du tableau` avec `points=` et `faits=`.

- [x] **Étape 1 : tests** (`board_test.go`, faux `BoardSource` en mémoire) : `TestBoardJSON`
  (champs et noms attendus, points fermés exclus, priorité absente si 0), `TestBoardError` (502
  et message), `TestBroadcasterKeepsLatest` (le diffuseur seul : trois publications sans lecture,
  l'abonné ne reçoit que la dernière), `TestBoardStreamSendsInitialAndChanges` (`: ouvert`, puis
  un `event: board`, puis un `event: error` après un `changed` qui fait échouer `Read`, puis un
  `event: board`), `TestBoardRoutesAbsentWithoutSource`, `TestFontsServed` (type, cache, corps non
  vide), `TestSecurityHeaders` mis à jour (`font-src 'self'`).
- [x] **Étape 2 : implémenter** ; tests verts ; `mise run lint`, `mise run test` ; CHANGELOG.
- [x] **Étape 3 :** PR en brouillon `phase-2-3-board-server`, relecture indépendante,
  corrections en commits séparés, PR prête, rapport au chef ; redéploiement local après fusion.

### Tâche 2.4 : sous-agents en cours

**Fichiers :**
- Modifier : `internal/domain/sessions/session.go` (type et port), `internal/adapters/transcripts/
  follow.go` (constructeur), `internal/adapters/httpui/server.go` (`Deps.Subagents`, `subagents`
  dans `/api/sessions`), `cmd/claude-chef-ui/main.go`, `CHANGELOG.md`.
- Créer : `internal/adapters/transcripts/subagents.go` ; test `subagents_test.go`.
- Tests modifiés : `follow_test.go` (nouvelle signature de `transcripts.New`).

**Interfaces produites** (package `sessions`) :

```go
type Subagent struct {
	Description, Type string
	StartedAt time.Time
	Unknown bool // meta.json illisible ou au format inattendu
}
type Subagents interface {
	Running(ctx context.Context, id SessionID) ([]Subagent, error)
}
```

Adaptateur : `transcripts.New(projectsDir string, poll, subagentFresh time.Duration) *Store`
(15 min en production) ; `(*transcripts.Store).Running` cherche
`projectsDir/*/<id>/subagents/agent-*.meta.json` par `os.ReadDir` + `Stat`, comme
`findTranscript`. En cours = pas de champ `finished` **et** `agent-<id>.jsonl` modifié depuis
moins de `subagentFresh`. `Type` = `agentType` ; `StartedAt` = horodatage de la première ligne du
jsonl, à défaut la date de modification du `meta.json`. `meta.json` illisible ou sans
`description` ni `agentType` : entrée `Unknown`, avertissement journalisé une fois par fichier.
`httpui.Deps` gagne `Subagents sessions.Subagents` (nil : `[]`). JSON :
`"subagents":[{"description","type","startedAt","unknown"}]`, seulement pour les sessions
vivantes (`Live()`), triés par `startedAt` ; tableau vide sinon. Si `Running` rend une erreur :
`[]` pour cette session, avertissement journalisé au changement d'état seulement (comme le
`Lister`).

- [x] **Étape 1 : tests** (arbre dans `t.TempDir()`, `os.Chtimes` pour les âges) :
  `TestRunningSubagents` (un en cours rendu avec ses champs, `StartedAt` de la première ligne),
  `TestRunningSubagentsSkipsFinished`, `TestRunningSubagentsSkipsStale` (pas de `finished`,
  jsonl de 16 min → absent), `TestRunningSubagentsUnknownFormat` (`meta.json` tronqué →
  `Unknown`, un seul avertissement sur deux appels), `TestRunningSubagentsNoDir` (aucun dossier →
  vide, pas d'erreur) ; côté `httpui` : `TestSessionsIncludeSubagents` (vivante : liste ;
  arrêtée : `[]`, `Running` pas appelé ; erreur : `[]`).
- [x] **Étape 2 : implémenter** ; tests verts ; lint et tests ; CHANGELOG.
- [x] **Étape 3 :** PR en brouillon `phase-2-4-subagents`, relecture indépendante, corrections
  en commits séparés, PR prête, rapport au chef ; redéploiement local après fusion.

### Tâche 2.5 : page, style et barre latérale

**Fichiers :**
- Modifier : `internal/adapters/httpui/page/index.html` (style, structure, script),
  `internal/adapters/httpui/page/page_test.mjs` (faux DOM étendu : `/api/board/stream` et ses
  événements nommés), `CHANGELOG.md`.

**Interfaces :**
- Consomme : `/api/sessions` avec `subagents` (2.4), `/api/board` et son flux (2.3), la police,
  `linkify` (2.0a).
- Produit (fonctions pures du script, testées par node, réutilisées par la 2.6) :
  ```js
  stateOf(agentSession, boardLine)   // → {key: "you"|"run"|"hold"|"done"|"idle"|"stopped", label: "t'attend"|"travaille"|"attend"|"finie"|"au repos"|"arrêtée"}
  joinSessions(agents, lines, chef)  // → {chef: carte|null, live: [carte…], ended: [carte…]}
  repoAndWorktree(cwd, worktree)     // → "dépôt · worktree" (derniers éléments)
  parisTime(iso), parisDay(iso)      // heure "HH:MM" et jour "AAAA-MM-JJ" de Paris (Intl, Europe/Paris)
  ```
  `joinSessions` rattache une ligne du tableau à une session par `sessionId` court, sinon par
  nom ; carte du chef : la session nommée `chef`, ou celle de `chef.chefSessionId`. Une session
  présente dans `claude agents` mais **non vivante** va dans `ended` avec l'état « arrêtée »,
  quel que soit l'état de sa ligne (jamais « travaille » pour une session arrêtée). Une ligne
  sans session dans `claude agents` va dans `live` (ou `ended` si `done`) avec la mention « hors
  de la vue agents ». `ended` : sessions non vivantes et lignes en `done`.

Rendu (d'après la maquette v2 et la conception, « La page ») :
- `@font-face` Inter (`/fonts/inter.woff2`, `font-display: swap`) ; texte en Inter, identifiants
  et code en `"Codelia", monospace`.
- Fond : dégradé doux pêche, lilas, menthe en clair, leurs teintes de nuit en sombre ; panneaux
  en verre dépoli moins opaques et moins saturés que la maquette (valeurs en variables CSS en tête
  de feuille, pour les réglages à l'essai) ; thème Catppuccin retiré partout, transcript compris.
- Barre latérale : « Tableau » avec pastille du nombre de points ouverts ; carte du chef
  épinglée, filet, sessions vivantes ; « Terminées (N) » replié par défaut ; quotas en bas. À
  400 px elle passe au-dessus, repliable.
- Carte : ligne 1 nom et pastille d'état ; ligne 2 `dépôt · worktree` ; ligne 3 `now` et son
  âge, la PR, `waitingFor` ; filet pointillé puis les sous-agents en cours (description, âge,
  « format inconnu » pour `unknown`) ; sélection : fond teinté de la couleur d'état.
- Zone principale : `#tableau` (par défaut ; le contenu du tableau arrive à la 2.6, ici un
  emplacement) ou `#<sessionId>` (transcript restylé). Le fragment d'URL garde la vue.

- [x] **Étape 1 : tests node** : `stateOf` (ligne `you` l'emporte sur `busy` ; sans ligne
  `waiting`/`busy`/`idle` traduits ; session non vivante → `stopped` même avec une ligne `run`),
  `joinSessions` (rattachement par id court puis par nom ; chef épinglé par nom et par
  `chefSessionId` ; session arrêtée avec ligne `run` dans `ended` ; ligne orpheline marquée ;
  `done` dans `ended`), `repoAndWorktree` (`/home/x/Projects/r/.claude/worktrees/w` → `r · w`,
  sans worktree → `r`), `parisDay("2026-12-04T23:30:00Z") === "2026-12-05"`.
- [x] **Étape 2 : implémenter** ; `mise run test-js` vert.
- [x] **Étape 3 : captures** (méthode des contraintes globales) ; comparer à la maquette v2 ;
  décrire les captures dans la PR (les images, faites sur données inventées, peuvent y être
  jointes).
- [ ] **Étape 4 :** lint et tests (`TestPageHasNoUnsafeSinks` vert) ; CHANGELOG ; PR en
  brouillon `phase-2-5-page-style`, relecture indépendante, corrections en commits séparés, PR
  prête, rapport au chef ; redéploiement local après fusion, avec une ligne à Gabriel (le tableau
  arrive à la 2.6).

### Tâche 2.6 : page, le tableau

**Fichiers :**
- Modifier : `internal/adapters/httpui/page/index.html`, `page_test.mjs`, `CHANGELOG.md`.

**Interfaces :**
- Consomme : `/api/board/stream` (2.3), les fonctions de la 2.5, `linkify` (2.0a).
- Produit (fonctions pures testées) :
  ```js
  sortPoints(points)                 // priorité 1,2,3 puis non triés ; à égalité createdAt croissant
  doneToday(done, now)               // {today: [...] (jour de Paris, plus récents d'abord), earlier: [...]}
  groupLater(items)                  // [{project, items}] ; groupes par ordre alphabétique, "Autres" (project vide) en dernier ; dans un groupe : datées par due, puis commitment, puis idea
  headline(openCount)                // "Rien ne t'attend" | "1 point t'attend" | "N points t'attendent"
  counters(cards, done, now)         // {sessions, travaillent (run/busy), attendent (hold), faitsAujourdhui}
  ```

Rendu (conception, « Le tableau ») : en-tête (titre, compteurs, mot du chef avec `parisTime` de
`wordAt`) ; colonne gauche **T'attend** (chaque point dépliable : contexte complet, « où
répondre », bouton Copier par `navigator.clipboard.writeText` ; les URL du contexte et des
textes passent par `linkify`) puis **Fait aujourd'hui** replié, 5 plus récents puis « Voir les N
autres » ; colonne droite **Plus tard** groupé (intertitre, compteur, filet ; 3 entrées puis
« Voir les N autres » par groupe) puis **Ressources** ; repliés en bas : consignes, notes, jours
précédents ; « sessions vues il y a N min » d'après `chef.checkedAt`. Le flux s'écoute par
`addEventListener("board")` et `addEventListener("error")` (événements nommés : `onmessage` ne
les reçoit pas). Sur `error` ou flux coupé : bandeau en tête avec le message, dernier tableau
gardé et son âge affiché, compté depuis le dernier événement `board` reçu (pas depuis `readAt`),
reconnexion comme le transcript.

- [ ] **Étape 1 : tests node** : `sortPoints` (priorités mêlées, non triés à la fin),
  `doneToday` aux bornes (`now` = `2026-12-05T00:10:00+01:00` : un fait à
  `2026-12-04T23:05:00Z` est d'aujourd'hui, un à `2026-12-04T22:50:00Z` d'hier),
  `groupLater` (ordre des groupes, « Autres » dernier, ordre interne avec `due`), `headline`
  (0, 1, 2), `counters` ; rendu du flux : un `board` puis un `error` → bandeau visible, points
  toujours là, âge compté depuis le `board` ; « Voir les N autres » avec 7 faits → 5 visibles,
  bouton « Voir les 2 autres ».
- [ ] **Étape 2 : implémenter** ; `mise run test-js` vert.
- [ ] **Étape 3 : captures** (méthode des contraintes globales, tableau inventé assez long pour
  les replis).
- [ ] **Étape 4 :** lint et tests ; CHANGELOG ; PR en brouillon `phase-2-6-page-board`,
  relecture indépendante, corrections en commits séparés, PR prête, rapport au chef ;
  redéploiement local après fusion, avec une ligne à Gabriel sur quoi regarder.

### Tâche 2.7 : essai de l'import, `v0.3.0`, PR dotfiles

**Fichiers (ce dépôt) :** `CHANGELOG.md` (`## v0.3.0 - <date>`), `README.md` ; tag annoté
`v0.3.0` après fusion.

**Fichiers (source chezmoi, une PR, branche `claude-chef-ui-bascule`, worktree par
`git wt-add`) :**
- `.chezmoidata/claude-chef-ui.yaml` : `claudeChefUi.version: v0.3.0`.
- `run_onchange_after_claude-chef-ui.sh.tmpl` : installer aussi
  `github.com/Crocmagnon/claude-chef-ui/cmd/chef-board@{{ .claudeChefUi.version }}` (même
  `GOBIN`) ; le reste inchangé.
- `dot_config/systemd/user/claude-chef-ui.service` : `-db %S/claude-chef-ui/board.db` dans
  `ExecStart` (`%S` vaut `$XDG_STATE_HOME`, sinon `~/.local/state`) ; vérifier que le shell de
  Gabriel n'a pas un `XDG_STATE_HOME` différent (sinon la CLI et le serveur liraient deux bases).
- `dot_claude/settings.json.tmpl` : dans `autoMode.allow`, la règle d'arrêt et de suppression
  des sessions par le chef dit « qui figurent sur son tableau de bord (la base locale
  `chef-board`, ou BOARD.md) » au lieu de « la base de la page ».
- `dot_claude/agents/chef.md` : section Board réécrite pour la base locale et la CLI (conception,
  « Chef et workers ») : outils MCP, slug, `ifVersion`, publication de la page, `pageSha256` et
  déclaration de capacités retirés ; démarrage en quatre cas : (1) `chef-board` absent : le dire
  et s'arrêter ; (2) base vide et `BOARD.md` avec `## Page` : import depuis l'artifact, et si les
  outils `claude-artifacts` manquent (cas possible au bureau), le dire et s'arrêter ; (3) base
  vide et anciennes sections : migration par la CLI ; (4) lecture (`chef-board list … --json`,
  `list points --open`, `list done --today`) et réconciliation ; ménage des 30 jours retiré
  (fait par le serveur) ; `project` posé sur chaque « plus tard » ; points pour un worker par
  `--as chef --session <worker>` ; `BOARD.md` garde `## Passation` et `## Vue`. Le paragraphe de
  consigne des workers devient :

  > When you need the user (a question, a decision, an approval to give in your session, a PR
  > to merge or review, a trial), open a point on the chef's board with the `chef-board` CLI:
  > `chef-board point open <name>-<topic> --as <name> --kind <question|decision|approval|pr|trial>
  > --title "<one self-sufficient line>" --context "<a few lines: options, your recommendation,
  > links>" [--session-id <id>] [--where "<where to answer>"]`. Your session id is the short
  > `id` (8 characters) of your entry in `claude agents --json` (same cwd); `--where` defaults to
  > `claude attach <id>`. If the id exists, pick another topic. Name the point in your report to
  > the chef. Once answered, close it yourself: `chef-board point close <id> --as <name>
  > --outcome "<one line>"`. Never touch a point you did not open.
  >
  > Keep your line true with `chef-board session set <name> --state <run|you|hold|done>
  > --label "<a few words>" --now "<one sentence>" [--pr <url>] [--session-id <id>]` each time
  > your state changes: `you` when you ask the user something, `run` as soon as you work again,
  > `done` last. Without `chef-board` on your PATH, send the point's fields and your state to
  > the chef with `SendMessage` instead.

- [x] **Étape 1 : essai de l'import sur une copie** (sans Gabriel, avant toute version) :
  construire les binaires depuis `main` dans `$CLAUDE_JOB_DIR/tmp` ; exporter la base de
  l'artifact du chef (slug dans `BOARD.md` du chef, section `## Page` ; `db_list` de chaque
  collection, lecture seule) dans `$CLAUDE_JOB_DIR/tmp/export.json` ; `chef-board -db
  $CLAUDE_JOB_DIR/tmp/board.db import …` ; comparer les comptes à l'export, lire les listes
  `Unknown`, `Derived`, `Invalid` ; lancer le serveur sur cette copie (socket d'essai, `curl
  --unix-socket`) et vérifier `/api/board`. Tout écart corrigé par une PR avant la version. Le
  résultat (comptes et noms de champs seulement, aucune donnée) va dans la PR dotfiles. Supprimer
  l'export et la copie après.
  Fait le 04/12 : comptes égaux par collection (export, import, `/api/board`, où les 60 points,
  tous fermés, ne figurent pas), flux conforme.
  Écarts : une ligne de session au `name` différent de son id, corrigée dans l'artifact par le
  chef ; `resources/*.deployed` versé dans la note (#31) ; `meta/chef.pageSha256` laissé de côté.
  Limite : l'export a été recopié par un agent (textes remplacés), pas extrait mécaniquement ; le
  contrôle complet est l'import réel de la bascule.
- [ ] **Étape 2 :** PR `v0.3.0` de ce dépôt (CHANGELOG, README) ; relecture ; le chef fusionne ;
  tag annoté `v0.3.0` poussé.
- [ ] **Étape 3 :** PR dotfiles en brouillon ; relecture indépendante ; corrections en commits
  séparés ; PR prête. Point `pr` pour Gabriel (moment 3) : relire et fusionner, puis choisir le
  moment calme de la bascule.

### Tâche 2.8 : la bascule (maison)

Par le chef sortant et la session qui construit, au moment choisi par Gabriel (conception, « La
bascule ») :

- [x] **Étape 1 :** Gabriel fusionne la PR dotfiles ; `chezmoi apply` avec son accord direct
  (dans la session qui l'exécute) ; `chef-board` et `claude-chef-ui` `v0.3.0` installés
  (`version=` dans le journal, `chef-board list chef` répond).
- [x] **Étape 2 : gel.** Le chef sortant demande aux workers vivants de ne plus écrire dans le
  tableau jusqu'à la nouvelle consigne (leurs points et leur état passent par `SendMessage`) et
  cesse lui-même d'y écrire ; il note l'heure du gel (`date -u +%FT%TZ`).
- [x] **Étape 3 :** il exporte l'artifact (même format qu'à la 2.7) hors dépôt, puis
  `chef-board import` dans la base réelle (vide) ; comptes comparés à l'export ; listes lues.
- [x] **Étape 4 :** passation vers un nouveau chef, qui démarre sur la base locale (cas 4),
  envoie la nouvelle consigne aux workers vivants et met `## Vue` dans `BOARD.md`. Le chef
  sortant a écrit dans `## Passation` l'heure du gel et les messages reçus pendant le gel ; le
  nouveau chef les verse par la CLI. La session qui construit (qui a encore les outils
  `claude-artifacts`, que le nouveau `chef.md` n'utilise plus) refait un `db_list` de l'artifact
  et rejoue par la CLI (`--as chef`) tout document dont `updatedAt`, `createdAt` ou `closedAt` est
  postérieur au gel (écriture d'un worker qui n'avait pas vu le gel).

  Fait le 04/12 : gel à 18:40:25 (Paris), import de 220 documents (points 63, sessions 2,
  resources 3, later 20, notes 13, done 102, rules 16, meta 1), aucun document postérieur au gel
  à rejouer (`meta/chef` modifié pour la dernière fois à 18:34:26).
- [x] **Étape 5 :** Gabriel regarde la page (point `trial`). L'artifact reste figé une semaine.
- [ ] **Étape 6 :** sur le oui de Gabriel (point `approval`), suppression de la page artifact
  (faite le 04/12 au soir) puis de `~/.claude/chef/dashboard.html` (PR dotfiles si le fichier
  vient de chezmoi), une à la fois.

### Tâche 2.9 : bureau

À partir du 07/12, sur la décision et la date de Gabriel ; rien n'en dépend. Dépend du serveur
sans Caddy (Tâche 2.12) pour l'écoute directe sur le port NATé : si le 07/12 arrive avant, le
bureau attend. Si Gabriel choisit le tunnel SSH, cette dépendance tombe (le serveur reste sur
`127.0.0.1`), mais le serveur sans Caddy garde l'intérêt d'un seul binaire.

- [ ] **Étape 1 :** Gabriel choisit l'accès (tunnel SSH, ou port NATé) et rend sa décision de
  conformité ; la PR dotfiles étend le déploiement à l'hôte du bureau sous la condition `work`
  (`-listen` sur l'adresse retenue, mot de passe vérifié par le binaire, linger). Pour la décision
  de conformité : sur un port NATé, la limite globale d'essais permet à n'importe qui sur ce
  réseau de bloquer une nouvelle connexion de Gabriel avec 10 essais par minute (une page déjà
  ouverte continue).
- [ ] **Étape 2 :** essai avec Gabriel ; le chef du bureau démarre et verse son board existant
  (cas 2 ou 3 de son démarrage ; cas 2 impossible sans outils `claude-artifacts` : il le dit et
  s'arrête) ; Gabriel regarde la page.

### Tâche 2.10 : projets en cours

**Objectif premier** (vision de Gabriel pour claude-chef-ui, 04/12 au soir) : « j'ai besoin de
visibilité, c'est le maître mot ». Le bloc doit lui faire voir d'un coup d'œil où en est chaque
projet ; ce critère tranche les choix de conception ci-dessous et l'ordre des retouches.

Demande de Gabriel (04/12, décidée avec le chef ; forme retenue par Gabriel, à ne pas lui
redemander) : un bloc « Projets » sur la page, qui montre pour chaque projet en cours où on en
est et ce qu'il reste (exemple : le build de la vue web). Le tient le chef, ou la session qui
porte le projet. Place dans la page, rendu de l'avancement et repli : laissés à l'implémenteur,
choix ci-dessous.

Ordre : après la 2.0d et la PR « Plus tard » replié (#36), avant les mineurs de « Retouches
après la 2.7 ». Deux PR : le domaine, la base et la CLI d'abord (le chef remplit le projet vue web
dès qu'elle est fusionnée et déployée), la page ensuite.

**Données.** Nouvelle collection `projects`, même modèle que les autres (une ligne par id,
`set` qui fusionne les champs donnés, `rm`, `updatedAt` posé par le service) :

| Go | SQL | JSON | Règle |
|---|---|---|---|
| `ID` | `id` | `id` | comme les autres collections |
| `Title` | `title` | `title` | `Title` ; requis à la création, comme les notes (`SetNote`) |
| `Repo` | `repo` | `repo` | texte libre, facultatif (comme `Repo` d'une session) |
| `Phase` | `phase` | `phase` | une ligne (même refus des fins de ligne que `ParseTitle`), facultatif |
| `ProgressDone`, `ProgressTotal` | `progress_done`, `progress_total` | `progressDone`, `progressTotal` | entiers ; `0 ≤ fait ≤ total`, vérifié après fusion ; `total = 0` : pas d'avancement |
| `DoneText` | `done_text` | `doneText` | ce qui est fait, court |
| `Left` | `left_text` | `left` | ce qu'il reste |
| `Next` | `next` | `next` | prochaine étape, une ligne comme `Phase` |

Les noms `progressDone`/`progressTotal` évitent la confusion avec la collection `done`.

Import : l'export de l'artifact gelé n'a pas de `projects` ; `ReadExport` continue de refuser une
collection inconnue. Le domaine, lui, les gère comme les autres : `Snapshot.Projects` entre dans
`Service.Import` (`putAll`, `validateSnapshot`) et dans `Empty()` (`tableNames`, sinon une base
qui n'a que des projets passe pour vide et un import l'écrase).

- [x] **Étape 1 (PR 2.10a, `phase-2-10a-projects`) :** #39, déployée le 04/12 (`92c379c`).
  - domaine : `Project`, `ProjectPatch`, validations, `SetProject`, `RemoveProject`,
    `Snapshot.Projects`, `Tx` (`Project`, `PutProject`, `DeleteProject`), import ;
  - `sqlitestore` : deuxième migration (nouvelle table, la première n'est jamais modifiée), avec
    un test qui fait passer une base v1 remplie en v2 sans perte ; `tableNames` ; purge inchangée
    (un projet ne se purge pas) ;
  - `/api/board` et le flux portent `projects` (`projectJSON` dans `httpui/board.go`, `[]` et
    jamais `null`), test dans `board_test.go` ;
  - CLI : `chef-board project set <id> [--title …] [--repo …] [--phase …]
    [--progress <fait>/<total>] [--done-text …] [--left …] [--next …]` et `chef-board project rm
    <id>` ; `--progress` pose les deux entiers ensemble, `--progress 0/0` efface l'avancement ;
    les textes acceptent `-` (entrée standard) comme les autres (`stdinTexts`) ; `projects` dans
    `collections` (`list`, `get`), les messages, le compte de l'import ; usage et README ;
  - tests Go d'abord (domaine, base temporaire, migration, bout en bout de la CLI) ; CHANGELOG.
- [x] **Étape 2 (PR 2.10b, `phase-2-10b-projects-page`, #43) :** fusionnée le 04/12. Bloc
  « Projets » en tête de la colonne de droite, au-dessus des ressources. Une carte par projet, triée
  par `updatedAt` décroissant : titre, dépôt en petit, pastille de phase, barre d'avancement
  (`<progress>` avec `aria-label` et « 3/7 » en texte à côté, rien si `total = 0`), prochaine étape
  visible ; « fait » et « reste » dans un dépli (mémorisé dans `boardOpen`, clé `project:<id>`),
  rendus avec `linkify`. Aucun projet : pas de bloc, choix délibéré (un bloc vide n'apprend rien, à
  la différence de « Rien ne t'attend »). Tests node d'abord, captures clair/sombre à 1400 et
  400 px ; CHANGELOG.
- [x] **Étape 3 :** faite le 04/12 (dotfiles#17, essai conclu par la décision sur les étapes,
  Tâche 2.11). Déployé, le chef remplit le projet vue web et propose à Gabriel la PR dotfiles
  qui met à jour `chef.md` (relue par Gabriel) ; il ouvre un point `trial` pour que Gabriel
  regarde la page.

### Tâche 2.11 : étapes des projets

Décision de Gabriel (04/12 au soir, après avoir vu le bloc « Projets » ;
`later/vue-web-projets-etapes`, relayée par le chef ; design arrêté, ne pas le redemander).
L'indicateur 11/12 trompait : il ne comptait que les tâches du plan, alors que « Reste » listait
encore le bureau, des retouches et une phase entière. Un projet porte désormais une **liste
d'étapes**, chacune faite ou à faire, à la place des textes libres « Fait » et « Reste » ; le
compteur fait/total se **calcule** sur cette liste et ne se saisit plus. Après les frictions (la
migration de la base suit la leur), avant le favicon. Une PR, branche `projets-etapes` : #51.

Ce que Gabriel a choisi :

```
Vue web du chef   ▓▓▓▓▓▓░░░░ 6/10
Finitions de la page tableau · Ensuite : frictions
 ✓ Page de lecture des sessions   ✓ Base locale et commande chef-board   …
 ☐ Frictions notées et affichées   ☐ Favicon   ☐ Accès depuis le bureau (dès le 7/12)   …
```

Les libellés lus par Gabriel (étapes, phase, textes de la page) nomment les choses en clair, sans
numéro de phase ou de tâche des plans (règle du chef `rules/parler-sans-numeros`) : un numéro
peut suivre entre parenthèses dans un texte technique, jamais seul. Données de test et migration :
les libellés du projet `vue-web` tels qu'ils sont dans la base (déjà réécrits par le chef).

- **Domaine** : `ProjectStep` = `ID` (choisi par l'appelant, unique dans le projet, même forme
  que les autres ids : `ParseID` ; un id déjà pris est une erreur nommée), `Title` (une ligne,
  requis), `Done`, rang (ajout = rang max + 1 dans la transaction, trous acceptés après un
  retrait ; cocher ou décocher ne change pas le rang). `Project.Steps` ; `ProgressDone`,
  `ProgressTotal`, `DoneText` et `Left` disparaissent de `Project` et de `ProjectPatch` ; fait et
  total se calculent sur `Steps`. Opérations : ajouter une étape (à la fin), la cocher, la
  décocher, la retirer ; chacune met à jour `updatedAt` du projet ; projet ou étape inconnus :
  erreur nommée. `RemoveProject` retire aussi les étapes du projet, dans la même transaction
  (`foreign_keys` n'est pas activé, `store.go:42` : sans ça, les étapes restent en base et
  reviennent si l'id est recréé). `Service.Import` et `Snapshot` portent les étapes (validation :
  ids en double, titres vides ; `ReadExport` ne lit pas les projets) ; `Empty()`/`tableNames`
  comptent `project_steps` ; la sonde de changement (`watch`) voit les étapes ; messages de la CLI
  et compte de l'import à jour.
- **Base** : migration v4, après la v3 des frictions (#47, à fusionner avant de commencer), écrite
  en SQL comme les précédentes (le mécanisme `[]string` des migrations ne change pas ; le découpage
  se fait par une CTE récursive) : nouvelle table `project_steps`, clé `(project_id, id)`, rang ;
  les migrations publiées ne changent pas. Elle convertit les projets existants : fins de ligne
  (`\n`, `\r`, U+0085, U+2028, U+2029) remplacées par une espace, puis chaque morceau de `done_text`
  séparé par « ; » devient une étape faite, chaque morceau de `left_text` une étape à faire, dans
  l'ordre (les faites d'abord dans le rang, puis les restantes), espaces autour et point final
  retirés, morceaux vides ignorés (un texte vide donne zéro étape), ids `e1`, `e2`… ;
  `progress_done` et `progress_total` sont jetés (le compteur se recalcule ; pour `vue-web`, 6
  faites et 4 à faire, soit 6/10, essayé par le relecteur sur une base `:memory:` avec les vraies
  chaînes) ; puis elle retire les colonnes `progress_done`, `progress_total`, `done_text`,
  `left_text`. Test : une base de la version précédente avec le projet `vue-web` réel (libellés et
  casse de la base, « base locale … », pas ceux du croquis) passe sans perte de libellé. Après le
  déploiement, le chef ajuste les étapes par la CLI (un morceau peut en contenir deux, comme « …
  dans la page. Puis écrire depuis la page »).
- **CLI** : `chef-board project step add <projet> <étape> --title … [--done]`,
  `project step done <projet> <étape>`, `project step undo <projet> <étape>`,
  `project step rm <projet> <étape>`. `project set` refuse `--progress`, `--done-text` et
  `--left` avec un message dédié (« --progress retirée : utilise project step … »). `list
  projects` calcule fait/total sur les étapes ; `get projects <id>` montre les étapes ; `--json`
  sort `steps` comme l'API, sans `progressDone`, `progressTotal`, `doneText` ni `left`. Usage,
  README.
- **API** : chaque projet porte `steps` (`[{id, title, done}]`, `[]` et jamais `null`, dans
  l'ordre du rang) ; plus de `progressDone`, `progressTotal`, `doneText`, `left`.
- **Page** : la barre et « 6/10 » se calculent sur les étapes (rien si aucune étape) ; le dépli
  montre les étapes faites (✓) puis celles qui restent (☐), chacune dans l'ordre du rang ; les
  liens y restent cliquables (`linkified`, comme « fait » et « reste » aujourd'hui,
  `index.html:1337`, au nom de la visibilité ; jamais de lien dans un `summary`) ; « Ensuite »
  reste visible. Tests node d'abord, captures clair et sombre à 1400 et 400 px.
- Tests Go d'abord (domaine, base temporaire, migration, bout en bout de la CLI, API) ; CHANGELOG.
- Déploiement : même ordre que les migrations précédentes (`chef-board list chef` puis
  redémarrage), sur l'accord permanent de Gabriel ; puis PR dotfiles qui met à jour `chef.md`
  (`project step add|done|undo|rm`, plus de `--progress`, `--done-text` ni `--left`), comme pour
  les frictions : sans elle, le chef appelle des options refusées.

### Tâche 2.12 : serveur sans Caddy

Décision de Gabriel (04/12 au soir, c'était son idée du matin ; `later/vue-web-sans-caddy`, relayée
par le chef ; design arrêté, ne pas le redemander). Pas urgent (Gabriel) : juste avant l'accès
depuis le bureau (Tâche 2.9), qui en dépend (écoute directe sur le port NATé). `claude-chef-ui`
écoute directement sur un port TCP, sert lui-même en TLS auto-signé et vérifie lui-même le mot de
passe ; Caddy, le socket Unix et leurs unités disparaissent. Pourquoi : un processus et un service
en moins, un seul binaire, le même à la maison et au bureau. Pas moins sûr : `127.0.0.1:8743` est
déjà joignable par tout compte local, et seul le mot de passe le protège. Accès depuis le tailnet :
`tailscale serve --https=443 https+insecure://localhost:8743` (certificat ts.net), en place
depuis dotfiles#19 (fusionnée le 04/12 à 22 h 33). Une PR de code ici (branche `sans-caddy`),
puis une PR dotfiles que Gabriel fusionne.

- **Écoute** : option `-listen` (défaut `127.0.0.1:8743`) ; au bureau, l'adresse du port NATé.
  `-socket` disparaît. L'URL de la maison ne change pas : `https://localhost:8743`. HTTP/2 gardé
  (Caddy le sert aujourd'hui ; en HTTP/1.1, la limite de 6 connexions par hôte bloquerait les flux
  SSE à plusieurs onglets) : `NextProtos` contient `h2` et `http/1.1` (ce dernier pour l'upgrade
  WebSocket) ; test : `curl -sk -o /dev/null -w '%{http_version}'` répond `2`.
- **TLS** : certificat auto-signé (ECDSA P-256 ; `IsCA=false`, `ExtKeyUsageServerAuth`, sinon
  Firefox répond « CA used as end-entity » ; noms `localhost`, `127.0.0.1`, `::1` et le nom de la
  machine, plus l'hôte de `-listen` quand il n'est pas local), créé au premier démarrage sous
  `$XDG_STATE_HOME/claude-chef-ui/tls/` (clé en 0600, dossier en 0700), puis réutilisé, pour que
  l'exception acceptée une fois par le navigateur tienne d'un redémarrage à l'autre ; validité de
  825 jours au plus (durée prudente pour un certificat accepté à la main), régénéré s'il manque, est
  illisible, si sa liste de noms change ou s'il expire dans moins de 30 jours (vérifié au démarrage
  et une fois par jour, le serveur rechargeant le certificat sans redémarrer : `GetCertificate`)
  (journalisé ; une nouvelle exception à accepter, à dire à Gabriel). Le certificat de Caddy
  disparaît : Gabriel accepte une exception une fois, à dire dans la ligne pour lui au déploiement.
- **Mot de passe** : basic auth, utilisateur `gabriel`, hash bcrypt pris dans l'environnement comme
  aujourd'hui pour Caddy (`CLAUDE_CHEF_UI_HASH`, format `$2…$`, coût 14) : **le mot de passe actuel
  reste le même**. Le serveur refuse de démarrer sans hash valide (message clair). Comparaison en
  temps constant (`subtle.ConstantTimeCompare` pour l'utilisateur, `bcrypt.CompareHashAndPassword`
  pour le mot de passe) ; nouvelle dépendance `golang.org/x/crypto` (bcrypt), à noter dans
  `CLAUDE.md`. Au coût 14, un bcrypt est coûteux (durée à mesurer dans la PR) : le serveur
  **garde** en mémoire l'empreinte du dernier couple accepté (HMAC-SHA-256 avec une clé aléatoire
  tirée au démarrage), comparée en temps constant, et ne fait qu'un bcrypt à la fois (une rafale
  de requêtes parallèles ne lance pas N calculs). Le blocage se revérifie une fois le verrou pris
  (une rafale de mauvais mots de passe en file derrière le verrou ne fait pas N bcrypt avant
  d'atteindre le seuil) ; test de ce cas.
- **Limite des essais** : globale, pas par adresse (derrière `tailscale serve`, tout arrive de
  `127.0.0.1`, et les en-têtes `X-Forwarded-*` ne sont pas fiables sur une adresse joignable par
  tout compte local). Seuls comptent les vrais échecs : une requête sans en-tête `Authorization`
  (le navigateur en envoie une à chaque nouvelle origine, le `curl` de vérification aussi) répond
  401 sans compter. Au-delà de N échecs par minute (réglage, défaut 10), réponse 429 avec
  `Retry-After` jusqu'à la fin de la fenêtre, sans calcul bcrypt ; une requête qui correspond à
  l'empreinte du couple accepté passe même pendant un blocage (la page déjà ouverte de Gabriel,
  ses flux et son terminal ne sont pas coupés). Un compte local qui inonde ne bloque donc qu'une
  nouvelle connexion de Gabriel, une minute : accepté, journalisé.
- **Journaux d'accès** : une ligne `slog` par requête (méthode, chemin, statut, durée, adresse,
  hôte), et une ligne à l'ouverture des flux longs (SSE, WebSocket), dont la ligne de fin n'arrive
  qu'à la fermeture ; les échecs de mot de passe et les 429 à part ; jamais l'en-tête
  `Authorization`. `Tailscale-User-Login`, ajouté par `serve`, peut être journalisé comme
  indicatif, jamais pris pour une preuve (falsifiable en local).
- **Derrière `tailscale serve`** (mesuré par `chef-ui-tailscale`) : `serve` transmet l'en-tête
  `Host` d'origine (`<machine>.<tailnet>.ts.net`) et les flux SSE passent. Le serveur n'impose donc
  pas l'hôte `localhost` ; le contrôle d'`Origin` actuel (`guard`, même hôte que `Host`) reste
  valable. Test : `Host` ts.net et `Origin` du même hôte, 401 sans mot de passe, la page avec. CSP
  et en-têtes de sécurité actuels inchangés (`connect-src 'self'` suit l'origine de la page) ; pas
  de délai d'écriture global (`WriteTimeout`), `Flush` conservé. Si le terminal dans la page est
  déjà là (l'ordre de Gabriel le place avant), son WebSocket est testé à travers l'authentification
  et le contrôle d'`Origin`, puis essayé pour de vrai par `tailscale serve` (la mesure n'a couvert
  que les SSE ; le terminal donne un shell) ; sinon, ces tests passent à la tâche du terminal.
- **Tests d'abord** : 401 sans mot de passe ou avec un mauvais (et `WWW-Authenticate`), page avec
  le bon, utilisateur faux refusé, requêtes sans `Authorization` non comptées, 429 après N échecs
  puis retour, couple accepté qui passe pendant un blocage, un seul bcrypt à la fois, démarrage
  refusé sans hash, certificat créé, réutilisé puis renouvelé, Host ts.net + Origin, SSE et
  WebSocket à travers l'authentification, HTTP/2. CHANGELOG, README (lancement, options, variable
  d'environnement). À mettre à jour aussi : les paragraphes « Captures » (serveur de test en
  `-listen` avec un hash de test, chromium `--ignore-certificate-errors`) et « Redéploiement »
  (plus de socket) du Handoff.
- **Déploiement** (sur l'accord permanent de Gabriel), **sans gel des redéploiements** : `-socket`
  reste accepté une version de plus (le serveur écoute alors sur le socket comme aujourd'hui, sans
  TLS ni mot de passe, Caddy devant ; journalisé comme déprécié) ; `-listen` et `-socket` ensemble
  sont refusés. La PR de code se fusionne et se redéploie localement comme les autres ; la version
  suivante retire `-socket` (PR à part, après l'application de la PR dotfiles). Ordre : PR de code
  fusionnée, tag de la version mineure suivante (accord du chef), puis PR dotfiles qui :
  - **arrête Caddy dans le script `after`, juste avant de redémarrer `claude-chef-ui`** (après le
    `go install`, pour que la page ne soit pas coupée pendant la compilation) : `.chezmoiremove`
    passe avant les scripts `after` et l'unité n'existe plus sur le disque, mais elle reste chargée
    jusqu'au `daemon-reload`. Donc `systemctl --user stop claude-chef-ui-caddy.service 2>/dev/null
    || true`, `rm -f` du lien `default.target.wants/claude-chef-ui-caddy.service`, puis
    `daemon-reload` (un `disable --now` échouerait sur l'unité absente et `set -eu` arrêterait le
    script avant le redémarrage, Caddy tenant encore le port 8743). Ces lignes ne coûtent rien sur
    une machine neuve (`chezmoi init --apply`, portable) ; la PR qui retire `-socket` les supprime ;
  - **réduit `enable` et `restart` à `claude-chef-ui.service` seul** (le script finit aujourd'hui
    par `enable` puis `restart` des deux unités : une fois l'unité Caddy retirée, `enable`
    échouerait, `set -eu` arrêterait le script avant le redémarrage et la page resterait coupée) ;
  - retire le Caddyfile de claude-chef-ui et l'unité `claude-chef-ui-caddy`, et les supprime aussi
    du disque (`.chezmoiremove` : retirer un fichier de la source chezmoi
    ne le supprime pas de la cible), avec l'ancien `caddy.env` (secret) ; Caddy lui-même reste (il
    sert encore `claude-proxy`) ;
  - change l'unité `claude-chef-ui` (`-listen`, `EnvironmentFile` du hash ; `caddy.env`, lu
    seulement par `claude-chef-ui-caddy` (ni `claude-proxy` ni le service `tailscale serve` de
    dotfiles#19, fusionnée le 04/12 à 22 h 33, ne le lisent), renommé en gardant le même secret) et
    monte la version ;
  - dans `run_onchange_after_claude-chef-ui.sh.tmpl`, retire les deux `include` qui ne se rendraient
    plus (Caddyfile, `claude-chef-ui-caddy.service`), et `lookPath "caddy"` et
    `command -v caddy … || exit 0`, devenus inutiles (Caddy reste installé pour `claude-proxy`, mais
    ce script n'en dépend plus) ; la ligne du secret hache `.secrets/encrypted_claude_chef_ui_hash`,
    pas `caddy.env` : rien à y changer ;
  - le service `tailscale serve` (dotfiles#19) vise déjà `https+insecure://localhost:8743` : rien
    à y changer.
  Gabriel fusionne, puis, dans la session qui a son accord, un `chezmoi apply` **complet** après
  un `chezmoi diff` (ou `chezmoi status`) qui ne montre que cette PR : avec des cibles, chezmoi ne
  lance ni les scripts ni `.chezmoiremove`. Vérification sans
  connaître le mot de passe : `version=` dans le journal (le serveur refuse de démarrer sans hash
  valide, donc le hash a été lu) ; `ss -ltnp 'sport = :8743'` montre `claude-chef-ui` et pas
  Caddy ; l'émetteur du certificat est l'auto-signé du serveur, pas « Caddy Local Authority » ;
  `systemctl --user is-enabled claude-chef-ui-caddy` ne le donne plus ; `curl -sk
  https://localhost:8743/` et `curl -sk https://<machine>.ts.net/` répondent 401 ; HTTP/2. Le
  contenu de la page se vérifie sur un serveur de test avec un hash de test. La ligne pour Gabriel
  dit que seul son passage sur la page prouve le vrai mot de passe, et qu'il accepte une fois
  l'exception du certificat. Le hash actuel est au format bcrypt brut (`$2a$`, vérifié le 04/12 sur
  les quatre premiers caractères) : pas de décodage base64.

## Retouches après la 2.7

Après la 2.7, par petites PR (la priorité de Gabriel est la page fonctionnelle avec le tableau
migré ; ces points attendent jusque-là) :

- ~~**En premier** : date du mot du chef~~ : #33.
- **Ressources repliées** (Gabriel, 04/12 après la bascule) : « Ressources » devient un repli
  « Ressources (N) », comme consignes et notes : #35. Corrigé par Gabriel (04/12, captures) :
  il voulait la vue compacte de l'artifact, pas un bloc replié. « Ressources exclusives »
  toujours visible au-dessus de « Plus tard », une ligne par ressource (nom, pastille), la file
  et la note dépliées au clic sur la ligne : #41.
- **« Plus tard » trop long** (Gabriel, 04/12) : il poussait les ressources en bas. Ressources
  au-dessus de « Plus tard », chaque groupe replié par défaut (« liseuses (4) »), ses entrées
  datées visibles dans tous les cas : #36. Puis Gabriel : replié, seulement les entrées dont
  l'échéance est atteinte (aujourd'hui ou avant, jour de Paris) : #40.
- ~~**« Plus tard » non groupé**~~ : les données, pas la page ; le chef a posé un `project` sur les
  20 entrées.
- ~~**2.0d**~~ : #38.
- **Après la 2.10b** (demandes de Gabriel du 04/12 au soir, `later/vue-web-frictions` et
  `later/vue-web-favicon`) : frictions notées dans la base par la CLI (toutes les sessions,
  Gabriel plus tard depuis la page) et affichées sur la page, à la place de FRICTIONS.md (ses 41
  lignes importées, puis le fichier supprimé) ; puis les étapes des projets (Tâche 2.11) ; puis un
  favicon pour la page, chacun dans sa PR. Frictions : #47 (base v3, `chef-board friction
  add|rm|import`, repli « Frictions » sur la page) ; après son déploiement, `chef-board friction
  import FRICTIONS.md --as chef`, puis supprimer le fichier.
  Étapes : #51, puis `project step set` (#53) ; favicon : #54 ; publiés en `v0.5.0` (#55,
  dotfiles#24).
- ~~**Demandes de Gabriel du 04/12 dans la nuit**~~ : sessions repliées sur mobile, bouton
  « Sessions (N) » des non terminées (#57) ; rappels du chef sous son mot (#58).
- ~~**Demandes de Gabriel du 05/12**~~ (décidées) : « N sessions » de l'en-tête compte les mêmes
  sessions que le bouton, les non terminées (#62) ; jauge du quota de la semaine en 7 jours, repères
  par jour et « jour N/7 » (#63). Retour de Gabriel sur #63 vue en vrai (« on dirait que j'ai
  franchi une limite déjà » : le trait de la part écoulée au bout du remplissage) : #66 remplace le
  trait par une zone claire, la part permise jusqu'à la fin du jour en cours, derrière le
  remplissage ; en avance d'au moins un point, seul le dépassement est orange (les seuils 80 % et
  100 % restent prioritaires). Gabriel l'a vue en vrai : « bien mieux ». Ses deux mineurs
  (contraste de la zone en clair, avance de 0,2 %) sont dans #67.
- ~~**Demande de Gabriel du 05/12**~~ (décidée) : pastille du nombre de points ouverts sur le
  favicon (#67, `/favicon.svg?n=<N>`, 9+ au-delà de 9). Mineur laissé : à 16 px réels (écran 1x),
  « 9+ » est illisible et 1 à 9 se devinent ; un point rouge sans chiffre au-delà de 9 si Gabriel
  le veut (laissé, à rouvrir sur sa demande). #66 et #67 sont publiées en `v0.5.1` (#68, tag sur
  `7193787`, dotfiles#25, `chezmoi apply` fait).
- ~~Erreur de liste cachée quand les sessions sont repliées sur mobile~~ (relecture de #57) : #60.
- ~~Avant la première liste, l'en-tête compte les lignes du tableau comme orphelines~~ (relecture
  de #62) : #69, les compteurs de sessions n'apparaissent qu'après la première liste.
- ~~Jauge de la semaine, en sombre : repères de jour discrets sur la partie vide~~ (relecture de
  #63) : #71 (`--track`, piste à 16 % en sombre). À 80 % et plus, une avance même énorme ne se voit
  pas : l'alarme « presque épuisé » l'emporte (relecture de #66, choix assumé).
- ~~Rappels du chef : alignement et titre~~ (relecture de #58) : #72 (`<section>`, `<h2>`, même
  boîte que `.word`). Choix assumé : sans mot du chef, les rappels gardent le retrait de 15 px.
- ~~Tableaux Markdown : plafond, cellules en trop, nom de test trompeur~~ (relecture de #27) : #73
  (64 colonnes au plus, 5 000 cellules par message, budget sur tout `renderMarkdown` ; cellules en
  trop rendues une par une dans la dernière).
- ~~`summarize` : masquer `Authorization` et `Bearer` dans le détail d'un appel Bash~~ : #79, étendu
  par Gabriel à tous les outils, avec `redact.go` copié de `Crocmagnon/memo` (`redact`, avant la
  coupe du détail ; seules les entrées d'outils sont affichées, pas leurs résultats). Corrigé ici,
  à reporter dans memo : `Authorization` en JSON, entre guillemets ou en concaténation, jeton à la
  ligne suivante, `Bearer` avec `=`, `:` ou espace insécable, `Bearer` avant `clé=valeur`.
  Les textes d'entrée des outils sont masqués une fois décodés du JSON. Limites connues, best
  effort voulu par Gabriel : la coupe à 64 Kio avant le masquage peut laisser un début de jeton ;
  faux positifs (`token := os.Getenv(…)`, `jq '{key: .name}'`, `Bearer Authentication`, noms
  `owner/repo/…` pris pour du base64) ; `Cookie`, `--user u:p`, `-uuser:p` et `Authorization "Basic x"`
  à la manière de nginx non couverts ; clé nommant un secret dans un JSON d'entrée sans masquage
  de sa valeur (`{"password": "x y"}` ne masque que le premier mot). Sur-masquage assumé : la fin de
  ligne après un en-tête non guillemeté. Le décompte sur les vrais
  transcripts n'a pas été fait (extraction refusée par le mode auto).
- Bloc de code : le texte après les ``` d'une ligne d'ouverture (chaîne d'info, ou texte collé)
  n'est jamais affiché (fuzz du chef sur #73 : 26 messages ; antérieur à #73).
  Corrigé (carte `chef-petits-defauts`, 05/12) : le langage s'affiche, le texte collé devient la
  première ligne du bloc.
- Résumés d'outils vides (154 constatés : outils MCP à tableaux, `AskUserQuestion`). Corrigé (même PR).
- `a_https://x` devient un lien. Corrigé (même PR).
- Sous-agent relancé (`revivedAt` et `finished`) : constaté le 05/12 sur les deux `meta.json`
  relancés de la session `e037cf49` : leurs `jsonl` ont été écrits après `revivedAt` puis `finished`
  est revenu, donc « fini » est exact ; pas de défaut. Reste inconnu : un sous-agent relancé encore
  en cours avec un `finished` périmé (aucun exemple).
- Page à 400 px : `main { min-height: 85vh }` laisse un panneau vide sous un transcript court.
- Sous-agents en cours dans l'en-tête du transcript (comme la maquette v2).
- ~~Heures du transcript en heure de Paris~~ : #59 (`parisClock`, avec les secondes ; les tests
  JS tournent sous `TZ=America/New_York`).
- Contraste AA : `--faint` est à 3,8 et les pastilles claires à 4,1–4,3, pour du texte de 12 px.
- L'âge à côté de `now` vient de `updatedAt`, qui n'est posé que quand l'état de la ligne change :
  il peut dater un `now` plus récent.
- La carte doit appeler `repoAndWorktree` au lieu de recomposer « dépôt · worktree » elle-même.
- L'`aria-controls` de `#side-toggle` pointe vers son propre ancêtre (`#side`).
- La pastille du tableau (`#board-badge`) n'a pas d'intitulé accessible.
- `#title-cwd` est entièrement en mono (la carte, elle, met le dépôt en sans-serif).
- À 390 px, le bandeau d'erreur du tableau sort de la vue après défilement.
- `aria-expanded` manque sur « Voir les N autres » ; « Copié » n'est pas annoncé et ne revient
  jamais à « Copier ».
- Singulier pour 0 (« 0 fait aujourd'hui »).
- Le jour du mot du chef au-delà d'hier (« mar. 02/12 ») n'a pas l'année, comme « Jours
  précédents » (relecture de #33).
- Les compteurs du tableau comptent aussi les lignes hors de la vue agents.
- `boardOpen` (replis ouverts) n'est jamais purgé.
- `ParseTitle`/`ParseLine` ne refusent que `\n` et `\r` : U+0085, U+2028 et U+2029 passent dans
  un titre, un texte d'une ligne ou un auteur, et cassent la sortie « une ligne par entrée » de
  `list` (relecture de #47).
- Import des frictions (relecture de #47) : un `\r` isolé en milieu de ligne passe la regex
  (`frictions.go:18`), puis le domaine refuse tout l'import avec l'id de la friction, sans le
  numéro de ligne.
- `checkRequiredLine` (`service.go:653`) accepte un texte fait seulement d'espaces (`--text " "`,
  `\v`, espace insécable), comme `ParseTitle` : à corriger partout ou nulle part (relecture de
  #47). `project step set --title " "` l'accepte aussi (relecture de #53).
- `chef-board project step … -h` n'affiche pas d'aide (relecture de #53).
- `gofmt -l` signale `internal/adapters/cli/parse_test.go` (pas de fin de ligne finale) et un
  alignement dans `internal/domain/board/service_test.go` (#51) : `golangci-lint` ne lance pas
  `gofmt` ; l'ajouter aux formateurs de `.golangci.yml` (relecture de #53).
- Repli « Frictions » à 400 px : le jour et l'auteur restent à gauche et le texte n'a que la
  moitié de la largeur (43 frictions font environ 10 000 px) ; les passer au-dessus du texte sur
  écran étroit (relecture de #47).
- Outillage : le fuzz Go cale à 0 exéc/s avec la minimisation par défaut ; passer
  `-fuzzminimizetime 2s` (à noter dans `resource-limits.md` et les briefs).
- ~~`chef-board project set --progress +3/+7` est accepté (signe plus) ; il devrait être refusé
  (relecture de #39).~~ Caduque : `--progress` disparaît avec les étapes des projets (Tâche 2.11).
- L'import liste `projects` à la fois dans « Entrées par collection » et dans « Non versés »
  (relecture de #39).
- Carte de projet (relecture de #43) : un titre d'un seul mot très long laisse le marqueur ▸
  seul sur sa ligne (`index.html:462`) ; une phase longue sans espace gonfle la pastille sur
  6 lignes et décale la puce ● (`index.html:1307`, CSS l. 465) ; la pastille de phase reprend le
  bleu `chip run` des sessions « travaille », source de confusion. Non vérifié par la relecture :
  fuzz sous Firefox, clavier et lecteur d'écran sur le `summary`.

## Ordre de la suite

Ordre fixé par Gabriel le 04/12 au soir, après les étapes des projets, le favicon et les petits
défauts (la phase 2 se clôt par le serveur sans Caddy et le bureau, après la phase 3) :

- Écritures depuis la page (marquer vu, repousser, priorité, notes par conversation ;
  `later/vue-web-ecrire-depuis-page`).
- Phase 3 : terminal `claude attach` (PTY, WebSocket, xterm.js embarqué), avec l'essai de
  `/voice` à travers le terminal, à la maison puis au bureau.
- Serveur sans Caddy (Tâche 2.12), puis bureau (Tâche 2.9).

## Handoff

Sixième passation de la session `phase2-build` (05/12, vers 12 h 40 ; id précédent `819b7868`, qui
avait repris de `096c1ea8`). La suite reprend dans le même worktree
(`.claude/worktrees/phase2-build`, repartir de `origin/main`), sous le même nom (`phase2-build`,
ligne `sessions/phase2-build`), avec un nouvel id à poser sur la ligne : l'`id` court (8
caractères) de son entrée dans `claude agents --json` (même cwd). Le chef arrête cette session et
lance la suite (consigne `rules/handoffs`). Lancement (fish) :

```
cd ~/Projects/github.com/Crocmagnon/claude-chef-ui/.claude/worktrees/phase2-build; and claude -n phase2-build "Tu es la suite de phase2-build. Lis la section ## Handoff (« Sixième passation ») de docs/plans/2026-12-04-phase2-bascule.md (git fetch, repars de origin/main), docs/vision.md et le journal .superpowers/sdd/2026-12-04-phase2-bascule/progress.md, puis reprends les fils ouverts."
```

**But** : finir la phase 2 par petites PR. Vision : `docs/vision.md` (fusionné par #74 ; « la
visibilité est le maître mot », ordre des prochains chantiers) ; elle tranche les choix de
conception et l'ordre. Règle `rules/parler-sans-numeros` : ce que Gabriel lit (lignes « pour
Gabriel », points, étapes et phase d'un projet, textes de la page) nomme les choses en clair,
sans numéro de phase ou de tâche des plans ; un numéro peut suivre entre parenthèses dans un
texte technique, jamais seul.

**Façon de travailler** (inchangée) : une branche et une PR en brouillon par retouche (sous-agent
implémenteur pour les grosses, moi pour les petites), relecture indépendante (un sous-agent qui
n'a pas écrit le code, briefé avec le diff et le but, pas mes conclusions ; avec captures pour
l'affichage, fuzz différentiel contre `origin/main` pour le parsing), corrections en commits
séparés, CI verte, PR prête, puis `SendMessage` au chef avec URL, tête et verdict : il fait relire
à son tour et fusionne (squash). Ligne `chef-board session set phase2-build …` dans le même tour
que chaque message au chef. Points pour Gabriel : `chef-board point open phase2-build-<sujet> …`,
fermés par moi une fois répondus. Limites de ressources :
`.superpowers/sdd/2026-12-04-phase2-bascule/resource-limits.md` dans chaque brief (le dossier de
travail y est celui d'un job précédent : donner celui du job courant, `$CLAUDE_JOB_DIR/tmp`),
**un seul gros processus par scope** `systemd-run`. **CHANGELOG** : une seule section
`## Unreleased` ; ajouter l'entrée dessous s'il y en a déjà une (#71 en avait créé une seconde).

**Redéploiement** : accord permanent de Gabriel, redonné directement à `819b7868` le 05/12 vers
11 h 30 (« ok pour accord permanent », en réponse au point `phase2-build-deploy-accord-2`, qui
nommait les gestes). Il couvre : réinstaller et redémarrer `claude-chef-ui` en local, redémarrer
son Caddy, `chezmoi apply` des fichiers d'une PR dotfiles fusionnée. Jamais : fusionner une PR
dotfiles, committer directement sur `main`. Il ne vaut que pour les sessions à qui Gabriel l'a
donné lui-même : la suite de `phase2-build` le lui redemande une fois, directement dans sa session
(un point `approval`, puis sa réponse dans la session ; un accord relayé, même par cette passation,
ne compte pas). Ne pas l'étendre.

Procédure (avec socket, jusqu'au serveur sans Caddy, Tâche 2.12, qui la change) : prendre
`resources/chef-ui-local` (`chef-board resource set chef-ui-local --holder phase2-build`) ;
`GOBIN=$HOME/.local/bin mise exec go@1.27 -- go install ./cmd/claude-chef-ui ./cmd/chef-board`
depuis `origin/main` détaché ; **`chef-board list chef >/dev/null` puis `systemctl --user restart
claude-chef-ui` aussitôt, sans autre `chef-board` entre les deux** (un serveur ancien face à une
base migrée répond 502, et l'inverse aussi) ; `version=` dans `journalctl --user -u
claude-chef-ui` ; page servie par `curl -s --unix-socket /run/user/1000/claude-chef-ui/ui.sock
http://x/` et `/api/board` ; note de la ressource (`déployé : <sha> (…)`), libérer (`--holder
""`), ligne pour Gabriel au chef. D'autres sessions déploient aussi (`sf-state` pour la base v5) :
toujours prendre la ressource, et regarder qui la tient avant.

En service à la passation : `9a5d003` (#73 ; contient aussi #76, `chef-board tokens` ;
`version=v0.5.2-0.20261205113404-9a5d00374ab7`), base v4. **Version épinglée dans dotfiles :
`v0.5.1`** (#68, tag sur `7193787`, dotfiles#25, `chezmoi apply` fait le 05/12 : binaires v0.5.1,
`chezmoi status` vide), qui lit la base v4. **Piège à venir** : #77 (`sf-state`, base v5) attendait
ce redéploiement ; à la passation, il est ouvert et en conflit avec `main` (à `sf-state` de le
rebaser). Une fois la base en v5, la `v0.5.1` épinglée la refuse (`tooNew`, `schema.go`). Le script
`run_onchange_after_claude-chef-ui.sh.tmpl` repart dès que son hash change (tout changement de
dotfiles qui le touche) : il réinstallerait la `v0.5.1`, `chef-board list chef` refuserait la
base, `set -eu` arrêterait le script avant le redémarrage, et l'ancien `chef-board` casserait
aussitôt pour toutes les sessions, chef compris ; le serveur tomberait à son prochain redémarrage
(voir `notes/chezmoi-apply-piege` et `later/vue-web-version-dotfiles`). Il faut donc, après #77 : PR de version `v0.5.2` (CHANGELOG), tag
annoté sur le commit de fusion (vérifier `proxy.golang.org`), PR dotfiles qui monte
`claudeChefUi.version` (point `pr` pour Gabriel, qui fusionne), puis `chezmoi apply`. Qui s'en
charge (`sf-state` ou `phase2-build`) : à proposer au chef. Réparation si le piège tombe : `go install`
des deux binaires depuis `main` (procédure ci-dessus), puis redémarrage. Entrées sous `## Unreleased`
à la passation : #69, #71, #72, #73, #76 (et #77 quand il sera fusionné).

**Fils ouverts**, dans l'ordre (ordre de `docs/vision.md`) :

1. **Petits défauts** de « Retouches après la 2.7 » : le suivant est `summarize` (masquer
   `Authorization` et `Bearer` dans le détail d'un appel Bash ; consigne du chef : la suite le
   commence, pas cette session). Puis, au choix d'après la vision : description d'un sous-agent
   comme résumé de son rapport (`<session>/subagents/agent-<id>.meta.json`, champ `description`,
   proposée au chef), texte après les ``` d'ouverture, résumés d'outils vides, etc.
2. **`v0.5.2`** après #77 (voir Redéploiement) : à proposer au chef, qui décide qui s'en charge.
3. **Écrire depuis la page** (`later/vue-web-ecrire-depuis-page` ; première utilisation : le backlog
   par projet, `docs/plans/2026-12-05-backlog.md`).
4. **Terminal des sessions dans la page** (phase 3).
5. **Serveur sans Caddy** (Tâche 2.12, `later/vue-web-sans-caddy`) : une PR de code, puis la PR
   dotfiles (Gabriel fusionne).
6. **Bureau** (2.9, à partir du 07/12, section « Tâche 2.9 ») : sur la décision et la date de
   Gabriel ; attend le serveur sans Caddy pour le port NATé (pas pour un tunnel SSH).
7. Ménage : 6 worktrees `agent-*` de PR fusionnées avec des fichiers non suivis (a064d7f8,
   a2914fb4, a601f5fa, a6bdd085, aa329c00, abe22bfd) : regarder ces fichiers avant de proposer quoi
   que ce soit à Gabriel. `/tmp/rev-chefui` n'est pas à `phase2-build`.

Fait pendant la session `819b7868` (05/12, matin) : accord de déploiement redonné ; #66 redéployée ;
#67 (pastille de points sur le favicon, avec les deux mineurs de #66) ; #68 et dotfiles#25
(`v0.5.1`, tag, `chezmoi apply`) ; #69 (en-tête sans compte avant la liste) ; #71 (repères de jour
en sombre) ; #72 (rappels du chef alignés, `<h2>`) ; #73 (plafond des tableaux Markdown,
reproducteur OOM, budget par message après relecture) ; tous fusionnés et déployés.
#74, #75, #76 et #77 sont d'autres sessions. Sessions précédentes : voir le journal SDD.

**Pinailles laissées de côté** (relectures du 04/12, à ne pas rouvrir sans raison) : nom d'un
message entre sessions coupé à 45 % même avec de la place (#38) ; espace insécable dans une URL du
résumé (Go `\s` ASCII contre JS) (#38) ; URL de « Ensuite » non cliquable dans une carte de projet
dépliable, pour ne pas mettre de lien dans un `summary` (#43) ; dans la migration v4 (#51), un
projet v3 avec un avancement mais des textes vides perd son compteur, le découpage sur « ; » coupe
dans une URL et un morceau fait d'une espace insécable donne une étape invisible : sans effet sur
la vraie base, la migration ne resservira pas. Du 05/12 : un code en ligne à cheval sur deux
cellules en trop d'un tableau n'est plus du code (cohérent avec GFM, #73).

**Captures** : chromium headless ne finit pas avec `--virtual-time-budget` (flux SSE) ; utiliser
`--timeout=5000` et `--ignore-certificate-errors` (certificat auto-signé), un serveur de test
(`XDG_STATE_HOME=<dossier>/state CLAUDE_CHEF_UI_HASH=<hash bcrypt de test> claude-chef-ui -listen
127.0.0.1:<port libre> -db <base>`, ouvert sur `https://<utilisateur>:<mot de passe de test>@127.0.0.1:<port>/`
ou avec un hash de `caddy hash-password`), une base remplie par `chef-board -db` (dossier de la
base en 0700), et
`--blink-settings=preferredColorScheme=0` pour le sombre. Quotas : `XDG_STATE_HOME=<dossier>/state`
avec `<dossier>/state/claude-usage/rate-limits.json` (`written_at`, `rate_limits.five_hour` et
`seven_day` avec `used_percentage` et `resets_at` en secondes epoch). Le serveur relit la base en
différé : attendre une seconde après un `chef set` avant la capture. Recadrer avec PIL (Python).
Ne jamais `pkill -f` un motif présent dans sa propre ligne de commande.

**Ne pas refaire** : redemander le design des étapes, des frictions ou du serveur sans Caddy
(arrêtés) ; le relevé des notes du harnais (comptes dans #38) ; la lecture de l'artifact gelé ;
l'enquête sur l'OOM de 18:58.

Le journal SDD (`.superpowers/sdd/2026-12-04-phase2-bascule/progress.md`) a l'historique.
`.superpowers/` est ignoré par git et n'existe que dans ce worktree : ne pas le supprimer sans
copier le dossier SDD.
