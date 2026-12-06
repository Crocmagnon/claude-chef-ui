# Utiliser d'autres LLM pour économiser le quota Claude (étude)

État : étude du 06/12/2026 (session `autres-llm`, carte `chef-utiliser-d-autres-llm`), conduite avec
Gabriel. Pas de code, rien d'installé, aucun autre LLM lancé. Les choix de Gabriel sont marqués
comme tels ; le reste est une proposition de la session.

## En bref

- **D'où vient le coût** : sur les 7 derniers jours, ≈ 2 980 $ pondérés au prix public, dont
  **72 % à la maison**, 26 % sur le serveur du bureau et 2 % sur le portable. Le coût suit la
  taille du contexte : **72 % viennent de requêtes à plus de 100 k tokens de contexte**, la
  moitié est de la relecture de cache.
- **Ce que Gabriel a choisi** : d'abord tout ce qui est gratuit, payer ensuite ; en premier,
  basculer **l'implémentation du bureau** sur les LLM gratuits du bureau ; par la **voie A**,
  Claude Code reste le worker mais parle à DeepSeek V4.1 Flash, à travers le proxy LLM du bureau
  qui compte l'usage. Claude Code reste le chef, et les relectures restent sur Claude.
- **Ce que ça rapporte, honnêtement** : l'implémentation du bureau pèse ≈ 6 à 10 % du quota de
  la semaine, ≈ 9 à 13 % avec les `/loop` de surveillance. C'est un vrai gain, gratuit, mais pas
  le gros du coût : **la maison fait 72 %**, et les options gratuites y sont minces (la carte
  graphique pour les petites tâches, des offres gratuites limitées à quelques centaines de
  requêtes par jour quand la maison en fait ≈ 5 000).
- **Premier levier, gratuit et sans autre LLM** : le bureau était à 98 % sur Opus la semaine
  écoulée ; la règle « Sonnet pour construire » de `chef.md` (choix de Gabriel du 05/12, à l'essai)
  est entrée après cette semaine. La faire appliquer au bureau dès lundi est immédiat (§ 8).
- **Ensuite** : un essai au bureau (§ 7), avec l'accord direct de Gabriel dans la session du chef
  du bureau ; puis, si l'essai tient, la même mécanique à la maison avec un modèle local pour les
  petites tâches (§ 8).

## Intention

Mots de Gabriel (carte, 06/12) : « le but est de réduire le coût en tokens. on est déjà à 55% du
weekly et je n'ai même pas encore commencé la semaine de travail. » Au bureau, il a accès à des
LLM gratuits à API compatible OpenAI ; à la maison, une carte graphique. « je pense garder Claude
Code en chef ».

Questions de la carte : quelles tâches consomment le plus ; lesquelles d'autres LLM pourraient
faire ; le chef saurait-il les lancer, les suivre et leur parler ; comment ils s'insèrent dans le
board.

### Objectifs

- Moins de quota Claude consommé par semaine, de façon mesurable (`chef-board tokens`, et l'usage
  du proxy du bureau).
- Le chef garde la main : il lance, suit et parle aux workers qui tournent sur un autre modèle
  comme aux autres.
- Le board ne ment pas : une session sur un autre modèle a sa ligne, sa carte et ses relectures
  comme les autres.

### Non-objectifs

- Remplacer Claude Code comme chef.
- Payer une API tant que les options gratuites ne sont pas épuisées (Gabriel, 06/12).
- Revoir les passations : elles se font déjà vers 250 k tokens (Gabriel, 06/12).

### Anti-objectifs

- **Plus de travail pour Gabriel** : des PR de moins bonne qualité qui demandent plus de tours de
  relecture, ou plus de points qui l'attendent. Une implémentation gratuite qui coûte trois tours
  de relecture Opus de plus n'économise rien.
- **Une session invisible** : un worker que ni `claude agents`, ni la page, ni le relevé de tokens
  ne voient.
- **Un outil fragile sur un serveur qui touche la prod** : un agent sans garde-fou, ou un
  composant dont la chaîne d'approvisionnement a déjà été compromise, sans version figée.

## 1. Ce que coûte la semaine

### Sources et méthode

- **Maison** : `chef-board tokens --days 7` (transcripts locaux, sous-agents compris), relevé le
  06/12 à 9 h 56 (fenêtre du 29/11 9 h 56 au 06/12 9 h 56 : tous les chiffres sur 7 jours), et un
  script jetable sur les mêmes transcripts pour le détail par jour, par
  type de token et par taille de contexte.
- **Autres machines** : `atuin sync` puis `atuin threads list --style json` (fils capturés sur
  les trois machines). Les fils donnent les tokens par fil, sans le détail cache 5 min / 1 h :
  l'écriture de cache y est comptée au tarif 5 min. Contrôle : sur la maison, les fils donnent
  2 148 $ et `chef-board tokens` 2 199 $ ; les deux sources concordent.
- **« $ »** : tokens pondérés par les prix publics d'Anthropic (`internal/domain/tokens/price.go`).
  C'est une mesure relative, pas la facture. **Limite** : on ne sait pas comment le quota de
  l'abonnement compte la relecture de cache ; si elle y pèse moins qu'au prix public, la part des
  longs contextes est surestimée ici.
- Un fil long est rangé au jour de sa dernière activité : le détail par jour d'une machine à
  l'autre est approché.

### Par machine (29/11 → 06/12)

| Machine | Fils | Coût pondéré | Part | Modèles |
|---|---|---|---|---|
| Maison (ce poste) | 1 110 | ≈ 2 150 $ | 72 % | Opus surtout ; Sonnet depuis le 05/12 au soir |
| Serveur du bureau | 220 | ≈ 780 $ | 26 % | Opus à 98 % |
| Portable | 9 | ≈ 50 $ | 2 % | Opus |

Le quota hebdomadaire est le même pour les trois (Gabriel, 06/12).

### Ce qui coûte : le contexte

Maison, 7 jours :

| Type de token | Part du coût |
|---|---|
| Relecture de cache | 50 % |
| Écriture de cache (5 min et 1 h) | 29 % |
| Sortie | 21 % |
| Entrée hors cache | ≈ 0 % |

| Taille du contexte de la requête | Requêtes | Part du coût |
|---|---|---|
| moins de 50 k | 3 327 | 8 % |
| 50 à 100 k | 10 799 | 21 % |
| 100 à 200 k | 14 679 | 33 % |
| plus de 200 k | 9 783 | 39 % |

Chaque tour d'un agent relit tout son contexte : une session qui vit jusqu'à 250 k tokens paie
chaque tour au prix de ces 250 k. Les passations vers 250 k (déjà en place) bornent ce coût ;
39 % au-delà de 200 k montre que les sessions vivent bien jusqu'au seuil. Un seuil plus bas
baisserait la relecture de cache mais multiplierait les passations et leurs écritures de cache :
noté pour mémoire, pas recommandé.

### Maison : par nature de tâche, depuis la consigne Sonnet

La table des modèles du chef (Sonnet pour construire) est entrée dans `chef.md` le 05/12 à 19 h 47.
Les dernières constructions sur Opus ont démarré avant 23 h le 05/12 (deux juste avant la
consigne, une reprise juste après, et leurs relèves) ; **depuis 22 h 30 le 05/12, toutes les
constructions tournent sur Sonnet**. Relevé séparé, du 05/12 22 h 30 au 06/12 10 h 30 (156 $ en
tout ; les lignes, arrondies, font 157 $) :

| Nature | Modèle | Coût pondéré | Part |
|---|---|---|---|
| Relectures de code | Opus | 41 $ | 26 % |
| Constructions | Sonnet | 39 $ | 25 % |
| Conceptions et diagnostics | Opus (choix de Gabriel) | 31 $ | 20 % |
| Sessions sans nom (lancées hors du chef) | Opus | 27 $ | 17 % |
| Chef | Opus | 16 $ | 10 % |
| Fins de relèves de constructions lancées sur Opus avant la consigne | Opus | 3 $ | 2 % |

**Les relectures de code sur Opus ne sont pas un choix de Gabriel** : c'est une recommandation de
la conception de la software factory (05/12, § 4), à juger sur la mesure. C'est le plus gros poste
Opus restant.

### Bureau : par nature de tâche

Classement sur le premier message de chaque fil (approché) :

| Nature | Fils | Coût pondéré | Part du bureau | Part du quota de la semaine |
|---|---|---|---|---|
| Conception, sessions directes, divers | 61 | ≈ 420 $ | 54 % | ≈ 14 % |
| Implémentation (sous-agents d'un plan, corrections) | 80 | ≈ 170 $ | 22 % | ≈ 6 % |
| `/loop` de surveillance en lecture seule (toutes les 2 h) | 5 | ≈ 80 $ | 10 % | ≈ 3 % |
| Relectures | 66 | ≈ 70 $ | 9 % | ≈ 2 % |
| Chef | 8 | ≈ 40 $ | 5 % | ≈ 1 % |

Une seule session de conception, de plus de 4 000 messages, coûte ≈ 150 $ ; une partie de la
ligne « divers » est de l'implémentation faite dans la session principale. D'où la fourchette de
≈ 6 à 10 % du quota pour toute l'implémentation du bureau : le bas ne compte que la ligne
« Implémentation » (≈ 170 $) ; le haut **suppose**, sans l'avoir mesuré, qu'environ 31 % de la
ligne « divers » (≈ 130 $) est de l'implémentation.

### Déjà essayé (ne pas refaire)

- Compression de la sortie shell par `rtk` : ajoutée puis retirée (dotfiles, PR #11).
- Règles personnelles raccourcies, chef plus économe (étude `token-optim` du 02/12, au bureau).
- Sonnet pour construire, Opus pour concevoir (05/12) : appliqué, voir ci-dessus.
- Passations vers 250 k tokens.

## 2. Ce que d'autres LLM pourraient faire

| Tâche | Poids | Un autre LLM ? | Pourquoi |
|---|---|---|---|
| Implémentation d'un plan, tâche par tâche | Fort | **Oui, au bureau en premier** | Tâche bornée par le plan, vérifiée par les tests et par une relecture Claude |
| `/loop` de surveillance en lecture seule | Moyen au bureau | **Oui** | Répétitif, peu de jugement ; le contexte grossit à chaque tour |
| Petites tâches (doc, config, ménage) | Faible | Oui | Bornées, faciles à relire |
| Relecture de code | Fort | **Pas maintenant** | C'est elle qui rattrape les défauts (conception du 05/12) ; avec une implémentation plus faible, elle compte plus. Pendant l'essai DeepSeek, elle reste telle quelle (Opus pour le code) : on ne change pas deux choses à la fois. Le passage des relectures à Sonnet (§ 8) s'essaie à part, sur des PR construites par Claude |
| Conception avec Gabriel | Fort | Non | Choix de Gabriel : Opus |
| Chef | Faible | Non | Choix de Gabriel |
| Résumés, changelog, recherches | Très faible | Oui, mais sans enjeu | Pèse trop peu pour mériter une mécanique |

## 3. Les modèles disponibles

### Au bureau, gratuits (seulement depuis le bureau)

Catalogue lu en direct le 06/12 (`GET /v1/models`), modèles utiles à un agent de code.
Les prix sont les prix publics par million de tokens, pour comparaison ; au bureau, l'usage est
gratuit.

| Modèle | Contexte | Prix public (entrée / sortie) | Note |
|---|---|---|---|
| **DeepSeek-V4.1-Flash-1017** | 1 M | 0,31 $ / 1,25 $ | Candidat principal |
| Qwen3.5-397B-A17B | 262 k | 0,71 $ / 4,25 $ | Gros modèle généraliste |
| Qwen3.6-27B, Qwen3.8-27B | 262 k | 0,47 $ / 3,19 $ | Moyens |
| gpt-oss-120b | 131 k | 0,09 $ / 0,47 $ | Contexte court pour un agent |
| qwen3.6-35b-a3b | 262 k | 0,20 $ / 1,33 $ | Petit, rapide |

DeepSeek annonce pour V4.1 Flash 74,2 % sur DeepSWE v1.1 (77,0 pour la mise à jour 1017), au
niveau d'Opus 5 sur ce test, et a passé Terminal-Bench dans Claude Code. **Chiffres de l'éditeur,
non reproduits** ; aucun score SWE-bench publié. Le catalogue n'affiche aucun prix de cache.

Les LLM du bureau ne sont pas joignables gratuitement depuis la maison (Gabriel, 06/12).

### À la maison, gratuit

**La carte graphique** (relevé en lecture seule, 06/12) : AMD Radeon RX 9070 / 9070 XT (Navi 48,
RDNA 4), **16 Go de VRAM** ; pilote Vulkan RADV installé, pas de ROCm ; Ryzen 7 7800X3D,
30 Go de RAM ; pas de serveur de modèles installé.

- Tiennent en VRAM : des modèles de 20 à 30 milliards de paramètres quantifiés en 4 bits
  (gpt-oss-20b, qwen3.6-35b-a3b en partie déchargé sur le processeur, Qwen3.6-27B serré).
- Le contexte utile reste de 32 à 64 k tokens : le cache des clés et valeurs prend la VRAM. Les
  sessions qui coûtent vivent au-delà de 100 k : **le local sert aux petites tâches et aux
  `/loop`, pas aux longues sessions**.
- llama.cpp sert nativement le format de Claude Code (`/v1/messages`, depuis janvier 2026), sur
  Vulkan : la voie A marche aussi en local, sans traducteur.

**Les offres gratuites en ligne** (sources tierces qui se contredisent, à vérifier chez chaque
fournisseur) : OpenRouter `:free` (20 requêtes par minute, 50 par jour, 1 000 après 10 $ crédités
une fois), Groq (1 000 requêtes et 200 k tokens par jour), Gemini (limites par modèle, prompts
utilisés pour l'entraînement). Mistral, Cerebras et GitHub Models semblent avoir retiré ou réduit les leurs. À la
maison, ≈ 5 000 requêtes par jour : **ces offres couvrent une tranche, pas le travail**. Elles
peuvent porter une `/loop` ou une petite tâche.

### À la maison, payant (pour plus tard)

Gabriel préfère épuiser le gratuit d'abord. Pour mémoire, la semaine de la maison (≈ 5,9 G tokens
d'entrée, presque tous en cache, et 25 M de sortie) coûterait, si l'autre modèle consommait
autant de tokens que Claude (non vérifié) :

| Fournisseur | Remise de cache | Semaine de la maison |
|---|---|---|
| DeepSeek en direct (`api.deepseek.com/anthropic`, compatible Claude Code) | Oui (0,003 à 0,006 $ / M) | ≈ 60 à 100 $ |
| Service du bureau, au prix public depuis la maison | Aucune affichée | ≈ 1 800 $ |
| Mammouth AI (API au token, l'abonnement couvre l'appli de chat) | Aucune documentée | du même ordre que ci-dessus |
| OpenRouter | Répercute celle des fournisseurs (à vérifier) | entre les deux |

Sans remise de cache, un agent à long contexte coûte presque autant qu'au prix Claude : le
critère d'un fournisseur payant est le prix de la relecture de cache, pas le prix affiché. Le code
des projets perso est public sur GitHub : DeepSeek, hébergé en Chine, est acceptable (Gabriel,
06/12).

## 4. Lancer, suivre, parler : les outils

Vérifié sur la documentation des outils le 06/12 (recherche déléguée à un sous-agent, rien
d'installé) ; les points non confirmés sont dans les risques.

| Outil | Lancer en fond | Suivre | Lui parler | Format OpenAI | Transcripts et tokens | Garde-fous |
|---|---|---|---|---|---|---|
| **Claude Code + autre modèle** | `claude --bg` comme aujourd'hui | `claude agents --json` | SendMessage | Non : `/v1/messages` seulement, natif chez DeepSeek, llama.cpp, Ollama, vLLM ; sinon un traducteur | Transcripts lus par la page et par `chef-board tokens` | Ceux de Claude Code et du mode auto |
| opencode | `opencode run`, `opencode serve` | API du serveur (`session/active`, journal en flux) | `POST …/prompt` | Oui | SQLite, tokens et coût | En v1, permissions par défaut en `allow`, sauf `.env`, dossiers extérieurs et boucles répétées en `ask`, et un `ask` sans réponse fait pendre `serve` et les sous-tâches (anomalyco/opencode #14473, #36868) ou `opencode github run` (#54477) ; la v2 autorise les dossiers extérieurs, et son `opencode run` répond aux demandes ; rien de connu sur `serve` en v2 |
| goose | `goose run --output-format stream-json` | `goose session list`, ACP | ACP (non vérifié), reprise `-r` | Oui | SQLite, tokens non confirmés | `GOOSE_MODE=auto` par défaut, d'après la doc des variables : exécute sans demander |
| Pi | `pi --mode json` | flux JSONL | `pi --mode rpc` (`prompt`, `steer`, `follow_up`) | Oui | JSONL avec usage | **Aucun** : « ne demande pas d'approbation avant chaque appel d'outil », pas de bac à sable intégré (page sécurité de Pi) |
| Codex CLI | `codex exec --json` | flux JSONL | `codex exec resume` | **Non** : API `responses` seulement depuis février 2026 | JSONL | Bac à sable par défaut |
| aider | `aider --message` | code de sortie | relance avec l'historique | Oui | Markdown | Aucun bac à sable |

Aucun autre outil n'a l'équivalent de `claude agents --json`.

### Les approches

**A. Claude Code reste le worker, branché sur un autre modèle (choix de Gabriel, 06/12).** Le chef
lance le worker comme aujourd'hui ; son worktree porte la configuration qui pointe vers le
modèle. Tout ce qui existe continue : `claude agents`, SendMessage, la ligne et la carte,
`worker.md`, les skills, les règles, les transcripts de la page, `chef-board tokens`.
Inconvénients : Anthropic dit ne pas prendre en charge Claude Code sur un modèle non-Claude à
travers une passerelle ; le prompt de Claude Code est réglé pour Claude ; il faut un point
d'entrée au format `/v1/messages` (le proxy du bureau, à vérifier, sinon un traducteur).

**B. opencode à côté, piloté par le chef (repli).** Natif sur le format OpenAI, serveur avec API.
Mais hors de `claude agents`, de la page et du relevé de tokens ; `worker.md` et les skills à
adapter ; le chef parle par l'API et non par SendMessage. Les blocages sur une permission en
`ask` seraient évitables en mettant chaque permission en `allow` ou `deny` dans sa configuration :
ils ne disqualifieraient pas B, mais demanderaient un essai.

**C. goose, Pi, Codex, aider : écartés.** Pi n'a aucun garde-fou, sur un serveur qui touche la
prod ; Codex n'accepte plus que l'API `responses` ; goose, en mode `auto` par défaut, exécute
sans demander lui aussi, et sa reprise d'une session avec un nouveau message n'est pas documentée,
là où opencode offre une API de serveur pour parler à une session vivante ; aider n'a ni sortie
structurée ni session.

## 5. Conception retenue : l'implémentation du bureau par la voie A

### Le chemin d'une requête

```
chef du bureau (Claude, abonnement)
  └─ claude --bg -w <nom> -n <nom> … --append-system-prompt-file ~/.claude/roles/worker.md
       worktree : .claude/settings.local.json → env
         ANTHROPIC_BASE_URL   = proxy LLM du bureau
         ANTHROPIC_AUTH_TOKEN = clé de Gabriel pour le proxy (ou apiKeyHelper)
         ANTHROPIC_MODEL et ANTHROPIC_DEFAULT_{OPUS,SONNET,HAIKU}_MODEL = DeepSeek V4.1 Flash
       └─ proxy LLM du bureau (compte l'usage)  →  DeepSeek V4.1 Flash, gratuit
relecteur (Claude, abonnement) : inchangé
```

- **Par worktree, pas par shell** : d'après la doc de la vue des agents, une session de fond lit
  la section `env` des settings du dossier où elle tourne ; un `export` dans le shell du chef
  n'atteint pas forcément le superviseur. Le fichier `.claude/settings.local.json` du worktree
  n'est pas versionné. La clé n'y est pas écrite en clair si le proxy accepte un `apiKeyHelper`.
- **Tous les alias vers DeepSeek** : sinon un sous-agent ou une tâche de fond (Haiku) du worker
  repartirait vers Claude, sur l'abonnement. `CLAUDE_CODE_SUBAGENT_MODEL` pour les sous-agents.
- **Le proxy du bureau** compte l'usage (exigence de Gabriel) et fonctionne avec DeepSeek et
  Claude. S'il accepte `/v1/messages`, aucun traducteur ; sinon, un traducteur local (LiteLLM à
  une version figée et vérifiée, ou claude-code-router) entre le worker et le proxy, et l'essai
  dit lequel.
- **Ce qui reste sur Claude** : le chef, les relectures (Opus pour le code, Sonnet pour la doc),
  les conceptions.

### Dans le board

- **Ligne de session** : inchangée, le worker l'écrit lui-même. Proposition : le libellé ou le
  rôle dit le modèle (`--role "worker DeepSeek"`), pour voir d'un coup d'œil qui tourne où ; un
  champ « modèle » lu dans le transcript serait plus fiable, carte à part si besoin.
- **Carte** : inchangée. La mesure par fonctionnalité (§ 5 de la software factory) compare
  naturellement une carte construite sur DeepSeek à une carte construite sur Sonnet.
- **Relectures** : inchangées, toujours sur Claude ; c'est leur nombre de tours qui juge l'essai.
- **`chef-board tokens`** : un modèle sans prix est compté en tokens mais pas pondéré. Ajouter
  DeepSeek à la table des prix, au prix public, garde la comparaison possible ; le relevé doit
  pouvoir montrer à part ce qui n'a pas touché le quota (petite PR dans ce dépôt).
- **`chef.md`** : une ligne de plus dans la table des modèles, « construction d'un plan, au
  bureau → DeepSeek par le proxy », avec la commande de lancement ; PR dotfiles à Gabriel après
  l'essai.

### Observabilité

- L'usage du proxy, côté bureau (tableau de bord, à confirmer avec Gabriel).
- `chef-board tokens` lancé sur le serveur du bureau : ce qui reste sur l'abonnement.
- Par carte : tours de relecture et défauts trouvés, DeepSeek contre Sonnet ou Opus.
- Le champ `model` des transcripts : preuve qu'aucune requête du worker n'est partie vers Claude.

## 6. Ce qu'il faut savoir du proxy du bureau

Gabriel n'a pas accès à son code ; il cherchera dans la doc interne ou auprès de ses collègues.
Les réponses s'intègrent ici.

1. Accepte-t-il `POST /v1/messages` (format Anthropic) ou seulement `/v1/chat/completions` ? Une
   page « Claude Code avec le proxy » ou les variables `ANTHROPIC_BASE_URL` / `ANTHROPIC_MODEL`
   de collègues qui s'en servent déjà répondraient d'un coup.
2. Authentification : clé personnelle, en-tête `x-api-key` ou `Authorization: Bearer`.
3. Nom exact du modèle DeepSeek derrière le proxy (route `/v1/models` ?).
4. Limites : requêtes par minute, requêtes simultanées, contexte et sortie maximaux, délai maximal
   d'une requête en flux.
5. Règles d'usage : un agent automatique y est-il permis, quel code peut y passer ?
6. Où voir son usage.
7. Claude à travers le proxy est-il facturé sur un budget de l'entreprise, hors de l'abonnement
   de Gabriel ? Si oui et si c'est permis, le travail du bureau pourrait sortir du quota sans
   changer de modèle. Décision de Gabriel.

## 7. L'essai au bureau

Mené par le chef du bureau (ou une session qu'il lance), avec **l'accord direct de Gabriel dans
cette session** pour lancer un autre LLM et écrire la configuration.

1. **Prise en main jetable** (dans un worktree de brouillon) : une session `claude --bg` sur le
   proxy démarre-t-elle ; appelle-t-elle ses outils (lire, éditer, Bash) ; apparaît-elle dans
   `claude agents --json` avec un état juste ; reçoit-elle un SendMessage du chef ; écrit-elle sa
   ligne avec `chef-board` ; le transcript porte-t-il le modèle DeepSeek et aucune requête Claude ?
   Si le proxy ne parle pas `/v1/messages`, même essai avec le traducteur.
2. **Une vraie tâche d'un plan**, petite et testée, construite par DeepSeek, relue comme
   d'habitude. On note : tours de relecture, défauts trouvés, temps, usage du proxy, et ce qui
   est resté sur l'abonnement.
3. **Verdict**, sur deux ou trois tâches :
   - **on garde** si les tours de relecture restent comparables à ceux des constructions Sonnet
     de la même période, à relever par `chef-board tokens` pendant l'essai, et que rien ne part
     sur l'abonnement. La base du 05/12 (1 à 4 tours par PR, moyenne 1,87) a été relevée du 02/12
     au 05/12 à 12 h 15, avant la consigne Sonnet (Sonnet n'y pèse que 4 % du coût) : elle ne
     sert pas de référence ;
   - **on essaie B** si la voie A casse sur une fonction de Claude Code (outils, fond, messages) ;
   - **on arrête** si les relectures doublent : l'économie part en tours de relecture Opus.

## 8. Les leviers gratuits, ensuite

**Au bureau, d'abord, sans autre LLM** : le bureau était à 98 % sur Opus la semaine écoulée
(29/11 → 06/12, toutes tâches confondues) ; la règle « Sonnet pour construire », choix de Gabriel
du 05/12 à l'essai, est entrée dans `chef.md` après cette semaine. Elle existe déjà : la carte
`chef-bureau-sonnet` vérifie qu'elle s'applique au chef du bureau (`chef.md` lui arrive par
chezmoi). À tokens égaux, elle divise par deux le prix pondéré de l'implémentation : Sonnet coûte
la moitié d'Opus pour chaque type de token (`internal/domain/tokens/price.go`). Elle n'attend pas
l'essai DeepSeek, qui prendrait ensuite le reste.

**À la maison**, dans l'ordre, chacun sur sa carte :

1. **Les relectures de code sur Opus** (26 % depuis le 05/12) : ce n'était pas un choix de
   Gabriel. Les passer sur Sonnet, ou ne garder Opus que pour les PR à risque, est le plus gros
   levier gratuit de la maison. Hors du sujet « autres LLM » : à décider par Gabriel, sur la
   mesure.
2. **Un modèle local pour les petites tâches et les `/loop`**, par la même voie A (llama.cpp sur
   Vulkan, qui sert `/v1/messages`), une fois l'essai du bureau concluant. Demande une
   installation (accord de Gabriel) et un essai de qualité ; gain modeste.
3. **Les offres gratuites en ligne** pour une `/loop` ou une petite tâche, si le local ne suffit
   pas.
4. **Payer** (DeepSeek en direct, avec remise de cache) seulement après, sur décision de Gabriel.

## Risques et non-vérifié

- **Rien n'a été essayé** : toutes les affirmations sur les outils viennent de leur doc, lue par
  un sous-agent le 06/12 ; les scores de DeepSeek viennent de l'éditeur.
- **Anthropic ne prend pas en charge** Claude Code sur un modèle non-Claude ; une mise à jour de
  Claude Code peut casser la voie A sans prévenir. Repli : B.
- **Le proxy du bureau** : format, limites et règles inconnus (§ 6).
- **Qualité** : un modèle moins fort peut produire des PR qui passent les tests mais demandent
  plus de relecture ; c'est le critère de l'essai.
- **LiteLLM**, si un traducteur est nécessaire : versions 1.82.7, 1.82.8 et 1.107.0 compromises en
  2026 ; figer une version vérifiée.
- **Le prix pondéré** approche le quota sans le mesurer ; la part de la relecture de cache dans le
  quota de l'abonnement est inconnue.
- **Le bureau seul** ne rapporte que ≈ 6 à 13 % du quota de la semaine.

## Cartes proposées (à valider par Gabriel)

- `chef-bureau-sonnet` : appliquer au bureau la règle « Sonnet pour construire » (§ 8).
- `chef-essai-deepseek-bureau` : l'essai du § 7, au bureau.
- `chef-tokens-deepseek` : DeepSeek dans la table des prix de `chef-board tokens`, et le relevé
  qui distingue ce qui n'a pas touché le quota.
- `chef-relectures-sonnet` : juger les relectures de code sur Sonnet contre Opus, sur la mesure.
- `chef-llm-local-maison` : llama.cpp sur la RX 9070 pour les petites tâches et les `/loop`,
  après l'essai du bureau.

## Sources

- Catalogue du service du bureau : `GET /v1/models`, lu le 06/12. Le dépôt étant public, le
  service, le proxy et les projets du bureau ne sont pas nommés ici.
- DeepSeek V4.1 Flash : [revue (prix, API compatible Anthropic)](https://www.buildfastwithai.com/blogs/deepseek-v4-1-flash-review),
  [API Anthropic de DeepSeek](https://api-docs.deepseek.com/guides/anthropic_api),
  [Hugging Face](https://huggingface.co/unsloth/DeepSeek-V4.1-Flash-1017).
- Claude Code : [variables d'environnement](https://code.claude.com/docs/en/env-vars),
  [passerelles LLM](https://code.claude.com/docs/en/llm-gateway),
  [vue des agents](https://code.claude.com/docs/en/agent-view.md).
- llama.cpp : [API Messages d'Anthropic](https://huggingface.co/blog/ggml-org/anthropic-messages-api-in-llamacpp) ;
  Ollama : [Claude Code](https://docs.ollama.com/integrations/claude-code).
- Outils : [opencode – serveur](https://opencode.ai/docs/server/), [opencode – permissions](https://opencode.ai/docs/permissions/),
  [goose – commandes](https://goose-docs.ai/docs/guides/goose-cli-commands),
  [Pi – RPC](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/rpc.md),
  [Pi – sécurité](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/security.md),
  [Codex – non interactif](https://learn.chatgpt.com/docs/non-interactive-mode),
  [Codex – retrait de Chat Completions](https://github.com/openai/codex/discussions/7782),
  [aider – scripts](https://aider.chat/docs/scripting.html).
- Passerelles : [LiteLLM avec Claude Code](https://docs.litellm.ai/docs/tutorials/claude_responses_api),
  [OpenRouter avec Claude Code](https://openrouter.ai/docs/guides/coding-agents/claude-code-integration).
- Offres gratuites : [OpenRouter – comparatif](https://openrouter.ai/blog/tutorials/free-llm-apis-compared/),
  [requesty](https://www.requesty.ai/blog/free-llm-apis), [klymentiev](https://klymentiev.com/blog/free-llm-api).
- Mammouth AI : [prix et API](https://reapi.ai/blog/mammouth-ai-pricing-plans-limits-2026).
