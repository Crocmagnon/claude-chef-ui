# Changelog

## v0.17.3 - 2026-12-11

Pas de changement de schéma de la base depuis v0.17.2 : l'ordre de mise à jour n'importe pas.

- Le journal ne porte plus l'interrogation de routine de la page : `GET /api/sessions` rendu en 200 en moins d'une seconde (une toutes les 3 s par page ouverte, un tiers des lignes du journal) passe au niveau debug, que le serveur n'écrit pas. Restent journalisés, comme avant : toutes les autres requêtes (y compris les autres `GET` de la page), les refus et erreurs de `GET /api/sessions` (401, 429, 500…), les ouvertures de flux et les refus d'authentification. Une interrogation plus lente que le seuil est journalisée aussi. Nouvelle option `-slow-request` (1 s) pour ajuster ce seuil.

## v0.17.2 - 2026-12-11

Pas de changement de schéma de la base depuis v0.17.1 : l'ordre de mise à jour n'importe pas. Le reste de la version est du refactor interne, sans changement visible.

- `mise run lint` et la CI vérifient désormais aussi le format gofmt (formateur `gofmt` de golangci-lint) : un fichier mal formaté fait échouer le lint.
- Après une relève, le nouveau chef pouvait reprendre la passation d'avant : `chef-board get handover` ne rendait que la dernière relève terminée, et le chef la lit dès son démarrage, souvent avant que le serveur le voie vivant et termine la sienne (relèves des 8/12 à 18 h 08 et 9/12 à 5 h 55). Une relève en lancement est désormais la passation à reprendre, pour `get handover` comme pour la « dernière passation » de la page ; si le lancement échoue, la dernière relève terminée le redevient.

## v0.17.1 - 2026-12-09

Pas de changement de schéma de la base depuis v0.17.0 : l'ordre de mise à jour n'importe pas. Le reste de la version est du refactor interne, sans changement visible.

- Une idée ajoutée depuis la page dans un projet à l'identifiant long recevait un refus sans rapport avec son titre (« identifiant de plus de 128 octets »). Son identifiant raccourcit désormais le titre pour tenir, suffixe -2 à -9 compris. Un projet trop long pour nommer une idée (plus de 121 octets) reçoit un refus qui le dit.

## v0.17.0 - 2026-12-09

Pas de changement de schéma de la base depuis v0.16.0 : l'ordre de mise à jour n'importe pas. Si tu passes `-socket` au serveur, remplace-le par `-listen` avant de mettre à jour : le serveur refuse désormais l'option.

- La page pouvait manquer des changements du tableau quand la relève est activée : le serveur suit la base pour les deux, et chaque écriture ne réveillait que celui des deux qui sondait le premier (la page restait sur l'ancien tableau jusqu'au changement suivant). Chaque écriture réveille désormais l'un et l'autre.
- `chef-board resource set` refuse un `--holder` ou une entrée de `--queue`, et `point open` une `--session`, qui ne sont pas des noms de session valides (vides dans une liste, plus de 128 octets, avec « / » ou un caractère de contrôle), comme il le faisait déjà pour `--item`. Les ressources et points déjà en base se relisent tels quels.
- Un hash bcrypt du mot de passe « x » est refusé au démarrage avec « hash du mot de passe « x », trop faible » au lieu d'un message illisible (« %!w(<nil>) »).
- Retiré : l'option `-socket`, dépréciée (utiliser `-listen`). Le serveur la refuse comme une option inconnue.
- Le bloc « Chef » du tiroir montre la taille du contexte du chef (« Contexte 213k, relève à 250k (calme nul à 340k) ») et, quand la relève est due, son motif (âge, contexte, compaction automatique) et ce qui la retient (calme « 7 min sur 19 exigées », pause complète, relève échouée ou ouverte) ou « peut partir ». Le serveur calcule le verdict comme `chef-board chef handover due` (même règle, mêmes réglages `CHEF_BOARD_HANDOVER_*`, lus au démarrage) et le recalcule toutes les 10 s en arrière-plan (une lecture du tableau ne l'attend jamais ; le verdict manque jusqu'au premier calcul) ; sans verdict (aucun chef vivant, transcript illisible), la ligne n'est pas affichée et le serveur le journalise une fois.
- Nouvelle commande `chef-board chef handover due [--json]` : dit si la relève du chef est due (âge de 8 h, contexte à 250k tokens, ou compaction automatique survenue) et si elle peut partir, avec ses motifs et ses chiffres. Le calme exigé baisse de 30 min à 250k jusqu'à 0 à 340k ; une compaction automatique l'annule. Elle juge le chef de la base et refuse (sortie 1) si ce n'est pas le `chef` vivant. Réglages : `CHEF_BOARD_HANDOVER_AGE`, `_QUIET`, `_CONTEXT`, `_CONTEXT_CEILING` (et `CHEF_BOARD_CLAUDE` pour le binaire `claude`). Le chef ne s'en sert pas encore : `chef.md` suit (conception : `docs/plans/2026-12-08-releve-contexte-design.md`).
- Terminal : un terminal ouvert depuis la page pouvait, de temps en temps, lancer `claude attach` sur le pseudo-terminal d'un autre programme (`/dev/pts/0`, celui de kwrited sous KDE) au lieu du sien : la page restait muette et la sortie de claude partait en notifications « Local System Message Service ». En cause, `creack/pty` (v1.1.24), qui lisait l'index du pseudo-terminal par une adresse que le ramasse-miettes pouvait périmer. Le serveur ouvre désormais l'esclave directement depuis le maître (`TIOCGPTPEER`, Linux ≥ 4.13) et ne dépend plus de `creack/pty`.
- `chef-board list chef --json` sort aussi `listeningAt`, le dernier battement de `wait board` qui écoute les réponses de Gabriel, que la page recevait déjà.

## v0.16.0 - 2026-12-08

- Terminal : coller une image (capture d'écran, copie d'image) dans la page l'envoie au serveur (`POST /api/terminal/images`, PNG, JPEG, GIF ou WebP, 32 Mio au plus), qui la dépose dans `$TMPDIR/claude-chef-ui-images-<uid>` (0700, fichiers purgés au bout de 24 h) et la page colle son chemin dans le terminal : claude en fait un `[Image #N]`. Avant, claude lisait le presse-papiers de la machine du serveur, d'où une image absente ou en double. Ctrl+V n'envoie donc plus ^V : le navigateur colle. Un refus du serveur s'affiche dans l'état du terminal. Un collage qui contient du texte reste inchangé. La route n'existe qu'avec `-terminal`. Une image collée pendant que le terminal est déconnecté, ou que la connexion tombe pendant l'envoi, n'est pas collée : l'état du terminal dit « image non envoyée : terminal déconnecté ».
- Fermer le terminal depuis la page raccroche `claude attach` au lieu de le tuer au bout de 2 s. Le serveur journalise désormais à `WARN` le cas où il doit encore le tuer (`claude attach tué après le délai de raccrochage`, avec pid et délai).
- La ligne « réglé à 9 h 40 : … » d'un blocage fermé après avoir été rendu au chef ne reste plus une heure sur sa carte, mais deux minutes.
- Un point ouvert sans `--session-id` ni où répondre (un accord de session lancée hors dépôt, par exemple) montre tout de même « claude attach <id> », Copier et « Ouvrir le terminal » : la page prend l'id de la ligne de sa session au tableau.
- Retiré : `chef-board import`, `friction import` et `chef handover seed`, qui ne servaient qu'à la bascule depuis l'ancien artifact (dernière version qui les a : v0.15.0, voir `docs/install.md`). Ils répondent désormais par un message qui le dit. Une passation reprise par `chef handover seed` reste dans la base et se relit comme avant.

## v0.15.0 - 2026-12-08

- `chef-board wait board` rend aussi les épisodes de blocage dus (`blockers` : id, règle, sujet, carte, situation, début) et les marque rendus ; le chef les marque traités par `blocker done`. Un épisode dû fait sortir l'attente sans attendre le calme de la page ; les gestes encore dans leur calme attendent le réveil suivant. `--blockers` est retirée : `chef-board` la refuse (« les blocages sont toujours rendus »). La sortie JSON gagne la clé `blockers`.
- Le serveur vérifie toutes les 10 s, même sans page ouverte, les quatre règles des blocages (carte en cours sans personne qui agit, PR toutes closes, session bloquée sans point, point sans priorité) et note chaque épisode dans la base ; il suit l'état du chef (au travail ou au repos) dans son transcript. Nouvelle option `-blockers-delay` (45 s). Le cache de la forge passe de 2 minutes à 45 s : une PR fusionnée se voit en moins d'une minute et quart.
- La page ne calcule plus l'état des sessions : elle lit celui du serveur, le même que lisent les contradictions. Sans changement visible, sauf : une carte dont l'assignée est une session interactive sans ligne montre sa puce ; avant la première réponse du serveur, la colonne des sessions reste vide ; une ligne réécrite change sa carte après une lecture de la liste (une seconde au plus). Le chef est reconnu par `-chef-name`, comme la relève.
- `chef-board` connaît les épisodes de blocage : `list blockers`, `blocker done <id>[,<id>…] [--listed]`, `blocker note <id> --text …` (réservés au chef). Le serveur les écrit (voir plus haut). Change le schéma de la base : sauvegarde-la avant (`docs/install.md`), mets à jour `chef-board` d'abord (il migre), puis redémarre le serveur.
- `/api/sessions` rend un objet : la vue de `claude agents`, les sessions rattachées à leur ligne avec leur état, l'assignée et les relecteurs de chaque carte. Pendant une panne de `claude agents`, le serveur sert la dernière liste réussie avec l'erreur. Un onglet ouvert pendant la mise à jour affiche « Liste indisponible : réponse inattendue » jusqu'à ce qu'on le recharge.
- Kanban : une carte montre une pastille par session sur la carte, avec son rôle, en pied de carte : pendant une relecture, l'assignée « attend » et le relecteur « relecture review-12 travaille », au lieu d'une carte qui semble arrêtée avec une ligne grise « relue par ». Seules les sessions de rôle `reviewer` ont une pastille, tant que leur ligne n'est pas `done` et que leur session vit ; elle suit leur vrai état (travaille, au repos, bloquée…). Le serveur ne produit plus de contradiction `reviewed-by`.
- Page : une carte en cours bloquée (personne qui agit, PR toutes closes, session bloquée sans point, point sans priorité) dit où en est le blocage : depuis quand, si le chef a été prévenu, ce qu'il en a dit, ou qu'il ne le verra qu'à sa passe ; au bout de 5 minutes sans que le chef soit prévenu alors qu'il écoute, la ligne passe en alerte. Elle remplace sur la carte « session arrêtée » et les alertes de PR fusionnée ou fermée.

## v0.14.1 - 2026-12-07

- Terminal : une touche morte (^ puis o ou e) n'est plus avalée par intermittence dans Firefox sous Linux : quand xterm.js relisait son champ trop tôt, ô ou ê ne partait pas du tout. La page envoie désormais le caractère composé quand xterm.js ne l'a pas émis.

## v0.14.0 - 2026-12-07

- Page : avec un chef vivant en arrière-plan, le bloc « Chef » offre « Nouveau chef » (confirmé avant l'envoi) : le chef écrit sa passation, le serveur l'arrête et lance le suivant. Si la demande reste sans passation plus de 10 minutes, ou si la relève a échoué alors que l'ancien chef vit encore, « Arrêter et relancer » arrête le chef sans nouvelle passation et en lance un autre ; sa confirmation dit que ce que l'ancien savait sans l'avoir écrit est perdu. Les deux exigent une connexion Authelia récente et respectent la garde anti-boucle de 5 minutes (409). La demande est aussi un geste de la page : `chef-board wait board` et `list gestures` rendent `handover` (l'id de la relève) et `handoverState` (son état actuel) ; `chef-board chef handover status` montre aussi la dernière relève quand elle a échoué ; `chef-board` migre la base (colonne ajoutée à `gestures`), mets-le à jour avant le serveur.
- Page : un bloc « Chef » dans le tiroir du bandeau (bouton « Chef », actif avec `-chef-dir`) montre le chef vivant et son âge, la dernière passation (repliée) et, quand aucun chef ne vit, un bouton « Lancer un chef » (confirmé avant l'envoi). Il exige une connexion Authelia de moins de `-terminal-auth-max-age` : sinon la page t'envoie te reconnecter, puis tu recliques. Refusé (409) si un chef vit déjà, ou si une relève arrête ou lance déjà un chef ; un chef lancé dans un terminal n'est pas relevable d'ici. Un bandeau annonce la relève ouverte, « Nouveau chef lancé à HH h MM » pendant une heure, ou la raison d'un échec jusqu'à la relève suivante. `-terminal-auth-max-age` s'applique désormais aussi sans `-terminal`.
- Le serveur sait mener la relève du chef : avec `-chef-dir <dossier du board>`, il arrête l'ancien chef quand une relève est prête, supprime ses restes puis lance le nouveau (`claude --bg --agent chef -n chef`) dans son propre scope systemd, de sorte qu'il survive au redémarrage du service. Il ne touche que les sessions nommées `-chef-name`. Options : `-handover-env` (variables du serveur passées au chef ; défaut `PATH,HOME,USER,LANG,XDG_RUNTIME_DIR,DBUS_SESSION_BUS_ADDRESS,SSH_AUTH_SOCK,GITHUB_API_TOKEN,ANTHROPIC_BASE_URL`), `-chef-name`, `-chef-agent`, `-handover-scope`. Sans `-chef-dir`, rien ne change.
- Le kanban se souvient des colonnes que tu as ouvertes ou fermées, par navigateur : un rafraîchissement ou une nouvelle visite ne les remet plus à l'état par défaut (sur téléphone, « À valider » et « À tester » ouvertes seules). Le choix n'était gardé que le temps de la page.
- Un point auquel tu as déjà répondu depuis la page (pas encore fermé par la session) n'est plus compté dans « N points t'attendent », la pastille du rail, l'icône de l'onglet ni le lien « N dans d'autres projets » ; il reste dans la liste.
- Le chef passe le relais par la base : `chef-board chef handover ready --text -` dépose sa passation (relève), `chef-board chef handover status` montre la relève ouverte et `chef-board get handover` rend la dernière passation reprise. Change le schéma de la base : sauvegarde-la avant (`docs/install.md`). Mets à jour `chef-board` d'abord (il migre), puis redémarre le serveur (un serveur plus ancien que la base démarre mais répond « base indisponible » jusqu'à son redémarrage ; seul l'ancien `chef-board` refuse).
- Terminal : une touche morte (^ puis e) ne double plus le caractère dans Firefox sous Linux : « tête » arrivait en « teê  te », avec la lettre de base et des morceaux de texte déjà tapé. xterm.js ne reçoit plus la touche morte ni les touches tapées pendant une composition ; le caractère composé arrive une fois.
- Terminal : Maj+Entrée fait un retour à la ligne dans le message de claude, comme Alt+Entrée, au lieu de l'envoyer.
- Les PR d'une carte (kanban et carte de session) s'affichent « PR dépôt#n » (ex. « PR claude-chef-ui#205 ») au lieu du seul numéro, ambigu entre dépôts : GitHub, Codeberg (Forgejo) et Bitbucket Server (Stash), dont les URL s'affichaient jusqu'ici en entier. Le survol montre l'URL complète ; une URL non reconnue reste affichée en entier.

## v0.13.0 - 2026-12-07

- Choisir une session dans la liste rouvre l'onglet où on l'avait laissée : repasser du tableau à la session de chef ramène au terminal, pas au transcript. La mémoire est propre à chaque navigateur (localStorage) et s'oublie au bout de 6 heures ; le bouton Retour, un lien direct ou une actualisation de la liste ne l'appliquent jamais.

## v0.12.0 - 2026-12-07

- Terminal : Ctrl+W reste au navigateur (fermer l'onglet), la page ne le reçoit jamais ; Ctrl+Retour arrière envoie ^W (effacer le mot précédent) à sa place, au lieu d'effacer un seul caractère. Au téléphone, un bouton « Ctrl W » rejoint la rangée de touches. Tant que le terminal est connecté, quitter la page (un Ctrl+W par réflexe) demande confirmation. Dans Chromium, une fenêtre d'application (Menu › Enregistrer et partager › Créer un raccourci › « Ouvrir dans une fenêtre ») laisse passer Ctrl+W lui-même ; Firefox le garde toujours.
- Terminal : une copie faite dans claude arrive dans le presse-papiers du navigateur aussi quand le serveur tourne sur une autre machine (sans presse-papiers natif, claude copie par la séquence OSC 52, que la page ignorait). Les demandes de lecture du presse-papiers restent ignorées ; une copie refusée par le navigateur s'affiche dans l'état du terminal.

## v0.11.0 - 2026-12-07

- Le terminal des sessions suit le thème de la page : fond, encre et palette ANSI claire le jour, sombre la nuit, avec bascule à `prefers-color-scheme` sans recharger ; police `"Codelia", monospace`, taille recalculée quand elle est chargée. Toutes les couleurs ANSI ont un contraste d'au moins 4,5 : 1 sur le fond, sauf le noir ANSI du thème sombre (couleur de fond de badges, volontairement discrète). Le cadre du terminal prend le fond du thème, avec une marge et des coins arrondis.
- Terminal sur téléphone : sous le terminal, une rangée de touches (Échap, ↑, ↓, Entrée, Tab, ⇧Tab, Ctrl C, 1, 2, 3) sur les écrans tactiles, qui ne ferme pas le clavier ouvert, et un champ de saisie pour écrire une phrase avec la correction du téléphone ou la dicter : « Envoyer » la colle dans la session (collage entre crochets respecté) puis envoie Entrée. Au poste, le champ est replié derrière un bouton « Saisie ».
- Sur un point ouvert dont la session est un terminal ouvrable, un bouton « Ouvrir le terminal » (à côté de « Où répondre ») mène à son terminal.

## v0.10.0 - 2026-12-07

**Changement de schéma : sauvegarde la base avant de mettre à jour.** La migration 17 ajoute
l'auteur de la création d'une carte (`created_by`), la migration 18 la limite de sessions en cours
(`session_limit`), la migration 19 l'auteur de la note d'une carte (`note_by`, `note_at`,
`note_sendback`), sans retour : installe `chef-board` et `claude-chef-ui` ensemble et redémarre le
serveur.

- Une seule vue « Tableau » : le kanban, avec le mot du chef, les ressources prises et le tiroir.
  Disparaissent la vue « Backlog » (un lien `#backlog` mène au tableau), « T'attend » (les points
  sont sur leur carte, ou dans « Hors carte »), « Fait aujourd'hui », « Projets », « Jours
  précédents », « Détail » et le chiffre « faits aujourd'hui ».
- Nouvelle option `-terminal` (désactivée par défaut) : le serveur ouvre le terminal d'une session (`claude attach`) par un WebSocket, derrière la connexion Authelia de moins de 12 h (`-terminal-auth-max-age`). `-terminal` exige `-oidc-issuer` (sans lui, chaque terminal aurait été refusé) et refuse de démarrer sinon.
- Terminal dans la page (avec `-terminal`) : la vue d'une session vivante d'arrière-plan gagne un onglet « Transcript | Terminal » (fragment `#<id>/terminal`), avec xterm.js embarqué. La page dit l'état du terminal (connexion, coupure et reprise, session terminée, reconnexion Authelia requise, trop de terminaux), le ferme en quittant la vue et 30 s après le passage en arrière-plan. Le thème, la police et le clavier du téléphone viennent dans des PR suivantes. La CSP admet les feuilles de style du serveur (`style-src 'self'`) pour celle de xterm.js.
- Le backlog montre sous son en-tête le mot du chef et les ressources prises, et des boutons
  « Rappels », « Consignes », « Notes », « Frictions » qui ouvrent un tiroir à droite, avec aussi la
  liste de toutes les ressources.

- Le backlog montre chaque point ouvert : un bloc « Hors carte » au-dessus des colonnes pour ceux
  qui n'ont pas de carte affichée, une pastille « N points » sur un groupe « En attente » ou un
  projet replié, et, avec un projet choisi, un lien « N dans d'autres projets ».

- La page ne contient plus de script en ligne : son code est servi par `/app.js` (et celui de la page de retour de connexion par `/return.js`), et la CSP n'admet plus `'unsafe-inline'` pour les scripts.
- Les contrôles de l'en-tête (pause, limite de sessions, projet) ont la même hauteur et la même
  allure ; « Nouveau projet » devient un bouton « + ».

- La pastille « N nouvelles » d'un projet replié ne compte plus que les cartes nouvelles de sa
  colonne, au lieu de celles du projet dans toutes les colonnes.

- Une carte en « Relecture » dont toutes les PR ont été fermées sans fusion affiche « PR fermée
  sans fusion » (2 min 30 au plus après la fermeture) : le chef la renvoie en cours ou la remet en
  Prêt. Une PR ouverte, fusionnée ou d'état illisible la retient, comme pour « fusionnée, à passer
  À tester ».

- `wait board` rejoue son départ à chaque battement tant que la base était indisponible au lancement :
  le vieux traitement du chef s'efface et la page ne dit plus « le chef s'en occupe » jusqu'à 15 min.

- Avant d'appliquer une migration, `chef-board` copie la base à côté d'elle, en `board.db.avant-mig<N>-<date>` (droits 0600, `N` = première migration appliquée), par exemple au premier appel après une mise à jour. Une base neuve ou déjà à jour n'est pas copiée ; si la copie échoue, la migration n'a pas lieu. Les copies ne sont jamais supprimées. Pour restaurer : arrête le serveur, supprime `board.db-wal` et `board.db-shm`, copie la sauvegarde sur `board.db` (`docs/install.md`).
- Le chef ou la session assignée peut renvoyer une carte « à tester » en construction, sur ton
  retour donné en chat ou dans la session (`item move <carte> build --note "<ton retour>"`, note
  obligatoire). La carte dit qui a relayé : « Ton retour (chat, relayé par le chef) » et « renvoyée
  par le chef à 10 h 12 », « retenue pendant la pause complète » en pause complète ; aucun geste
  n'est écrit, le chef n'est pas réveillé. Ta note de renvoi ne devient plus « Note du chef » au
  bout d'une heure, et ne reste plus sur la face quand la carte est repassée en construction par la
  relecture. Une note posée par une session dit « Note de ‹session› ». La migration rattrape les
  renvois faits depuis la page de moins de 30 jours ; `get items --json` sert `noteBy`, `noteAt` et
  `noteSendback`, que l'import relit.

- Limite de sessions en cours, 3 par défaut, de 1 à 20 : une carte prête ne démarre plus sur une
  session neuve quand la limite est atteinte (`item move` refusé, comme pendant la pause) ; une carte
  donnée à une session qui en porte déjà une passe toujours. Chaque session non terminée compte pour
  une, un relecteur pour la session de la carte qu'il relit. La page montre « n/limite sessions »
  avec − et + à côté de la pause (les sessions comptées en infobulle, ambre à la limite), et
  « limite atteinte » sur chaque carte prête qu'elle retient ; monter la limite réveille le chef.
  `chef-board chef set --session-limit <n>` la règle aussi, `chef-board get chef --json` sert
  `sessionLimit` et `sessionsActive`.

- Une carte créée par le chef ou une session naît « nouvelle » (pastille et « Lu »), à valider comme
  prête ; celles que Gabriel crée depuis la page, et les cartes d'avant la mise à jour, ne le sont
  pas. Un déplacement par Gabriel (Valider, Écarter, Vu, Renvoyer…) vaut lecture.
- L'en-tête de chaque colonne du kanban compte ses cartes nouvelles et les points de ses cartes qui
  attendent la réponse de Gabriel.
- Ces comptes sont des chiffres courts : le nombre de cartes, puis une pastille par compte avec son
  pictogramme (sablier : en attente ; point : nouvelles ; bulle : points sans réponse), sur une ligne,
  avec une infobulle qui dit ce qu'elle compte. Fini « 19 + 1 en attente » coupé sur deux lignes.
- `chef-board wait board` transmet un geste de la page 15 s après sa dernière écriture au lieu de 60 s
  (`--quiet` règle toujours cette durée). La page lit cette durée du serveur (`wakeQuietMs`) pour dater
  le retard d'un geste : une seule source.
- La carte du backlog est plus légère : « nouveau » devient un point orange à côté de la frise d'étape ; un
  clic dessus marque lu (plus de bouton « Lu »), l'état passe en gris sous le titre, une ligne grise
  regroupe la session, la durée et les PR, et un point ouvert de la carte reste sur la face. Le Détail
  se lit en deux onglets, État et Demande (ou Carte).
- Sur une carte sans frise (Prêt, À valider, À tester), le point « nouveau » est en tête du titre, qui
  s'enroule autour de lui, et non sur une ligne à lui ; sur une carte en cours, il précède la frise (à droite
  il se confondait avec la poignée de glisser, et la carte avait deux versions). La note du dernier déplacement dit de qui elle est (« À tester : », « Ta note : »
  après un renvoi, « Note du chef : ») et cède la face à un dernier état écrit après elle (elle reste dans
  le Détail). Les alertes de la carte (session arrêtée, PR fusionnée…) tiennent sur une seule ligne.
- Sur la face d'une carte, l'en-tête d'un point ouvert garde son badge, son genre et son âge sur une seule
  ligne : le nom de session n'y figure plus (il reste dans « T'attend » et dans la ligne de la carte).
- Les boutons d'action d'une carte (Valider, Écarter, Vu, Renvoyer…) sont plus fins : 28 px de haut au lieu
  de 36, et leur champ de note aussi.
- Le rail de navigation n'affiche plus l'icône de pause, replié comme déplié : le bandeau suffit.
- Le « Détail » d'une carte titre chaque bloc : « Dernier état · session · âge », puis « Carte » (ou
  « Demande de Gabriel »), séparés. « par session » ne semble plus signer le texte de la carte.
- `chef-board wait replies` est retirée : `wait board` la remplace (réponses de Gabriel et gestes de la
  page). La commande sort en erreur et renvoie à `wait board`.
- La page dit pourquoi une carte prête ne part pas encore, où en est un renvoi, et si le chef a pris
  la pause ; un geste resté plus de 5 minutes sans être pris passe en alerte.

## v0.9.0 - 2026-12-06

**Changement de schéma : sauvegarde la base avant de mettre à jour.** Cette version applique la
migration 16 (le journal des gestes et six colonnes de la ligne du chef), sans retour : un binaire
plus ancien refuse ensuite la base. Installe `chef-board` et `claude-chef-ui` ensemble et redémarre
le serveur.

- `chef-board wait board` attend les réponses et les gestes de la page (carte validée, renvoi,
  pause), une minute après la dernière écriture de la page ; `gesture done`, `gesture hold`,
  `gesture release` et `list gestures` tiennent le journal des gestes. `list items --state <état>`
  sans `--project` range désormais les cartes comme la colonne de la page, tous projets mêlés
  (avant : par projet, puis par colonne) ; avec `--project`, ou sans `--state`, rien ne change.

- Rail des sessions : les noms ne sont plus coupés net. Le rail est une liste qui défile seule, entre
  les icônes Tableau/Backlog et le bouton Déplier ; avant, toute la colonne défilait et le haut ou le
  bas des pastilles passait sous le bord de la colonne ou sous le bouton (« reveil-ge », « autres-llm
  etn »), sans « … ».

## v0.8.0 - 2026-12-06

**Changement de schéma : sauvegarde la base avant de mettre à jour.** Cette version applique six
migrations (10 à 15, de la version 9 à la 15), toutes additives (colonnes et table
`point_replies` ajoutées, rien de supprimé), mais sans retour en arrière : un `chef-board` ou un
serveur plus ancien refuse ensuite la base. Copie le fichier SQLite du tableau avant le premier
lancement du nouveau binaire.

- Réponses aux points : la page dit quand le chef n'écoute pas. `chef-board wait replies` écrit un
  battement en base au départ puis toutes les 30 s (migration 15, colonne `listening_at` de la
  table `chef`) et l'efface quand on l'arrête (Ctrl-C, SIGTERM) ; sans battement depuis 90 s, ou
  jamais, chaque zone de réponse affiche « Le chef n'écoute pas les réponses : … dis-le-lui dans le
  chat » (en rouge, au-dessus du champ), et l'alerte apparaît ou disparaît d'elle-même. Un
  `wait replies` d'avant cette version ne bat pas : il faut relancer le nouveau binaire.

- Cartes : `chef-board item add … --requested "<date et circonstance>" --as chef` crée directement
  « prête » la carte d'une tâche que Gabriel a demandée explicitement dans le chat (migration 14,
  colonne `requested`). Réservé au chef, mention obligatoire (une ligne), refusé à toute autre
  session et avec `--state` ; la carte affiche « Demandée par Gabriel : … » sur la page et
  `list|get items --json` rend `requested`. Le reste est inchangé : « Reprendre » la renvoie à
  valider, le chef la lance ensuite avec `item move … design|build`.
- Rail des sessions (colonne réduite) : un nom de plus de 18 caractères est coupé par « … » dans le
  texte même (plus de nom tronqué sans signe), et les noms jusqu'à 18 caractères passent en entier
  (quotas-colonne, pause-domaine) ; le nom entier reste en infobulle.
- Cartes : « d'autres PR à venir » (`chef-board item set <carte> --more-prs true|false`, migration 13)
  pour une carte qui couvre plusieurs PR : tant qu'il est posé, la carte n'est pas signalée « PR
  fusionnée » quand les PR listées sont toutes fusionnées ; ajouter une nouvelle PR le lève. La
  carte le dit discrètement sur la page, `list|get items --json` le rend (`morePrs`).
- Contradictions : la session de rôle `reviewer` posée sur une carte s'affiche « relue par », sans
  alerte, quel que soit l'état de la carte (une carte à plusieurs PR reste en implémentation pendant
  la relecture de l'une) ; elle ne passe plus en « travaillée par » orange.
- Contradictions : « PR fusionnée » sur une carte en conception ou en implémentation ne se lève plus
  dès qu'une de ses PR est fusionnée, mais quand toutes ses PR (hors fermées sans fusion) le sont ;
  une carte dont une PR est encore ouverte ou en brouillon n'est plus signalée à tort.
- Kanban : le dernier état de chaque carte, marqué « nouveau » jusqu'au clic sur « Lu » ; les points
  qui t'attendent s'affichent sur leur carte et tu y réponds depuis la page ; Projets compte les
  cartes nouvelles, et un groupe « En attente » ou un projet replié dit les cartes nouvelles qu'il
  cache.
- Pause du chef depuis la page : sélecteur Normal, Pause démarrage, Pause complète sur le Tableau et
  le Backlog, bandeau qui dit depuis quand et ce qui tourne encore, « en pause » sur la colonne
  « Prêt », icône pause sur les liens de navigation.
- Points : rattachés à leur carte (`chef-board point open|edit --item <carte>`) ; Gabriel peut y
  répondre depuis la page (sauf aux accords, qui se donnent dans la session) ; le chef attend les
  réponses avec `chef-board wait replies` et les marque transmises par `chef-board point
  forwarded <point> --upto <n>`. Une carte portée par un point ouvert ne se retire pas
  (`item rm`). `list items --json` et `get items` servent aussi `newAt`.
- Cartes : un dernier état, écrit en entier par `chef-board item status <carte> --text … --as …`
  (1 200 caractères au plus, 120 pour la première ligne), avec son heure et son auteur ; poser ou
  lever l'attente d'une carte la rend aussi nouvelle ; la page pourra la marquer lue.
- Colonne de gauche : les quotas restent collés en bas, juste au-dessus de « Réduire », quel que soit
  le nombre de sessions (avec peu de sessions ils flottaient au milieu) ; avec beaucoup, leur dernière
  ligne n'est plus cachée par le bouton.
- Kanban : la pastille d'une colonne compte les cartes à lancer et dit à part celles en attente
  (« 6 + 2 en attente »), comme l'en-tête d'un projet ; plus de « Prêt 12 » dont la moitié ne se lance pas.
- Messages : le langage d'un bloc de code (` ```go `) s'affiche au-dessus du bloc ; un texte collé
  après les ``` d'ouverture devient la première ligne du bloc (un bloc ` ```texte``` ` tient sur une
  ligne) ; `a_https://x` n'est plus un lien. Appels d'outils : un appel dont les arguments sont
  des tableaux ou des objets a un résumé (`batch[2] container{}`), et `AskUserQuestion` montre sa
  première question.
- Pause du chef : `chef-board chef set --pause start|full` et `--resume` ; pendant une pause,
  aucune carte prête ne démarre.
- Kanban : les contradictions des cartes (« fusionnée, à passer À tester », session arrêtée,
  « travaillée par ») apparaissent et disparaissent sans recharger la page. Le serveur les relit
  toutes les 30 s tant qu'une page est ouverte (la forge garde chaque PR 2 minutes, sans appel de plus quand aucune carte en
  cours ne porte de PR) et dès que le tableau change, et ne pousse que ce qui change, sur le flux
  du tableau (événement `contradictions`). La page ne les interroge plus ; la route
  `GET /api/board/contradictions` disparaît. Un échec de lecture du tableau est journalisé.
- Kanban : les boutons ↑ ↓ de « Prêt » sont retirés ; la poignée ⠿ (glisser-déposer, souris et
  doigt) range les cartes de « À valider », « Prêt » et « À tester ».
- Masquage : un mot de passe échappé pour le shell (`PGPASSWORD=\!S3cr3tPass`) est masqué en entier,
  le backslash et la suite ne fuient plus.
- Kanban : une PR fermée sans fusion est abandonnée, la contradiction « fusionnée, à passer À
  tester » l'ignore. Une carte en relecture dont les PR restantes sont toutes fusionnées est
  signalée même si une autre PR a été fermée ; sans PR fusionnée, rien n'est signalé.
- Kanban, « Tous les projets » : un seul sous-groupe « En attente (N) » en bas de chaque colonne,
  après tous les projets, au lieu d'un par projet ; déplié, chaque carte rappelle son projet. Un
  projet replié n'y met pas ses cartes. L'en-tête d'un projet compte à part celles parties en bas :
  « Dotfiles (1 + 2 en attente) ».
- Kanban : une carte en relecture montre sa session de revue (rôle `reviewer`) par « relue par
  review-<n> », sans alerte, au lieu de « travaillée par » en orange. Une autre session qui travaille
  la carte sans en être l'assignée reste une alerte.
- Grand écran : le bouton « Réduire », en bas de la colonne de gauche, la réduit en rail de 4,5 rem
  pour laisser la place au kanban. Le rail garde Tableau et Backlog (icône, badge sur son coin) et
  une tuile par session non terminée, chef compris : point d'état, nom écrit à la verticale ; la
  tuile qui t'attend est cerclée et auréolée, et celles qui t'attendent ou sont bloquées passent en tête (le rail défile, le bouton Déplier reste collé en bas). Nom et état en infobulle, un clic ouvre la session ;
  une erreur de la liste y devient un « ! ». Le choix est gardé dans le navigateur ; sur
  téléphone, rien ne change.
- Kanban : « Modifier », dans le détail de chaque carte, change son titre et son texte (ajouter un
  détail ou une question, renommer). Le serveur l'enregistre comme les autres gestes de la page
  (`POST /api/board/items/<id>/edit`). Entrée dans le titre ou Ctrl+Entrée dans le texte
  enregistrent, Échap annule. Le détail est désormais présent sur toutes les cartes, même sans
  texte.
- Kanban : dans chaque colonne sauf « Fait », les cartes en attente forment en bas un sous-groupe
  « En attente (N) », replié par défaut ; un clic le déplie, et ce choix est gardé par colonne dans
  le navigateur. Une carte en attente dont l'échéance est atteinte n'est pas repliée : elle reste en
  tête avec son alerte.
- Kanban, « Tous les projets » : un clic sur le nom d'un projet replie ses cartes dans toutes les
  colonnes (les autres projets restent visibles) ; le choix est gardé dans le navigateur.

## v0.7.0 - 2026-12-05

- Kanban : une mise à jour reçue en direct (carte, session) ne ramène plus les colonnes en haut ;
  chaque colonne, la vue et la page gardent leur défilement.
- Kanban sur téléphone (moins de 900 px) : les colonnes empilées suivent l'ordre du flux, À valider,
  Prêt, En cours, À tester, au lieu de mettre À tester en 2e. Les dispositions à 2 et 4 colonnes
  ne changent pas.
- « Plus tard » est retiré : ses entrées sont des cartes du backlog, en attente ou datées. La page
  n'a plus le bloc « Plus tard » ; `/api/board` ne porte plus `later` ; `chef-board later
  add|edit|rm`, `list later` et `get later` répondent par un message qui renvoie à `item add|set
  --waiting … --due …` et `list items --due`, et l'import refuse une clé `later` non vide.
  Migration de schéma 9 (suppression de la table `later`), refusée sans rien toucher tant qu'il
  reste une entrée : passer d'abord `docs/plans/2026-12-05-cartes-attente-migration.sh`. Serveur
  et `chef-board` se déploient ensemble.
- Glisser-déposer dans le kanban : la poignée ⠿ d'une carte la range parmi celles de son projet
  dans « À valider », « Prêt » et « À tester », à la souris comme au doigt. Les boutons ↑ ↓ de
  « Prêt » restent.
- Glisser-déposer : pendant le glisser, les cartes voisines s'écartent et ouvrent une place en
  pointillés à l'endroit où la carte arrivera ; la carte glissée est un peu réduite.
- Bouton « Nouveau projet » dans la vue Backlog : identifiant et titre, dépôt facultatif. Le projet
  créé est choisi en haut ; un identifiant déjà pris est refusé, sans écraser le projet existant.
  Nouvelle route `POST /api/board/projects`.
- Une nouvelle carte, créée depuis la page (« Nouvelle idée ») ou par `chef-board item add`, arrive
  en haut de la colonne « À valider » de son projet, et non plus en bas.
- Kanban : une carte montre son échéance (« Échéance 07/12 », en alerte une fois atteinte, sauf
  dans « Fait ») et son attente (« En attente : … », carte atténuée). « À valider », « Prêt » et
  chaque étape d'« En cours » rangent les cartes à lancer avant celles en attente, et dans chaque
  groupe les datées d'abord, par échéance, puis le rang ; dans « Prêt », les cartes en attente
  passent sous l'intertitre « En attente », une fois par projet. La poignée ⠿ (« À valider »,
  « Prêt », « À tester ») et ↑ ↓ (« Prêt ») ne rangent plus que les cartes sans échéance ni
  attente, entre elles. « Ensuite : » du bloc Projets
  nomme la première carte prête qui n'attend rien.
- Cartes en attente et échéances : `chef-board item add|set --waiting … --due AAAA-MM-JJ` (une
  valeur vide les lève). Une carte en attente ne se lance pas : le passage de « Prêt » à conception
  ou implémentation est refusé tant que l'attente n'est pas levée (`item set <id> --waiting ""`).
  `list items` range les cartes par projet et par colonne, et chaque colonne comme la page le
  fera : les cartes à lancer avant celles en attente, les datées d'abord, par échéance, puis le
  rang ; `list items --due` liste les cartes dont l'échéance est atteinte, ni faites ni écartées.
  `/api/board` et l'import portent `waiting` et `due`. Migration de schéma 8 (deux colonnes) :
  serveur et `chef-board` se déploient ensemble.
- Colonnes du kanban selon la largeur de la fenêtre : à partir de 1400 px, les quatre sur une
  rangée dans l'ordre du flux (À valider, Prêt, En cours, À tester) ; de 900 à 1399 px, deux par
  rangée, À valider | À tester puis Prêt | En cours ; en dessous, empilées (À valider, À tester,
  Prêt, En cours). « Fait » reste en dessous, sur toute la largeur, repliée.
- Bouton « Reprendre » sur une carte prête du kanban : il la renvoie dans « À valider ». Seul
  Gabriel, depuis la page, peut faire ce retour (`ready → validate`).
- Contradictions sur les cartes du backlog : une carte en cours dit, par une pastille et une
  phrase, que sa session assignée est arrêtée, finie ou absente (« session arrêtée »), qu'une de
  ses PR est fusionnée alors qu'elle est en conception ou en implémentation (« PR fusionnée »),
  que toutes ses PR sont fusionnées alors qu'elle est en relecture (« fusionnée, à passer À
  tester »), et toute carte, qu'une autre session que l'assignée y travaille (« travaillée par
  … »). Rien n'est déplacé. L'état des PR vient de `gh pr view` (GitHub seulement, chaque PR lue
  au plus toutes les 2 minutes, seulement pour les cartes en cours et vue Backlog ouverte) ; sans
  `gh` dans le `PATH` du serveur, ou pour une autre forge, rien n'est signalé des PR. Nouvelle
  route `GET /api/board/contradictions`.
- Les étapes de projet (`chef-board project step …`) et `project set --next` sont retirés au profit
  des cartes du backlog (`chef-board item …`) : l'avancement d'un projet, « Ensuite : » et « En
  cours : » de la page viennent de ses cartes, et `/api/board` n'envoie plus `steps` ni `next`. La
  migration de schéma qui supprime `project_steps` et la colonne `next` refuse de s'appliquer tant
  qu'il reste une étape ou un `next` non vide, et la base n'est alors pas modifiée : migre-les
  d'abord vers les cartes avec chef-board v0.6.0 (`docs/plans/2026-12-05-backlog-migration.sh`,
  puis `project set <projet> --next ""`). Une base en version 3 ou moins dont un projet a un texte
  « fait » ou « reste » ne migre plus directement : ces textes deviennent des étapes, que la
  migration refuse ; passe-la d'abord par chef-board v0.6.0.

## v0.6.0 - 2026-12-05

- Connexion par Authelia (OpenID Connect) : `-oidc-issuer`, `-oidc-client-id` et `-oidc-users`
  (liste séparée par des virgules) activent une connexion par un client public (PKCE, sans secret)
  de l'Authelia indiqué. La session dure 30 jours glissants, 90 au plus depuis la connexion, et
  survit aux redémarrages (clé de signature `session-signing.key` dans
  `~/.local/state/claude-chef-ui/`, créée en 0600 ; la supprimer coupe toutes les sessions). Elle
  tient en deux moitiés : un cookie `HttpOnly` et une clé que la page garde dans son
  `localStorage`. Avec OIDC, la coquille de la page est publique, les données restent derrière la
  session, et le mot de passe seul (`CLAUDE_CHEF_UI_HASH`, toujours obligatoire) n'est accepté que
  depuis la machine du serveur, par `/auth/basic` ou `curl -u`. Sans `-oidc-issuer`, rien ne change,
  sauf qu'une `Origin` étrangère sans mot de passe reçoit 403 au lieu de 401. Nouvelles
  dépendances : `github.com/coreos/go-oidc/v3` et `golang.org/x/oauth2`.
- `-listen` est répétable (une écoute TLS par adresse, même certificat) ; le certificat porte les
  hôtes de toutes les adresses. Une adresse en double ou sans port valide refuse le démarrage ;
  cela vaut aussi sans OIDC : le port 0 et les noms de service (`:https`) sont désormais refusés,
  seul un port numérique de 1 à 65535 est accepté.
- Le journal gagne `auth login start|ok|refused`, `auth session renewed|invalid` (avec
  `X-Forwarded-For` derrière `tailscale serve`) et `oidc discovery`, et la ligne d'accès `user` et
  `auth`.
- Le backlog s'écrit depuis la page : Valider et Écarter (note facultative) sur une carte à valider,
  ↑ et ↓ pour l'ordre des cartes prêtes, Vu et Renvoyer (note obligatoire, retour à l'implémentation
  pour la même session) sur une carte à tester, et un champ « Nouvelle idée » qui crée une carte à
  valider. Un geste refusé s'affiche sur la carte. Routes `POST /api/board/items`,
  `/api/board/items/{id}/move` et `/api/board/items/{id}/rank`, acteur `gabriel`, qui exigent un
  en-tête `Origin` de la même origine et un corps JSON ; les pages ouvertes reçoivent le tableau
  aussitôt. Une écriture qui suit le remplacement de la base va dans la nouvelle. En mode `-socket`
  (déprécié, sans mot de passe), ces routes n'existent pas.
- La page montre le backlog : un bouton « Backlog » dans la barre latérale ouvre une vue kanban,
  cinq colonnes (à valider, à tester, prêt, en cours, et fait repliée sur toute la largeur), qui
  passent à la ligne quand la fenêtre est étroite (écran partagé) au lieu de défiler à l'horizontale
  ; une longue colonne défile en elle-même, sauf au téléphone. « En cours » réunit conception,
  implémentation et relecture : chaque carte y montre son étape dans une frise. Un sélecteur de
  projet (« Tous les projets » groupe par projet), et sur chaque carte l'assigné avec son rôle, son
  état et sa phrase « maintenant », les PR, la note et depuis quand l'état tient. La pastille du
  bouton compte les cartes à tester. L'en-tête du tableau ajoute « N à valider · N à tester » dès
  qu'il y a des cartes, et « Fait aujourd'hui » compte les cartes passées à tester ou faites dans la
  journée (« dispo », « vu ») avec les lignes faites qui ne sont pas d'une carte ; celles qui citent
  l'URL d'une PR de carte passent dans « Détail ». L'avancement d'un projet vient du serveur
  (`progress`, étapes tant qu'il y en a, cartes ensuite) ; un projet sans étape montre sa prochaine
  carte « Prêt » et ses cartes en cours. `/api/board` porte `items` (sans les cartes écartées),
  `progress` et `item` des lignes de session.

## v0.5.4 - 2026-12-05

- `-tls-name <nom DNS ou IP>` (répétable) ajoute des noms au certificat auto-signé : le nom par
  lequel on atteint le serveur quand `-listen` ne le donne pas (port NATé écouté en `0.0.0.0`).
  Changer la liste refait le certificat, et le navigateur redemande une exception.

## v0.5.3 - 2026-12-05

- `claude-chef-ui` n'a plus besoin de Caddy : il écoute sur un port TCP (`-listen`, défaut
  `127.0.0.1:8743`), sert en HTTPS avec un certificat auto-signé (créé dans
  `~/.local/state/claude-chef-ui/tls/`, réutilisé d'un démarrage à l'autre ; une exception à accepter
  une fois dans le navigateur) et vérifie lui-même la basic auth, utilisateur `gabriel`, hash bcrypt
  de `CLAUDE_CHEF_UI_HASH` (obligatoire). Comparaison en temps constant, un seul bcrypt à la fois,
  429 au-delà de 10 mots de passe refusés par minute (`-max-auth-failures`), journal d'accès (une
  ligne par requête, une à l'ouverture d'un flux). `-socket` reste accepté une version de plus
  (déprécié, sans TLS ni mot de passe) ; `-listen` et `-socket` ensemble sont refusés. Nouvelle
  dépendance : `golang.org/x/crypto` (bcrypt).
- La jauge de la semaine porte une légende : chaque cran est nommé par le jour qui contient le plus
  de ses heures travaillées (8 h à 18 h, heure de Paris ; à égalité, le jour où il finit), le cran
  courant en gras, et l'infobulle donne ses bornes (« ven. 4 21:00 → sam. 5 21:00 »). Les crans
  vont de l'heure de remise à zéro à la même heure, pas de minuit à minuit : avec une remise à zéro
  à 21 h, le cran du vendredi 21 h au samedi 21 h s'appelle « sam. 5 ». Cette heure est lue dans
  les données, pas fixée dans la page, et le calcul suit le changement d'heure.
- La vue d'une session affiche son modèle actuel et son effort de raisonnement dans l'en-tête
  (« opus-5-5 · xhigh »), lus sur la dernière réponse du transcript ; ils changent quand la session
  change de modèle. L'effort manque aux transcripts qui ne l'enregistrent pas : seul le modèle
  s'affiche alors.
- Le détail et le résumé de tous les appels d'outils d'un transcript (Bash, WebFetch, Write, outils
  MCP, etc.) masquent les identifiants : en-tête `Authorization`, jetons `Bearer`, `clé=valeur`
  (password, secret, token, key), `-u user:pass`, identifiants dans une URL, `--password`, préfixes
  connus (`ghp_`, `sk-`, AWS, Vault…) et longues suites hex ou base64 (`[masqué]`). Le masquage
  vient de `Crocmagnon/memo` (`redact.go`).
- Le backlog par projet, à la CLI (la page ne le montre pas encore) : `chef-board item add|set|move|pr
  add|rank|rm` tient une carte par fonctionnalité, d'« à valider » à « fait » (états `validate`,
  `ready`, `design`, `build`, `review`, `trial`, `done`, plus `dropped`, écartée et purgée après 30
  jours). Une carte naît à valider ; valider, marquer vu et renvoyer sont réservés à Gabriel, qui n'agit que
  depuis la page, et la CLI refuse `--as gabriel`. `list items [--project …] [--state …]` les lit,
  `session set --item <carte>` dit la carte qu'une session travaille, et `import` verse des cartes
  (`items`) dans tous les états, même dans une base déjà remplie. Une base existante migre à la
  première ouverture par ce binaire (version 6). L'avancement d'un projet sans étape se calcule sur
  ses cartes ; `project rm` refuse un projet qui a des cartes.

## v0.5.2 - 2026-12-05

- Tableaux Markdown des messages : un tableau de plus de 64 colonnes, ou les tableaux d'un message
  au-delà de 5 000 cellules en tout, s'affichent en texte au lieu de bloquer la page (quelques Kio
  de « | » donnaient des millions de cellules) ; les cellules en trop d'une ligne vont dans sa
  dernière cellule au lieu d'être perdues.
- `chef-board tokens [--days <n>] [--top <n>] [--json]` relève les tokens des transcripts par
  session, rôle et modèle (pondérés par les prix publics) et les tours de relecture par PR. Il
  ne touche pas à la base du tableau.
- La carte d'une session dit ce que `claude agents` montre, pas seulement ce que sa ligne écrit :
  « bloquée » (permission demandée), « arrêtée » (aussi quand l'id de session de sa ligne a disparu
  de la vue), « finie », « travaille » même si sa ligne dit « t'attend » ; la carte ajoute « sa
  ligne dit … » quand elle la contredit.
- Les lignes de session ont un rôle (`chef-board session set <nom> --role worker`, 32 caractères
  parmi a-z, 0-9 et `-`), affiché sur la carte ; un long rôle se raccourcit avant le nom. Une base
  existante migre à la première ouverture par ce binaire (version 5) : les lignes gardent un rôle
  vide.
- `chef-board done add` et `friction add` refusent une `--at` à plus de deux minutes dans le futur
  (par exemple une heure de Paris écrite avec un `Z`) ; une date sans heure d'aujourd'hui vaut midi
  à Paris, ou maintenant avant midi.
- Les rappels du chef s'alignent sur la carte de son mot (texte et bord droit), et leur intitulé
  « Rappels du chef » est un vrai titre pour les lecteurs d'écran.
- En thème sombre, la piste des jauges de quota est plus claire : les repères de jour de la jauge
  de la semaine se voient aussi sur la partie vide.
- Avant le premier chargement de la liste des sessions, l'en-tête du tableau n'affiche plus les
  comptes de sessions, « travaillent » et « attendent » (il comptait toutes les lignes du
  tableau) : seulement les faits du jour.

## v0.5.1 - 2026-12-05

- Sur écran étroit, une erreur de chargement des sessions reste visible quand la liste est
  repliée.
- Sur écran étroit (mobile), les sessions sont repliées au chargement de la page, et le bouton qui
  les déplie affiche le nombre de sessions non terminées, chef compris : « Sessions (3) ».
- Le tableau affiche les rappels du chef (`chef-board chef set --reminders …`) sous son mot,
  liens cliquables ; rien quand il n'y en a pas.
- Les heures du transcript (messages, appels d'outils, messages entre sessions) sont en heure
  de Paris, quel que soit le fuseau du navigateur, comme le reste de la page.
- Le chiffre « N sessions » en tête du tableau compte les sessions non terminées, comme le bouton
  des sessions sur mobile : un chef arrêté n'y est plus compté.
- La jauge du quota de la semaine est découpée en 7 jours : un repère par jour, une zone claire pour
  la part permise jusqu'à la fin du jour en cours (derrière le remplissage) et « jour N/7 » à côté
  de la remise à zéro ; sous 80 %, quand la consommation dépasse cette part d'au moins un point,
  seul le dépassement est orange.
- L'icône de l'onglet porte une pastille rouge avec le nombre de points ouverts (9+ au-delà de 9) ;
  rien quand aucun point n'attend.

## v0.5.0 - 2026-12-04

- Un projet porte une liste d'étapes, chacune faite ou à faire, à la place de l'avancement saisi
  et des textes « fait » et « reste » : le compte fait/total se calcule sur les étapes.
  `chef-board project step add <projet> <étape> --title … [--done]` ajoute une étape à la fin,
  `project step done|undo <projet> <étape>` la coche ou la décoche, `project step rm <projet>
  <étape>` la retire ; `project rm` retire aussi les étapes. `project set` refuse désormais
  `--progress`, `--done-text` et `--left` en renvoyant vers `project step`. `list projects` compte
  fait/total sur les étapes, `get projects <id>` les liste (✓ ou ☐, identifiant, titre), et le JSON
  de la CLI comme `/api/board` portent `steps` (`[{id, title, done}]`, `[]` sans étape) au lieu de
  `progressDone`, `progressTotal`, `doneText` et `left`. Sur la page, la barre et « 7/15 » se
  calculent sur les étapes (rien sans étape) et le dépli d'un projet montre les étapes faites (✓)
  puis celles qui restent (☐), liens cliquables. La base passe en version 4 au premier appel de
  `chef-board` : chaque morceau des textes « fait » et « reste » séparé par « ; » devient une étape
  faite ou à faire (`e1`, `e2`…), dans l'ordre, sans perdre de libellé.
- `chef-board project step set <projet> <étape> --title …` renomme une étape sans changer son
  rang ni son état fait ou à faire (`--title -` lit l'entrée standard) ; avant, il fallait la
  retirer puis la rajouter, ce qui la remettait en dernier.
- La page a un favicon (une toque blanche sur fond sombre), servi en `/favicon.svg`.

## v0.4.0 - 2026-12-04

- Nouvelle collection `frictions` au tableau, à la place de `FRICTIONS.md` : une friction a un
  jour, un auteur et un texte d'une ligne, et ne se purge jamais. `chef-board friction add <id>
  --as <session> --text … [--at …]` la note, `chef-board friction rm <id>` la retire, et
  `chef-board friction import <FRICTIONS.md | -> --as <auteur>` verse une fois le fichier existant
  (tout ou rien, la ligne fautive nommée). `list frictions`, `get frictions <id>`, `/api/board` et
  le flux les portent, la plus récente d'abord. Sur la page, un repli « Frictions (N) » entre
  « Notes » et « Jours précédents » : jour, auteur et texte, liens cliquables ; sans friction, pas
  de repli. La base passe en version 3 au premier appel de `chef-board`.
- Nouvelle collection `projects` au tableau : un projet en cours a un titre, un dépôt, une phase,
  un avancement (fait/total), ce qui est fait, ce qu'il reste et sa prochaine étape.
  `chef-board project set <id> [--title …] [--repo …] [--phase …] [--progress <fait>/<total>]
  [--done-text …] [--left …] [--next …]` le crée ou le fusionne, `chef-board project rm <id>` le
  retire ; `list projects` et `get projects <id>` le lisent, et `/api/board` comme le flux portent
  `projects`. La base passe en version 2 au premier appel de `chef-board` : le serveur refuse de la
  lire tant qu'il n'est pas à jour, et un serveur à jour attend cette migration.
- Bloc « Projets » en tête de la colonne de droite du tableau, au-dessus des ressources : une
  carte par projet, le plus récemment mis à jour d'abord, avec son titre, sa phase, son dépôt, une
  barre d'avancement (« 3/7 ») et sa prochaine étape ; un clic déplie ce qui est fait et ce qu'il
  reste. Sans projet, pas de bloc.
- Le mot du chef porte son jour quand il n'est pas d'aujourd'hui : « le chef, hier 09:05 », puis
  « le chef, mer. 02/12 09:05 ».
- « Ressources exclusives », au-dessus de « Plus tard », toujours visible et compact comme sur
  l'ancienne page artifact : une ligne par ressource, son nom et une pastille (qui la tient, ou
  « libre ») ; un clic sur la ligne déplie la file d'attente et la note. Un nom ou un titulaire
  coupé se lit entier au survol ; sans ressource, le bloc affiche « Aucune ressource suivie. ».
- Chaque groupe de « Plus tard » est replié par défaut (« liseuses (4) ») et ne montre alors que
  ses entrées dont l'échéance est atteinte (aujourd'hui ou avant, jour de Paris) ; un clic sur le
  groupe le déplie.
- Les messages entre sessions (« Message de … », « Message à … », « Rapport de … ») sont repliés
  sur une ligne : le correspondant, l'heure et un résumé (le `summary` du `SendMessage` pour un
  message envoyé, sinon la première ligne du texte, sans les `#` d'un titre ni les marques en
  ligne : gras, italique, code, lien). Sur un écran étroit, un nom de correspondant long est
  coupé avant l'heure et le résumé, et se lit entier au survol ou une fois déplié. Dépliés, ils
  montrent le texte entier en markdown ; « Voir tout » disparaît. Les notes que Claude Code
  ajoute à ces messages (cadre d'un rapport de sous-agent, avertissement de motifs suspects en
  tête d'un rapport, note sur le contenu d'artifact écrit par d'autres) sont retirées du texte et
  du résumé, sur leurs formes exactes, et restent lisibles dans un repli discret « note du
  système ».
- Le markdown rend un bloc de code indenté (quatre espaces ou une tabulation), sauf après une
  liste, où l'indentation continue souvent un élément.

## v0.3.0 - 2026-12-04

- Le tableau du chef s'affiche sur la page, en direct : « N points t'attendent », compteurs
  (sessions, travaillent, attendent, faits aujourd'hui), mot du chef avec son heure et « sessions
  vues il y a N min ». À gauche, **T'attend**, trié par priorité puis date, chaque point dépliable
  (contexte avec liens, où répondre, bouton Copier pour `claude attach`), puis **Fait
  aujourd'hui** (jour de Paris) : les 5 plus récents, puis « Voir les N autres ». À droite,
  **Plus tard** groupé par projet (« Autres » en dernier ; datées, engagements, puis idées ;
  3 entrées par groupe avant « Voir les N autres ») et **Ressources**. Repliés en bas :
  consignes, notes, jours précédents. Les replis ouverts restent ouverts d'un tableau au suivant.
  Si le flux se coupe ou que la base est indisponible, un bandeau le dit, le dernier tableau reste
  affiché, grisé, avec l'âge de sa réception, et le flux est rouvert.
- `chef-board import` verse le champ `deployed` d'une ressource dans sa note (« déployé : <valeur> »
  sur une nouvelle ligne si la ressource a déjà une note) au lieu de le laisser dans les champs non
  versés ; le rapport le compte parmi les champs tirés d'un autre champ. Un `deployed` qui n'est
  pas un texte rend l'entrée invalide et bloque l'import (il partait avant dans les champs non
  versés).
- La page change de style : fond en dégradé doux (pêche, lilas, menthe ; teintes de nuit en
  sombre), panneaux en verre dépoli, police Inter ; le thème Catppuccin est retiré, transcript
  compris. La barre latérale commence par « Tableau » (pastille du nombre de points ouverts), puis
  la carte du chef épinglée, les sessions vivantes, « Terminées (N) » replié et les quotas en bas.
  Chaque session est une carte : nom et état (t'attend, travaille, attend, finie, au repos,
  arrêtée), `dépôt · worktree`, ce qu'elle fait d'après le tableau avec son âge, sa PR, ses
  sous-agents en cours. Une ligne du tableau sans session dans `claude agents` reste affichée,
  marquée « hors de la vue agents ». La zone principale montre le tableau (`#tableau`, par défaut)
  ou le transcript de la session choisie. À 400 px, la barre latérale passe au-dessus et se
  replie.
- Les tableaux Markdown des messages sont rendus (alignements, formatage dans les cellules ; un
  tableau large défile horizontalement).
- `GET /api/sessions` donne, pour chaque session vivante, ses sous-agents en cours
  (`subagents` : `description`, `type`, `startedAt`, `unknown`), triés par début, lus dans
  `subagents/agent-*.meta.json`. En cours : ni `finished` ni `stoppedByUser`, et un jsonl modifié
  depuis moins de 15 min (un sous-agent tué n'apparaît plus). Un `meta.json` illisible ou au
  format inattendu donne une entrée `unknown`, journalisée une fois par fichier.
- Chaque appel d'outil dit ce qu'il fait, comme le terminal (« → Bash · Lance les tests »,
  « → Read · chemin du fichier », « serveur · outil » et ses premiers arguments pour un outil MCP),
  et se déplie sur son détail (la commande entière, ou l'entrée JSON, tronquée au-delà de 4 Kio).
  Les appels qui se suivent se regroupent en une ligne repliée « 9 outils : Bash ×6, Read ×3 »,
  mise à jour en direct ; une fin de tâche ou un message la coupe.
- Les messages entre sessions s'affichent : reçus (« Message de … », ou « Rapport de … » pour le
  retour d'un sous-agent) et envoyés par `SendMessage` (« Message à … »), en markdown, repliés
  au-delà de 12 lignes ou 1 200 caractères avec « Voir tout ».
- Nouvelle commande `chef-board` : écrit et lit le tableau de bord du chef dans une base SQLite
  locale (`${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/board.db`, `CHEF_BOARD_DB` ou `-db`),
  une commande par objet (points, sessions, ressources, plus tard, notes, faits, consignes, mot du
  chef) qui valide, pose les dates et fusionne ; lecture en texte ou en JSON ; import unique de
  l'export de la page artifact, tout ou rien, avec un rapport des champs non versés.
- Les URL `http://` et `https://` des messages sont cliquables (ouverture dans un nouvel onglet),
  y compris dans les commandes `!` et `/` et dans la partie `(url)` d'un lien markdown ; la
  ponctuation finale reste hors du lien.
- Le serveur sert le tableau du chef, lu dans la base SQLite de `chef-board` (option `-db`,
  variable `CHEF_BOARD_DB`, défaut `${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/board.db`) :
  `GET /api/board` en JSON et `GET /api/board/stream` en SSE, poussé à chaque changement. Une
  base absente ou illisible donne un 502 (ou `event: error`) qui dit quoi faire, sans empêcher le
  démarrage ; le serveur la reprend seul dès qu'elle est lisible. Il purge au démarrage puis
  toutes les heures les points fermés et les faits de plus de 30 jours (journal `purge du
  tableau`).
- La police Inter 4.1 (SIL OFL 1.1) est embarquée et servie sous `/fonts/inter.woff2`, avec sa
  licence ; la CSP autorise `font-src 'self'`.
- Le transcript rend les lignes à balises du terminal au lieu du XML brut : fin de tâche ou de
  sous-agent en arrière-plan (son résumé, y compris sous la forme de pièce jointe en file),
  commandes `!` et leur sortie, commandes `/` avec leurs arguments, sortie des commandes locales.
  Les commandes sont affichées en texte brut, comme un message de l'utilisateur, sans mise en forme
  markdown. Les séquences d'échappement (couleurs, hyperliens) sont retirées des textes affichés.

## v0.2.0 - 2026-12-04

- La liste des sessions affiche les quotas de l'abonnement : session (5 h) et semaine, avec la
  remise à zéro en heure de Paris et l'âge de la donnée, grisée au-delà de 30 min. Source : le
  fichier `${XDG_STATE_HOME:-~/.local/state}/claude-usage/rate-limits.json`, écrit par la
  statusline ; sans fichier ni fenêtre valide, le bloc est masqué. Un fichier illisible ou aux
  dates aberrantes (millisecondes, futur) est refusé et journalisé ; la page garde alors le dernier
  bloc connu, qui vieillit et se grise.
- Le transcript montre aussi les messages tapés pendant un tour (mis en file) et les points
  d'étape de l'assistant (blocs `thinking` affichés par le terminal), qui manquaient.
- Les messages de l'utilisateur et de Claude sont rendus en markdown : paragraphes, titres, blocs de
  code, listes imbriquées, citations, code en ligne, gras et italique. Les liens s'affichent en
  texte, le HTML reste du texte et les autres lignes du transcript ne changent pas.
- Le flux d'un transcript s'ouvre par un commentaire `: ouvert`, pour que le client voie la
  connexion établie sans attendre le premier événement (hypothèse sur le délai « reconnexion… »).
- Après un `reset` ou un `truncated`, la page ne reprend plus le flux à l'ancien offset (bug de
  la v0.1.0).
- Suites de relecture : `claude agents` est tué dès que sa sortie dépasse la borne (même s'il ignore
  SIGPIPE) et l'erreur n'est plus masquée par le délai ; une réouverture impossible du transcript
  remplacé n'arrête plus le suivi ; l'origine est comparée sans tenir compte de la casse ; la page
  signale une réponse de liste invalide et distingue les messages manqués après une coupure.

## v0.1.0 - 2026-12-04

- Dépôt, outillage (mise, golangci-lint, CI) et types du domaine `sessions` (identifiants validés,
  tri des sessions).
- Adaptateur `claudecli` : liste des sessions par `claude agents --json --all`, avec cache de 2 s,
  délai maximal et journal des changements d'état seulement.
- Adaptateur `transcripts` : recherche, lecture et suivi des transcripts Claude Code (reprise à un
  octet, backlog borné, lignes incomplètes retenues).
- Suites de relecture des adaptateurs : sortie de `claude agents` bornée, entrées invalides
  signalées une fois, suivi qui repart de zéro si le transcript est tronqué ou remplacé, tests
  sous détecteur de courses (`-race`).
- Serveur `claude-chef-ui -socket <chemin>` sur socket Unix (0600, dossier 0700) : page web
  embarquée (liste des sessions rafraîchie toutes les 3 s, transcript en direct par SSE avec
  reprise après coupure), API `/api/sessions` et `/api/sessions/{id}/transcript`, en-têtes de
  sécurité et refus des autres origines. Couleurs Catppuccin (Latte en clair, Mocha en sombre,
  selon le thème du système).
