package httpui

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// BoardSource est le tableau du chef vu par le serveur.
type BoardSource interface {
	Read(ctx context.Context) (board.Snapshot, error)
	// Watch appelle changed quand le tableau a pu changer, jusqu'à la fin de ctx.
	Watch(ctx context.Context, changed func()) error
}

type pointJSON struct {
	ID        string `json:"id"`
	Author    string `json:"author,omitempty"`
	Session   string `json:"session,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Title     string `json:"title,omitempty"`
	Context   string `json:"context,omitempty"`
	Where     string `json:"where,omitempty"`
	Priority  int    `json:"priority,omitempty"`
	Open      bool   `json:"open"`
	CreatedAt string `json:"createdAt,omitempty"`
	ClosedAt  string `json:"closedAt,omitempty"`
	Outcome   string `json:"outcome,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	// Item : la carte du point ; Replies : les réponses de Gabriel, pos étant la position que
	// point forwarded --upto compte.
	Item    string      `json:"item,omitempty"`
	Replies []replyJSON `json:"replies,omitempty"`
}

type replyJSON struct {
	Pos         int    `json:"pos"`
	At          string `json:"at"`
	Text        string `json:"text"`
	ForwardedAt string `json:"forwardedAt,omitempty"`
}

type sessionLineJSON struct {
	Name      string `json:"name"`
	SessionID string `json:"sessionId,omitempty"`
	Repo      string `json:"repo,omitempty"`
	Worktree  string `json:"worktree,omitempty"`
	PR        string `json:"pr,omitempty"`
	State     string `json:"state,omitempty"`
	Label     string `json:"label,omitempty"`
	Role      string `json:"role,omitempty"`
	Now       string `json:"now,omitempty"`
	Item      string `json:"item,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type resourceJSON struct {
	ID        string   `json:"id"`
	Name      string   `json:"name,omitempty"`
	Holder    string   `json:"holder,omitempty"`
	Queue     []string `json:"queue,omitempty"`
	Note      string   `json:"note,omitempty"`
	UpdatedAt string   `json:"updatedAt,omitempty"`
}

type noteJSON struct {
	ID        string `json:"id"`
	Title     string `json:"title,omitempty"`
	Text      string `json:"text,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type doneJSON struct {
	ID        string `json:"id"`
	Title     string `json:"title,omitempty"`
	Text      string `json:"text,omitempty"`
	At        string `json:"at,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type ruleJSON struct {
	ID        string `json:"id"`
	Title     string `json:"title,omitempty"`
	Text      string `json:"text,omitempty"`
	Given     string `json:"given,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// projectJSON porte l'avancement de ses cartes, calculé par le domaine.
type projectJSON struct {
	ID        string       `json:"id"`
	Title     string       `json:"title,omitempty"`
	Repo      string       `json:"repo,omitempty"`
	Phase     string       `json:"phase,omitempty"`
	Progress  progressJSON `json:"progress"`
	UpdatedAt string       `json:"updatedAt,omitempty"`
}

type progressJSON struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// itemJSON : une carte du backlog. Les cartes écartées ne sont pas envoyées.
type itemJSON struct {
	ID         string   `json:"id"`
	Project    string   `json:"project"`
	Title      string   `json:"title"`
	Text       string   `json:"text,omitempty"`
	State      string   `json:"state"`
	Rank       int      `json:"rank"`
	Assignee   string   `json:"assignee,omitempty"`
	AssigneeID string   `json:"assigneeId,omitempty"`
	PRs        []string `json:"prs"`
	Note       string   `json:"note,omitempty"`
	Waiting    string   `json:"waiting,omitempty"`
	Due        string   `json:"due,omitempty"`
	CreatedAt  string   `json:"createdAt,omitempty"`
	StateAt    string   `json:"stateAt,omitempty"`
	UpdatedAt  string   `json:"updatedAt,omitempty"`
	Status     string   `json:"status,omitempty"`
	StatusAt   string   `json:"statusAt,omitempty"`
	StatusBy   string   `json:"statusBy,omitempty"`
	WaitingAt  string   `json:"waitingAt,omitempty"`
	NewAt      string   `json:"newAt,omitempty"`
	ReadAt     string   `json:"readAt,omitempty"`
	MorePRs    bool     `json:"morePrs,omitempty"`
	Requested  string   `json:"requested,omitempty"`
	CreatedBy  string   `json:"createdBy,omitempty"`
	// NoteBy, NoteAt et NoteSendback : qui a posé la note, quand, et si c'est un renvoi ; la page
	// compare noteAt à stateAt pour savoir si le renvoi est le dernier passage en construction.
	NoteBy       string `json:"noteBy,omitempty"`
	NoteAt       string `json:"noteAt,omitempty"`
	NoteSendback bool   `json:"noteSendback,omitempty"`
}

type frictionJSON struct {
	ID        string `json:"id"`
	At        string `json:"at,omitempty"`
	Author    string `json:"author,omitempty"`
	Text      string `json:"text,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type chefJSON struct {
	Word          string `json:"word,omitempty"`
	WordAt        string `json:"wordAt,omitempty"`
	CheckedAt     string `json:"checkedAt,omitempty"`
	ChefSessionID string `json:"chefSessionId,omitempty"`
	Reminders     string `json:"reminders,omitempty"`
	Pause         string `json:"pause,omitempty"`
	PauseAt       string `json:"pauseAt,omitempty"`
	ListeningAt   string `json:"listeningAt,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
	// Ce que la page dit des gestes : la dernière écriture de la page, les battements de
	// `wait board`, et ce qu'elle a rendu au chef (le traitement en cours).
	PageWriteAt            string `json:"pageWriteAt,omitempty"`
	GesturesListeningAt    string `json:"gesturesListeningAt,omitempty"`
	GesturesListeningSince string `json:"gesturesListeningSince,omitempty"`
	HandlingAt             string `json:"handlingAt,omitempty"`
	HandlingUpto           int64  `json:"handlingUpto,omitempty"`
	HandlingRepliesUpto    string `json:"handlingRepliesUpto,omitempty"`
	// Les blocages : l'état du chef lu par le serveur, les battements de la vérification et de
	// `wait board`, et le délai réglé (absent : celui par défaut).
	ChefBusy            bool   `json:"chefBusy,omitempty"`
	ChefIdleSince       string `json:"chefIdleSince,omitempty"`
	BlockersCheckedAt   string `json:"blockersCheckedAt,omitempty"`
	BlockersListeningAt string `json:"blockersListeningAt,omitempty"`
	BlockersDelayMs     int64  `json:"blockersDelayMs,omitempty"`
	// La limite de sessions en cours, effective (le défaut quand elle n'est pas posée), et les
	// sessions qu'elle compte, calculées par le domaine.
	SessionLimit   int      `json:"sessionLimit"`
	SessionsActive []string `json:"sessionsActive"`
}

// gestureJSON : une ligne du journal des gestes de la page.
type gestureJSON struct {
	ID        int64  `json:"id"`
	At        string `json:"at"`
	Kind      string `json:"kind"`
	Item      string `json:"item,omitempty"`
	Note      string `json:"note,omitempty"`
	PauseFrom string `json:"pauseFrom,omitempty"`
	PauseTo   string `json:"pauseTo,omitempty"`
	HandledAt string `json:"handledAt,omitempty"`
	Held      bool   `json:"held,omitempty"`
}

// blockerJSON : un épisode de blocage. DueAt : l'heure où il est dû (vide s'il ne peut pas l'être).
type blockerJSON struct {
	ID         int64  `json:"id"`
	Rule       string `json:"rule"`
	Subject    string `json:"subject"`
	Item       string `json:"item,omitempty"`
	Situation  string `json:"situation"`
	StartedAt  string `json:"startedAt"`
	UnseenAt   string `json:"unseenAt,omitempty"`
	EndedAt    string `json:"endedAt,omitempty"`
	NotifiedAt string `json:"notifiedAt,omitempty"`
	HandledAt  string `json:"handledAt,omitempty"`
	Note       string `json:"note,omitempty"`
	DueAt      string `json:"dueAt,omitempty"`
}

// gestureWindow : un geste traité depuis plus longtemps ne sert plus à dire « pris à » ; un renvoi
// retenu reste jusqu'à son gesture release.
const gestureWindow = time.Hour

// blockerWindow : un épisode fermé depuis plus longtemps ne sert plus à dire « réglé à ».
const blockerWindow = 2 * time.Minute

// boardJSON : les collections sont toujours des listes, vides plutôt qu'absentes.
type boardJSON struct {
	Points    []pointJSON       `json:"points"`
	Sessions  []sessionLineJSON `json:"sessions"`
	Resources []resourceJSON    `json:"resources"`
	Notes     []noteJSON        `json:"notes"`
	Done      []doneJSON        `json:"done"`
	Rules     []ruleJSON        `json:"rules"`
	Projects  []projectJSON     `json:"projects"`
	Items     []itemJSON        `json:"items"`
	// Frictions : de la plus récente à la plus ancienne, l'ordre de la lecture.
	Frictions []frictionJSON `json:"frictions"`
	Chef      chefJSON       `json:"chef"`
	// WakeQuietMs : le calme par défaut de `wait board`, dont la page tire la fin du calme.
	WakeQuietMs int64 `json:"wakeQuietMs"`
	// Gestures : les gestes non traités, les renvois retenus et les traités depuis moins d'une heure, par ID.
	Gestures []gestureJSON `json:"gestures"`
	// Blockers : les épisodes ouverts et ceux fermés depuis moins d'une heure, par ID.
	Blockers []blockerJSON `json:"blockers"`
	ReadAt   string        `json:"readAt"`
	// Handover : absent quand la relève du chef n'est pas activée.
	Handover *handoverJSON `json:"handover,omitempty"`
}

// stamp rend une date RFC 3339 en UTC, vide pour la date zéro (le champ est alors omis).
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func repliesJSON(rs []board.Reply) []replyJSON {
	var out []replyJSON
	for i, r := range rs {
		out = append(out, replyJSON{Pos: i, At: stamp(r.At), Text: r.Text, ForwardedAt: stamp(r.ForwardedAt)})
	}
	return out
}

func toBoardJSON(s board.Snapshot, readAt time.Time) boardJSON {
	out := boardJSON{
		Points:    []pointJSON{},
		Sessions:  make([]sessionLineJSON, 0, len(s.Sessions)),
		Resources: make([]resourceJSON, 0, len(s.Resources)),
		Notes:     make([]noteJSON, 0, len(s.Notes)),
		Done:      make([]doneJSON, 0, len(s.Done)),
		Rules:     make([]ruleJSON, 0, len(s.Rules)),
		Projects:  make([]projectJSON, 0, len(s.Projects)),
		Items:     make([]itemJSON, 0, len(s.Items)),
		Frictions: make([]frictionJSON, 0, len(s.Frictions)),
		Gestures:  []gestureJSON{},
		Blockers:  []blockerJSON{},
		Chef: chefJSON{
			Word: s.Chef.Word, WordAt: stamp(s.Chef.WordAt), CheckedAt: stamp(s.Chef.CheckedAt),
			ChefSessionID: string(s.Chef.ChefSessionID), Reminders: s.Chef.Reminders,
			Pause: string(s.Chef.Pause), PauseAt: stamp(s.Chef.PauseAt),
			ListeningAt: stamp(s.Chef.ListeningAt), UpdatedAt: stamp(s.Chef.UpdatedAt),
			PageWriteAt: stamp(s.Chef.PageWriteAt), GesturesListeningAt: stamp(s.Chef.GesturesListeningAt),
			GesturesListeningSince: stamp(s.Chef.GesturesListeningSince), HandlingAt: stamp(s.Chef.HandlingAt),
			HandlingUpto: int64(s.Chef.HandlingUpto), HandlingRepliesUpto: stamp(s.Chef.HandlingRepliesUpto),
			ChefBusy: s.Chef.ChefBusy, ChefIdleSince: stamp(s.Chef.ChefIdleSince),
			BlockersCheckedAt: stamp(s.Chef.BlockersCheckedAt), BlockersListeningAt: stamp(s.Chef.BlockersListeningAt),
			BlockersDelayMs: s.Chef.BlockersDelay.Milliseconds(),
			SessionLimit:    s.Chef.Limit(), SessionsActive: []string{},
		},
		WakeQuietMs: board.WakeQuiet.Milliseconds(),
		ReadAt:      stamp(readAt),
		Handover:    toHandoverJSON(s, readAt),
	}
	for _, a := range board.ActiveSessions(s.Sessions, s.Items) {
		out.Chef.SessionsActive = append(out.Chef.SessionsActive, string(a))
	}
	for _, p := range s.Points {
		if !p.Open {
			continue
		}
		out.Points = append(out.Points, pointJSON{
			ID: string(p.ID), Author: string(p.Author), Session: string(p.Session), SessionID: string(p.SessionID),
			Kind: string(p.Kind), Title: string(p.Title), Context: p.Context, Where: p.Where,
			Priority: int(p.Priority), Open: p.Open, CreatedAt: stamp(p.CreatedAt),
			ClosedAt: stamp(p.ClosedAt), Outcome: p.Outcome, UpdatedAt: stamp(p.UpdatedAt),
			Item: string(p.Item), Replies: repliesJSON(p.Replies),
		})
	}
	for _, x := range s.Sessions {
		out.Sessions = append(out.Sessions, sessionLineJSON{
			Name: string(x.Name), SessionID: string(x.SessionID), Repo: x.Repo, Worktree: x.Worktree,
			PR: x.PR, State: string(x.State), Label: x.Label, Role: string(x.Role), Now: x.Now, Item: string(x.Item), UpdatedAt: stamp(x.UpdatedAt),
		})
	}
	for _, r := range s.Resources {
		out.Resources = append(out.Resources, resourceJSON{
			ID: string(r.ID), Name: r.Name, Holder: string(r.Holder), Queue: idStrings(r.Queue), Note: r.Note,
			UpdatedAt: stamp(r.UpdatedAt),
		})
	}
	for _, n := range s.Notes {
		out.Notes = append(out.Notes, noteJSON{
			ID: string(n.ID), Title: string(n.Title), Text: n.Text, UpdatedAt: stamp(n.UpdatedAt),
		})
	}
	for _, d := range s.Done {
		out.Done = append(out.Done, doneJSON{
			ID: string(d.ID), Title: string(d.Title), Text: d.Text, At: stamp(d.At), UpdatedAt: stamp(d.UpdatedAt),
		})
	}
	for _, r := range s.Rules {
		out.Rules = append(out.Rules, ruleJSON{
			ID: string(r.ID), Title: string(r.Title), Text: r.Text, Given: r.Given, UpdatedAt: stamp(r.UpdatedAt),
		})
	}
	for _, p := range s.Projects {
		done, total := s.Progress(p)
		out.Projects = append(out.Projects, projectJSON{
			ID: string(p.ID), Title: string(p.Title), Repo: p.Repo, Phase: string(p.Phase),
			Progress: progressJSON{Done: done, Total: total}, UpdatedAt: stamp(p.UpdatedAt),
		})
	}
	for _, it := range s.Items {
		if it.State == board.ItemDropped {
			continue
		}
		prs := it.PRs
		if prs == nil {
			prs = []string{}
		}
		out.Items = append(out.Items, itemJSON{
			ID: string(it.ID), Project: string(it.Project), Title: string(it.Title), Text: it.Text,
			State: string(it.State), Rank: it.Rank, Assignee: it.Assignee, AssigneeID: string(it.AssigneeID),
			PRs: prs, Note: string(it.Note), Waiting: string(it.Waiting), Due: string(it.Due), CreatedAt: stamp(it.CreatedAt), StateAt: stamp(it.StateAt),
			UpdatedAt: stamp(it.UpdatedAt), Status: it.Status, StatusAt: stamp(it.StatusAt), StatusBy: it.StatusBy,
			WaitingAt: stamp(it.WaitingAt), NewAt: stamp(it.NewAt()), ReadAt: stamp(it.ReadAt), MorePRs: it.MorePRs, Requested: string(it.Requested),
			CreatedBy: it.CreatedBy, NoteBy: it.NoteBy, NoteAt: stamp(it.NoteAt), NoteSendback: it.NoteSendback,
		})
	}
	for _, f := range s.Frictions {
		out.Frictions = append(out.Frictions, frictionJSON{
			ID: string(f.ID), At: stamp(f.At), Author: f.Author, Text: f.Text, CreatedAt: stamp(f.CreatedAt),
			UpdatedAt: stamp(f.UpdatedAt),
		})
	}
	for _, g := range s.Gestures {
		if !g.Pending() && !g.Held && readAt.Sub(g.HandledAt) >= gestureWindow {
			continue
		}
		out.Gestures = append(out.Gestures, gestureJSON{
			ID: int64(g.ID), At: stamp(g.At), Kind: string(g.Kind), Item: string(g.Item), Note: string(g.Note),
			PauseFrom: string(g.PauseFrom), PauseTo: string(g.PauseTo), HandledAt: stamp(g.HandledAt), Held: g.Held,
		})
	}
	for _, b := range s.Blockers {
		if !b.Open() && readAt.Sub(b.EndedAt) >= blockerWindow {
			continue
		}
		due, _ := b.DueAt(s.Chef)
		out.Blockers = append(out.Blockers, blockerJSON{
			ID: int64(b.ID), Rule: string(b.Rule), Subject: string(b.Subject), Item: string(b.Item), Situation: b.Situation,
			StartedAt: stamp(b.StartedAt), UnseenAt: stamp(b.UnseenAt), EndedAt: stamp(b.EndedAt),
			NotifiedAt: stamp(b.NotifiedAt), HandledAt: stamp(b.HandledAt), Note: string(b.Note), DueAt: stamp(due),
		})
	}
	return out
}

func (s *server) boardSnapshot(w http.ResponseWriter, r *http.Request) {
	snap, err := s.board.Read(r.Context())
	if err != nil {
		// La source journalise elle-même ses échecs d'ouverture, seulement quand le message change.
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, toBoardJSON(snap, time.Now()))
}

func (s *server) boardStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	if err := rc.Flush(); err != nil {
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	st := &stream{w: w, rc: rc}
	if err := st.write(": ouvert\n\n"); err != nil {
		return
	}
	events, unsubscribe := s.boards.subscribe()
	defer unsubscribe()
	contradictions, unsubscribeContradictions := s.contradictions.subscribe()
	defer unsubscribeContradictions()
	// Le suivi ne tourne que pour des abonnés : le nouvel arrivant reçoit l'état courant, même vide.
	s.forceContradictions.Store(true)
	s.kickContradictions()
	pinger := st.pingEvery(ctx, cancel, pingInterval)
	defer pinger.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-events:
			if err := st.writeEvent(ev); err != nil {
				cancel()
				return
			}
		case ev := <-contradictions:
			if err := st.writeEvent(ev); err != nil {
				cancel()
				return
			}
		}
	}
}

func (s *stream) writeEvent(ev boardEvent) error {
	return s.write("event: " + ev.name + "\ndata: " + string(ev.data) + "\n\n")
}

// boardEvent est un événement SSE déjà sérialisé, une fois pour tous les abonnés.
type boardEvent struct {
	name string // board ou error
	data []byte
}

// broadcaster garde le dernier état du tableau et le passe à chaque abonné. Le canal d'un abonné
// ne tient qu'un état : le plus récent remplace celui qui n'a pas été lu, un client lent ne
// bloque ni les autres ni la relecture.
type broadcaster struct {
	mu     sync.Mutex
	latest *boardEvent
	// stateless : publish ne garde rien, un abonné tardif n'est pas servi d'un état périmé.
	stateless bool
	subs      map[chan boardEvent]struct{}
}

func newBroadcaster() *broadcaster {
	return &broadcaster{subs: map[chan boardEvent]struct{}{}}
}

// subscribe rend un canal qui reçoit d'abord le dernier état, s'il y en a un.
func (b *broadcaster) subscribe() (<-chan boardEvent, func()) {
	ch := make(chan boardEvent, 1)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.latest != nil {
		ch <- *b.latest
	}
	b.subs[ch] = struct{}{}
	return ch, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.subs, ch)
	}
}

func (b *broadcaster) subscribers() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs)
}

func (b *broadcaster) publish(ev boardEvent) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.stateless {
		b.latest = &ev
	}
	for ch := range b.subs {
		// Seul publish envoie, sous le verrou : après la vidange, la place est libre.
		select {
		case <-ch:
		default:
		}
		ch <- ev
	}
}

// run relit le tableau à l'ouverture puis à chaque changement signalé par src, jusqu'à la fin
// de ctx. after est appelé après chaque publication.
func (b *broadcaster) run(ctx context.Context, src BoardSource, after func()) {
	refresh := func() {
		b.publish(readBoardEvent(ctx, src))
		after()
	}
	refresh()
	if err := src.Watch(ctx, refresh); err != nil && ctx.Err() == nil {
		slog.Error("suivi du tableau arrêté", "erreur", err)
	}
}

func readBoardEvent(ctx context.Context, src BoardSource) boardEvent {
	snap, err := src.Read(ctx)
	if err != nil {
		return errorEvent(err.Error())
	}
	data, err := json.Marshal(toBoardJSON(snap, time.Now()))
	if err != nil {
		return errorEvent("tableau illisible : " + err.Error())
	}
	return boardEvent{name: "board", data: data}
}

func errorEvent(msg string) boardEvent {
	data, _ := json.Marshal(map[string]string{"error": msg})
	return boardEvent{name: "error", data: data}
}

// idStrings rend les identifiants en chaînes, nil pour nil.
func idStrings(ids []board.ID) []string {
	if ids == nil {
		return nil
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}
