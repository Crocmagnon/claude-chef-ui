// Package board porte le tableau de bord du chef : entités, valeurs fermées, règles d'écriture
// (Service) et port Store que l'adaptateur de stockage implémente.
package board

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

var (
	ErrExists       = errors.New("existe déjà : choisis un autre identifiant")
	ErrNotFound     = errors.New("introuvable")
	ErrNotAuthor    = errors.New("réservé à l'auteur du point ou au chef")
	ErrClosed       = errors.New("point déjà fermé")
	ErrSchemaTooNew = errors.New("base plus récente que ce binaire")
	ErrFuture       = errors.New("date dans le futur : vérifie l'heure avec `date -u` (UTC, pas l'heure de Paris suffixée Z)")

	ErrHasItems   = errors.New("projet qui a encore des cartes")
	ErrTransition = errors.New("transition impossible")
	ErrForbidden  = errors.New("acteur non autorisé")
	// ErrConflict : l'état actuel refuse la demande (relève déjà ouverte ou dans la garde).
	ErrConflict = errors.New("conflit avec l'état actuel")
	// ErrUnavailable : la base ne peut pas être ouverte (absente, en migration) ; réessayer plus tard.
	ErrUnavailable = errors.New("base indisponible")
	// ErrInvalid : une donnée refusée avant tout accès à la base (identifiant, titre, état,
	// rang…), à distinguer d'une erreur de la base.
	ErrInvalid = errors.New("donnée invalide")
)

// Chef est le nom de session du chef : il peut traiter les points des autres sessions.
const Chef = "chef"

// Gabriel est l'acteur des gestes faits depuis la page : valider, reprendre, marquer vu, renvoyer,
// écarter. La CLI ne le connaît pas ; c'est une garde contre l'oubli, pas contre un agent qui
// écrirait dans la base.
const Gabriel = "gabriel"

const maxIDBytes = 128

// ID identifie une ligne du tableau (et nomme une session) : non vide, au plus 128 octets, sans
// '/' ni caractère de contrôle.
type ID string

func ParseID(s string) (ID, error) {
	switch {
	case s == "":
		return "", errors.New("identifiant vide")
	case len(s) > maxIDBytes:
		return "", fmt.Errorf("identifiant de plus de %d octets : %q", maxIDBytes, s)
	case strings.ContainsRune(s, '/'):
		return "", fmt.Errorf("identifiant avec '/' : %q", s)
	case strings.ContainsFunc(s, unicode.IsControl):
		return "", fmt.Errorf("identifiant avec un caractère de contrôle : %q", s)
	}
	return ID(s), nil
}

type PointKind string

var pointKinds = []string{"question", "decision", "approval", "pr", "trial"}

// KindApproval : un accord à donner dans la session qui le demande, jamais depuis la page.
const KindApproval PointKind = "approval"

func ParsePointKind(s string) (PointKind, error) {
	v, err := parseClosed("kind", s, pointKinds)
	return PointKind(v), err
}

// Role est la recette de lancement d'une session (worker, reviewer…) : 1 à 32 caractères parmi
// a-z, 0-9 et '-', ou vide quand la session n'en a pas.
type Role string

var roleRe = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

// RoleReviewer : le rôle que le chef pose sur la ligne d'une session de revue.
const RoleReviewer Role = "reviewer"

func ParseRole(s string) (Role, error) {
	if s != "" && (!roleRe.MatchString(s) || s == "-") {
		return "", fmt.Errorf("rôle invalide : %q (1 à 32 caractères parmi a-z, 0-9 et '-')", s)
	}
	return Role(s), nil
}

type SessionState string

var sessionStates = []string{"run", "you", "hold", "done"}

func ParseSessionState(s string) (SessionState, error) {
	v, err := parseClosed("state", s, sessionStates)
	return SessionState(v), err
}

func parseClosed(field, s string, allowed []string) (string, error) {
	if !slices.Contains(allowed, s) {
		return "", fmt.Errorf("%s invalide : %q (valeurs : %s)", field, s, strings.Join(allowed, ", "))
	}
	return s, nil
}

// Priority va de 1 (la plus haute) à 3 ; 0 : pas encore triée.
type Priority int

func ParsePriority(n int) (Priority, error) {
	if n < 1 || n > 3 {
		return 0, fmt.Errorf("priorité invalide : %d (de 1 à 3)", n)
	}
	return Priority(n), nil
}

// Title tient sur une ligne.
type Title string

func ParseTitle(s string) (Title, error) {
	switch {
	case s == "":
		return "", errors.New("titre vide")
	case strings.ContainsAny(s, "\n\r"):
		return "", fmt.Errorf("titre sur plusieurs lignes : %q (le détail va dans le texte)", s)
	}
	return Title(s), nil
}

// Line tient sur une ligne, comme Title, mais peut être vide.
type Line string

func ParseLine(s string) (Line, error) {
	if strings.ContainsAny(s, "\n\r") {
		return "", fmt.Errorf("texte sur plusieurs lignes : %q (une seule ligne attendue)", s)
	}
	return Line(s), nil
}

// Due est une date sans heure, "AAAA-MM-JJ", ou vide.
type Due string

const dueLayout = "2006-01-02"

func ParseDue(s string) (Due, error) {
	if s == "" {
		return "", nil
	}
	// time.Parse refuse un jour hors du mois (2026-02-30) et exige les zéros de tête.
	if _, err := time.Parse(dueLayout, s); err != nil {
		return "", fmt.Errorf("échéance invalide : %q (format AAAA-MM-JJ)", s)
	}
	return Due(s), nil
}

type Point struct {
	ID ID
	// Author : la session qui a ouvert le point ; Session : celle pour qui il est ouvert.
	Author, Session ID
	SessionID       sessions.ShortID
	Kind            PointKind
	Title           Title
	Context, Where  string
	Priority        Priority
	Open            bool
	CreatedAt       time.Time
	ClosedAt        time.Time
	Outcome         string
	UpdatedAt       time.Time
	// Item : la carte du backlog que le point concerne ; vide, il ne s'affiche que dans « T'attend ».
	Item ID
	// Replies : les réponses de Gabriel depuis la page, dans l'ordre. Les transmises forment un
	// préfixe : MarkForwarded les marque par position.
	Replies []Reply
}

// Reply est une réponse de Gabriel à un point, écrite depuis la page ; ForwardedAt dit quand le
// chef l'a transmise à la session (nul : pas encore).
type Reply struct {
	At          time.Time
	Text        string
	ForwardedAt time.Time
}

type SessionLine struct {
	Name               ID
	SessionID          sessions.ShortID
	Repo, Worktree, PR string
	State              SessionState
	Label, Now         string
	Role               Role
	// Item : la carte du backlog sur laquelle la session travaille, vide sinon. La session la pose
	// et la vide elle-même.
	Item      ID
	UpdatedAt time.Time // depuis quand l'état tient
}

type Resource struct {
	ID   ID
	Name string
	// Holder : la session qui tient la ressource ; Queue : celles qui l'attendent, dans l'ordre.
	Holder    ID
	Queue     []ID
	Note      string
	UpdatedAt time.Time
}

type Note struct {
	ID        ID
	Title     Title
	Text      string
	UpdatedAt time.Time
}

type DoneItem struct {
	ID        ID
	Title     Title
	Text      string
	At        time.Time
	UpdatedAt time.Time
}

type Rule struct {
	ID          ID
	Title       Title
	Text, Given string
	UpdatedAt   time.Time
}

// Project est un projet en cours ; son avancement se calcule sur ses cartes.
type Project struct {
	ID        ID
	Title     Title
	Repo      string
	Phase     Line
	UpdatedAt time.Time
}

// ItemState est l'état d'une carte du backlog.
type ItemState string

const (
	ItemValidate ItemState = "validate" // à valider
	ItemReady    ItemState = "ready"    // prêt pour un agent
	ItemDesign   ItemState = "design"   // conception
	ItemBuild    ItemState = "build"    // implémentation
	ItemReview   ItemState = "review"   // relecture
	ItemTrial    ItemState = "trial"    // à tester par Gabriel
	ItemDone     ItemState = "done"     // fait
	ItemDropped  ItemState = "dropped"  // écarté : caché, purgé 30 jours après StateAt
)

var itemStates = []string{"validate", "ready", "design", "build", "review", "trial", "done", "dropped"}

func ParseItemState(s string) (ItemState, error) {
	v, err := parseClosed("état", s, itemStates)
	return ItemState(v), err
}

// Item est une carte du backlog : une fonctionnalité d'un projet. ID est unique dans toute la base.
type Item struct {
	ID      ID
	Project ID
	Title   Title
	Text    string
	State   ItemState
	// Rank ordonne la carte dans sa colonne (projet et état) ; RankItem le garde dense, 1 à n.
	Rank int
	// Assignee est la session qui porte la carte, AssigneeID l'id court de sa ligne au moment de
	// l'assignation : un nom réutilisé par une passation ne trompe pas le croisement.
	Assignee   string
	AssigneeID sessions.ShortID
	PRs        []string // dans l'ordre d'ajout
	// MorePRs : la carte couvre d'autres PR, pas encore ouvertes. Elle coupe l'alerte « PR fusionnée »
	// jusqu'à la PR suivante : AddItemPR la lève.
	MorePRs bool
	// Requested : comment Gabriel a demandé la carte (« demandée dans le chat le … »). Seul le chef la
	// pose, à la création, ce qui fait naître la carte « prête » ; vide, la carte est née à valider.
	Requested Line
	// Note est le dernier mot posé avec --note : renvoi ou rejet de Gabriel, où essayer du chef.
	Note Line
	// NoteBy, NoteAt et NoteSendback décrivent la note en place : qui l'a posée, quand (l'instant
	// du StateAt de ce déplacement) et si elle vient d'un renvoi (trial → build), donc des mots de
	// Gabriel, posés par lui ou relayés par NoteBy. Tous vides sans note, ou pour une note d'avant
	// ces champs.
	NoteBy       string
	NoteAt       time.Time
	NoteSendback bool
	// Waiting est la condition attendue, à lire après « en attente de » : tant qu'elle n'est pas
	// vide, la carte ne se lance pas. Due est l'échéance, qui ne bloque rien.
	Waiting Line
	Due     Due
	// StateAt dit depuis quand l'état tient ; un changement de rang ou de texte ne le touche pas.
	CreatedAt, StateAt, UpdatedAt time.Time
	// CreatedBy est l'auteur de la création : une carte créée par le chef ou une session naît
	// nouvelle pour Gabriel. Vide pour les cartes d'avant ce champ, qui ne le deviennent pas.
	CreatedBy string
	// Status est le dernier état de la carte, réécrit en entier par la session assignée (le chef
	// sans session vivante) : tout ce que Gabriel doit savoir. StatusAt, à la seconde, et StatusBy
	// disent quand et par qui ; tous trois sont vides quand l'état l'est.
	Status   string
	StatusAt time.Time
	StatusBy string
	// WaitingAt, à la seconde, date la dernière pose ou levée de l'attente : une carte qui part
	// sous « En attente » (souvent par le chef) est nouvelle sans que la session écrive un état.
	WaitingAt time.Time
	// ReadAt est le NewAt que Gabriel a marqué lu : la carte est nouvelle tant qu'il le dépasse.
	ReadAt time.Time
}

// DueReached : la carte n'est ni faite ni écartée et son échéance est today (AAAA-MM-JJ) ou passée.
func (it Item) DueReached(today string) bool {
	return it.Due != "" && string(it.Due) <= today && it.State != ItemDone && it.State != ItemDropped
}

// NewAt dit depuis quand la carte a du nouveau pour Gabriel : le plus récent de l'état, de
// l'attente et, quand un autre que lui l'a créée, de la création à la seconde (la page renvoie
// newAt à la seconde avec « Lu ») ; zéro quand elle n'a rien de tout cela.
func (it Item) NewAt() time.Time {
	at := it.StatusAt
	if it.WaitingAt.After(at) {
		at = it.WaitingAt
	}
	if it.CreatedBy != "" && it.CreatedBy != Gabriel {
		if born := it.CreatedAt.Truncate(time.Second); born.After(at) {
			at = born
		}
	}
	return at
}

// IsNew dit si la carte porte du nouveau que Gabriel n'a pas encore lu.
func (it Item) IsNew() bool { return !it.NewAt().IsZero() && it.NewAt().After(it.ReadAt) }

// Progress rend le nombre de cartes faites et le total des cartes du projet (écartées exclues).
func (s Snapshot) Progress(p Project) (done, total int) {
	for _, it := range s.Items {
		if it.Project != p.ID || it.State == ItemDropped {
			continue
		}
		total++
		if it.State == ItemDone {
			done++
		}
	}
	return done, total
}

// Friction est une gêne notée par une session ; elle ne se purge jamais.
type Friction struct {
	ID                   ID
	At                   time.Time
	Author, Text         string // une ligne chacun, requis
	CreatedAt, UpdatedAt time.Time
}

// PauseLevel est l'état de pause global : tant qu'il n'est pas PauseNone, aucune carte prête ne
// démarre.
type PauseLevel string

const (
	PauseNone  PauseLevel = ""
	PauseStart PauseLevel = "start"
	PauseFull  PauseLevel = "full"
)

func checkPause(p PauseLevel) error {
	switch p {
	case PauseNone, PauseStart, PauseFull:
		return nil
	}
	return fmt.Errorf("pause %q inconnue : start ou full ; chef-board chef set --resume la lève", string(p))
}

// label dit la pause dans les messages à Gabriel.
func (p PauseLevel) label() string {
	if p == PauseFull {
		return "pause complète"
	}
	return "pause démarrage"
}

type ChefMeta struct {
	Word              string
	WordAt, CheckedAt time.Time
	ChefSessionID     sessions.ShortID
	Reminders         string
	// PauseAt est posée quand le niveau change, vide à PauseNone.
	Pause   PauseLevel
	PauseAt time.Time
	// SessionLimit : la limite de sessions en cours, de MinSessionLimit à MaxSessionLimit ; 0 tant
	// qu'elle n'a jamais été posée, lu comme DefaultSessionLimit (voir Limit).
	SessionLimit int
	// ListeningAt : le dernier battement de `wait board`, qui dit que le chef écoute les réponses
	// de Gabriel ; nul : aucune attente en cours. Le poser ne touche pas UpdatedAt.
	ListeningAt time.Time
	// PageWriteAt : la dernière écriture de la page (acteur Gabriel), geste journalisé ou non ; le
	// calme de `wait board` se compte depuis elle.
	PageWriteAt time.Time
	// GesturesListeningAt : le battement de `wait board`, qui dit que le chef écoute les gestes (et
	// pas seulement les réponses). GesturesListeningSince : depuis quand elle écoute, gardé à
	// l'arrêt.
	GesturesListeningAt, GesturesListeningSince time.Time
	// Le traitement : ce que `wait board` a rendu au chef, tant qu'il ne l'a pas marqué traité.
	// HandlingUpto est le dernier ID de geste rendu, HandlingRepliesUpto la plus récente At des
	// réponses rendues.
	HandlingAt          time.Time
	HandlingUpto        GestureID
	HandlingRepliesUpto time.Time
	// Les blocages (blockers.go) : l'état du chef lu par le serveur dans son transcript, et les
	// battements de la vérification et de `wait board`. Aucun ne touche UpdatedAt.
	// ChefIdleSince : passage au repos ; nul : au travail, ou aucun chef vivant. BlockersDelay :
	// le délai que le serveur applique ; 0 : BlockerDelay.
	ChefBusy            bool
	ChefIdleSince       time.Time
	BlockersCheckedAt   time.Time
	BlockersDelay       time.Duration
	BlockersListeningAt time.Time
	// UpdatedAt : aucun des champs de battement, de page ou de traitement ci-dessus n'y touche.
	UpdatedAt time.Time
}

// Snapshot est le tableau entier.
type Snapshot struct {
	Points    []Point
	Sessions  []SessionLine
	Resources []Resource
	Notes     []Note
	Done      []DoneItem
	Rules     []Rule
	Projects  []Project
	Frictions []Friction
	Items     []Item    // par projet, puis rang croissant
	Gestures  []Gesture // tout le journal, par ID croissant
	Blockers  []Blocker // tous les épisodes, par ID croissant
	Chef      ChefMeta
	// La relève du chef n'est pas lue par la base du tableau : l'adaptateur HTTP les remplit quand
	// la relève est activée. Handover : la relève à montrer (CurrentHandover) ; LastDone : la
	// dernière relève terminée, dont le texte est la passation à reprendre.
	HandoverOn         bool
	HandoverChef       string // le nom de la session du chef (-chef-name)
	Handover, LastDone *Handover
	// HandoverDue : le verdict de relève due du chef avec les seuils qui l'ont produit ; nil quand
	// il n'a pas pu être calculé (aucun chef vivant, transcript illisible).
	HandoverDue       *HandoverVerdict
	HandoverDueConfig HandoverDueConfig
	// HandoverStates : l'état actuel des relèves que les gestes handover demandent, rempli par la
	// CLI (HandoverStatesOf) pour ce qu'elle sert.
	HandoverStates map[HandoverID]HandoverState
}
