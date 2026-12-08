package httpui

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// fakeItems note chaque écriture ; errs donne, appel après appel, l'erreur à rendre.
type fakeItems struct {
	mu    sync.Mutex
	calls []string
	errs  []error
	after func() // appelé après une écriture réussie
}

func (f *fakeItems) record(call string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
	var err error
	if len(f.errs) > 0 {
		err, f.errs = f.errs[0], f.errs[1:]
	}
	if err == nil && f.after != nil {
		f.after()
	}
	return err
}

func (f *fakeItems) AddItem(_ context.Context, as string, it board.Item) error {
	return f.record(fmt.Sprintf("add %s %s %s %q %q", as, it.ID, it.Project, it.Title, it.Text))
}

func (f *fakeItems) MoveItem(_ context.Context, id board.ID, to board.ItemState, as string, o board.MoveOpts) error {
	note := "<nil>"
	if o.Note != nil {
		note = fmt.Sprintf("%q", *o.Note)
	}
	return f.record(fmt.Sprintf("move %s %s %s assignee=%q note=%s", id, to, as, o.Assignee, note))
}

func (f *fakeItems) RankItem(_ context.Context, id board.ID, as string, pos int) error {
	return f.record(fmt.Sprintf("rank %s %s %d", id, as, pos))
}

func (f *fakeItems) SetItem(_ context.Context, id board.ID, as string, p board.ItemPatch) error {
	field := func(v *string) string {
		if v == nil {
			return "<nil>"
		}
		return fmt.Sprintf("%q", *v)
	}
	var title *string
	if p.Title != nil {
		title = new(string(*p.Title))
	}
	return f.record(fmt.Sprintf("set %s %s title=%s text=%s other=%t", id, as, field(title), field(p.Text),
		p.Assignee != nil || p.Waiting != nil || p.Due != nil))
}

func (f *fakeItems) MarkItemRead(_ context.Context, id board.ID, as string, newAt time.Time) error {
	return f.record(fmt.Sprintf("read %s %s %s", id, as, newAt.UTC().Format(time.RFC3339)))
}

func (f *fakeItems) AddProject(_ context.Context, as string, p board.Project) error {
	return f.record(fmt.Sprintf("project %s %s %q %q", as, p.ID, p.Title, p.Repo))
}

func (f *fakeItems) SetPause(_ context.Context, as string, p board.PauseLevel) error {
	return f.record(fmt.Sprintf("pause %s %q", as, p))
}

func (f *fakeItems) SetSessionLimit(_ context.Context, as string, n int) error {
	return f.record(fmt.Sprintf("limit %s %d", as, n))
}

func (f *fakeItems) got() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func itemsHandler(t *testing.T, items ItemWriter) http.Handler {
	t.Helper()
	return New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: &fakeBoard{}, Items: items, Backlog: 300})
}

// post envoie comme la page : même origine, JSON.
func post(t *testing.T, h http.Handler, target, body string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	req.Header.Set("Origin", "http://"+req.Host)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestItemWritesAsGabriel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, target, body string
		want               []string
	}{
		{"valider", "/api/board/items/web-a/move", `{"to":"ready"}`, []string{`move web-a ready gabriel assignee="" note=<nil>`}},
		{"renvoyer avec une note", "/api/board/items/web-a/move", `{"to":"build","note":"le bouton ne marche pas"}`,
			[]string{`move web-a build gabriel assignee="" note="le bouton ne marche pas"`}},
		{"modifier", "/api/board/items/web-a/edit", `{"title":"Nouveau titre","text":"détail\nune question ?"}`,
			[]string{`set web-a gabriel title="Nouveau titre" text="détail\nune question ?" other=false`}},
		{"modifier en vidant le texte", "/api/board/items/web-a/edit", `{"title":"T","text":""}`,
			[]string{`set web-a gabriel title="T" text="" other=false`}},
		{"ordonner", "/api/board/items/web-a/rank", `{"rank":3}`, []string{"rank web-a gabriel 3"}},
		{"marquer lu", "/api/board/items/web-a/read", `{"newAt":"2026-12-05T21:07:03+01:00"}`,
			[]string{"read web-a gabriel 2026-12-05T20:07:03Z"}},
		{"nouvelle idée", "/api/board/items", `{"project":"web","title":"Glisser-déposer les cartes !","text":"au téléphone aussi"}`,
			[]string{`add gabriel web-glisser-deposer-les-cartes web "Glisser-déposer les cartes !" "au téléphone aussi"`}},
		{"nouveau projet", "/api/board/projects", `{"id":"liseuses","title":"Liseuses","repo":"Crocmagnon/reader-hub"}`,
			[]string{`project gabriel liseuses "Liseuses" "Crocmagnon/reader-hub"`}},
		{"nouveau projet sans dépôt", "/api/board/projects", `{"id":"maison","title":"Maison"}`,
			[]string{`project gabriel maison "Maison" ""`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			items := &fakeItems{}
			rec := post(t, itemsHandler(t, items), tt.target, tt.body, nil)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("statut %d (%s), want 204", rec.Code, rec.Body)
			}
			if got := items.got(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("appels %q, want %q", got, tt.want)
			}
		})
	}
}

// Deux idées au même titre : la seconde prend le premier suffixe libre.
func TestNewIdeaIDTakenGetsSuffix(t *testing.T) {
	t.Parallel()
	items := &fakeItems{errs: []error{board.ErrExists, board.ErrExists}}
	rec := post(t, itemsHandler(t, items), "/api/board/items", `{"project":"web","title":"Idée"}`, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("statut %d (%s), want 204", rec.Code, rec.Body)
	}
	want := []string{`add gabriel web-idee web "Idée" ""`, `add gabriel web-idee-2 web "Idée" ""`, `add gabriel web-idee-3 web "Idée" ""`}
	if got := items.got(); !reflect.DeepEqual(got, want) {
		t.Errorf("appels %q, want %q", got, want)
	}
}

func TestNewIdeaWithoutLettersStillGetsAnID(t *testing.T) {
	t.Parallel()
	items := &fakeItems{}
	rec := post(t, itemsHandler(t, items), "/api/board/items", `{"project":"web","title":"???"}`, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("statut %d (%s), want 204", rec.Code, rec.Body)
	}
	if got := items.got(); len(got) != 1 || !strings.HasPrefix(got[0], "add gabriel web-idee ") {
		t.Errorf("appels %q, want un id web-idee", got)
	}
}

func TestSlug(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"Élan vers l'été":              "elan-vers-l-ete",
		"Straße":                       "strasse",
		"Œuvre et æther":               "oeuvre-et-aether",
		"ﬁchier ﬂou":                   "fichier-flou",
		"   ":                          "idee",
		strings.Repeat("a", 70):        strings.Repeat("a", 60),
		strings.Repeat("a", 59) + "ﬃ":  strings.Repeat("a", 59) + "f",
		strings.Repeat("a", 59) + " ﬃ": strings.Repeat("a", 59),
	} {
		if got := slug(title); got != want {
			t.Errorf("slug(%q) = %q, want %q", title, got, want)
		}
	}
}

// Le journal d'une idée porte l'id que la route lui a donné.
func TestNewIdeaLogsItsID(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	rec := post(t, itemsHandler(t, &fakeItems{}), "/api/board/items", `{"project":"web","title":"Idée"}`, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("statut %d (%s), want 204", rec.Code, rec.Body)
	}
	for line := range strings.Lines(logs.String()) {
		if strings.Contains(line, "écriture depuis la page") && !strings.Contains(line, "id=web-idee") {
			t.Errorf("journal sans l'id de la carte : %s", line)
		}
	}
	if !strings.Contains(logs.String(), "écriture depuis la page") {
		t.Errorf("pas de journal de l'écriture : %s", logs.String())
	}
}

func TestItemWriteRefused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, body string
		header     map[string]string
		code       int
	}{
		{"sans origine", `{"to":"ready"}`, map[string]string{"Origin": ""}, http.StatusForbidden},
		{"autre origine", `{"to":"ready"}`, map[string]string{"Origin": "https://ailleurs.example"}, http.StatusForbidden},
		{"pas du JSON", `{"to":"ready"}`, map[string]string{"Content-Type": "text/plain"}, http.StatusForbidden},
		{"formulaire", `to=ready`, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, http.StatusForbidden},
		{"JSON illisible", `{"to":`, nil, http.StatusBadRequest},
		{"champ inconnu", `{"to":"ready","as":"chef"}`, nil, http.StatusBadRequest},
		{"deux objets", `{"to":"ready"}{"to":"done"}`, nil, http.StatusBadRequest},
		{"trop gros", `{"to":"` + strings.Repeat("a", maxWriteBody) + `"}`, nil, http.StatusRequestEntityTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			items := &fakeItems{}
			rec := post(t, itemsHandler(t, items), "/api/board/items/web-a/move", tt.body, tt.header)
			if rec.Code != tt.code {
				t.Fatalf("statut %d (%s), want %d", rec.Code, rec.Body, tt.code)
			}
			if got := items.got(); len(got) != 0 {
				t.Errorf("écriture faite malgré le refus : %q", got)
			}
		})
	}
}

// Modifier envoie toujours le titre et le texte : un champ absent effacerait ou garderait sans que
// la page l'ait voulu.
func TestItemEditNeedsTitleAndText(t *testing.T) {
	t.Parallel()
	for _, body := range []string{`{"title":"T"}`, `{"text":"x"}`, `{}`, `{"title":"T","text":"x","waiting":"w"}`, `{"title":"  \t","text":"x"}`} {
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			items := &fakeItems{}
			rec := post(t, itemsHandler(t, items), "/api/board/items/web-a/edit", body, nil)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("statut %d (%s), want 400", rec.Code, rec.Body)
			}
			if got := items.got(); len(got) != 0 {
				t.Errorf("écriture faite malgré le refus : %q", got)
			}
		})
	}
}

func TestItemReadNeedsReadableNewAt(t *testing.T) {
	t.Parallel()
	for _, body := range []string{`{}`, `{"newAt":""}`, `{"newAt":"hier"}`, `{"newAt":"2026-12-05"}`, `{"newAt":"2026-12-05T20:07:03Z","x":1}`} {
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			items := &fakeItems{}
			rec := post(t, itemsHandler(t, items), "/api/board/items/web-a/read", body, nil)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("statut %d (%s), want 400", rec.Code, rec.Body)
			}
			if got := items.got(); len(got) != 0 {
				t.Errorf("écriture faite malgré le refus : %q", got)
			}
		})
	}
}

// Une carte écartée refuse le « lu » : le refus du domaine devient un 409.
func TestItemReadDroppedCardIs409(t *testing.T) {
	t.Parallel()
	items := &fakeItems{errs: []error{fmt.Errorf("carte web-a : écartée : %w", board.ErrTransition)}}
	rec := post(t, itemsHandler(t, items), "/api/board/items/web-a/read", `{"newAt":"2026-12-05T20:07:03Z"}`, nil)
	if rec.Code != http.StatusConflict {
		t.Errorf("statut %d (%s), want 409", rec.Code, rec.Body)
	}
}

// Un texte trop long est dit en clair, avec la limite.
func TestItemWriteTooLargeSaysTheLimit(t *testing.T) {
	t.Parallel()
	rec := post(t, itemsHandler(t, &fakeItems{}), "/api/board/items/web-a/edit",
		`{"title":"T","text":"`+strings.Repeat("a", maxWriteBody)+`"}`, nil)
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "16 Kio") {
		t.Errorf("statut %d (%s), want 413 et la limite de 16 Kio", rec.Code, rec.Body)
	}
}

func TestItemWriteJSONWithCharsetAccepted(t *testing.T) {
	t.Parallel()
	items := &fakeItems{}
	rec := post(t, itemsHandler(t, items), "/api/board/items/web-a/rank", `{"rank":1}`, map[string]string{"Content-Type": "application/json; charset=utf-8"})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("statut %d (%s), want 204", rec.Code, rec.Body)
	}
}

func TestItemWriteDomainErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err  error
		code int
	}{
		{fmt.Errorf("carte web-a : validate → done : %w", board.ErrTransition), http.StatusConflict},
		{fmt.Errorf("carte web-a : à faire par Gabriel : %w", board.ErrForbidden), http.StatusForbidden},
		{fmt.Errorf("carte web-a : %w", board.ErrNotFound), http.StatusNotFound},
		{fmt.Errorf("%w : base absente", board.ErrUnavailable), http.StatusServiceUnavailable},
		{fmt.Errorf("note : sur plusieurs lignes : %w", board.ErrInvalid), http.StatusBadRequest},
		{errors.New("database is locked (5) (SQLITE_BUSY)"), http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.err.Error(), func(t *testing.T) {
			t.Parallel()
			items := &fakeItems{errs: []error{tt.err}}
			rec := post(t, itemsHandler(t, items), "/api/board/items/web-a/move", `{"to":"done"}`, nil)
			if rec.Code != tt.code {
				t.Fatalf("statut %d, want %d", rec.Code, tt.code)
			}
			if !strings.Contains(rec.Body.String(), tt.err.Error()) {
				t.Errorf("corps %q, want le message du domaine %q", rec.Body, tt.err)
			}
		})
	}
}

func TestItemRoutesAbsentWithoutWriter(t *testing.T) {
	t.Parallel()
	h := New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: &fakeBoard{}, Backlog: 300})
	if rec := post(t, h, "/api/board/items/web-a/move", `{"to":"ready"}`, nil); rec.Code != http.StatusNotFound {
		t.Errorf("statut %d, want 404", rec.Code)
	}
	if rec := post(t, h, "/api/board/projects", `{"id":"p","title":"P"}`, nil); rec.Code != http.StatusNotFound {
		t.Errorf("nouveau projet : statut %d, want 404", rec.Code)
	}
}

// Un projet existant n'est pas écrasé : le domaine refuse, la page le dit.
func TestNewProjectTakenIsConflict(t *testing.T) {
	t.Parallel()
	items := &fakeItems{errs: []error{fmt.Errorf("projet p : %w", board.ErrExists)}}
	rec := post(t, itemsHandler(t, items), "/api/board/projects", `{"id":"p","title":"P"}`, nil)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "existe déjà") {
		t.Errorf("statut %d (%s), want 409 et le message du domaine", rec.Code, rec.Body)
	}
}

// Une écriture de la page part tout de suite vers les pages ouvertes, sans attendre la sonde.
func TestItemWriteRefreshesStream(t *testing.T) {
	t.Parallel()
	src := &fakeBoard{snap: board.Snapshot{Notes: []board.Note{{ID: "n1", Title: "Avant"}}}}
	items := &fakeItems{after: func() { src.set(board.Snapshot{Notes: []board.Note{{ID: "n1", Title: "Après"}}}, nil) }}
	h := New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: src, Items: items, Backlog: 300})
	srv := httptest.NewServer(h)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/board/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	r := bufio.NewReader(resp.Body)
	next := func() string {
		t.Helper()
		var block string
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				t.Fatalf("flux coupé : %v (reçu %q)", err, block)
			}
			if line == "\n" {
				// Les contradictions ont leur propre test : ce bloc-ci ne les suit pas.
				if strings.HasPrefix(block, "event: contradictions\n") {
					block = ""
					continue
				}
				return block
			}
			block += line
		}
	}
	if b := next(); b != ": ouvert\n" {
		t.Fatalf("premier bloc %q", b)
	}
	if b := next(); !strings.Contains(b, `"Avant"`) {
		t.Fatalf("bloc %q, attendu le tableau d'avant", b)
	}

	wreq, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/board/items/web-a/rank", strings.NewReader(`{"rank":1}`))
	if err != nil {
		t.Fatal(err)
	}
	wreq.Header.Set("Origin", srv.URL)
	wreq.Header.Set("Content-Type", "application/json")
	wresp, err := http.DefaultClient.Do(wreq)
	if err != nil {
		t.Fatal(err)
	}
	_ = wresp.Body.Close()
	if wresp.StatusCode != http.StatusNoContent {
		t.Fatalf("écriture : statut %d", wresp.StatusCode)
	}
	if b := next(); !strings.Contains(b, `"Après"`) {
		t.Fatalf("bloc %q, attendu le tableau d'après", b)
	}
}

func TestPauseWriteCallsDomain(t *testing.T) {
	t.Parallel()
	items := &fakeItems{}
	rec := post(t, itemsHandler(t, items), "/api/board/pause", `{"pause":"full"}`, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("statut %d (%s), want 204", rec.Code, rec.Body)
	}
	if got, want := items.got(), []string{`pause gabriel "full"`}; !reflect.DeepEqual(got, want) {
		t.Errorf("appels %q, want %q", got, want)
	}
}

func TestPauseWriteDomainError(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("pause : niveau inconnu : %w", board.ErrInvalid)
	items := &fakeItems{errs: []error{err}}
	rec := post(t, itemsHandler(t, items), "/api/board/pause", `{"pause":"x"}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("statut %d, want 400", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), err.Error()) {
		t.Errorf("corps %q, want le message du domaine %q", rec.Body, err)
	}
}

func TestPauseRouteAbsentWithoutWriter(t *testing.T) {
	t.Parallel()
	h := New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: &fakeBoard{}, Backlog: 300})
	if rec := post(t, h, "/api/board/pause", `{"pause":"full"}`, nil); rec.Code != http.StatusNotFound {
		t.Errorf("statut %d, want 404", rec.Code)
	}
}

func TestPauseWriteRequiresLevel(t *testing.T) {
	t.Parallel()
	for _, body := range []string{`{}`, `{"pause":null}`} {
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			items := &fakeItems{}
			rec := post(t, itemsHandler(t, items), "/api/board/pause", body, nil)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("statut %d, want 400", rec.Code)
			}
			if got := items.got(); len(got) != 0 {
				t.Errorf("appels %q, want aucun", got)
			}
		})
	}
}
