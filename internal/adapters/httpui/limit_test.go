package httpui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestSessionLimitWriteCallsDomain(t *testing.T) {
	t.Parallel()
	items := &fakeItems{}
	rec := post(t, itemsHandler(t, items), "/api/board/session-limit", `{"limit":4}`, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("statut %d (%s), want 204", rec.Code, rec.Body)
	}
	if got, want := items.got(), []string{"limit gabriel 4"}; !reflect.DeepEqual(got, want) {
		t.Errorf("appels %q, want %q", got, want)
	}
}

func TestSessionLimitWriteRequiresLimit(t *testing.T) {
	t.Parallel()
	for _, body := range []string{`{}`, `{"limit":null}`, `{"limit":"4"}`} {
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			items := &fakeItems{}
			rec := post(t, itemsHandler(t, items), "/api/board/session-limit", body, nil)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("statut %d, want 400", rec.Code)
			}
			if got := items.got(); len(got) != 0 {
				t.Errorf("appels %q, want aucun", got)
			}
		})
	}
}

func TestSessionLimitWriteDomainError(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("limite de sessions 21 hors de 1 à 20 : %w", board.ErrInvalid)
	items := &fakeItems{errs: []error{err}}
	rec := post(t, itemsHandler(t, items), "/api/board/session-limit", `{"limit":21}`, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), err.Error()) {
		t.Fatalf("statut %d, corps %q ; want 400 et le message du domaine", rec.Code, rec.Body)
	}
}

// Le tableau sert la limite effective et les sessions qu'elle compte : la page ne refait pas le
// calcul du domaine.
func TestBoardJSONSessionLimit(t *testing.T) {
	t.Parallel()
	snap := board.Snapshot{
		Chef: board.ChefMeta{SessionLimit: 4},
		Sessions: []board.SessionLine{
			{Name: "w1", State: "run"}, {Name: "w2", State: "done"},
			{Name: "rev", State: "run", Role: board.RoleReviewer, Item: "x"},
		},
		Items: []board.Item{{ID: "x", Project: "p", State: board.ItemReview, Assignee: "w1"}},
	}
	rec := get(t, boardHandler(t, &fakeBoard{snap: snap}), "/api/board", nil)
	var got struct {
		Chef struct {
			SessionLimit   int      `json:"sessionLimit"`
			SessionsActive []string `json:"sessionsActive"`
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Chef.SessionLimit != 4 || !reflect.DeepEqual(got.Chef.SessionsActive, []string{"w1"}) {
		t.Errorf("chef = %+v, want limite 4 et [w1]", got.Chef)
	}
}
