# Base de tokens (phase 0 de la software factory)

Relevé du 5/12/2026 à 12:10 (Europe/Paris), sur les 3 derniers jours, par
`chef-board tokens --top 15` (`--json` pour tout, toutes sessions comprises). Chaque phase de
`2026-12-05-software-factory-design.md` se compare à ce relevé : refaire la commande, comparer le
total par rôle et par modèle, et les tours de relecture par PR.

## Comment lire

- Source : les transcripts `~/.claude/projects/*/*.jsonl` et leurs sous-agents. Une réponse écrite
  sur plusieurs lignes n'est comptée qu'une fois (par `message.id`, plus grand compteur gardé).
- « $ » : tokens pondérés par les prix publics par modèle et par type de token (entrée, sortie,
  écriture de cache 5 min et 1 h, lecture de cache), page de prix d'Anthropic lue le 5/12/2026.
  Coefficients dans `internal/domain/tokens/price.go`. C'est une mesure relative, pas la facture
  ni le quota de l'abonnement.
- Rôle : `chef` (session nommée « chef »), `relecteur` (session `review-<n>` ou sous-agent dont la
  description parle de relecture), `worker` (autre session nommée), `sous-agent` (les autres
  sous-agents), `sans-nom` (session sans nom).
- Tours de relecture par PR : une session `review-<n>` ou un sous-agent de relecture citant
  « PR #<n> » compte un tour. Les numéros de PR de dépôts différents se confondent, et un
  sous-agent de relecture sans numéro (« Review Task 2 ») n'est rattaché à aucune PR.
- Limite : un sous-agent de relecture dont la description n'a ni « review » ni « relecture » est
  rangé en `sous-agent`.

## Relevé

```
Tokens depuis le 02/12/2026 12:10 (Europe/Paris). « $ » : tokens pondérés par les prix publics, pas une facture.
Total : 17040 requêtes, entrée 36k, sortie 11.30M, cache écrit 52.78M, cache lu 2333.50M, $985.91

Par rôle
        rôle|  req.|  entrée|  sortie|  cache écrit|  cache lu|$
        chef|  1051|    2585|    490k|        2.55M|   155.42M|$61.28
   relecteur|  3967|    8048|   2.94M|       17.78M|   289.55M|$193.45
    sans-nom|  1768|    4273|    869k|        3.86M|   291.51M|$106.60
  sous-agent|  3108|    6410|   2.45M|       12.77M|   376.47M|$168.70
      worker|  7146|     15k|   4.55M|       15.81M|  1220.55M|$455.88

Par modèle
             modèle|   req.|  entrée|  sortie|  cache écrit|  cache lu|$
   claude-haiku-5-5|     60|     122|    101k|         898k|     3.05M|$0.46
    claude-opus-5-5|  15535|     33k|  10.24M|       45.13M|  2248.45M|$949.99
  claude-sonnet-5-5|   1445|    2974|    957k|        6.76M|    82.00M|$35.47

Par session, rôle et modèle (les 15 plus chères sur 266 ; --top 0 pour toutes)
          session|        rôle|           modèle|  req.|  entrée|  sortie|  cache écrit|  cache lu|$
     phase2-build|  sous-agent|  claude-opus-5-5|   799|    1650|    706k|        3.63M|   128.17M|$57.91
     phase2-build|      worker|  claude-opus-5-5|   428|     975|    228k|         776k|    93.02M|$29.38
    xteink-sync-3|  sous-agent|  claude-opus-5-5|   395|     822|    289k|        1.66M|    74.69M|$29.00
             chef|        chef|  claude-opus-5-5|   283|     683|    116k|         847k|    43.95M|$17.89
          chef-ui|      worker|  claude-opus-5-5|   257|     609|    152k|         487k|    54.07M|$17.76
     phase2-build|      worker|  claude-opus-5-5|   254|     525|    131k|         554k|    51.12M|$17.28
         88d70566|   relecteur|  claude-opus-5-5|   349|     712|    269k|        1.10M|    28.99M|$16.68
     phase2-build|      worker|  claude-opus-5-5|   216|     462|    144k|         325k|    45.46M|$14.57
         88d70566|    sans-nom|  claude-opus-5-5|   242|     609|    108k|         300k|    48.82M|$14.33
  sessions-view-2|      worker|  claude-opus-5-5|   157|     372|    122k|         587k|    35.14M|$14.16
      xteink-sync|      worker|  claude-opus-5-5|   194|     403|    155k|         469k|    36.28M|$14.12
    xteink-sync-2|  sous-agent|  claude-opus-5-5|   171|     356|    164k|         937k|    27.46M|$13.47
     phase2-build|   relecteur|  claude-opus-5-5|   215|     444|    195k|         935k|    20.39M|$12.65
        kobo-lumi|      worker|  claude-opus-5-5|   170|     378|    124k|         310k|    38.38M|$12.65
      kobo-colour|      worker|  claude-opus-5-5|   184|     374|    108k|         273k|    38.31M|$12.00

Tours de relecture par PR (numéro seul : le dépôt n'est pas distingué)
    PR|  tours|$
    #1|      1|$0.34
    #2|      2|$0.54
    #3|      1|$0.44
    #4|      1|$0.52
    #5|      1|$0.46
    #6|      3|$1.55
    #7|      4|$1.77
    #8|      2|$1.01
    #9|      3|$2.86
   #10|      2|$0.48
   #11|      1|$2.38
   #15|      2|$3.82
   #16|      3|$0.32
   #17|      1|$0.41
   #18|      2|$0.73
   #19|      3|$1.93
   #22|      1|$1.26
   #23|      2|$1.20
   #24|      2|$1.64
   #25|      2|$0.96
   #26|      2|$2.23
   #27|      1|$1.15
   #28|      1|$1.41
   #29|      1|$3.82
   #30|      1|$2.47
   #31|      1|$0.88
   #33|      1|$1.74
   #34|      1|$0.19
   #35|      3|$4.16
   #36|      2|$1.56
   #37|      1|$0.24
   #38|      3|$2.03
   #39|      1|$0.85
   #41|      2|$0.87
   #42|      1|$0.14
   #43|      2|$2.66
   #44|      2|$1.04
   #46|      2|$0.65
   #47|      4|$5.58
   #48|      4|$2.71
   #49|      4|$2.74
   #51|      2|$4.30
   #52|      1|$0.16
   #53|      2|$1.32
   #54|      2|$0.20
   #55|      2|$0.92
   #57|      3|$7.14
   #58|      1|$0.47
   #59|      2|$1.42
   #60|      2|$0.65
   #61|      2|$0.34
   #62|      2|$0.22
   #63|      2|$1.14
   #65|      1|$0.14
   #66|      3|$2.17
   #67|      4|$1.68
   #68|      1|$0.13
   #69|      3|$0.84
   #71|      1|$0.54
   #72|      1|$0.63
   #73|      1|$0.64
   #86|      1|$0.26
   #99|      2|$1.03
  #100|      1|$0.51
  #108|      1|$0.21
  #109|      1|$1.56
  #110|      1|$0.10
```
