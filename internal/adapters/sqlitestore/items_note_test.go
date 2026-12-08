package sqlitestore

import (
	"context"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// noteFieldsVersion : la version qu'atteint la migration des champs de la note.
const noteFieldsVersion = 19

// La migration rattrape les renvois faits depuis la page : la note d'une carte égale à celle de son
// dernier geste sendback devient la note de Gabriel, datée du geste. Un geste purgé ne rattrape rien.
func TestMigrateBackfillsSendbackNotes(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	sentAt, laterAt := itemAt, itemAt.Add(time.Hour)
	writeOldBase(t, path, noteFieldsVersion-1, func(tx board.Tx) error {
		x := tx.(txn).tx
		for _, c := range []struct{ id, note, stateAt string }{
			{"p-a", "n", ts(sentAt)}, {"p-b", "autre", ts(laterAt)}, {"p-c", "n", ts(sentAt)},
		} {
			if _, err := x.Exec(`INSERT INTO items (id, project, title, text, state, rank, assignee, assignee_id,
				note, waiting, due, created_at, state_at, updated_at) VALUES (?, 'p', 'T', '', 'build', 1, '', '', ?, '', '', ?, ?, ?)`,
				c.id, c.note, ts(itemAt), c.stateAt, ts(itemAt)); err != nil {
				return err
			}
		}
		for _, g := range []struct{ item, note, at string }{
			{"p-a", "ancien", ts(sentAt.Add(-time.Hour))}, {"p-a", "n", ts(sentAt)},
			{"p-b", "autre", ts(laterAt.Add(-time.Hour))}, {"p-b", "plus récent", ts(laterAt)},
		} {
			if _, err := x.Exec(`INSERT INTO gestures (at, kind, item, note) VALUES (?, 'sendback', ?, ?)`,
				g.at, g.item, g.note); err != nil {
				return err
			}
		}
		return nil
	})
	snap, err := open(t, path).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[board.ID]board.Item{}
	for _, it := range snap.Items {
		got[it.ID] = it
	}
	if a := got["p-a"]; a.NoteBy != board.Gabriel || !a.NoteSendback || !a.NoteAt.Equal(a.StateAt) {
		t.Errorf("p-a : NoteBy %q, NoteSendback %v, NoteAt %v, StateAt %v ; want gabriel, true, NoteAt = StateAt",
			a.NoteBy, a.NoteSendback, a.NoteAt, a.StateAt)
	}
	for _, id := range []board.ID{"p-b", "p-c"} {
		if it := got[id]; it.NoteBy != "" || it.NoteSendback || !it.NoteAt.IsZero() {
			t.Errorf("%s : %q %v %v, want vides", id, it.NoteBy, it.NoteSendback, it.NoteAt)
		}
	}
}
