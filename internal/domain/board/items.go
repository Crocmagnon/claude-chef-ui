package board

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// ItemPatch ne change que ses champs non nil.
type ItemPatch struct {
	Title *Title
	Text  *string
	// Assignee réassigne une carte en conception, implémentation ou relecture (après une passation) :
	// réservé au chef, il ne change pas StateAt.
	Assignee *string
	// Waiting et Due : vides, ils lèvent l'attente et l'échéance.
	Waiting *Line
	Due     *Due
	// MorePRs pose ou lève « d'autres PR à venir ».
	MorePRs *bool
}

// MoveOpts : ce qu'un déplacement peut changer en plus de l'état.
type MoveOpts struct {
	// Assignee, réservé au chef, assigne la carte en la passant en conception ou implémentation ;
	// vide : l'assigné actuel reste.
	Assignee string
	// Note remplace la note de la carte ; nil la garde.
	Note *string
}

// who dit qui a le droit d'une transition.
type who uint8

const (
	byGabriel who = 1 << iota
	byChef
	byAssignee // la session assignée à la carte
)

func (w who) String() string {
	var parts []string
	if w&byGabriel != 0 {
		parts = append(parts, "Gabriel, depuis la page")
	}
	if w&byChef != 0 {
		parts = append(parts, "le chef")
	}
	if w&byAssignee != 0 {
		parts = append(parts, "la session assignée")
	}
	return strings.Join(parts, " ou ")
}

type move struct{ from, to ItemState }

var transitions = func() map[move]who {
	t := map[move]who{
		{ItemValidate, ItemReady}: byGabriel,
		{ItemReady, ItemValidate}: byGabriel,
		{ItemReady, ItemDesign}:   byChef,
		{ItemReady, ItemBuild}:    byChef,
		{ItemDesign, ItemBuild}:   byChef | byAssignee,
		{ItemBuild, ItemReview}:   byChef | byAssignee,
		{ItemReview, ItemBuild}:   byChef | byAssignee,
		{ItemDesign, ItemReady}:   byChef,
		{ItemBuild, ItemReady}:    byChef,
		{ItemReview, ItemReady}:   byChef,
		{ItemReview, ItemTrial}:   byChef,
		// À la fusion d'une carte qui n'est pas passée par la relecture : une doc, ou plusieurs PR
		// relues une à une.
		{ItemDesign, ItemTrial}: byChef,
		{ItemBuild, ItemTrial}:  byChef,
		{ItemTrial, ItemDone}:   byGabriel,
		// Un renvoi : Gabriel depuis la page, ou le chef et la session assignée sur son retour donné
		// en chat ou dans la session, jamais de leur initiative (consigne, le code ne le sait pas).
		{ItemTrial, ItemBuild}: byGabriel | byChef | byAssignee,
	}
	// Une carte écartée ne revient pas : aucune sortie de dropped.
	for _, s := range itemStates {
		if st := ItemState(s); st != ItemDropped {
			t[move{st, ItemDropped}] = byGabriel
		}
	}
	t[move{ItemReady, ItemDropped}] |= byChef
	return t
}()

// checkMove refuse une transition que la table ne connaît pas, ou un acteur qui n'y a pas droit.
func checkMove(it Item, to ItemState, as string) error {
	w, ok := transitions[move{it.State, to}]
	if !ok {
		var next []string
		for _, s := range itemStates {
			if _, ok := transitions[move{it.State, ItemState(s)}]; ok {
				next = append(next, s)
			}
		}
		from := "aucune sortie"
		if len(next) > 0 {
			from = "sorties : " + strings.Join(next, ", ")
		}
		return fmt.Errorf("carte %s : %s → %s : %w (depuis %s, %s)", it.ID, it.State, to, ErrTransition, it.State, from)
	}
	if actorBits(it, as)&w == 0 {
		return fmt.Errorf("carte %s : %s → %s à faire par %s, pas par %s : %w", it.ID, it.State, to, w, as, ErrForbidden)
	}
	return nil
}

// actorBits : les rôles de as sur la carte.
func actorBits(it Item, as string) who {
	switch {
	case as == Gabriel:
		return byGabriel
	case as == Chef:
		return byChef
	case it.Assignee != "" && as == it.Assignee:
		return byAssignee
	}
	return 0
}

func checkItemState(s ItemState) error {
	_, err := ParseItemState(string(s))
	return err
}

// needsAssignee : les états où la carte porte une session. Trial la garde pour un renvoi, mais peut
// aussi n'en avoir aucune (carte migrée).
func needsAssignee(s ItemState) bool {
	return s == ItemDesign || s == ItemBuild || s == ItemReview
}

// checkItem vérifie ce qu'une carte doit à elle seule, avant tout accès à la base.
func checkItem(it Item) error {
	errs := []error{checkID(string(it.ID)), checkID(string(it.Project)), checkTitle(it.Title),
		checkItemState(it.State), checkLine("note", it.Note), checkShortID(it.AssigneeID),
		checkLine("attente", it.Waiting), checkDue(it.Due)}
	if it.Rank < 0 {
		errs = append(errs, fmt.Errorf("rang négatif : %d", it.Rank))
	}
	if it.Assignee != "" {
		errs = append(errs, checkID(it.Assignee))
	}
	seen := map[string]bool{}
	for _, u := range it.PRs {
		err := checkPRURL(u)
		if seen[u] {
			err = errors.Join(err, fmt.Errorf("PR en double : %q", u))
		}
		seen[u] = true
		errs = append(errs, err)
	}
	return validate(errs...)
}

// checkPRURL exige une URL http(s) sans espace : le texte de la carte porte le reste.
func checkPRURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		strings.ContainsFunc(s, unicode.IsSpace) {
		return fmt.Errorf("URL de PR invalide : %q (http ou https, sans espace)", s)
	}
	return nil
}

// trimWaiting rogne l'attente : une attente blanche bloquerait la carte sans rien dire de ce
// qu'elle attend, elle vaut une attente levée.
func trimWaiting(w Line) Line { return Line(strings.TrimSpace(string(w))) }

// CompareItemsInColumn ordonne les cartes d'une même colonne : celles à
// lancer avant celles en attente, et dans chaque groupe les datées d'abord, par échéance, puis
// les autres par rang (à rang égal, par création puis id, comme placeAt). La page suit cet ordre
// dans « À valider », « Prêt » et chaque étape d'« En cours » ; la première carte prête est ainsi
// la même pour le chef et pour Gabriel.
func CompareItemsInColumn(a, b Item) int {
	waiting := func(it Item) int {
		if it.Waiting != "" {
			return 1
		}
		return 0
	}
	undated := func(it Item) int {
		if it.Due == "" {
			return 1
		}
		return 0
	}
	if c := waiting(a) - waiting(b); c != 0 {
		return c
	}
	if c := undated(a) - undated(b); c != 0 {
		return c
	}
	if c := strings.Compare(string(a.Due), string(b.Due)); c != 0 {
		return c
	}
	return cmp.Or(a.Rank-b.Rank, a.CreatedAt.Compare(b.CreatedAt), strings.Compare(string(a.ID), string(b.ID)))
}

// CompareItems ordonne les cartes par projet, puis dans l'ordre des colonnes (de « À valider » à
// « Écarté »), puis comme CompareItemsInColumn.
func CompareItems(a, b Item) int {
	return cmp.Or(strings.Compare(string(a.Project), string(b.Project)),
		slices.Index(itemStates, string(a.State))-slices.Index(itemStates, string(b.State)),
		CompareItemsInColumn(a, b))
}

// nextRank rend le rang qui met une carte en fin de la colonne state parmi items.
func nextRank(items []Item, state ItemState) int {
	r := 0
	for _, it := range items {
		if it.State == state {
			r = max(r, it.Rank)
		}
	}
	return r + 1
}

// AddItem crée une carte « à valider », en haut de sa colonne, au nom de as : le chef, une session
// ou Gabriel (depuis la page) proposent. Une carte que Gabriel a demandée dans le chat naît « prête »
// quand le chef la crée avec la mention Requested ; seul l'import crée une carte dans un autre état.
func (s *Service) AddItem(ctx context.Context, as string, it Item) error {
	it.Waiting = trimWaiting(it.Waiting)
	it.Requested = Line(strings.TrimSpace(string(it.Requested)))
	born := ItemValidate
	if it.Requested != "" {
		born = ItemReady
		if as != Chef {
			return fmt.Errorf("carte %s : --requested réservé au chef, pas à %s : %w", it.ID, as, ErrForbidden)
		}
	}
	if it.State == "" {
		it.State = born
	}
	if it.State != born {
		if it.State == ItemReady {
			return fmt.Errorf("carte %s : une carte naît prête seulement sur une demande de Gabriel (--requested \"…\", chef) : %w",
				it.ID, ErrTransition)
		}
		if it.Requested != "" {
			return fmt.Errorf("carte %s : --requested fait naître la carte prête : sans --state, ou --state ready, pas %s : %w",
				it.ID, it.State, ErrTransition)
		}
		return fmt.Errorf("carte %s : une carte naît à valider, pas en %s (seul l'import crée dans un autre état) : %w",
			it.ID, it.State, ErrTransition)
	}
	if err := validate(checkID(as), checkItem(Item{ID: it.ID, Project: it.Project, Title: it.Title, State: it.State,
		Waiting: it.Waiting, Due: it.Due}), checkLine("demande", it.Requested)); err != nil {
		return err
	}
	now := s.nowUTC()
	it = Item{ID: it.ID, Project: it.Project, Title: it.Title, Text: it.Text, State: born, Requested: it.Requested,
		Waiting: it.Waiting, Due: it.Due, CreatedAt: now, StateAt: now, UpdatedAt: now, CreatedBy: as}
	if it.Waiting != "" {
		it.WaitingAt = now.Truncate(time.Second)
	}
	if as == Gabriel {
		it.ReadAt = it.NewAt() // ce qu'il vient d'écrire n'est pas du nouveau pour lui
	}
	return s.store.Update(ctx, func(tx Tx) error {
		if _, err := mustGet(tx.Project, "projet", it.Project); err != nil {
			return err
		}
		if _, found, err := tx.Item(it.ID); err != nil {
			return err
		} else if found {
			return fmt.Errorf("carte %s : %w", it.ID, ErrExists)
		}
		if err := placeAt(tx, it, 1, now); err != nil {
			return err
		}
		return pageWrite(tx, as, now)
	})
}

// assigneeLine rend le nom et l'id court de la ligne de session de l'assigné : sans ligne ou sans
// id, la carte ne pourrait pas être croisée avec claude agents.
func assigneeLine(tx Tx, name string) (string, sessions.ShortID, error) {
	if err := checkID(name); err != nil {
		return "", "", fmt.Errorf("assigné : %w", err)
	}
	l, found, err := tx.Session(ID(name))
	switch {
	case err != nil:
		return "", "", err
	case !found:
		return "", "", fmt.Errorf("assigné %s : %w (sa ligne de session doit exister : chef-board session set %s --session-id …)",
			name, ErrNotFound, name)
	case l.SessionID == "":
		return "", "", fmt.Errorf("assigné %s : sa ligne de session n'a pas de sessionId (chef-board session set %s --session-id …)",
			name, name)
	}
	return name, l.SessionID, nil
}

// SetItem change le titre, le texte, l'attente, l'échéance, l'assigné ou « d'autres PR à venir »
// d'une carte qui n'est pas écartée.
func (s *Service) SetItem(ctx context.Context, id ID, as string, p ItemPatch) error {
	errs := []error{checkID(string(id)), checkID(as), checkOptionalTitle(p.Title)}
	if p.Waiting != nil {
		p.Waiting = new(trimWaiting(*p.Waiting))
		errs = append(errs, checkLine("attente", *p.Waiting))
	}
	if p.Due != nil {
		errs = append(errs, checkDue(*p.Due))
	}
	if err := validate(errs...); err != nil {
		return err
	}
	return s.editItem(ctx, id, as, func(tx Tx, it *Item) error {
		if p.Assignee != nil {
			if as != Chef {
				return fmt.Errorf("carte %s : --assignee réservé au chef, pas à %s : %w", id, as, ErrForbidden)
			}
			if !needsAssignee(it.State) {
				return fmt.Errorf("carte %s : --assignee ne vaut qu'en design, build ou review, la carte est en %s : %w",
					id, it.State, ErrTransition)
			}
			var err error
			if it.Assignee, it.AssigneeID, err = assigneeLine(tx, *p.Assignee); err != nil {
				return err
			}
		}
		set(&it.Title, p.Title)
		set(&it.Text, p.Text)
		if p.Waiting != nil && *p.Waiting != it.Waiting {
			it.WaitingAt = s.nowUTC().Truncate(time.Second)
		}
		set(&it.Waiting, p.Waiting)
		set(&it.Due, p.Due)
		if p.MorePRs != nil {
			it.MorePRs = *p.MorePRs
		}
		return nil
	})
}

// Les plafonds du dernier état : au-delà, c'est un compte rendu, pas une nouvelle.
const (
	maxStatusRunes     = 1200
	maxStatusFirstLine = 120
)

func checkStatus(text string) error {
	var errs []error
	if n := utf8.RuneCountInString(text); n > maxStatusRunes {
		errs = append(errs, fmt.Errorf("état de %d caractères, au plus %d : garde ce que Gabriel doit savoir", n, maxStatusRunes))
	}
	first, _, _ := strings.Cut(text, "\n")
	if n := utf8.RuneCountInString(first); n > maxStatusFirstLine {
		errs = append(errs, fmt.Errorf("première ligne de l'état de %d caractères, au plus %d : "+
			"elle dit l'essentiel, la suite détaille", n, maxStatusFirstLine))
	}
	return validate(errs...)
}

// SetItemStatus réécrit en entier le dernier état de la carte au nom de as (la session assignée, ou
// le chef) ; un texte vide l'efface. Gabriel ne l'écrit pas : il le lit.
func (s *Service) SetItemStatus(ctx context.Context, id ID, as string, text string) error {
	text = strings.TrimRight(text, " \t\r\n")
	if err := validate(checkID(string(id)), checkID(as), checkStatus(text)); err != nil {
		return err
	}
	if as == Gabriel {
		return fmt.Errorf("carte %s : l'état s'écrit par une session ou le chef, Gabriel le lit : %w", id, ErrForbidden)
	}
	return s.editItem(ctx, id, as, func(_ Tx, it *Item) error {
		if text == "" {
			it.Status, it.StatusAt, it.StatusBy = "", time.Time{}, ""
			return nil
		}
		it.Status, it.StatusAt, it.StatusBy = text, s.nowUTC().Truncate(time.Second), as
		return nil
	})
}

// MarkItemRead marque lu le nouveau de la carte daté de newAt (son NewAt tel que la page l'a reçu).
// Du nouveau écrit depuis reste nouveau : ReadAt ne dépasse jamais NewAt, et ne recule pas. Une
// carte sans rien de nouveau (état effacé) n'a rien à marquer. Ce n'est pas une modification de la
// carte : UpdatedAt ne bouge pas.
func (s *Service) MarkItemRead(ctx context.Context, id ID, as string, newAt time.Time) error {
	if err := validate(checkID(string(id)), checkID(as)); err != nil {
		return err
	}
	newAt = newAt.UTC()
	return s.store.Update(ctx, func(tx Tx) error {
		it, err := mustGet(tx.Item, "carte", id)
		if err != nil {
			return err
		}
		if it.State == ItemDropped {
			return fmt.Errorf("carte %s : écartée, plus rien ne la change (recrée-la) : %w", id, ErrTransition)
		}
		if !it.NewAt().IsZero() && newAt.After(it.NewAt()) {
			return validate(fmt.Errorf("carte %s : le nouveau du %s est inconnu, le dernier date du %s",
				id, newAt.Format(time.RFC3339), it.NewAt().Format(time.RFC3339)))
		}
		if !it.NewAt().IsZero() && newAt.After(it.ReadAt) {
			it.ReadAt = newAt
			if err := tx.PutItem(it); err != nil {
				return err
			}
		}
		return pageWrite(tx, as, s.nowUTC())
	})
}

// editItem applique fn à la carte id, qui n'est pas écartée, et pose sa date de mise à jour. Une
// écriture de la page pose PageWriteAt.
func (s *Service) editItem(ctx context.Context, id ID, as string, fn func(Tx, *Item) error) error {
	return s.store.Update(ctx, func(tx Tx) error {
		it, err := mustGet(tx.Item, "carte", id)
		if err != nil {
			return err
		}
		if it.State == ItemDropped {
			return fmt.Errorf("carte %s : écartée, plus rien ne la change (recrée-la) : %w", id, ErrTransition)
		}
		if err := fn(tx, &it); err != nil {
			return err
		}
		it.UpdatedAt = s.nowUTC()
		if err := tx.PutItem(it); err != nil {
			return err
		}
		return pageWrite(tx, as, it.UpdatedAt)
	})
}

// MoveItem passe la carte à l'état to, si la table des transitions le permet à as. Elle va en fin
// de la colonne d'arrivée et StateAt vaut maintenant.
func (s *Service) MoveItem(ctx context.Context, id ID, to ItemState, as string, o MoveOpts) error {
	var note error
	if o.Note != nil {
		note = checkLine("note", Line(*o.Note))
	}
	if err := validate(checkID(string(id)), checkID(as), checkItemState(to), note); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		it, err := mustGet(tx.Item, "carte", id)
		if err != nil {
			return err
		}
		if err := checkMove(it, to, as); err != nil {
			return err
		}
		if it.State == ItemReady && it.Waiting != "" && (to == ItemDesign || to == ItemBuild) {
			return fmt.Errorf("carte %s : en attente de %s, elle ne se lance pas ; lève l'attente d'abord : "+
				"chef-board item set %s --waiting \"\" --as … : %w", id, it.Waiting, id, ErrTransition)
		}
		if it.State == ItemReady && (to == ItemDesign || to == ItemBuild) {
			c, err := tx.Chef()
			if err != nil {
				return err
			}
			if c.Pause != PauseNone {
				return fmt.Errorf("carte %s : %s : aucune carte ne démarre ; Gabriel la lève depuis la page, "+
					"ou le chef à sa demande : chef-board chef set --resume : %w", id, c.Pause.label(), ErrTransition)
			}
		}
		if o.Assignee != "" {
			if to != ItemDesign && to != ItemBuild {
				return fmt.Errorf("carte %s : --assignee ne vaut qu'en passant en design ou build : %w", id, ErrTransition)
			}
			if as != Chef {
				return fmt.Errorf("carte %s : --assignee réservé au chef, pas à %s : %w", id, as, ErrForbidden)
			}
			if it.Assignee, it.AssigneeID, err = assigneeLine(tx, o.Assignee); err != nil {
				return err
			}
		}
		switch {
		case (to == ItemDesign || to == ItemBuild) && it.Assignee == "":
			return fmt.Errorf("carte %s : assigne-la en la passant en %s : --assignee <session> : %w", id, to, ErrTransition)
		case to == ItemReady || to == ItemDone:
			it.Assignee, it.AssigneeID = "", ""
		}
		if it.State == ItemReady && (to == ItemDesign || to == ItemBuild) {
			if err := checkStartWithinLimit(tx, it, it.Assignee); err != nil {
				return err
			}
		}
		if it.State == ItemTrial && to == ItemBuild && (o.Note == nil || strings.TrimSpace(*o.Note) == "") {
			return fmt.Errorf("carte %s : un renvoi dit ce qui ne va pas : --note … : %w", id, ErrTransition)
		}
		from, hadWaiting := it.State, it.Waiting != ""
		now := s.nowUTC()
		if o.Note != nil {
			it.Note = Line(*o.Note)
			it.NoteBy, it.NoteAt, it.NoteSendback = as, now, from == ItemTrial && to == ItemBuild
			if strings.TrimSpace(string(it.Note)) == "" { // une note blanche vaut une note vide
				it.Note, it.NoteBy, it.NoteAt, it.NoteSendback = "", "", time.Time{}, false
			}
		}
		siblings, err := tx.ItemsOf(it.Project)
		if err != nil {
			return err
		}
		it.Rank, it.State, it.StateAt, it.UpdatedAt = nextRank(siblings, to), to, now, now
		if to == ItemTrial || to == ItemDone || to == ItemDropped {
			it.MorePRs = false // une carte finie n'attend plus de PR
		}
		if as == Gabriel && it.NewAt().After(it.ReadAt) {
			it.ReadAt = it.NewAt() // agir sur la carte vaut lecture
		}
		if err := tx.PutItem(it); err != nil {
			return err
		}
		if err := pageWrite(tx, as, now); err != nil {
			return err
		}
		switch {
		case from == ItemValidate && to == ItemReady && !hadWaiting:
			return journal(tx, as, Gesture{At: now, Kind: GestureValidate, Item: id})
		case from == ItemTrial && to == ItemBuild:
			return journal(tx, as, Gesture{At: now, Kind: GestureSendback, Item: id, Note: it.Note})
		}
		return nil
	})
}

// AddItemPR ajoute l'URL à la fin des PR de la carte ; une URL déjà là ne change rien.
func (s *Service) AddItemPR(ctx context.Context, id ID, prURL, as string) error {
	if err := validate(checkID(string(id)), checkID(as), checkPRURL(prURL)); err != nil {
		return err
	}
	return s.editItem(ctx, id, as, func(_ Tx, it *Item) error {
		if !slices.Contains(it.PRs, prURL) {
			it.PRs = append(slices.Clone(it.PRs), prURL)
			it.MorePRs = false
		}
		return nil
	})
}

// RankItem place la carte à la position pos (de 1, la première) de sa colonne et renumérote la
// colonne de 1 à n. Elle ne change pas StateAt.
func (s *Service) RankItem(ctx context.Context, id ID, as string, pos int) error {
	var badPos error
	if pos < 1 {
		badPos = fmt.Errorf("carte %s : rang %d invalide (à partir de 1)", id, pos)
	}
	if err := validate(checkID(string(id)), checkID(as), badPos); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		it, err := mustGet(tx.Item, "carte", id)
		if err != nil {
			return err
		}
		if it.State == ItemDropped {
			return fmt.Errorf("carte %s : écartée, plus rien ne la change (recrée-la) : %w", id, ErrTransition)
		}
		now := s.nowUTC()
		if err := placeAt(tx, it, pos, now); err != nil {
			return err
		}
		return pageWrite(tx, as, now)
	})
}

// placeAt met it à la position pos (de 1) de sa colonne (projet et état), renumérote la colonne de
// 1 à n et écrit les cartes dont le rang change ; une carte nouvelle arrive avec le rang 0.
func placeAt(tx Tx, it Item, pos int, now time.Time) error {
	all, err := tx.ItemsOf(it.Project)
	if err != nil {
		return err
	}
	var column []Item
	for _, o := range all {
		if o.State == it.State && o.ID != it.ID {
			column = append(column, o)
		}
	}
	slices.SortStableFunc(column, func(a, b Item) int {
		if c := a.Rank - b.Rank; c != 0 {
			return c
		}
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(string(a.ID), string(b.ID))
	})
	column = slices.Insert(column, min(pos-1, len(column)), it)
	for i, o := range column {
		if o.Rank == i+1 {
			continue
		}
		o.Rank, o.UpdatedAt = i+1, now
		if err := tx.PutItem(o); err != nil {
			return err
		}
	}
	return nil
}

// RemoveItem retire la carte et ses PR : réservé au chef.
func (s *Service) RemoveItem(ctx context.Context, id ID, as string) error {
	if as != Chef {
		return fmt.Errorf("carte %s : retrait réservé au chef, pas à %s : %w", id, as, ErrForbidden)
	}
	return s.store.Update(ctx, func(tx Tx) error {
		points, err := tx.PointsOf(id)
		if err != nil {
			return err
		}
		for _, p := range points {
			if p.Open {
				return fmt.Errorf("carte %s : le point ouvert %s la porte, ferme-le d'abord (chef-board point close %s ou point edit %s --item \"\") : %w",
					id, p.ID, p.ID, p.ID, ErrTransition)
			}
		}
		for _, p := range points { // fermés : détachés, comme la purge le fait
			p.Item = ""
			if err := tx.PutPoint(p); err != nil {
				return err
			}
		}
		found, err := tx.DeleteItem(id)
		if err == nil && !found {
			err = fmt.Errorf("carte %s : %w", id, ErrNotFound)
		}
		return err
	})
}

// importItems verse les cartes de l'import dans tx : projet existant, identifiant libre, assigné
// recopié de sa ligne de session, rang en fin de colonne quand il manque. Elles gardent leurs
// dates ; seules celles qui manquent valent maintenant.
func (s *Service) importItems(tx Tx, items []Item) error {
	now := s.nowUTC()
	for _, it := range items {
		it.PRs = slices.Clone(it.PRs)
		it.Waiting = trimWaiting(it.Waiting)
		if _, err := mustGet(tx.Project, "projet", it.Project); err != nil {
			return fmt.Errorf("carte %s : %w", it.ID, err)
		}
		if _, found, err := tx.Item(it.ID); err != nil {
			return err
		} else if found {
			return fmt.Errorf("carte %s : %w", it.ID, ErrExists)
		}
		if it.Assignee != "" {
			var err error
			if it.Assignee, it.AssigneeID, err = assigneeLine(tx, it.Assignee); err != nil {
				return fmt.Errorf("carte %s : %w", it.ID, err)
			}
		}
		if it.CreatedAt.IsZero() {
			it.CreatedAt = now
		}
		if it.StateAt.IsZero() {
			it.StateAt = it.CreatedAt
		}
		if it.UpdatedAt.IsZero() {
			it.UpdatedAt = now
		}
		for _, at := range []*time.Time{&it.CreatedAt, &it.StateAt, &it.UpdatedAt, &it.NoteAt} {
			if at.After(now) { // dans la tolérance de checkImportedItem
				*at = now
			}
		}
		if it.Rank == 0 {
			siblings, err := tx.ItemsOf(it.Project)
			if err != nil {
				return err
			}
			it.Rank = nextRank(siblings, it.State)
		}
		if err := tx.PutItem(it); err != nil {
			return err
		}
	}
	return nil
}

// checkImportedItem : checkItem, et ce que l'import ajoute (dates, assigné selon l'état).
func (s *Service) checkImportedItem(it Item, now time.Time) error {
	errs := []error{checkItem(Item{ID: it.ID, Project: it.Project, Title: it.Title, State: it.State,
		Rank: it.Rank, Assignee: it.Assignee, PRs: it.PRs, Note: it.Note, Waiting: it.Waiting, Due: it.Due}),
		checkStatus(it.Status), checkLine("demande", it.Requested)}
	if it.Status != "" && (it.StatusAt.IsZero() || it.StatusBy == "") {
		errs = append(errs, fmt.Errorf("carte %s : un état demande statusAt et statusBy", it.ID))
	}
	errs = append(errs, checkImportedNote(it))
	switch {
	case (needsAssignee(it.State) || it.State == ItemTrial) && it.Assignee == "":
		// Un renvoi (trial → build) revient à l'assigné, et seul le chef peut en poser un.
		errs = append(errs, fmt.Errorf("assigné requis en %s", it.State))
	case (it.State == ItemValidate || it.State == ItemReady || it.State == ItemDone) && it.Assignee != "":
		errs = append(errs, fmt.Errorf("pas d'assigné en %s", it.State))
	}
	if !it.CreatedAt.IsZero() {
		at := it.CreatedAt
		errs = append(errs, checkNotFuture("carte "+string(it.ID)+", createdAt", &at, now))
	}
	if !it.StateAt.IsZero() {
		at := it.StateAt
		errs = append(errs, checkNotFuture("carte "+string(it.ID)+", stateAt", &at, now))
	}
	if !it.UpdatedAt.IsZero() {
		at := it.UpdatedAt
		errs = append(errs, checkNotFuture("carte "+string(it.ID)+", updatedAt", &at, now))
	}
	if !it.NoteAt.IsZero() {
		at := it.NoteAt
		errs = append(errs, checkNotFuture("carte "+string(it.ID)+", noteAt", &at, now))
	}
	return validate(errs...)
}

// checkImportedNote : les champs de la note vont ensemble, avec une note, ou sont tous absents
// (une carte d'avant ces champs).
func checkImportedNote(it Item) error {
	if it.NoteBy == "" && it.NoteAt.IsZero() && !it.NoteSendback {
		return nil
	}
	if it.Note == "" || it.NoteBy == "" || it.NoteAt.IsZero() {
		return fmt.Errorf("carte %s : noteBy, noteAt et noteSendback demandent une note, noteBy et noteAt", it.ID)
	}
	return checkID(it.NoteBy)
}
