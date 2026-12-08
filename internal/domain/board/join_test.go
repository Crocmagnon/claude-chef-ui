package board

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// Relevés réels de `claude agents --json --all` (5 décembre 2026).
var (
	rBusy       = sessions.Session{State: "working", Status: "busy"}
	rIdle       = sessions.Session{State: "working", Status: "idle"}
	rDoneAlive  = sessions.Session{State: "done", Status: "idle"}
	rDone       = sessions.Session{State: "done"}
	rStopped    = sessions.Session{State: "stopped"}
	rPermission = sessions.Session{State: "blocked", Status: "waiting", WaitingFor: "permission prompt"}
)

func withName(s sessions.Session, name string) sessions.Session { s.Name = name; return s }

func withIDs(s sessions.Session, id, short string) sessions.Session {
	s.ID, s.ShortID = sessions.SessionID(id), sessions.ShortID(short)
	return s
}

func uuid(n string) string { return "aaaaaaaa-0000-4000-8000-00000000000" + n }

func ln(name, short string, st SessionState) SessionLine {
	return SessionLine{Name: ID(name), SessionID: sessions.ShortID(short), State: st}
}

func TestStateOf(t *testing.T) {
	t.Parallel()
	line := func(st SessionState) *SessionLine { l := ln("s", "", st); return &l }
	lineWithID := func(short string, st SessionState) *SessionLine { l := ln("s", short, st); return &l }
	ptr := func(s sessions.Session) *sessions.Session { return &s }
	tests := []struct {
		name  string
		s     *sessions.Session
		l     *SessionLine
		known bool
		want  EntryState
	}{
		{name: "au repos, la ligne dit pourquoi (you)", s: ptr(rIdle), l: line("you"), known: true, want: EntryYou},
		{name: "au repos, la ligne dit pourquoi (hold)", s: ptr(rIdle), l: line("hold"), known: true, want: EntryHold},
		{name: "au repos, la ligne dit pourquoi (done)", s: ptr(rIdle), l: line("done"), known: true, want: EntryDone},
		{name: "au repos, la ligne dit pourquoi (run)", s: ptr(rIdle), l: line("run"), known: true, want: EntryRun},
		{name: "au repos sans ligne", s: ptr(rIdle), known: true, want: EntryIdle},
		{name: "busy l'emporte sur la ligne you", s: ptr(rBusy), l: line("you"), known: true, want: EntryRun},
		{name: "busy l'emporte sur la ligne hold", s: ptr(rBusy), l: line("hold"), known: true, want: EntryRun},
		{name: "busy l'emporte sur la ligne done", s: ptr(rBusy), l: line("done"), known: true, want: EntryRun},
		{name: "busy sans ligne", s: ptr(rBusy), known: true, want: EntryRun},
		{name: "bloquée sur une permission, ligne run", s: ptr(rPermission), l: line("run"), known: true, want: EntryBlocked},
		{name: "bloquée sur une permission, ligne done", s: ptr(rPermission), l: line("done"), known: true, want: EntryBlocked},
		{name: "bloquée sur une permission, sans ligne", s: ptr(rPermission), known: true, want: EntryBlocked},
		{name: "en attente d'une réponse (input needed)", s: &sessions.Session{State: "blocked", Status: "waiting", WaitingFor: "input needed"}, l: line("run"), known: true, want: EntryYou},
		{name: "en attente d'une réponse (dialog open)", s: &sessions.Session{State: "blocked", Status: "waiting", WaitingFor: "dialog open"}, l: line("run"), known: true, want: EntryYou},
		{name: "en attente d'une réponse (sandbox request)", s: &sessions.Session{State: "blocked", Status: "waiting", WaitingFor: "sandbox request"}, l: line("run"), known: true, want: EntryYou},
		{name: "en attente d'une réponse (worker request)", s: &sessions.Session{State: "blocked", Status: "waiting", WaitingFor: "worker request"}, l: line("run"), known: true, want: EntryYou},
		{name: "bloquée sans attente, la ligne dit pourquoi", s: &sessions.Session{State: "blocked", Status: "idle"}, l: line("hold"), known: true, want: EntryHold},
		{name: "bloquée sans attente, sans ligne", s: &sessions.Session{State: "blocked", Status: "idle"}, want: EntryYou},
		{name: "finie, ligne run", s: ptr(rDone), l: line("run"), known: true, want: EntryDone},
		{name: "finie morte, ligne you", s: ptr(rDone), l: line("you"), known: true, want: EntryDone},
		{name: "finie morte, sans ligne", s: ptr(rDone), known: true, want: EntryDone},
		{name: "finie vivante, ligne run", s: ptr(rDoneAlive), l: line("run"), known: true, want: EntryDone},
		{name: "finie vivante, ligne you", s: ptr(rDoneAlive), l: line("you"), known: true, want: EntryYou},
		{name: "finie vivante, ligne hold", s: ptr(rDoneAlive), l: line("hold"), known: true, want: EntryHold},
		{name: "finie vivante, sans ligne", s: ptr(rDoneAlive), known: true, want: EntryDone},
		{name: "arrêtée, ligne run", s: ptr(rStopped), l: line("run"), known: true, want: EntryStopped},
		{name: "arrêtée, ligne you", s: ptr(rStopped), l: line("you"), known: true, want: EntryStopped},
		{name: "arrêtée, ligne hold", s: ptr(rStopped), l: line("hold"), known: true, want: EntryStopped},
		{name: "arrêtée, ligne done", s: ptr(rStopped), l: line("done"), known: true, want: EntryStopped},
		{name: "échouée", s: &sessions.Session{State: "failed"}, l: line("run"), known: true, want: EntryStopped},
		{name: "arrêtée mais avec un status", s: &sessions.Session{State: "stopped", Status: "idle"}, known: true, want: EntryStopped},
		{name: "non vivante, ligne run", s: &sessions.Session{State: "working"}, l: line("run"), known: true, want: EntryStopped},
		{name: "sans session, ligne sans id", l: line("run"), known: true, want: EntryRun},
		{name: "id absent de la vue (run)", l: lineWithID("abcd1234", "run"), known: true, want: EntryStopped},
		{name: "id absent de la vue (you)", l: lineWithID("abcd1234", "you"), known: true, want: EntryStopped},
		{name: "id absent de la vue (hold)", l: lineWithID("abcd1234", "hold"), known: true, want: EntryStopped},
		{name: "id absent, vue inconnue", l: lineWithID("abcd1234", "run"), known: false, want: EntryRun},
		{name: "id absent, ligne done", l: lineWithID("abcd1234", "done"), known: true, want: EntryDone},
		// Un état de ligne vide ou inconnu (l'ensemble est fermé à l'écriture) ne dit rien : la page ne
		// le tenait pas pour « arrêtée » non plus, et l'ancien code Go, si.
		{name: "id absent de la vue, ligne sans état", l: lineWithID("abcd1234", ""), known: true, want: EntryIdle},
		{name: "ni session ni ligne", known: true, want: EntryIdle},
		{name: "status inconnu", s: &sessions.Session{State: "working", Status: "constructor"}, want: EntryIdle},
		{name: "status inconnu (__proto__)", s: &sessions.Session{State: "working", Status: "__proto__"}, want: EntryIdle},
		{name: "status waiting sans attente", s: &sessions.Session{State: "working", Status: "waiting"}, l: line("hold"), known: true, want: EntryYou},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := stateOf(tc.s, tc.l, tc.known); got != tc.want {
				t.Fatalf("stateOf = %q, attendu %q", got, tc.want)
			}
		})
	}
}

func TestLineSays(t *testing.T) {
	t.Parallel()
	snap := func(l SessionLine) Snapshot { return Snapshot{Sessions: []SessionLine{l}} }
	view := func(s sessions.Session) SessionView { return SessionView{Known: true, Sessions: []sessions.Session{s}} }
	named := func(s sessions.Session) sessions.Session { return withIDs(withName(s, "w"), uuid("1"), "abcd1234") }
	l := SessionLine{Name: "w", SessionID: "abcd1234", Role: RoleReviewer, State: "you", Now: "Question"}

	c := Join(snap(l), view(named(rBusy)), "chef").Live[0]
	if c.Line.Role != RoleReviewer || c.State != EntryRun || c.LineSays != "you" {
		t.Fatalf("busy : role=%q state=%q lineSays=%q", c.Line.Role, c.State, c.LineSays)
	}
	if same := Join(snap(l), view(named(rIdle)), "chef").Live[0]; same.LineSays != "" {
		t.Fatalf("au repos, la ligne dit la même chose : lineSays=%q", same.LineSays)
	}
	// Une ligne done sur une session arrêtée est normale.
	done := l
	done.State = "done"
	if ended := Join(snap(done), view(named(rStopped)), "chef").Ended[0]; ended.LineSays != "" {
		t.Fatalf("done sur arrêtée : lineSays=%q", ended.LineSays)
	}
	none := Join(Snapshot{}, view(withName(rBusy, "x")), "chef").Live[0]
	if none.Line != nil || none.LineSays != "" {
		t.Fatalf("sans ligne : line=%v lineSays=%q", none.Line, none.LineSays)
	}
}

func names(es []Entry) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, cardName(e))
	}
	return out
}

func known(ss ...sessions.Session) SessionView { return SessionView{Known: true, Sessions: ss} }

func TestJoinUnmatchedLineIsStoppedAndOrphanEnded(t *testing.T) {
	t.Parallel()
	j := Join(Snapshot{Sessions: []SessionLine{ln("w", "abcd1234", "run")}}, known(), "chef")
	if len(j.Live) != 0 || len(j.Ended) != 1 || j.Ended[0].State != EntryStopped || j.Ended[0].Session != nil {
		t.Fatalf("attendu une orpheline arrêtée parmi les terminées : %+v", j)
	}
}

func TestJoinUnknownView(t *testing.T) {
	t.Parallel()
	j := Join(Snapshot{Sessions: []SessionLine{ln("w", "abcd1234", "run")}}, SessionView{}, "chef")
	if j.Known || len(j.Live) != 1 || j.Live[0].State != EntryRun || len(j.Ended) != 0 {
		t.Fatalf("vue inconnue : %+v", j)
	}
}

func TestJoinLineWithIDIsNotJoinedByName(t *testing.T) {
	t.Parallel()
	fresh := withIDs(withName(rBusy, "w"), uuid("1"), "ffffffff")
	j := Join(Snapshot{Sessions: []SessionLine{ln("w", "abcd1234", "you")}}, known(fresh), "chef")
	if j.Ended[0].State != EntryStopped || j.Live[0].Line != nil {
		t.Fatalf("la ligne avec id ne prend pas la session par nom : %+v", j)
	}
	// Sans id de session, le rattachement par nom reste.
	j = Join(Snapshot{Sessions: []SessionLine{ln("w", "", "you")}}, known(fresh), "chef")
	if j.Live[0].Line == nil || j.Live[0].Line.Name != "w" {
		t.Fatalf("une ligne sans id se rattache par nom : %+v", j)
	}
}

func TestJoinLineWithoutIDTakesAnySessionByName(t *testing.T) {
	t.Parallel()
	withShort := withIDs(withName(rBusy, "w"), uuid("1"), "ffffffff")
	j := Join(Snapshot{Sessions: []SessionLine{ln("w", "", "hold")}}, known(withShort), "chef")
	if len(j.Live) != 1 || j.Live[0].Line == nil || j.Live[0].Session.ShortID != "ffffffff" {
		t.Fatalf("la ligne sans id prend la session qui a un id court : %+v", j)
	}
}

func TestJoinStoppedOrFailedSessionIsEnded(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"stopped", "failed"} {
		s := withName(sessions.Session{State: state, Status: "idle"}, "w")
		j := Join(Snapshot{}, known(s), "chef")
		if len(j.Live) != 0 || len(j.Ended) != 1 || j.Ended[0].State != EntryStopped {
			t.Fatalf("%s : %+v", state, j)
		}
	}
}

func TestJoinInteractiveSessionOneEntry(t *testing.T) {
	t.Parallel()
	inter := withIDs(withName(rBusy, "w"), uuid("1"), "")
	// Par le début de son identifiant complet…
	// Le nom de la ligne diffère de celui de la session : seul le début d'UUID peut les rattacher.
	j := Join(Snapshot{Sessions: []SessionLine{ln("autre-nom", "aaaaaaaa", "you")}}, known(inter), "chef")
	if len(j.Live) != 1 || len(j.Ended) != 0 || j.Live[0].Line == nil || j.Live[0].Line.Name != "autre-nom" {
		t.Fatalf("par début d'UUID : %+v", j)
	}
	// …ou, l'id ne correspondant à rien, par son nom.
	j = Join(Snapshot{Sessions: []SessionLine{ln("w", "abcd1234", "you")}}, known(inter), "chef")
	if len(j.Live) != 1 || len(j.Ended) != 0 || j.Live[0].Line == nil || j.Live[0].Line.Name != "w" {
		t.Fatalf("par nom : %+v", j)
	}
}

func TestJoinUUIDPrefixDoesNotTakeLineOfSessionWithThatShortID(t *testing.T) {
	t.Parallel()
	owner := withIDs(withName(rBusy, "a"), "aaaaaaaa-0000-4000-8000-000000000001", "11111111")
	inter := withIDs(withName(rBusy, "b"), "11111111-2222-4222-8222-222222222222", "")
	lines := []SessionLine{ln("a", "11111111", "you"), ln("b", "22222222", "hold")}
	j := Join(Snapshot{Sessions: lines}, known(inter, owner), "chef")
	got := map[string]string{}
	for _, e := range j.Live {
		got[e.Session.Name] = string(e.Line.Name)
	}
	if !reflect.DeepEqual(got, map[string]string{"a": "a", "b": "b"}) {
		t.Fatalf("rattachement : %v", got)
	}

	// La passe par début d'UUID n'atteint que les sessions sans id court : ici la passe par id exact
	// ne prend pas la ligne (id court différent), et la session, qui a un id court, ne la prend pas
	// non plus par son début d'UUID.
	withShort := withIDs(withName(rBusy, "s"), "11111111-3333-4333-8333-333333333333", "dddddddd")
	j = Join(Snapshot{Sessions: []SessionLine{ln("x", "11111111", "you")}}, known(withShort), "chef")
	if len(j.Live) != 1 || j.Live[0].Line != nil || len(j.Ended) != 1 || j.Ended[0].Session != nil {
		t.Fatalf("la ligne reste orpheline : %+v", j)
	}
}

func TestJoinByShortIDThenByName(t *testing.T) {
	t.Parallel()
	un := withIDs(withName(rIdle, "un"), uuid("1"), "aaaaaaaa")
	deux := withIDs(withName(rIdle, "deux"), uuid("2"), "bbbbbbbb")
	// La première ligne « deux » porte l'id court de « un » : l'id l'emporte sur le nom ; la seconde se rattache par nom.
	lines := []SessionLine{{Name: "deux", SessionID: "aaaaaaaa", State: "you", Now: "relit"}, {Name: "deux", State: "hold"}}
	j := Join(Snapshot{Sessions: lines}, known(un, deux), "chef")
	by := map[string]Entry{}
	for _, e := range j.Live {
		by[e.Session.Name] = e
	}
	if by["un"].Line.Now != "relit" || by["un"].State != EntryYou || by["deux"].State != EntryHold || len(j.Live) != 2 || len(j.Ended) != 0 {
		t.Fatalf("rattachement : %+v", j)
	}
}

func TestJoinChefByNameOrByID(t *testing.T) {
	t.Parallel()
	w := withName(rIdle, "w")
	byName := Join(Snapshot{}, known(w, withIDs(withName(rIdle, "chef"), uuid("3"), "")), "chef")
	if byName.Chef == nil || byName.Chef.Session.Name != "chef" || !slices.Equal(names(byName.Live), []string{"w"}) {
		t.Fatalf("chef par nom : %+v", byName)
	}
	snap := Snapshot{Chef: ChefMeta{ChefSessionID: "cccccccc"}}
	byID := Join(snap, known(w, withIDs(withName(rIdle, "pilote"), uuid("4"), "cccccccc")), "chef")
	if byID.Chef == nil || byID.Chef.Session.Name != "pilote" || !slices.Equal(names(byID.Live), []string{"w"}) {
		t.Fatalf("chef par id : %+v", byID)
	}
	if Join(Snapshot{}, known(w), "chef").Chef != nil {
		t.Fatal("sans chef, Chef doit être nil")
	}
}

func TestJoinChefOrder(t *testing.T) {
	t.Parallel()
	stale := withIDs(withName(sessions.Session{State: "working"}, "ancien"), uuid("5"), "dddddddd")
	named := withIDs(withName(rIdle, "chef"), uuid("6"), "")
	byLiveID := withIDs(withName(rIdle, "pilote"), uuid("7"), "eeeeeeee")
	chefAt := func(id string, ss ...sessions.Session) *Entry {
		return Join(Snapshot{Chef: ChefMeta{ChefSessionID: sessions.ShortID(id)}}, known(ss...), "chef").Chef
	}
	if c := chefAt("dddddddd", stale, named); c == nil || c.Session.Name != "chef" {
		t.Fatalf("un chefSessionId périmé ne l'emporte pas sur le chef vivant : %+v", c)
	}
	if c := chefAt("eeeeeeee", named, byLiveID); c == nil || c.Session.Name != "pilote" {
		t.Fatalf("le chefSessionId vivant l'emporte : %+v", c)
	}
	if c := chefAt("dddddddd", stale); c == nil || c.Session.Name != "ancien" {
		t.Fatalf("à défaut, la session qui porte chefSessionId : %+v", c)
	}
	if c := chefAt("", stale); c != nil {
		t.Fatalf("sans ChefSessionID, la session périmée n'est pas le chef : %+v", c)
	}
}

func TestJoinChefName(t *testing.T) {
	t.Parallel()
	pilote := withName(rIdle, "pilote")
	chef := withName(rIdle, "chef")
	for _, tc := range []struct{ chefName, wantChef, wantLive string }{
		{"pilote", "pilote", "chef"},
		{"chef", "chef", "pilote"},
		{"", "chef", "pilote"},
	} {
		j := Join(Snapshot{}, known(pilote, chef), tc.chefName)
		if j.Chef == nil || j.Chef.Session.Name != tc.wantChef || !slices.Equal(names(j.Live), []string{tc.wantLive}) {
			t.Fatalf("chefName=%q : chef=%v live=%v", tc.chefName, j.Chef, names(j.Live))
		}
	}
}

func TestJoinByNameLiveSessionFirst(t *testing.T) {
	t.Parallel()
	old := withIDs(withName(sessions.Session{State: "working"}, "w"), uuid("8"), "")
	cur := withIDs(withName(rIdle, "w"), uuid("9"), "")
	lines := []SessionLine{{Name: "w", State: "hold", Now: "attend"}}
	for _, view := range [][]sessions.Session{{old, cur}, {cur, old}} {
		j := Join(Snapshot{Sessions: lines}, known(view...), "chef")
		if j.Live[0].Session.ID != sessions.SessionID(uuid("9")) || j.Live[0].Line.Now != "attend" || j.Ended[0].Line != nil {
			t.Fatalf("la vivante l'emporte : %+v", j)
		}
	}
}

func TestJoinStoppedSessionWithRunLineIsEnded(t *testing.T) {
	t.Parallel()
	j := Join(Snapshot{Sessions: []SessionLine{ln("w", "", "run")}}, known(withName(sessions.Session{State: "working"}, "w")), "chef")
	if len(j.Live) != 0 || !slices.Equal(names(j.Ended), []string{"w"}) || j.Ended[0].State != EntryStopped {
		t.Fatalf("%+v", j)
	}
}

func TestJoinOrphanLines(t *testing.T) {
	t.Parallel()
	lines := []SessionLine{ln("loin", "", "run"), ln("fini", "", "done"), ln("w", "", "done")}
	j := Join(Snapshot{Sessions: lines}, known(withName(rIdle, "w")), "chef")
	if !slices.Equal(names(j.Live), []string{"loin"}) || j.Live[0].Session != nil {
		t.Fatalf("live : %+v", j.Live)
	}
	got := names(j.Ended)
	slices.Sort(got)
	if !slices.Equal(got, []string{"fini", "w"}) {
		t.Fatalf("ended : %v", got)
	}
	for _, e := range j.Ended {
		if (e.Line.Name == "fini") != (e.Session == nil) {
			t.Fatalf("seule « fini » est hors vue : %+v", e)
		}
	}
}

func TestJoinGroupsOrder(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	mk := func(name string, base sessions.Session) sessions.Session {
		base.StartedAt = at
		return withName(base, name)
	}
	view := known(
		mk("idle", rIdle),
		mk("busy", rBusy),
		mk("waiting", sessions.Session{State: "working", Status: "waiting"}),
		mk("stopped", rStopped),
	)
	lines := []SessionLine{ln("o2", "", "run"), ln("o1", "", "you"), ln("o0", "", "done")}
	j := Join(Snapshot{Sessions: lines}, view, "chef")
	if got := names(j.Live); !slices.Equal(got, []string{"waiting", "busy", "idle", "o2", "o1"}) {
		t.Fatalf("live : %v", got)
	}
	if got := names(j.Ended); !slices.Equal(got, []string{"stopped", "o0"}) {
		t.Fatalf("ended : %v", got)
	}
}

func TestJoinIgnoresViewOrder(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	mk := func(name, id string, minutes int) sessions.Session {
		return sessions.Session{ID: sessions.SessionID(id), Name: name, State: "working", Status: "idle", StartedAt: t0.Add(time.Duration(minutes) * time.Minute)}
	}
	views := []sessions.Session{
		mk("w", uuid("1"), 1), mk("w", uuid("2"), 2), mk("chef", uuid("3"), 3), mk("chef", uuid("4"), 4),
	}
	snap := Snapshot{Sessions: []SessionLine{ln("w", "", "hold")}}
	want := Join(snap, known(views...), "chef")
	if want.Chef.Session.ID != sessions.SessionID(uuid("4")) {
		t.Fatalf("le chef est le plus récent : %v", want.Chef.Session.ID)
	}
	for _, e := range want.Live {
		if e.Session.Name == "w" && e.Line != nil && e.Session.ID != sessions.SessionID(uuid("2")) {
			t.Fatalf("la ligne w prend la plus récente : %v", e.Session.ID)
		}
	}
	permute(views, func(p []sessions.Session) {
		if got := Join(snap, known(p...), "chef"); !reflect.DeepEqual(got, want) {
			t.Fatalf("l'ordre de la vue change le résultat : %+v\nattendu %+v", got, want)
		}
	})
}

func permute(s []sessions.Session, f func([]sessions.Session)) {
	var rec func(k int)
	rec = func(k int) {
		if k == len(s) {
			f(slices.Clone(s))
			return
		}
		for i := k; i < len(s); i++ {
			s[k], s[i] = s[i], s[k]
			rec(k + 1)
			s[k], s[i] = s[i], s[k]
		}
	}
	rec(0)
}

func TestJoinDoesNotMutateView(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	view := known(
		sessions.Session{ID: sessions.SessionID(uuid("1")), Name: "a", Status: "idle", StartedAt: t0},
		sessions.Session{ID: sessions.SessionID(uuid("2")), Name: "b", Status: "waiting", StartedAt: t0},
		sessions.Session{ID: sessions.SessionID(uuid("3")), Name: "c", State: "stopped", StartedAt: t0},
	)
	before := slices.Clone(view.Sessions)
	Join(Snapshot{}, view, "chef")
	if !reflect.DeepEqual(view.Sessions, before) {
		t.Fatalf("la vue de l'appelant a été modifiée : %+v", view.Sessions)
	}
}

func TestAssignee(t *testing.T) {
	t.Parallel()
	it := func(id string) Item { return Item{ID: "c", AssigneeID: sessions.ShortID(id)} }
	// Par la ligne.
	byLine := Join(Snapshot{Sessions: []SessionLine{ln("w", "aaaaaaa1", "run")}}, known(), "chef")
	if e, ok := byLine.Assignee(it("aaaaaaa1")); !ok || e.Line.Name != "w" {
		t.Fatalf("par la ligne : %+v %v", e, ok)
	}
	// Par l'id court de la session.
	byShort := Join(Snapshot{}, known(withIDs(withName(rBusy, "w"), uuid("1"), "aaaaaaa1")), "chef")
	if _, ok := byShort.Assignee(it("aaaaaaa1")); !ok {
		t.Fatal("par l'id court")
	}
	// Par début d'UUID d'une session sans id court et sans ligne.
	inter := Join(Snapshot{}, known(withIDs(withName(rBusy, "w"), "aaaaaaa1-2222-4222-8222-222222222222", "")), "chef")
	if _, ok := inter.Assignee(it("aaaaaaa1")); !ok {
		t.Fatal("par début d'UUID")
	}
	// Pas par le nom.
	byName := Join(Snapshot{}, known(withIDs(withName(rBusy, "w"), uuid("1"), "bbbbbbb2")), "chef")
	if _, ok := byName.Assignee(Item{ID: "c", Assignee: "w", AssigneeID: "aaaaaaa1"}); ok {
		t.Fatal("une session nommée comme l'assignée n'est pas l'assignée")
	}
	if _, ok := byName.Assignee(it("")); ok {
		t.Fatal("sans id, pas d'assignée")
	}
	// Le chef compris.
	chef := Join(Snapshot{}, known(withIDs(withName(rBusy, "chef"), uuid("2"), "ccccccc3")), "chef")
	if e, ok := chef.Assignee(it("ccccccc3")); !ok || chef.Chef == nil || e.Session.ID != chef.Chef.Session.ID {
		t.Fatalf("le chef : %+v %v", e, ok)
	}
}

func TestReviewers(t *testing.T) {
	rev := func(name, short string, st SessionState, extra ...func(*SessionLine)) SessionLine {
		l := SessionLine{Name: ID(name), SessionID: sessions.ShortID(short), State: st, Role: RoleReviewer, Item: "a"}
		for _, f := range extra {
			f(&l)
		}
		return l
	}
	item := Item{ID: "a", Assignee: "w", AssigneeID: "aaaaaaa1"}
	sess := func(name, short string, base sessions.Session) sessions.Session {
		n := short
		if n == "" {
			n = "0"
		}
		return withIDs(withName(base, name), "bbbbbbbb-0000-4000-8000-00000000000"+n[len(n)-1:], short)
	}
	reviewersOf := func(it Item, lines []SessionLine, ss ...sessions.Session) []string {
		return names(Join(Snapshot{Sessions: lines}, known(ss...), "chef").Reviewers(it))
	}

	t.Run("lignes seules, par nom", func(t *testing.T) {
		got := reviewersOf(item, []SessionLine{
			rev("review-9", "", "run"), rev("review-10", "", "hold"),
			{Name: "w", SessionID: "aaaaaaa1", State: "run", Role: "worker", Item: "a"},
		})
		if !slices.Equal(got, []string{"review-10", "review-9"}) {
			t.Fatalf("%v", got)
		}
	})
	t.Run("exclusions : done, autre rôle, autre carte", func(t *testing.T) {
		it := Item{ID: "a", Assignee: "review-1", AssigneeID: "rrrrrrr1"}
		// Toutes les sessions vivent : seules les règles d'exclusion écartent les lignes ; « ok » est
		// le témoin qui prouve que le test voit un relecteur quand il y en a un.
		live := func(n string) sessions.Session { return sess("review-"+n, "rrrrrrr"+n, rBusy) }
		got := reviewersOf(it, []SessionLine{
			rev("review-1", "rrrrrrr1", "run"),
			rev("review-2", "rrrrrrr2", "done"),
			rev("tester", "rrrrrrr3", "run", func(l *SessionLine) { l.Role = "trial" }),
			rev("review-4", "rrrrrrr4", "run", func(l *SessionLine) { l.Item = "autre" }),
			rev("ok", "rrrrrrr5", "run"),
		}, live("1"), live("2"), sess("tester", "rrrrrrr3", rBusy), live("4"), sess("ok", "rrrrrrr5", rBusy))
		if !slices.Equal(got, []string{"ok"}) {
			t.Fatalf("seul le témoin est relecteur : %v", got)
		}
	})
	t.Run("l'assignée par le nom seul", func(t *testing.T) {
		// Sa ligne n'a pas d'id de session (sous-agent) : seul le nom la désigne.
		got := reviewersOf(Item{ID: "a", Assignee: "review-1"}, []SessionLine{rev("review-1", "", "run"), rev("ok", "", "run")})
		if !slices.Equal(got, []string{"ok"}) {
			t.Fatalf("%v", got)
		}
	})
	t.Run("l'assignée par l'id seul (renommée)", func(t *testing.T) {
		got := reviewersOf(Item{ID: "a", Assignee: "ancien-nom", AssigneeID: "rrrrrrr1"},
			[]SessionLine{rev("review-1", "rrrrrrr1", "run"), rev("ok", "rrrrrrr5", "run")},
			sess("review-1", "rrrrrrr1", rBusy), sess("ok", "rrrrrrr5", rBusy))
		if !slices.Equal(got, []string{"ok"}) {
			t.Fatalf("%v", got)
		}
	})
	t.Run("session arrêtée ou finie exclue", func(t *testing.T) {
		gone := sess("review-1", "rrrrrrr1", sessions.Session{State: "working"})
		fin := sess("review-2", "rrrrrrr2", sessions.Session{State: "done", Status: "idle"})
		ok3 := sess("review-3", "rrrrrrr3", rBusy)
		got := reviewersOf(Item{ID: "a"}, []SessionLine{
			rev("review-1", "rrrrrrr1", "run"), rev("review-2", "rrrrrrr2", "run"), rev("review-3", "rrrrrrr3", "run"),
		}, gone, fin, ok3)
		if !slices.Equal(got, []string{"review-3"}) {
			t.Fatalf("%v", got)
		}
	})
	t.Run("ligne done exclue même si le processus travaille", func(t *testing.T) {
		busy := sess("review-4", "rrrrrrr4", rBusy)
		if got := reviewersOf(Item{ID: "a"}, []SessionLine{rev("review-4", "rrrrrrr4", "done")}, busy); len(got) != 0 {
			t.Fatalf("%v", got)
		}
	})
	t.Run("sous-agent : ligne reviewer sans session", func(t *testing.T) {
		got := reviewersOf(Item{ID: "a"}, []SessionLine{rev("sub", "", "run")})
		if !slices.Equal(got, []string{"sub"}) {
			t.Fatalf("%v", got)
		}
	})
	t.Run("ligne reviewer rattachée au chef : pas un relecteur", func(t *testing.T) {
		chef := sess("chef", "ccccccc3", rBusy)
		if got := reviewersOf(Item{ID: "a"}, []SessionLine{rev("chef", "ccccccc3", "run")}, chef); len(got) != 0 {
			t.Fatalf("%v", got)
		}
	})
	t.Run("session interactive dont l'UUID commence par AssigneeID", func(t *testing.T) {
		inter := withIDs(withName(rBusy, "inter"), "aaaaaaa1-2222-4222-8222-222222222222", "")
		got := reviewersOf(item, []SessionLine{rev("inter", "", "run")}, inter)
		if len(got) != 0 {
			t.Fatalf("%v", got)
		}
	})
	t.Run("ordre : nom de carte, pas nom de ligne", func(t *testing.T) {
		zz := sess("zz", "rrrrrrr1", rBusy)
		mm := sess("mm", "rrrrrrr2", rBusy)
		got := reviewersOf(Item{ID: "a"}, []SessionLine{
			rev("aa", "rrrrrrr1", "run"), rev("mm", "rrrrrrr2", "run"), rev("bb", "", "run"),
		}, zz, mm)
		if !slices.Equal(got, []string{"bb", "mm", "zz"}) {
			t.Fatalf("%v", got)
		}
	})
}

func TestEntryCarries(t *testing.T) {
	t.Parallel()
	if (Entry{}).Carries("") {
		t.Fatal("un id vide ne porte rien")
	}
	e := Entry{Session: &sessions.Session{ID: sessions.SessionID(uuid("1")), ShortID: "abcd1234"}}
	if !e.Carries("abcd1234") || e.Carries("aaaaaaaa") {
		t.Fatal("id court")
	}
}
