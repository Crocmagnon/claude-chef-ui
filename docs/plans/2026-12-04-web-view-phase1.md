# Vue web locale des sessions, phase 1 (lecture) : plan d'implémentation

> **Pour les agents qui l'exécutent :** sous-skill requis : `superpowers:subagent-driven-development`
> (recommandé) ou `superpowers:executing-plans`, tâche par tâche. Les étapes se cochent (`- [ ]`).

État : plan du 04/12 (session web-view-plan), relu par un sous-agent indépendant (corrections
reprises), **approuvé par Gabriel le 04/12**. Cette copie, dans `claude-chef-ui`, est désormais la source (celle de `chef-board/docs/plans/` n'est plus qu'un renvoi).

**But :** un serveur Go local qui liste les sessions de la vue agents et montre leur transcript en
direct, servi derrière Caddy (TLS, `basic_auth`) sur `https://localhost:8743`, déployé à la maison
par chezmoi.

**Architecture :** un binaire `claude-chef-ui` lit `claude agents --json --all` et suit les
transcripts `.jsonl` ; il sert une page sans build (embarquée par `embed`) et une API (JSON pour la
liste, SSE pour le transcript) sur un socket Unix en mode 600. Caddy, lancé par le même utilisateur,
s'y branche et porte TLS et authentification. Rien ne répond aux sessions dans cette phase : le
terminal `claude attach` est la phase 2, les données du chef la phase 3 (passée avant la 2, voir
« Après la phase 1 ») ; le tableau de bord reste l'artifact.

**Technique :** Go 1.27 (bibliothèque standard seulement), HTML/CSS/JS sans dépendance, Caddy 2.11
(paquet Arch, déjà installé par arch-config), systemd utilisateur, chezmoi.

**Spec :** `docs/plans/2026-12-04-web-view-study.md` du dépôt local `chef-board` (non publié ;
voie B, choix de Gabriel, résultats de la phase 0). Prototype de référence, **pas à copier tel
quel** : `docs/plans/2026-12-04-web-view-phase0/main.go`, au même endroit.

## Décisions de Gabriel (04/12)

- **Plan approuvé.**
- **Dépôt** : `Crocmagnon/claude-chef-ui`, **public**, créé le 04/12 (vide ; la branche `main`
  naît au premier push de la tâche 1.1). Le binaire porte le même nom.
- **Revue des PR** : Gabriel ne relit pas les PR du dépôt (mêmes règles que reader-hub). Une PR
  de code est fusionnée (squash) par le chef une fois la revue indépendante passée et la CI
  verte ; une PR de doc ou de plan, après revue indépendante. La session qui l'ouvre envoie au
  chef l'URL, le verdict de la revue et ce qui a été vraiment vérifié.

## Contraintes globales

- Dépôt `github.com/Crocmagnon/claude-chef-ui`, branche par défaut `main` ; module Go du même nom ;
  `go 1.27` dans `go.mod`.
- Gabarit Go de Gabriel : `cmd/claude-chef-ui/` (configuration, câblage), `internal/domain/` (types
  et ports, n'importe aucun adaptateur), `internal/adapters/` (`claudecli`, `transcripts`,
  `httpui`, `usagefile` ; ils ne s'importent pas entre eux). Les ports ne prennent et ne rendent
  que des types du domaine ou des valeurs simples.
- **Aucune dépendance hors bibliothèque standard** en phase 1 (`coder/websocket` et `creack/pty`
  arrivent en phase 2).
- **Aucune ressource externe dans la page** (pas de CDN, pas de police distante) : tout est
  embarqué dans le binaire.
- Le serveur n'écoute **que** sur un socket Unix, mode `0600`, dans un dossier `0700`. Aucune
  option TCP.
- Toute requête dont l'en-tête `Origin` est présent et dont l'hôte (`url.Parse(origin).Host`)
  diffère de `Host` est refusée en 403 ; `Origin: null` aussi. Pas de CORS.
- Toutes les réponses portent : `Content-Security-Policy: default-src 'none'; script-src 'self'
  'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; img-src 'self';
  frame-ancestors 'none'; base-uri 'none'`, `X-Frame-Options: DENY`, `Cache-Control: no-store`,
  `Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff`. La page donnera un shell en
  phase 2 : ces en-têtes arrivent dès maintenant.
- Le texte des transcripts s'affiche **comme du texte** (`textContent`), jamais comme du HTML.
- Caddy : `bind 127.0.0.1`, port **8743**, site `https://localhost:8743`, `tls internal`,
  `skip_install_trust`, `basic_auth` (utilisateur `gabriel`, hash bcrypt fourni par
  l'environnement), journal d'accès.
- Le mot de passe n'apparaît jamais dans une commande lancée par une session Claude (il
  finirait dans le transcript) : les vérifications authentifiées sont faites par Gabriel.
- Textes de la page en français. Logs par `log/slog` (texte) sur stderr, lus par journald.
- Apparence : la page suit le thème du système (clair ou sombre par `prefers-color-scheme`), forme
  un ensemble harmonieux, et en phase 2 le terminal suit le même mode que la page. Police à chasse
  fixe : `font-family: "Codelia", monospace;`, Codelia par son nom seulement (police sous licence,
  jamais distribuée : ni fichier, ni `@font-face`, ni lien) ; la mise en page ne dépend pas de ses
  métriques, car le Firefox de Gabriel peut la masquer (protection contre l'empreinte).
- Commandes de vérification : `mise run lint` (`go vet` + `golangci-lint`) et `mise run test`
  (`go test -race ./...`, `CGO_ENABLED=1`, sans `-count=1` ; lance d'abord `mise run test-js`,
  le test node de la page).
- Chaque changement visible ajoute une entrée à `CHANGELOG.md` ; versions par tag `vX.Y.Z`.
- Faits mesurés : le jsonl s'écrit environ 0,2 s après chaque bloc (phase 0) ; `claude agents
  --json --all` (Claude Code 2.1.336) rend une liste d'objets `id` (8 caractères), `sessionId`,
  `name`, `cwd`, `kind` (`background` vu ; `interactive` documenté, pas vu), `state` (`working`,
  `done` vus), `startedAt` (ms epoch), et pour les sessions vivantes seulement `pid`, `status`
  (`busy`, `idle` vus ; `waiting` documenté, pas vu), `waitingFor`.

## Points à surveiller en relecture

Entrées que les tests nominaux ne couvrent pas et qui mordraient Gabriel, par probabilité :

1. **Transcript énorme** (17 transcripts locaux dépassent 5 Mo), à l'ouverture comme à la reprise
   après une nuit de veille : jamais plus de 300 événements anciens envoyés, et la page dit
   combien elle en a sautés. Tests : tâche 1.3, `TestFollowBacklogTruncates`,
   `TestFollowResumeCapsBacklog`.
2. **Reconnexion** (`claude-chef-ui` relancé par `chezmoi apply`, Caddy qui répond 502 entre-temps,
   portable en veille) : `EventSource` abandonne sur une réponse non 200, donc la page recrée
   elle-même le flux avec `?from=<dernier id>` ; le serveur reprend à cet octet sans doublon ni
   trou ; un `from` au-delà de la taille du fichier repart du début, précédé d'un `reset` qui vide
   l'affichage. Tests : tâche 1.3, `TestFollowResumesFromOffset`,
   `TestFollowOffsetPastEndResets` ; tâche 1.4, `TestTranscriptResumeParams`.
3. **Ligne en cours d'écriture** : une ligne sans `\n` final n'est émise qu'une fois complète.
   Test : tâche 1.3, `TestFollowWaitsForCompleteLine`.
4. **`claude` absent, en erreur ou lent** : `/api/sessions` répond 502 avec le message, la page
   l'affiche et réessaie ; délai maximal 10 s ; le journal ne dit l'échec qu'au changement d'état.
   Tests : tâche 1.2, `TestListCommandFails`, `TestListCommandTimesOut`.
5. **Contenu hostile dans un transcript** (HTML, `<script>`) ou identifiant forgé
   (`../`, chemin) : affiché comme texte, identifiant refusé en 400. Tests : tâche 1.1,
   `TestParseSessionIDRejects` ; tâche 1.4, `TestPageHasNoUnsafeSinks`, `TestTranscriptBadID`,
   `TestSecurityHeaders`.

---

## Découpage

Une tâche = une PR dans `claude-chef-ui` (la 1.5 et une partie de la 1.6 : une PR dans le dépôt
chezmoi), relisible seule. Ordre : 1.1, puis 1.2 et 1.3 **en parallèle** (fichiers disjoints ;
seul `CHANGELOG.md` peut entrer en conflit, à rebaser), puis 1.4, puis 1.5, puis 1.7, puis 1.6 ;
la 1.7 et la 1.6 sortent ensemble en `v0.2.0`.

| Tâche | Livre | Vérifié par |
|---|---|---|
| 1.1 | Dépôt, outillage, types du domaine | tests du domaine, CI verte |
| 1.2 | Adaptateur `claudecli` (liste des sessions) | tests sur fixture et faux `claude` |
| 1.3 | Adaptateur `transcripts` (trouver, lire, suivre) | tests sur fichiers temporaires |
| 1.4 | Serveur HTTP, page, binaire, tag `v0.1.0` | tests `httptest`, essai local à la main |
| 1.5 | Déploiement chezmoi (binaire, Caddy, unités) | essai réel par Gabriel sur `https://localhost:8743` |
| 1.7 | Markdown dans le transcript, commentaire SSE initial | tests node et `httptest`, essai Firefox par Gabriel |
| 1.6 | Quotas 5 h et hebdo (pas Fable : aucune source), tag `v0.2.0` | tests sur fixture, comparaison avec `/usage` |

### Tâche 1.1 : dépôt, outillage, domaine

**Fichiers :**
- Créer : `go.mod`, `mise.toml`, `.golangci.yml`, `.github/workflows/ci.yml`, `README.md`,
  `CHANGELOG.md`, `CLAUDE.md`, `docs/plans/2026-12-04-web-view-phase1.md` (copie de ce plan)
- Créer : `internal/domain/sessions/session.go`, `internal/domain/sessions/transcript.go`
- Test : `internal/domain/sessions/session_test.go`

**Interfaces produites** (package `sessions`) :

```go
type SessionID string // UUID minuscule, 36 caractères
func ParseSessionID(s string) (SessionID, error)
type ShortID string   // 8 caractères hexadécimaux minuscules, ou vide (session interactive)
func ParseShortID(s string) (ShortID, error) // "" accepté

type Session struct {
	ID         SessionID
	ShortID    ShortID
	Name, Cwd  string
	Kind       string    // "background" | "interactive", tel que lu
	State      string    // "working", "done"…, tel que lu
	Status     string    // "busy" | "waiting" | "idle" | "" ; tel que lu
	WaitingFor string
	StartedAt  time.Time
}

// Live : la session tourne (Claude Code ne donne status qu'aux sessions vivantes).
// Seule définition de « vivante » : Sort et la page (champ JSON "live") s'en servent.
func (s Session) Live() bool { return s.Status != "" }

// Sort ordonne pour la page : vivantes d'abord (waiting, puis busy, puis idle, puis tout autre
// status), les autres ensuite ; à rang égal, StartedAt décroissant.
func Sort(s []Session)

type Lister interface {
	List(ctx context.Context) ([]Session, error)
}

type EventKind string // "user" | "assistant" | "tool" | "unknown" | "truncated" | "reset"
type Event struct {
	Kind    EventKind
	At      time.Time // zéro pour "truncated" et "reset"
	Text    string    // vide pour "unknown", "truncated", "reset"
	Skipped int       // seulement pour "truncated"
	Offset  int64     // octet qui suit la ligne ; 0 pour "truncated" et "reset" (pas d'id SSE)
}

type FollowOptions struct {
	From    int64 // octet de reprise ; 0 : depuis le début
	Backlog int   // nombre maximal d'événements déjà écrits envoyés à l'ouverture
}

var ErrNoTranscript = errors.New("transcript introuvable")

type Transcripts interface {
	// Follow émet les événements puis suit le fichier jusqu'à l'annulation de ctx ;
	// rend nil sur annulation, ErrNoTranscript sans rien émettre si le fichier n'existe pas,
	// l'erreur de emit si emit échoue.
	Follow(ctx context.Context, id SessionID, opt FollowOptions, emit func(Event) error) error
}
```

`State`, `Status` et `Kind` restent des chaînes lues telles quelles : les valeurs de Claude Code
ne sont pas documentées en entier, un type fermé casserait à la première nouvelle valeur.
`ShortID` est validé dès maintenant parce que la phase 2 le passera à `claude attach`.

- [x] **Étape 1 : cloner le dépôt** (créé le 04/12, vide) dans
  `~/Projects/github.com/Crocmagnon/claude-chef-ui`, branche de travail `phase-1-1-domain`.
- [x] **Étape 2 : outillage.** `mise.toml` : `go = "1.27"`, `golangci-lint` épinglé à une version
  compilée avec Go 1.27 ou plus, tâches `lint` (`go vet ./... && golangci-lint run`) et `test`
  (`go test -race ./...`, `CGO_ENABLED=1`). CI (`jdx/mise-action`) : `mise run lint` et
  `mise run test` sur `push` vers `main` et sur `pull_request`. `CLAUDE.md` : le gabarit Go, les commandes, le lien vers ce plan.
  `CHANGELOG.md` : section `## Unreleased`.
- [x] **Étape 3 : tests qui échouent.**
  - `TestParseSessionIDAccepts` : `"f7acde20-cdd1-43f0-8d22-9291ba19b6be"` passe.
  - `TestParseSessionIDRejects` : `""`, `"../etc/passwd"`, `"f7acde20"`,
    `"F7ACDE20-CDD1-43F0-8D22-9291BA19B6BE"`, `"f7acde20-cdd1-43f0-8d22-9291ba19b6be/x"`, `"*"`
    rendent une erreur.
  - `TestParseShortID` : `"f7acde20"` et `""` passent ; `"f7acde2"`, `"F7ACDE20"`, `"-h"`,
    `"f7acde20 x"` échouent.
  - `TestSort` : entrées `done` (récente), `idle`, `busy`, `waiting`, `done` (ancienne) → ordre
    `waiting, busy, idle, done récente, done ancienne`.
- [x] **Étape 4 :** `mise run test` → échec (symboles absents).
- [x] **Étape 5 : implémenter** `ParseSessionID` (`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`),
  `ParseShortID` (`^([0-9a-f]{8})?$`) et `Sort` (`slices.SortStableFunc`).
- [x] **Étape 6 :** `mise run lint` et `mise run test` → verts ; CI verte sur la PR.
- [x] **Étape 7 :** commit, PR en brouillon, prête après relecture.

### Tâche 1.2 : adaptateur `claudecli`

**Fichiers :**
- Créer : `internal/adapters/claudecli/agents.go`
- Test : `internal/adapters/claudecli/agents_test.go`, `internal/adapters/claudecli/testdata/agents.json`

**Interfaces :**
- Consomme : `sessions.Session`, `sessions.Lister`, `sessions.ParseSessionID`, `sessions.ParseShortID`.
- Produit :

```go
// New lit la liste par `<bin> agents --json --all`. Les appels à moins de ttl du précédent
// rendent le résultat en cache (une seule exécution à la fois). Délai maximal : timeout.
func New(bin string, ttl, timeout time.Duration) *Agents
func (a *Agents) List(ctx context.Context) ([]sessions.Session, error) // implémente sessions.Lister
```

Valeurs câblées par `cmd/` : `bin` = `claude` (cherché dans `PATH`), `ttl` = 2 s, `timeout` = 10 s.

- [x] **Étape 1 : fixture synthétique.** `testdata/agents.json` : 4 entrées écrites à la main sur
  le modèle de la sortie réelle (champs des contraintes globales) : une `done` sans `pid` ni
  `status`, une `busy`, une `idle`, une `waiting` avec `waitingFor`. Identifiants et chemins
  inventés, aucun nom réel.
- [x] **Étape 2 : tests qui échouent.** Le faux `claude` est un script shell écrit par le test dans
  `t.TempDir()` (il affiche la fixture, ou échoue, ou dort) et passé comme `bin`. Ces tests ne
  sont pas en `t.Parallel()` (écrire puis exécuter un script en parallèle peut donner `ETXTBSY`).
  - `TestListParsesFixture` : 4 sessions ; pour la `waiting`, `Status == "waiting"`,
    `WaitingFor` non vide, `StartedAt` égal à `time.UnixMilli(<startedAt de la fixture>)` ;
    pour la `done`, `Status == ""` et `Live() == false`.
  - `TestListSkipsBadIDs` : une entrée au `sessionId` invalide et une au `id` invalide sont
    ignorées (et journalisées), les autres restent.
  - `TestListCaches` : deux appels à moins de `ttl` → le script n'est exécuté qu'une fois (il
    incrémente un compteur dans un fichier).
  - `TestListSharedRunSurvivesCallerCancel` : deux appels simultanés, le contexte du premier
    annulé pendant l'exécution → le second reçoit la liste.
  - `TestListCommandFails` : script en code 1 avec `boom` sur stderr → erreur contenant `boom`.
  - `TestListCommandTimesOut` : script `exec sleep 5`, `timeout` 100 ms → erreur en moins d'1 s.
- [x] **Étape 3 :** `go test ./internal/adapters/claudecli/` → échec.
- [x] **Étape 4 : implémenter.** L'exécution partagée tourne sous
  `context.WithTimeout(context.WithoutCancel(ctx), timeout)` (un appelant qui part n'annule pas
  les autres) ; `cmd.WaitDelay` = 1 s (sinon un petit-fils qui garde stdout ouvert fait attendre
  au-delà du délai) ; stderr capturé (borné à 4 Kio) dans l'erreur ; décodage dans une struct
  privée aux étiquettes JSON ci-dessus ; cache protégé par un `sync.Mutex`. Une erreur n'est pas
  mise en cache. Journal au **changement d'état** seulement : `slog.Warn` au premier échec
  (commande, code, durée, stderr), `slog.Info` au retour à la normale.
- [x] **Étape 5 :** `mise run lint` et `mise run test` → verts.
- [x] **Étape 6 :** commit, PR.

### Tâche 1.3 : adaptateur `transcripts`

**Fichiers :**
- Créer : `internal/adapters/transcripts/find.go`, `parse.go`, `follow.go`
- Test : `find_test.go`, `parse_test.go`, `follow_test.go`, `testdata/transcript.jsonl`

**Interfaces :**
- Consomme : `sessions.SessionID`, `sessions.Event`, `sessions.FollowOptions`,
  `sessions.ErrNoTranscript`, `sessions.Transcripts`.
- Produit :

```go
// New cherche les transcripts sous projectsDir (~/.claude/projects en production) et relit
// la fin du fichier toutes les poll.
func New(projectsDir string, poll time.Duration) *Store
func (s *Store) Follow(ctx context.Context, id sessions.SessionID, opt sessions.FollowOptions,
	emit func(sessions.Event) error) error // implémente sessions.Transcripts

// parseLine rend ok=false pour une ligne qui ne s'affiche pas.
func parseLine(line []byte, offset int64) (ev sessions.Event, ok bool)
```

Valeurs câblées par `cmd/` : `poll` = 250 ms ; `Backlog` = 300 (passé par `httpui`).

Comportement de `Follow` :
- si `From` dépasse la taille du fichier : émettre `reset`, puis faire comme `From` = 0 ;
- à l'ouverture, lire de `From` jusqu'à la fin ; s'il y a plus de `Backlog` événements, émettre
  `truncated` (`Skipped` = le nombre sauté) puis les `Backlog` derniers ; sinon tous. La règle
  vaut aussi pour une reprise (`From` > 0) : après une nuit de veille, pas de rattrapage de
  dizaines de Mo ;
- ensuite, relire la fin toutes les `poll` ; une ligne incomplète reste en tampon.

Règles de `parseLine`, d'après les transcripts réels (2.1.336) :

| Ligne | Événement |
|---|---|
| `type` ≠ `user`/`assistant`/`attachment` (`system`, `api-request*`, `mode`, `custom-title`, `continued-in`…) | aucun |
| `attachment` `queued_command` d'origine `human` (message tapé pendant un tour, sans ligne `user`) | `user`, texte de `prompt` (chaîne ou blocs `text` non vides) ; sans texte : aucun ; `prompt` illisible ou `null` : `unknown` |
| `attachment` `queued_command` d'origine `task-notification` (forme courante d'une fin de tâche ou de sous-agent) | texte de `prompt` (chaîne ou blocs `text`) traité comme la ligne `user` `<task-notification>` : `tool`, résumé ou `— tâche terminée —` ; texte qui n'est pas une notification fermée : aucun ; pas de dédoublonnage (un agent repris renvoie la notification) |
| autre `attachment` (`queued_command` d'origine `peer`, fichiers…) | aucun |
| `user` avec `isMeta: true` ou `isVisibleInTranscriptOnly: true` | aucun |
| `user` avec `isCompactSummary: true` | `tool`, texte `— conversation compactée —` |
| `user` dont le texte commence par `<task-notification>` (fermée) | `tool`, texte de `<summary>` rogné, séquences d'échappement retirées (cherché avant `<note>`/`<result>`) ; sans `<summary>` ou vide : `— tâche terminée —` |
| `user` dont le texte commence par `<bash-input>` (fermée) | `command`, `! ` + commande (séquences d'échappement retirées) |
| `user` dont le texte commence par `<bash-stdout>` (fermée, avec `<bash-stderr>` éventuel) | `tool`, sortie puis erreurs (séquences d'échappement retirées) jointes par `\n`, parties vides omises ; les deux vides : aucun |
| `user` dont le texte commence par `<command-name>` (fermée) | `command`, `<command-name> <command-args>` (nom seul si args vides ; séquences d'échappement retirées) |
| `user` dont le texte commence par `<local-command-stdout>` (fermée) | `tool`, son texte rogné, séquences d'échappement retirées ; vide : aucun |
| `user` à balise inconnue (`<pasted_content …>`…), ou connue dont une balise (ouvrante ou fermante, y compris la seconde d'une paire : `<bash-stderr>`, `<command-args>`) manque | `user`, texte inchangé |
| `user`, `content` chaîne, ou blocs `text` (hors balises ci-dessus) | `user`, texte joint par `\n` |
| `user`, seulement des blocs `tool_result` | aucun |
| `assistant`, blocs `text` | `assistant`, texte |
| `assistant`, seulement des blocs `tool_use` | `tool`, `→ <name>` par bloc, joints par `\n` |
| `assistant`, `thinking` non vide avec `thinkingDisplay: "updates"` (le terminal l'affiche) | `assistant`, texte du bloc |
| `assistant`, autre `thinking` (vide, ou `thinkingDisplay` autre que `updates`) | aucun |
| blocs `text` vides | ignorés : une ligne qui n'a que du texte vide ne donne aucun événement ; texte vide + `tool_use` donne `tool` |
| `user`/`assistant` dont `message.content` ne se décode ni en chaîne ni en blocs, ou ligne JSON invalide | `unknown` |

Une ligne `assistant` qui mêle `text` et `tool_use` donne un seul événement `assistant` dont le
texte contient aussi les lignes `→ <name>`. `At` vient de `timestamp` (RFC 3339). Hors phase :
`continued-in` (une session qui continue dans un autre fichier) ; la page s'arrête simplement au
dernier événement du fichier.

- [x] **Étape 1 : fixture synthétique.** `testdata/transcript.jsonl` écrit à la main, une ligne
  par cas du tableau. Les lignes ignorées sont minimales (`{"type":"api-request-blob"}`) ; les
  autres ne gardent que `type`, `timestamp`, `isMeta`/`isCompactSummary`/`isVisibleInTranscriptOnly`
  et `message`, avec des textes neutres. **Aucune ligne copiée d'un vrai transcript** (prompt
  système, CLAUDE.md, `cwd`, branches, identifiants).
- [x] **Étape 2 : tests qui échouent.**
  - `TestFindTranscript` : `projectsDir/<a>/<id>.jsonl` trouvé ;
    `projectsDir/<a>/<id>/subagents/agent-x.jsonl` ignoré ; absent → `ErrNoTranscript` ; deux
    fichiers du même nom dans deux projets → le plus récemment modifié.
  - `TestParseLineCases` : un cas par ligne du tableau, sur la fixture.
  - `TestFollowBacklogTruncates` : fichier de 1000 lignes `user`, `Backlog` 300 → `truncated`
    avec `Skipped == 700`, puis 300 événements, le dernier d'`Offset` égal à la taille du fichier.
  - `TestFollowResumeCapsBacklog` : `From` = `Offset` du 10e événement d'un fichier de 1000 →
    `truncated` (`Skipped == 690`) puis 300 événements.
  - `TestFollowResumesFromOffset` : `From` = `Offset` du 10e événement d'un fichier de 20 → les
    événements 11 à 20, sans `truncated`.
  - `TestFollowOffsetPastEndResets` : `From` > taille du fichier → `reset`, puis comme `From` = 0.
  - `TestFollowEmitsAppendedLines` : après le backlog, une ligne ajoutée est émise en moins de
    `5*poll`.
  - `TestFollowWaitsForCompleteLine` : écrire une moitié de ligne sans `\n` → rien pendant
    `3*poll` ; écrire la fin → un seul événement, texte complet.
  - `TestFollowMissing` : pas de fichier → `ErrNoTranscript`, `emit` jamais appelé.
  - `TestFollowStopsOnCancel` : annuler `ctx` → `Follow` rend `nil` en moins de `2*poll`.
  - `TestFollowStopsOnEmitError` : `emit` rend une erreur → `Follow` la rend.
- [x] **Étape 3 :** `go test ./internal/adapters/transcripts/` → échec.
- [x] **Étape 4 : implémenter.** Recherche par `filepath.Glob(projectsDir/*/<id>.jsonl)` (jamais
  par calcul depuis `cwd`). Lecture par `bufio.Reader` (tampon 1 Mio), offset tenu à la main ;
  backlog en tampon circulaire. Suivi par relecture toutes les `poll` (pas d'inotify). Journal :
  `slog.Info` à l'ouverture et à la fermeture d'un suivi (session, offset, durée), `slog.Warn`
  une fois par suivi au premier événement `unknown` (avec le `type` de la ligne).
  Implémenté par `os.ReadDir` + `Stat` plutôt que `filepath.Glob` : les métacaractères de glob
  dans `projectsDir` restent sans effet (et le parcours suit les liens symboliques).
- [x] **Étape 5 :** `mise run lint` et `mise run test` → verts.
- [x] **Étape 6 :** commit, PR.

### Tâche 1.4 : serveur HTTP, page, binaire

**Fichiers :**
- Créer : `internal/adapters/httpui/server.go`, `internal/adapters/httpui/page/index.html`
- Créer : `cmd/claude-chef-ui/main.go`
- Test : `internal/adapters/httpui/server_test.go`

**Interfaces :**
- Consomme : `sessions.Lister`, `sessions.Transcripts`, `sessions.Sort`, `Session.Live`,
  `sessions.ParseSessionID`, `sessions.ErrNoTranscript`.
- Produit :

```go
func New(l sessions.Lister, t sessions.Transcripts, backlog int) http.Handler
```

Routes (toutes avec les en-têtes de sécurité et le contrôle d'`Origin` des contraintes globales) :

| Route | Réponse |
|---|---|
| `GET /` | la page (`text/html; charset=utf-8`) |
| `GET /api/sessions` | `200` JSON : `[{"sessionId","shortId","name","cwd","kind","state","status","waitingFor","startedAt","live"}]` triée par `Sort` (`startedAt` en RFC 3339) ; `502` + `{"error": "..."}` si `List` échoue |
| `GET /api/sessions/{id}/transcript[?from=N]` | `400` si `id` invalide ou si `from`/`Last-Event-ID` n'est pas un entier ≥ 0. Sinon `200 text/event-stream`, en-têtes écrits et vidés **avant** d'appeler `Follow` ; chaque événement : `id: <Offset>` (omis quand `Offset` vaut 0) puis `data: {"kind","at","text","skipped"}` ; commentaire `: ouvert` dès les en-têtes vidés (1.7), puis `: ping` toutes les 15 s. Sur `ErrNoTranscript` : un événement `{"kind":"missing"}` puis fin du flux |

Reprise : `from` en paramètre l'emporte sur l'en-tête `Last-Event-ID` ; sans les deux, `From` = 0.
`Backlog` vaut toujours `backlog`.

Le binaire : `claude-chef-ui -socket <chemin>` (obligatoire ; pas de valeur par défaut). Il crée le
socket (en retirant un socket périmé), le passe en `0600`, refuse de démarrer si le dossier
parent n'est pas en `0700`. `http.Server` avec `ReadHeaderTimeout` = 10 s et **sans**
`WriteTimeout` (il couperait les flux SSE) ; `BaseContext` rend un contexte annulé à la
réception de `SIGTERM`/`SIGINT`, avant `Shutdown` (5 s) : les flux SSE ouverts se ferment au lieu
de bloquer l'arrêt. `projectsDir` = `$HOME/.claude/projects`. Log au démarrage : version
(`debug.ReadBuildInfo`), socket, chemin de `claude`.

La page (un seul fichier, CSS et JS en ligne) :
- à gauche, la liste, rafraîchie toutes les 3 s : nom, `shortId`, statut, `waitingFor` en
  évidence, `cwd` avec `$HOME` remplacé par `~`, âge ; les sessions dont `live` est faux
  repliées sous « Terminées » ; en cas d'erreur, le message en tête et l'ancienne liste gardée ;
- à droite, le transcript de la session choisie par `EventSource` ; défilement automatique
  seulement si l'utilisateur est déjà en bas ; `truncated` s'affiche « N messages non affichés »
  (« N messages manqués pendant la coupure » après une reprise, depuis #6), `unknown`
  « (format inconnu) », `reset` vide l'affichage, `missing`
  « Pas encore de transcript. » puis nouvel essai toutes les 5 s ;
- reconnexion : sur `onerror` avec `readyState === EventSource.CLOSED`, ou sur fin de flux, la
  page ferme le flux et en ouvre un nouveau 2 s plus tard avec `?from=<dernier id reçu>` (sans
  `from` si aucun id) ; elle affiche « reconnexion… » entre-temps ;
- la session choisie est gardée dans le fragment d'URL (`#<sessionId>`), pour un rechargement ;
- tout le texte inséré par `textContent` ou `createTextNode`.

- [x] **Étape 1 : tests qui échouent** (faux `Lister` et faux `Transcripts` en mémoire).
  - `TestSessionsJSON` : deux sessions dans le désordre → JSON trié, champs ci-dessus, `live`.
  - `TestSessionsListerError` : `List` échoue → 502, corps JSON avec `error`.
  - `TestForeignOriginRefused` (`Host: localhost:8743`) : `Origin: https://evil.example` → 403 ;
    `Origin: https://evil.example.localhost:8743` → 403 ; `Origin: null` → 403 ;
    `Origin: https://localhost:8743` → 200 ; sans `Origin` → 200.
  - `TestSecurityHeaders` : `/`, `/api/sessions` et le flux portent les cinq en-têtes des
    contraintes globales, valeurs exactes.
  - `TestTranscriptSSE` : 3 événements → `200 text/event-stream`, trois blocs `id:`/`data:` ;
    un `truncated` n'a pas de ligne `id:`.
  - `TestTranscriptHeadersBeforeEvents` : faux `Transcripts` qui bloque sans rien émettre → le
    client reçoit `200` et `Content-Type: text/event-stream` avant toute donnée.
  - `TestTranscriptResumeParams` : `?from=42` → `From == 42` ; `Last-Event-ID: 42` → `From == 42` ;
    les deux (`from=7`, en-tête 42) → `From == 7` ; aucun → `From == 0` ; toujours `Backlog == 300` ;
    `?from=-1` et `?from=x` → 400.
  - `TestTranscriptBadID` : `/api/sessions/..%2F..%2Fx/transcript` → 400.
  - `TestTranscriptMissing` : `ErrNoTranscript` → 200, un événement `{"kind":"missing"}`, fin du flux.
  - `TestPageHasNoUnsafeSinks` : la page embarquée ne contient ni `innerHTML`, `outerHTML`,
    `insertAdjacentHTML`, `document.write`, `eval(`, `new Function`, ni `http://`/`https://`
    dans un `src` ou `href`.
- [x] **Étape 2 :** `go test ./internal/adapters/httpui/` → échec.
- [x] **Étape 3 : implémenter** `server.go` (`http.ServeMux` avec motifs Go 1.22, en-têtes et
  `Origin` en enveloppe), la page, `cmd/claude-chef-ui/main.go`.
- [x] **Étape 4 :** `mise run lint` et `mise run test` → verts.
- [x] **Étape 5 : essai local à la main**, sans Caddy :
  `mkdir -m 700 $XDG_RUNTIME_DIR/sw-try; go run ./cmd/claude-chef-ui -socket $XDG_RUNTIME_DIR/sw-try/ui.sock`,
  puis `curl --unix-socket $XDG_RUNTIME_DIR/sw-try/ui.sock http://localhost/api/sessions` (liste
  réelle), `curl -N --unix-socket … http://localhost/api/sessions/<sessionId vivant>/transcript`
  (flux qui avance pendant un tour), et `kill -TERM` du serveur pendant ce flux (arrêt en moins
  de 5 s, `curl` se termine). Noter le résultat dans la PR.
- [x] **Étape 6 :** entrée `CHANGELOG.md` `## v0.1.0`, commit, PR ; après fusion, tag `v0.1.0`
  sur `main` et `git push origin v0.1.0`. Fait le 04/12 : tag annoté sur `f5c006b`.

### Tâche 1.5 : déploiement par chezmoi (maison)

Dans le dépôt chezmoi (`~/.local/share/chezmoi`), sur une branche, par PR. Postes concernés :
desktops perso Arch seulement (même condition que `claude-proxy` : `not work`, `not headless`,
Arch). L'hôte du bureau attend l'essai avec Gabriel (à partir du 07/12) et sa décision de
conformité : hors de cette phase.

**Fichiers (source chezmoi) :**
- Créer : `.chezmoidata/claude-chef-ui.yaml` (`claudeChefUi.version: v0.1.0`).
- Créer : `run_onchange_after_claude-chef-ui.sh.tmpl`, même condition et même forme que
  `run_onchange_after_claude-proxy.sh.tmpl` : `GOBIN="$HOME/.local/bin" mise exec go@1.27 --
  go install github.com/Crocmagnon/claude-chef-ui/cmd/claude-chef-ui@{{ .claudeChefUi.version }}`
  (le `GOBIN` de mise dépend de la version de Go : l'unité ne doit pas en dépendre ; cache de
  modules global), puis `systemctl --user daemon-reload`, `enable` et `restart` des deux unités ;
  empreintes de la version, du Caddyfile et des unités en commentaire.
- Créer : `dot_config/systemd/user/claude-chef-ui.service` : `ExecStart=%h/.local/bin/claude-chef-ui
  -socket %t/claude-chef-ui/ui.sock`, `RuntimeDirectory=claude-chef-ui`,
  `RuntimeDirectoryMode=0700`, `Restart=on-failure` ; `[Install] WantedBy=default.target`.
- Créer : `dot_config/systemd/user/claude-chef-ui-caddy.service` : `After=` et `Wants=`
  `claude-chef-ui.service` (pas `Requires=` : voir l'essai réel ci-dessous),
  `EnvironmentFile=%h/.config/claude-chef-ui/caddy.env`,
  `Environment=CLAUDE_CHEF_UI_SOCKET=%t/claude-chef-ui/ui.sock`,
  `ExecStart=/usr/bin/caddy run --config %h/.config/caddy/claude-chef-ui.Caddyfile --adapter caddyfile`,
  `Restart=on-failure` ; `[Install] WantedBy=default.target`.
- Créer : `dot_config/caddy/claude-chef-ui.Caddyfile` (syntaxe validée par `caddy validate` 2.11.7) :

  ```
  {
  	admin off
  	auto_https disable_redirects
  	skip_install_trust
  	grace_period 2s
  }

  https://localhost:8743 {
  	bind 127.0.0.1
  	tls internal
  	log
  	basic_auth {
  		gabriel {env.CLAUDE_CHEF_UI_HASH}
  	}
  	reverse_proxy unix/{env.CLAUDE_CHEF_UI_SOCKET}
  }
  ```
- Créer : `dot_config/private_claude-chef-ui/private_caddy.env.tmpl`, contenu
  `CLAUDE_CHEF_UI_HASH={{ include ".secrets/encrypted_claude_chef_ui_hash" | trim }}` (git-crypt,
  comme la clé de Rotatrix). Le mot de passe lui-même n'est écrit nulle part : Gabriel le choisit
  et le garde dans Bitwarden.
- Modifier : `.chezmoiignore` : ajouter seulement `.config/systemd/user/claude-chef-ui*.service` et
  `.config/claude-chef-ui` au bloc des desktops perso Arch (`.config/caddy` y est déjà).

- [x] **Étape 1 :** Gabriel génère le hash (`caddy hash-password`, dans son terminal) et le dépose
  dans `.secrets/encrypted_claude_chef_ui_hash` ; la session ne voit pas le mot de passe.
- [x] **Étape 2 :** fichiers ci-dessus ; `chezmoi diff` ne montre que ces cibles.
- [x] **Étape 3 :** PR dans le dépôt chezmoi ; après fusion, `chezmoi apply` (par Gabriel ou avec
  son accord). Fait le 04/12 : dotfiles #8, apply par la session avec l'accord de Gabriel.
- [x] **Étape 4 : certificat.** `tls internal` émet un certificat de site qui vit 12 h : accepter
  une exception dans le navigateur serait à refaire deux fois par jour. Gabriel importe une fois
  l'autorité de Caddy (`~/.local/share/caddy/pki/authorities/local/root.crt`) dans son navigateur
  (Firefox : Paramètres → Certificats → Autorités → Importer, « identifier des sites web »).
- [x] **Étape 5 : vérification réelle**, notée dans la PR. Par la session :
  - `systemctl --user is-enabled claude-chef-ui claude-chef-ui-caddy` → `enabled` ; `is-active` →
    `active` ;
  - `stat -c %a $XDG_RUNTIME_DIR/claude-chef-ui $XDG_RUNTIME_DIR/claude-chef-ui/ui.sock` → `700`, `600` ;
  - `ss -ltn 'sport = :8743'` → seulement `127.0.0.1:8743` ;
  - `curl -sk -o /dev/null -w '%{http_code}' https://localhost:8743/` → `401`, et la ligne
    correspondante dans `journalctl --user -u claude-chef-ui-caddy`.

  Par Gabriel (le mot de passe ne passe pas par une session) : ouvrir `https://localhost:8743`,
  sans avertissement de certificat ; voir la liste ; ouvrir le transcript d'une session vivante et
  le voir avancer pendant un tour ; `systemctl --user restart claude-chef-ui` pendant ce temps → la
  page se reconnecte sans doublon. Dans l'inspecteur de Firefox, onglet Polices : noter quelle
  police rend le transcript, puis recommencer avec la protection renforcée contre le pistage
  désactivée pour `https://localhost:8743` (bouclier de la barre d'adresse) ; noter les deux
  résultats.

  **Résultats (04/12).** Par la session : unités `enabled` et `active`, `700`/`600`, seulement
  `127.0.0.1:8743`, `401` et sa ligne dans le journal. Par Gabriel : liste, transcript en direct,
  reprise sans doublon (`from` = dernier id, vu dans le journal), Codelia rendue avec la protection
  renforcée active (elle reste quand la police monospace par défaut de Firefox est changée).
  Deux défauts trouvés :
  - **Restart lent (67 s)** : avec `Requires=`, systemd arrêtait Caddy d'abord ; Caddy, sans
    `grace_period`, attendait sans limite que le navigateur ferme son flux SSE, et le backend qui
    l'aurait fermé n'était arrêté qu'après. Corrigé par dotfiles #9 (`grace_period 2s`, `Wants=`).
  - **« reconnexion… » jusqu'au premier octet** : Firefox ne reçoit les en-têtes du flux repris
    qu'avec le premier octet du corps (le `: ping` de 15 s si la session est calme), alors que
    `curl` les reçoit en 6 ms en direct comme à travers Caddy (HTTP/1.1 et HTTP/2). Cause exacte non
    établie ; correctif prévu à la tâche 1.7 (commentaire SSE initial).

### Tâche 1.6 : quotas d'usage

Demande de Gabriel (04/12) : afficher le quota de session, le quota hebdomadaire et le
quota Fable. Rien des tâches 1.1 à 1.5 n'en dépend ; elle passe après la 1.7 et sort avec elle
en `v0.2.0`.

**Ce qu'on peut lire de façon fiable** (doc officielle, vérifiée le 04/12 par un agent
`claude-code-guide`) :

- **Seule source documentée : le JSON que Claude Code passe à la statusline**
  ([statusline](https://code.claude.com/docs/en/statusline.md), « Rate limit usage ») :
  `rate_limits.five_hour` et `rate_limits.seven_day`, chacun avec `used_percentage` (0 à 100) et
  `resets_at` (secondes epoch). Présent seulement pour un abonnement claude.ai (Pro, Max), après la
  première réponse de l'API dans la session ; chaque fenêtre peut manquer. Les valeurs sont
  poussées à chaque message : sans session active, elles vieillissent.
- **Quota Fable (par modèle) : aucune source documentée.** Pas de champ par modèle dans la
  statusline, rien dans les hooks, les mods ou un fichier local. **Pas dans ce plan.**
- Écartés : `/usage` et `/status` (interactifs, pas de sortie `-p` documentée) ; l'endpoint
  `api/oauth/usage` (non documenté, exige de lire le jeton OAuth de
  `~/.claude/.credentials.json`) ; les API Analytics (organisation, en dollars, pas les fenêtres
  de l'abonnement).
- Au bureau, derrière le proxy d'API de l'entreprise, `rate_limits` sera vraisemblablement absent
  (pas un abonnement claude.ai) : la page masque alors le bloc.

**Mécanisme :** la statusline existante (`dot_claude/executable_statusline.sh` du dépôt chezmoi)
écrit `rate_limits` tel quel, avec l'heure d'écriture, dans
`${XDG_STATE_HOME:-$HOME/.local/state}/claude-usage/rate-limits.json` (écriture dans un fichier
temporaire puis `mv`, seulement si `rate_limits` est présent). Le serveur le lit à chaque requête
de `GET /api/usage`. Plusieurs sessions écrivent le même fichier : la dernière gagne, ce qui
convient puisque le quota est celui du compte.

**Fichiers :**
- Dépôt chezmoi : modifier `dot_claude/executable_statusline.sh` (une PR à part).
- `claude-chef-ui` : créer `internal/domain/usage/usage.go` (types `Window{UsedPercent float64;
  ResetsAt time.Time}`, `Snapshot{FiveHour, SevenDay *Window; WrittenAt time.Time}`, port
  `Reader{ Read(ctx) (Snapshot, error) }`, `ErrNoUsage`), `internal/adapters/usagefile/file.go`
  (`New(path string) *File`), route `GET /api/usage` dans `httpui` (`200` JSON, `204` sur
  `ErrNoUsage`), bloc dans la page ; entrée `CHANGELOG.md`.

- [x] **Étape 1 : tests qui échouent** (`usagefile`) : `TestReadBothWindows` (fixture complète) ;
  `TestReadMissingWindow` (seulement `seven_day` → `FiveHour == nil`) ; `TestReadNoFile` →
  `ErrNoUsage` ; `TestReadExpiredWindow` (`resets_at` passé → fenêtre à `nil`) ; (`httpui`)
  `TestUsageNoContent` → 204.
- [x] **Étape 2 :** implémenter ; la page montre deux barres (« Session (5 h) », « Semaine »), l'heure
  de remise à zéro en heure de Paris, et « mis à jour il y a N min » ; au-delà de 30 min, la donnée
  est grisée.
- [x] **Étape 3 :** entrée CHANGELOG des quotas sous `## Unreleased` ; `mise run lint` et
  `mise run test` verts ; PR en brouillon (branche `phase-1-6-usage`), relecture indépendante,
  corrections en commits séparés, PR prête ; le chef fusionne.
- [x] **Étape 4 :** PR `v0.2.0` de ce dépôt : `## Unreleased` devient `## v0.2.0 - <date>` ; après
  fusion, tag `v0.2.0` sur `main`.
- [x] **Étape 5 :** statusline (PR dotfiles, avec `claudeChefUi.version` à `v0.2.0`) : écriture du
  fichier ; après `chezmoi apply` et un message, vérifier que le fichier existe et que
  `jq .rate_limits` le lit.
- [x] **Étape 6 :** vérification réelle par Gabriel : les pourcentages de la page égalent ceux de
  `/usage` dans une session.

### Tâche 1.7 : markdown dans le transcript, et suites de l'essai

Demandes de Gabriel pendant l'essai réel (04/12), avant la 1.6 (même fichier de page). Une PR,
branche `phase-1-7-markdown`.

**Markdown.** Seuls les messages `user` et `assistant` passent par le rendu ; les autres lignes
(outils, notes, `missing`, `reset`, `truncated`) restent en texte brut, inchangées. Une fonction
pure `renderMarkdown(text)` du script de `index.html` rend un `DocumentFragment` construit avec
`createElement`, `createTextNode`, `textContent` et `setAttribute` seulement, jamais `innerHTML` :
`TestPageHasNoUnsafeSinks` reste vrai. Grammaire retenue, rien de plus :

- **Blocs.**
  - Paragraphes séparés par une ligne vide ; dans un paragraphe, un saut de ligne simple devient
    un `<br>` (les messages s'écrivent souvent ligne à ligne).
  - Un titre, une clôture ` ``` `, un élément de liste ou une ligne `>` interrompt un paragraphe
    sans ligne vide : « Étapes :\n- a » donne un paragraphe puis une liste (forme fréquente chez
    Claude).
  - Titres `#` à `######` suivis d'un espace : tous rendus comme un même titre gras, à peine plus
    grand que le texte.
  - Blocs de code ouverts par ` ``` ` en début de ligne et fermés par la même clôture ; la chaîne
    d'information (` ```go `) est ignorée, sans coloration ; un bloc non fermé court jusqu'à la fin
    du message ; rien n'est interprété dedans. `~~~` n'est pas reconnu (texte brut). Une clôture
    peut être indentée d'espaces, où qu'elle soit (bloc de code dans un élément de liste, fréquent
    chez Claude ; pas les tabulations, et la clôture fermante n'a pas à avoir la même indentation) :
    elle termine la liste, et chaque ligne du bloc perd au plus autant d'espaces que la clôture en
    a.
  - Listes `-`, `*`, `+` et ordonnées `N.` (N entier quelconque), le marqueur toujours suivi d'un
    espace (`3.14 est…` et `-x` restent du texte). Imbrication (retour de Gabriel sur le
    déploiement, 04/12) : un élément plus indenté que le précédent ouvre une liste dans celui-ci,
    à n'importe quelle profondeur ; un élément moins indenté referme les niveaux plus indentés
    que lui ; ordonnées et non ordonnées se mêlent d'un niveau à l'autre, et un changement de type
    au même niveau ouvre une nouvelle liste. Une liste ordonnée garde son numéro de départ
    (`start`), les suivants se numérotent à la suite. Limites acceptées, à revoir à l'essai :
    toute indentation plus grande imbrique, même plus étroite que le marqueur (`1. a\n  2. b`
    imbrique, CommonMark non) ; un élément entre deux niveaux ouvre une liste sœur au lieu de
    rejoindre la liste ouverte (en `ol`, la numérotation repart) ; une tabulation compte pour un
    espace ; une clôture dans un élément imbriqué termine toute la liste, et les éléments suivants
    repartent au premier niveau. Une ligne faite de trois `-`, `*` ou `_` ou plus, séparés
    ou non par des espaces (`* * *`, `---`), n'est pas un élément : elle reste du texte. Une ligne
    sans marqueur qui suit un élément, sans ligne
    vide, continue cet élément (un `<br>` la sépare) ; une ligne vide termine la liste.
  - Citations : des lignes `>` (suivi d'un espace ou en fin de ligne : `>= 3` reste du texte)
    consécutives forment une seule citation ; son contenu (sans `>` ni
    l'espace qui suit) est rendu en paragraphes, sans blocs imbriqués. Une ligne sans `>` termine
    la citation.
  - Le texte en ligne est interprété dans les paragraphes, titres, éléments de liste et citations.
- **En ligne.**
  - `` `code` `` (rien n'est interprété dedans), `**gras**`, `*italique*` et `_italique_` ;
    `__gras__` n'est pas reconnu.
  - Bornes : `*` et `**` ouvrants sont suivis d'un non-espace, fermants précédés d'un non-espace
    (`*.go et *.md` reste tel quel) ; `_` n'ouvre ni ne ferme jamais à l'intérieur d'un mot
    (`snake_case_name`, `a_b_c.go` restent tels quels) ; un délimiteur sans fermeture reste tel
    quel. Limites acceptées : les délimiteurs imbriqués sont approximatifs (`**a *b***`) ; une ligne
    qui commence par ` ```x``` y ` perd son texte ; `*` peut ouvrir et fermer dans un mot ou entre deux ponctuations
    (`a*b*c`, `foo*.go et bar*.md`, `src/**/*.go et lib/**/*.ts` donnent de l'italique ou du gras),
    comme les règles de bord de CommonMark dans plusieurs de ces cas ; à reprendre si l'essai
    réel le montre gênant.
  - `\` devant une ponctuation ASCII l'affiche telle quelle ; devant un autre caractère, `\` reste.
  - Un lien `[texte](url)` s'affiche `texte (url)`, en texte non cliquable ; le texte ne contient
    ni `[` ni `]`, l'url ni espace ni parenthèse (`[a [b](c)` donne `[a b (c)`, une image dans un
    lien reste du texte) ; un délimiteur ne se ferme pas à l'intérieur d'un lien. Tableaux,
    images, règles horizontales et HTML brut restent en texte brut.
- **Style.** Code en ligne et blocs en `"Codelia", monospace`. `.ev .text` garde `white-space:
  pre-wrap` pour les autres événements ; le conteneur d'un message rendu prend en plus la classe
  `md`, et la règle `.ev .text.md { white-space: normal; }`, placée après `.ev .text`, la bat ;
  ses blocs de code gardent `pre-wrap`. Pas d'optimisation
  des longs messages : chaque message est rendu une fois, à son arrivée.

**Commentaire SSE initial.** Dans `server.go`, juste après le `Flush` des en-têtes et avant
`pingEvery` et `Follow`, le flux écrit `: ouvert` puis une ligne vide, par `stream` (sous son
verrou) et avec un `Flush`. C'est une hypothèse sur la cause du délai « reconnexion… » (voir
l'essai de la 1.5), pas un correctif prouvé : Gabriel vérifie sous Firefox.

**Nits de la relecture de #6.** Dans `page_test.mjs`, le faux DOM s'étend : `createElement` garde
le nom de balise (`tagName`), `createDocumentFragment`, `createTextNode` et `setAttribute`
existent, et `textContent` se lit récursivement (texte construit par `createTextNode` et
`append`) ; les scénarios du test « Aucune session est visible » vérifient en plus que `list-error`
est vide et, pour « sessions puis [] », que la liste a eu un enfant après la première réponse.
Dans `index.html`, `NO_OFFSET` sort du commentaire qui décrit `hasContent` et `placeholder`.

**CHANGELOG**, sous `## Unreleased` : le markdown ; le commentaire SSE initial ; le correctif de
`lastId` après `reset` ou `truncated` (bug de la v0.1.0, corrigé par #6, pas encore décrit).

- [x] **Étape 1 : tests qui échouent.** `page_test.mjs` : faux DOM étendu, puis un test par
  construction de la grammaire, du HTML brut affiché comme texte, un bloc de code non fermé, un
  `*` isolé, `*.go et *.md`, `snake_case_name`, `a_b_c.go`, un `\*`, une liste ordonnée qui
  commence à 3, `3.14 est…` (paragraphe), « Étapes :\n- a » (paragraphe puis liste), une ligne
  sans marqueur après un élément (suite de l'élément), deux lignes `>` consécutives, et les nits
  ci-dessus. `server_test.go` : un faux
  `Follow` qui bloque jusqu'à un signal ; le client lit `: ouvert` avant que le test ne libère
  `Follow`. Lancer et montrer l'échec.
- [x] **Étape 2 :** implémenter (`renderMarkdown`, CSS, `server.go`, `NO_OFFSET`) ; CHANGELOG.
- [x] **Étape 3 :** `mise run lint` et `mise run test` verts.
- [x] **Étape 4 :** PR en brouillon, relecture indépendante, corrections en commits séparés, PR
  prête ; le chef fusionne. Pas de tag : la 1.7 sort avec la 1.6 en `v0.2.0`.
- [x] **Étape 5 :** après le déploiement de `v0.2.0`, Gabriel vérifie sous Firefox le rendu
  markdown d'un vrai transcript et que « reconnexion… » ne dure plus après un restart.

### Tâche 1.8 : lignes à balises du transcript

Décision de Gabriel (04/12, réponse au chef) : après la 1.6, hors
`v0.2.0`, avec le rendu ci-dessous ; la forme courte du terminal est confirmée. Aujourd'hui, des
lignes `user` (ni `isMeta` ni `isVisibleInTranscriptOnly`) s'affichent en XML brut comme des
messages de Gabriel. Effectifs relevés sur les transcripts locaux le 04/12 :

| Ligne `user` dont le texte commence par | Effectif | Événement |
|---|---|---|
| `<task-notification>` (fin d'une tâche ou d'un sous-agent en arrière-plan, `origin.kind: "task-notification"`) | 129 | `tool`, texte de `<summary>` ; la même notification existe aussi en `attachment` `queued_command` (`origin.kind: "task-notification"`, 925 localement le 04/12), rendue de même |
| `<bash-input>` (commande `!`) | 39 | `command`, `! <commande>` |
| `<bash-stdout>` avec `<bash-stderr>` (sortie d'une commande `!`) | 39 | `tool`, sortie et erreurs jointes, vides omises |
| `<command-name>` avec `<command-args>` et `<command-message>` (commande `/`) | 21 | `command`, `<command-name> <command-args>` |
| `<local-command-stdout>` | 16 | `tool`, son texte |

- [x] **Étape 1 : tests qui échouent** (`transcripts`) : une ligne de fixture par cas du tableau,
  textes neutres, plus une balise inconnue (reste un message `user`, inchangé) et une balise sans
  fermeture.
- [x] **Étape 2 :** implémenter dans `parseLine` ; table « Règles de parseLine » de la 1.3 et
  CHANGELOG mis à jour.
- [x] **Étape 3 :** `mise run lint` et `mise run test` verts ; PR en brouillon (branche
  `phase-1-8-tagged-lines`), relecture indépendante, corrections en commits séparés ; le chef
  fusionne ; redéploiement local.
- [x] **Étape 4 :** Gabriel compare la vue et le terminal sur une session qui a des `!`, des `/` et
  des sous-agents.

## Après la phase 1

- Ordre (décision de Gabriel, 04/12) : la bascule du tableau de bord (données du chef, « phase 3 »)
  passe avant le terminal (« phase 2 ») ; les mentions « phase 2 » de ce plan désignent le terminal.
- Phase 2 : terminal `claude attach` (PTY, WebSocket, xterm.js embarqué), badge « t'attend ». Le
  thème de xterm.js suit le mode clair ou sombre de la page (jamais un terminal sombre dans une
  page claire) et sa police est `"Codelia", monospace`, par son nom seulement. Ses essais incluent
  le mode voix (`/voice`) à travers le terminal embarqué, à la maison puis au bureau ; non
  bloquant, Gabriel peut revenir à un terminal.
- Essai sur l'hôte du bureau avec Gabriel (à partir du 07/12) : `bind` sur l'adresse du port
  NATé, linger, et sa décision de conformité.

## Handoff

État au 04/12 vers 14 h 50 (Paris), écrit par la session chef-ui-4 : la phase 1 est terminée
(relecture finale faite, ménage fait). La section reprend la passation de chef-ui-3, mise à jour.

**Fait par chef-ui-4.**
- #17 (`98a0a27`) : nits de la relecture du chef sur #15 (séquences nF et Fp, OSC non terminé,
  attachment `task-notification` qui n'en est pas une ignoré).
- #18 (`df35801`) : relecture finale de toute la phase depuis `d6b8e1b` (sous-agent opus) : aucun
  bug ; constantes `sessions.Kind*`, trim de `<bash-input>`, code mort et docs ; et les deux
  mineurs du chef sur #17 (retrait des échappements en une seule regex, OSC non terminé arrêté au
  saut de ligne). Écartés, raisons dans la PR : `SessionID` en struct, helper commun de collecte de
  texte, retrait du repli `poll <= 0`.
- Ménage, sur les oui directs de Gabriel : branches locales et distantes des PR #8 à #18 supprimées,
  worktree dotfiles `claude-usage` et sa branche retirés, `main` du clone principal avancé.

**Fait par chef-ui-3.**
- #11 (`811e598`) : tâche 1.6, quotas (`internal/domain/usage`, `internal/adapters/usagefile`,
  `GET /api/usage`, bloc dans la page).
- #12 (`e0fb97f`) : suites de la relecture du chef sur les quotas (epochs aberrants ou flottants
  refusés ou lus, dernier snapshot re-rendu sur erreur, seuils sur la valeur arrondie).
- #13 (`e1c833f`) : `v0.2.0`, tag annoté poussé ; dotfiles#10 (`12d8f8f`, fusionnée) : la
  statusline écrit `~/.local/state/claude-usage/rate-limits.json` (`{"written_at": <s>,
  "rate_limits": …}`) et `claudeChefUi.version` vaut `v0.2.0` ; `chezmoi apply` fait le 04/12
  (statusline puis `--include=scripts`) avec l'accord direct de Gabriel.
- #14 (`ceb83b5`) : tâche 1.8, lignes `user` à balises.
- #15 (`0c26da0`, relue par le chef : approuvée avec nits) : kind `command` pour `!` et `/` (rendu en `<pre>`
  sans markdown), retrait OSC, échappements à deux caractères et ESC isolés, et **bug** des fins
  de sous-agents : Claude Code les écrit surtout en `attachment` `queued_command` d'origine
  `task-notification` (925 en local le 04/12 contre 129 lignes `user`), que la vue masquait.

**Fusion des PR.** Le chef fusionne les PR de code de ce dépôt (règle `web-view-merge`) ; le mode
auto le lui permet (une exception couvre `gh pr merge`, réécrit par rtk compris : le refus de #14
venait de la forme de la commande). Pas de point de fusion à Gabriel pour ce dépôt : le rapport va
au chef.

**Essais de Gabriel.**
- Quotas contre `/usage` (1.6, étape 6) : faits. Session 12 % = 12 % ; semaine 79 % (page) contre
  80 % ; remises à zéro à une minute près (18:20 contre 18:19, 21:00 contre 20:59). La page montre
  telles quelles les valeurs de la statusline (heure ronde, pourcentage entier, figés au dernier
  message) ; accepté avec cette limite. Point `chef-ui-3-essai-quotas` fermé.
- Firefox (1.7, étape 5, point `chef-ui-3-essai-firefox-balises` fermé à la demande de Gabriel) :
  markdown d'un vrai transcript bon, y compris `!` et `/` ; « reconnexion… » très bref après un
  restart, le fil ouvert de la 1.5 est clos ; fins de sous-agents corrigées dans #15. 1.8, étape 4 :
  essai fini par Gabriel, cochée.

**Déploiement local.** `main` (`df35801`, avec #18) tourne, installé depuis le worktree
`.claude/worktrees/chef-ui` alors détaché sur ce commit ; chezmoi a `v0.2.0`. Ressource
`resources/chef-ui-local` du tableau du chef au nom de chef-ui-4 : la session suivante la reprend à
son nom (`merge` avec `ifVersion`). Règle inchangée : à chaque étape terminée (tests verts),
`GOBIN=$HOME/.local/bin mise exec go@1.27 -- go install ./cmd/claude-chef-ui`, `systemctl --user
restart claude-chef-ui`, `version=` dans `journalctl --user -u claude-chef-ui`, puis une ligne à
Gabriel sur quoi regarder. L'accord de Gabriel pour ces redéploiements est donné à chaque session
dans sa propre session.

**Pour démarrer.** Travailler dans un worktree (`git fetch` d'abord), une branche par tâche ou
par PR de suite depuis `origin/main`. Vérifier avec `mise run lint` et `mise run test` (qui lance
d'abord `mise run test-js`). Une PR qui change du parsing ou le JS de la page est aussi fuzzée en
relecture : 60 s, tous les cœurs (`go test -run '^$' -fuzz <Fuzz…> -fuzztime 60s -parallel
$(nproc)`), dans un fichier `Fuzz…` jetable du paquet, retiré ensuite avec son `testdata/fuzz`.
Propriétés utilisées pour `stripEscapes` : aucun ESC en sortie, texte sans ESC inchangé, sauts de
ligne conservés, sortie sous-séquence de l'entrée, différentiel contre l'ancienne version.

**Reste.** Rien pour la phase 1. Ménage restant, sur un oui de Gabriel : la branche locale et
distante `plan-phase-1-done` une fois #19 fusionnée ; le worktree `.claude/worktrees/chef-ui` une
fois la session chef-ui-4 arrêtée (`git worktree remove --force` : il garde des fichiers non
suivis, dont le registre `.superpowers/sdd/`, perdu avec lui ; ce qui compte est dans ce plan et
les PR). Suite : la phase 3 (bascule du tableau de bord), décrite seulement par une ligne dans
« Après la phase 1 » : la session suivante en écrit d'abord le plan.

**Décisions de chef-ui-3 (à ne pas rejouer).**
- Format du fichier des quotas et chemin `${XDG_STATE_HOME:-~/.local/state}/claude-usage/` fixés
  par le contrôleur ; un fichier aux dates aberrantes (> 5 min dans le futur pour `written_at`,
  `resets_at` à plus de 8 jours) est refusé en entier (signe de format inattendu).
- Commandes `!` et `/` : kind `command` plutôt qu'un échappement du markdown côté parseur.
- Une même notification de tâche peut revenir (sous-agent relancé) : pas de dédoublonnage.
- Laissés : avertissement journalisé chaque minute si le fichier des quotas reste illisible ;
  `role="progressbar"` ; un prompt `task-notification` illisible donne `unknown` (comme `human`).

**Décisions des passations précédentes (à ne pas rejouer).**
- Une branche et une PR en brouillon par tâche ; corrections de relecture en commits séparés ; le
  chef fusionne les PR de ce dépôt après sa relecture et une CI verte, Gabriel celles des dotfiles.
- Le dépôt est public : aucun nom de session, cwd, id ou texte de transcript réel dans les commits
  et les PR.
- Le mot de passe n'apparaît jamais dans une commande : les vérifications authentifiées sont faites
  par Gabriel. Ne jamais afficher le hash chiffré ni `caddy.env` rendu (pas de `chezmoi cat`/`diff`
  sur lui, pas de `-v`, exclure `.secrets` des `git diff`/`show`).
- Codelia : par son nom seulement (`"Codelia", monospace`), jamais de fichier, `@font-face` ni lien.
  `code` et `pre` ne l'héritent pas : la règle `.md code, .md pre` est nécessaire.
- `chezmoi apply`, unités systemd et tout ce qui touche la machine hors dépôt : accord direct de
  Gabriel dans la session qui agit ; un accord relayé ne compte pas.
- Toute modification du JS de la page passe par un test node (`mise run test-js`) et une relecture ;
  un rendu se vérifie aussi dans Chromium sans interface (`chromium --headless=new --screenshot`
  sur une copie de `index.html` qui appelle `showEvent`, hors dépôt).
- Horodatages des points et lignes du tableau : prendre l'heure avec `date -u`.

**Nits laissés des passations précédentes.** `thinkingDisplay` et `block.Thinking` restent décodés
en types stricts (une forme inattendue fait échouer toute la ligne) ; un garde-fou de temps pour
les tests de la page est écarté (la boucle est synchrone, le timeout de `node:test` ne
l'interrompt pas).

**Fils ouverts.**
- Quand une session change d'id (par exemple `/model` sur une session d'arrière-plan), l'ancien
  transcript finit par une ligne `continued-in` et le nouveau fichier n'est créé qu'au premier
  échange suivant : entre les deux, la vue reste « en attente du transcript ». Suivre
  `continued-in` serait une évolution, non décidée par Gabriel.
- `<bash-input></bash-input>` (commande `!` vide) rend `! ` seul, alors que les sorties vides
  (`<bash-stdout>`, `<local-command-stdout>`) sont masquées : suite possible, sans PR pour l'instant.
- Compromis voulu : un OSC qui contient un saut de ligne s'arrête au saut, et sa fin reste visible
  (`ESC ]0;a` + `\n` + `b` BEL `c` donne `\nb` BEL `c`) ; une séquence ne traverse jamais une ligne.

Le registre local `.superpowers/sdd/2026-12-04-web-view-phase1-plans/progress.md` du worktree
(non versionné) garde le détail des rulings et des relectures, jusqu'au retrait du worktree.
