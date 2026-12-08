package sqlitestore

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

var itemAt = time.Date(2026, 12, 5, 10, 30, 15, 123456789, time.UTC)

func someItems() []board.Item {
	return []board.Item{
		{ID: "vue-web-b", Project: "vue-web", Title: "Seconde", Text: "Plan : docs/plans/x.md\nsur deux lignes",
			State: board.ItemBuild, Rank: 2, Assignee: "backlog-build", AssigneeID: "603deeb1",
			PRs:  []string{"https://github.com/o/r/pull/9", "https://github.com/o/r/pull/2"},
			Note: "essaie sur la page Backlog", NoteBy: "chef", NoteAt: itemAt.Add(time.Minute), NoteSendback: true, Waiting: "un retour de Gabriel", Due: "2026-12-07",
			CreatedAt: itemAt, StateAt: itemAt.Add(time.Minute), UpdatedAt: itemAt.Add(2 * time.Minute),
			Status: "Relecture en cours\nIl reste le test de migration", StatusAt: itemAt.Add(3 * time.Minute),
			StatusBy: "backlog-build", WaitingAt: itemAt.Add(4 * time.Minute), ReadAt: itemAt.Add(time.Minute), MorePRs: true, Requested: "demandée dans le chat le 6/12",
			CreatedBy: "chef"},
		{ID: "vue-web-a", Project: "vue-web", Title: "Première", State: board.ItemReady, Rank: 1,
			CreatedAt: itemAt, StateAt: itemAt, UpdatedAt: itemAt},
		{ID: "aaa", Project: "autre", Title: "D'un autre projet", State: board.ItemValidate, Rank: 1,
			CreatedAt: itemAt, StateAt: itemAt, UpdatedAt: itemAt},
	}
}

func TestRoundTripItemsAndSessionItem(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	ctx := context.Background()
	items := someItems()
	line := board.SessionLine{Name: "backlog-build", SessionID: "603deeb1", Item: "vue-web-b", UpdatedAt: itemAt}
	err := s.Update(ctx, func(tx board.Tx) error {
		return errors.Join(tx.PutItem(items[0]), tx.PutItem(items[1]), tx.PutItem(items[2]), tx.PutSession(line))
	})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Lues par projet, puis par rang ; les PR dans l'ordre d'ajout, pas celui des URL.
	want := []board.Item{items[2], items[1], items[0]}
	if !reflect.DeepEqual(snap.Items, want) {
		t.Errorf("relu :\n%+v\nwant :\n%+v", snap.Items, want)
	}
	if len(snap.Sessions) != 1 || snap.Sessions[0].Item != "vue-web-b" {
		t.Errorf("ligne : %+v", snap.Sessions)
	}
}

func TestTxItemAndItemsOf(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	ctx := context.Background()
	items := someItems()
	if err := s.Update(ctx, func(tx board.Tx) error {
		return errors.Join(tx.PutItem(items[0]), tx.PutItem(items[1]), tx.PutItem(items[2]))
	}); err != nil {
		t.Fatal(err)
	}
	err := s.Update(ctx, func(tx board.Tx) error {
		got, found, err := tx.Item("vue-web-b")
		if err != nil || !found || !reflect.DeepEqual(got, items[0]) {
			return fmt.Errorf("Item : %+v, found=%v, %w", got, found, err)
		}
		if _, found, err := tx.Item("nope"); err != nil || found {
			return fmt.Errorf("Item inconnu : found=%v, %w", found, err)
		}
		of, err := tx.ItemsOf("vue-web")
		if want := []board.Item{items[1], items[0]}; err != nil || !reflect.DeepEqual(of, want) {
			return fmt.Errorf("ItemsOf :\n%+v\nwant\n%+v, %w", of, want, err)
		}
		none, err := tx.ItemsOf("rien")
		if err != nil || len(none) != 0 {
			return fmt.Errorf("projet sans carte : %+v, %w", none, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPutItemReplacesPRsAndDeleteTakesThem(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	ctx := context.Background()
	it := someItems()[0]
	prCount := func() (n int) {
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM item_prs`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	put := func(it board.Item) {
		t.Helper()
		if err := s.Update(ctx, func(tx board.Tx) error { return tx.PutItem(it) }); err != nil {
			t.Fatal(err)
		}
	}
	put(it)
	it.PRs = []string{"https://github.com/o/r/pull/2"}
	put(it)
	if n := prCount(); n != 1 {
		t.Errorf("PR après remplacement : %d, want 1", n)
	}
	it.PRs = nil
	put(it)
	if n := prCount(); n != 0 {
		t.Errorf("PR après retrait : %d, want 0", n)
	}
	it.PRs = []string{"https://github.com/o/r/pull/3"}
	put(it)
	err := s.Update(ctx, func(tx board.Tx) error {
		if found, err := tx.DeleteItem(it.ID); err != nil || !found {
			return fmt.Errorf("suppression : found=%v, %w", found, err)
		}
		if found, err := tx.DeleteItem(it.ID); err != nil || found {
			return fmt.Errorf("deuxième suppression : found=%v, %w", found, err)
		}
		if empty, err := tx.Empty(); err != nil || !empty {
			return fmt.Errorf("après suppression : empty=%v, %w", empty, err)
		}
		return tx.PutItem(board.Item{ID: it.ID, Project: "p", Title: "Recréée", State: board.ItemValidate})
	})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := s.Read(ctx)
	if err != nil || len(snap.Items) != 1 || snap.Items[0].PRs != nil {
		t.Errorf("carte recréée : %+v, %v (les PR de l'ancienne ne reviennent pas)", snap.Items, err)
	}
}

func TestEmptyCountsItemsAndPRs(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	err := s.Update(context.Background(), func(tx board.Tx) error {
		if err := tx.PutItem(board.Item{ID: "i", Project: "p", Title: "Seule", State: board.ItemValidate}); err != nil {
			return err
		}
		if empty, err := tx.Empty(); err != nil || empty {
			return fmt.Errorf("une seule carte : empty=%v, %w", empty, err)
		}
		if _, err := tx.DeleteItem("i"); err != nil {
			return err
		}
		// Une PR seule, comme en laisserait une base sans clés étrangères.
		if _, err := tx.(txn).tx.Exec(`INSERT INTO item_prs (item_id, url, pos) VALUES ('i', 'https://x.test/1', 0)`); err != nil {
			return err
		}
		if empty, err := tx.Empty(); err != nil || empty {
			return fmt.Errorf("une seule PR : empty=%v, %w", empty, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Une base v5 remplie passe à la version de ce binaire sans rien perdre : elle gagne les cartes,
// leurs PR et la colonne item des lignes de session, qui s'écrivent ensuite.
func TestMigrateV5ToV6AddsItems(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	want := v1Snapshot(t)
	writeOldBase(t, path, 5, func(tx board.Tx) error { return putV1(tx, want) })
	s := openMigrated(t, path, want)
	ctx := context.Background()
	line := want.Sessions[0]
	line.Item = "vue-web-b"
	it := someItems()[0]
	err := s.Update(ctx, func(tx board.Tx) error { return errors.Join(tx.PutSession(line), tx.PutItem(it)) })
	if err != nil {
		t.Fatalf("écriture après migration : %v", err)
	}
	got, err := s.Read(ctx)
	if err != nil || got.Sessions[0].Item != "vue-web-b" || !reflect.DeepEqual(got.Items, []board.Item{it}) {
		t.Errorf("relu : %+v, %v", got.Items, err)
	}
}

// Une carte d'une base v7 passe la migration sans attente ni échéance.
func TestMigrateV7KeepsItemsWithoutWaitingOrDue(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeOldBase(t, path, 7, func(tx board.Tx) error {
		_, err := tx.(txn).tx.Exec(`INSERT INTO items (id, project, title, text, state, rank, assignee, assignee_id,
			note, created_at, state_at, updated_at) VALUES ('p-a', 'p', 'T', '', 'ready', 1, '', '', '', ?, ?, ?)`,
			ts(itemAt), ts(itemAt), ts(itemAt))
		return err
	})
	s := open(t, path)
	snap, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []board.Item{{ID: "p-a", Project: "p", Title: "T", State: board.ItemReady, Rank: 1,
		CreatedAt: itemAt, StateAt: itemAt, UpdatedAt: itemAt}}
	if !reflect.DeepEqual(snap.Items, want) {
		t.Errorf("relu : %+v", snap.Items)
	}
}

// Une carte d'une base v10 passe la migration sans dernier état ni « lu », et l'état s'écrit ensuite.
func TestMigrateKeepsItemsWithoutStatus(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeOldBase(t, path, 10, func(tx board.Tx) error {
		_, err := tx.(txn).tx.Exec(`INSERT INTO items (id, project, title, text, state, rank, assignee, assignee_id,
			note, waiting, due, created_at, state_at, updated_at) VALUES ('p-a', 'p', 'T', '', 'ready', 1, '', '', '', '', '', ?, ?, ?)`,
			ts(itemAt), ts(itemAt), ts(itemAt))
		return err
	})
	s := open(t, path)
	ctx := context.Background()
	snap, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []board.Item{{ID: "p-a", Project: "p", Title: "T", State: board.ItemReady, Rank: 1,
		CreatedAt: itemAt, StateAt: itemAt, UpdatedAt: itemAt}}
	if !reflect.DeepEqual(snap.Items, want) {
		t.Fatalf("relu : %+v", snap.Items)
	}
	it := want[0]
	it.Status, it.StatusAt, it.StatusBy, it.WaitingAt, it.ReadAt = "état", itemAt, "w", itemAt, itemAt
	if err := s.Update(ctx, func(tx board.Tx) error { return tx.PutItem(it) }); err != nil {
		t.Fatal(err)
	}
	if snap, err = s.Read(ctx); err != nil || !reflect.DeepEqual(snap.Items, []board.Item{it}) {
		t.Errorf("après écriture : %+v, %v", snap.Items, err)
	}
}

// Une carte d'une base v12 passe la migration sans « d'autres PR à venir », et le drapeau s'écrit ensuite.
func TestMigrateKeepsItemsWithoutMorePRs(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeOldBase(t, path, 12, func(tx board.Tx) error {
		_, err := tx.(txn).tx.Exec(`INSERT INTO items (id, project, title, text, state, rank, assignee, assignee_id,
			note, waiting, due, created_at, state_at, updated_at) VALUES ('p-a', 'p', 'T', '', 'ready', 1, '', '', '', '', '', ?, ?, ?)`,
			ts(itemAt), ts(itemAt), ts(itemAt))
		return err
	})
	s := open(t, path)
	ctx := context.Background()
	snap, err := s.Read(ctx)
	if err != nil || len(snap.Items) != 1 || snap.Items[0].MorePRs {
		t.Fatalf("relu : %+v, %v", snap.Items, err)
	}
	it := snap.Items[0]
	it.MorePRs = true
	if err := s.Update(ctx, func(tx board.Tx) error { return tx.PutItem(it) }); err != nil {
		t.Fatal(err)
	}
	if snap, err = s.Read(ctx); err != nil || !snap.Items[0].MorePRs {
		t.Errorf("après écriture : %+v, %v", snap.Items, err)
	}
}

// Une carte d'une base v16 passe la migration sans auteur de création, et l'auteur s'écrit ensuite.
func TestMigrateKeepsItemsWithoutCreatedBy(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeOldBase(t, path, 16, func(tx board.Tx) error {
		_, err := tx.(txn).tx.Exec(`INSERT INTO items (id, project, title, text, state, rank, assignee, assignee_id,
			note, waiting, due, created_at, state_at, updated_at) VALUES ('p-a', 'p', 'T', '', 'validate', 1, '', '', '', '', '', ?, ?, ?)`,
			ts(itemAt), ts(itemAt), ts(itemAt))
		return err
	})
	s := open(t, path)
	ctx := context.Background()
	snap, err := s.Read(ctx)
	if err != nil || len(snap.Items) != 1 || snap.Items[0].CreatedBy != "" || snap.Items[0].IsNew() {
		t.Fatalf("relu : %+v, %v", snap.Items, err)
	}
	it := snap.Items[0]
	it.CreatedBy = "chef"
	if err := s.Update(ctx, func(tx board.Tx) error { return tx.PutItem(it) }); err != nil {
		t.Fatal(err)
	}
	if snap, err = s.Read(ctx); err != nil || snap.Items[0].CreatedBy != "chef" {
		t.Errorf("après écriture : %+v, %v", snap.Items, err)
	}
}

// Deux Store écrivent des cartes en même temps : un déplacement par l'un, un texte par l'autre,
// sur la même carte, ne s'effacent pas ; deux créations de la même carte, une seule réussit.
func TestConcurrentItemWrites(t *testing.T) {
	t.Parallel()
	path := migratedPath(t)
	stores := []*Store{open(t, path), open(t, path)}
	ctx := context.Background()
	now := func() time.Time { return itemAt }
	svcs := []*board.Service{board.New(stores[0], now), board.New(stores[1], now)}
	if err := svcs[0].SetProject(ctx, "p", board.ProjectPatch{Title: new(board.Title("P"))}); err != nil {
		t.Fatal(err)
	}
	if err := svcs[0].SetSession(ctx, "w", board.SessionPatch{SessionID: new(sessions.ShortID("aaaaaaaa"))}); err != nil {
		t.Fatal(err)
	}
	if err := svcs[0].AddItem(ctx, board.Chef, board.Item{ID: "p-a", Project: "p", Title: "A"}); err != nil {
		t.Fatal(err)
	}

	// Au plus quelques écritures à la fois : les écritures s'attendent au plus busy_timeout, et
	// 100 écrivains d'un coup sur une machine chargée font dépasser cette attente au dernier
	// (SQLITE_BUSY) sans que la base ait perdu quoi que ce soit.
	var wg sync.WaitGroup
	inflight := make(chan struct{}, 8)
	write := func(fn func() error) error {
		inflight <- struct{}{}
		defer func() { <-inflight }()
		return fn()
	}
	creations := make(chan error, 40)
	for i := range 20 {
		for j := range svcs {
			wg.Go(func() {
				id := board.ID(fmt.Sprintf("p-c%d", i))
				creations <- write(func() error {
					return svcs[j].AddItem(ctx, board.Chef, board.Item{ID: id, Project: "p", Title: "Idée"})
				})
			})
		}
	}
	wg.Wait()
	close(creations)
	created, exists := 0, 0
	for err := range creations {
		switch {
		case err == nil:
			created++
		case errors.Is(err, board.ErrExists):
			exists++
		default:
			t.Fatal(err)
		}
	}
	if created != 20 || exists != 20 {
		t.Errorf("%d créées, %d refusées, want 20 et 20", created, exists)
	}

	if err := svcs[0].MoveItem(ctx, "p-a", board.ItemValidate, board.Gabriel, board.MoveOpts{}); err == nil {
		t.Fatal("transition vide acceptée")
	}
	if err := svcs[0].MoveItem(ctx, "p-a", board.ItemReady, board.Gabriel, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 100)
	for i := range 50 {
		wg.Go(func() {
			errs <- write(func() error {
				return svcs[0].SetItem(ctx, "p-a", board.Chef, board.ItemPatch{Text: new(fmt.Sprintf("texte-%d", i))})
			})
		})
		wg.Go(func() {
			errs <- write(func() error {
				return svcs[1].AddItemPR(ctx, "p-a", fmt.Sprintf("https://x.test/pr/%d", i), board.Chef)
			})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	snap, err := stores[0].Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var a board.Item
	for _, it := range snap.Items {
		if it.ID == "p-a" {
			a = it
		}
	}
	if len(a.PRs) != 50 || a.Text == "" || a.State != board.ItemReady {
		t.Errorf("écriture perdue : %d PR, texte %q, état %s", len(a.PRs), a.Text, a.State)
	}
}
