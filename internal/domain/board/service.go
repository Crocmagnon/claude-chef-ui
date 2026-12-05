package board

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// Service porte les règles d'écriture du tableau : il valide, pose les dates et fusionne les
// correctifs, chaque commande dans une seule transaction.
type Service struct {
	store Store
	now   func() time.Time
}

func New(store Store, now func() time.Time) *Service {
	return &Service{store: store, now: now}
}

// Les correctifs ne changent que leurs champs non nil.
type (
	PointEdit struct {
		Title          *Title
		Context, Where *string
	}
	SessionPatch struct {
		SessionID          *sessions.ShortID
		Repo, Worktree, PR *string
		State              *SessionState
		Label, Now         *string
		Role               *Role
		// Item : la carte sur laquelle la session travaille ; "" la vide.
		Item *ID
	}
	ResourcePatch struct {
		Name, Holder *string
		Queue        *[]string
		Note         *string
	}
	LaterPatch struct {
		Kind       *LaterKind
		Title      *Title
		Text, When *string
		Due        *Due
		Project    *string
	}
	NotePatch struct {
		Title *Title
		Text  *string
	}
	RulePatch struct {
		Title       *Title
		Text, Given *string
	}
	ProjectPatch struct {
		Title *Title
		Repo  *string
		Phase *Line
		Next  *Line
	}
	ChefPatch struct {
		// Word "" efface le mot et sa date.
		Word *string
		// Checked pose CheckedAt à maintenant.
		Checked   bool
		SessionID *sessions.ShortID
		Reminders *string
	}
)

func set[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

func (s *Service) nowUTC() time.Time { return s.now().UTC() }

// Now rend l'heure de l'horloge du service, pour que les lectures datées (faits du jour) suivent
// la même horloge que les écritures.
func (s *Service) Now() time.Time { return s.nowUTC() }

// OpenPoint ouvre le point p au nom de la session as. p.Session vide vaut as ; seul le chef ouvre
// un point pour une autre session.
func (s *Service) OpenPoint(ctx context.Context, as string, p Point) error {
	if err := validate(checkID(string(p.ID)), checkID(as), checkKind(p.Kind), checkTitle(p.Title),
		checkOptionalPriority(p.Priority), checkShortID(p.SessionID)); err != nil {
		return err
	}
	if p.Session == "" {
		p.Session = as
	}
	if p.Session != as && as != Chef {
		return fmt.Errorf("point %s pour la session %s ouvert par %s : %w", p.ID, p.Session, as, ErrNotAuthor)
	}
	if p.Where == "" && p.SessionID != "" {
		p.Where = "claude attach " + string(p.SessionID)
	}
	now := s.nowUTC()
	p.Author, p.Open, p.CreatedAt, p.UpdatedAt = as, true, now, now
	p.ClosedAt, p.Outcome = time.Time{}, ""
	return s.store.Update(ctx, func(tx Tx) error {
		if _, found, err := tx.Point(p.ID); err != nil {
			return err
		} else if found {
			return fmt.Errorf("point %s : %w", p.ID, ErrExists)
		}
		return tx.PutPoint(p)
	})
}

// editOpenPoint applique fn au point ouvert id, si as en est l'auteur ou le chef.
func (s *Service) editOpenPoint(ctx context.Context, id ID, as string, fn func(*Point, time.Time)) error {
	return s.store.Update(ctx, func(tx Tx) error {
		p, err := mustGet(tx.Point, "point", id)
		if err != nil {
			return err
		}
		if as != p.Author && as != Chef {
			return fmt.Errorf("point %s, auteur %s, traité par %s : %w", id, p.Author, as, ErrNotAuthor)
		}
		if !p.Open {
			return fmt.Errorf("point %s : %w", id, ErrClosed)
		}
		now := s.nowUTC()
		fn(&p, now)
		p.UpdatedAt = now
		return tx.PutPoint(p)
	})
}

func (s *Service) ClosePoint(ctx context.Context, id ID, as, outcome string) error {
	return s.editOpenPoint(ctx, id, as, func(p *Point, now time.Time) {
		p.Open, p.ClosedAt, p.Outcome = false, now, outcome
	})
}

func (s *Service) EditPoint(ctx context.Context, id ID, as string, e PointEdit) error {
	if err := checkOptionalTitle(e.Title); err != nil {
		return err
	}
	return s.editOpenPoint(ctx, id, as, func(p *Point, _ time.Time) {
		set(&p.Title, e.Title)
		set(&p.Context, e.Context)
		set(&p.Where, e.Where)
	})
}

func (s *Service) SetPriority(ctx context.Context, id ID, prio Priority) error {
	if _, err := ParsePriority(int(prio)); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		p, err := mustGet(tx.Point, "point", id)
		if err != nil {
			return err
		}
		p.Priority, p.UpdatedAt = prio, s.nowUTC()
		return tx.PutPoint(p)
	})
}

// SetSession crée ou fusionne la ligne ; UpdatedAt dit depuis quand l'état tient : il ne bouge
// qu'à la création et quand State change.
func (s *Service) SetSession(ctx context.Context, name ID, p SessionPatch) error {
	if err := validate(checkID(string(name)), checkOptionalShortID(p.SessionID)); err != nil {
		return err
	}
	if p.Role != nil {
		if _, err := ParseRole(string(*p.Role)); err != nil {
			return err
		}
	}
	if p.State != nil {
		if _, err := ParseSessionState(string(*p.State)); err != nil {
			return err
		}
	}
	if p.Item != nil && *p.Item != "" {
		if err := checkID(string(*p.Item)); err != nil {
			return fmt.Errorf("carte : %w", err)
		}
	}
	return s.store.Update(ctx, func(tx Tx) error {
		l, found, err := tx.Session(name)
		if err != nil {
			return err
		}
		if p.Item != nil && *p.Item != "" {
			if _, err := mustGet(tx.Item, "carte", *p.Item); err != nil {
				return err
			}
		}
		if !found || (p.State != nil && *p.State != l.State) {
			l.UpdatedAt = s.nowUTC()
		}
		l.Name = name
		set(&l.SessionID, p.SessionID)
		set(&l.Repo, p.Repo)
		set(&l.Worktree, p.Worktree)
		set(&l.PR, p.PR)
		set(&l.State, p.State)
		set(&l.Label, p.Label)
		set(&l.Now, p.Now)
		set(&l.Role, p.Role)
		set(&l.Item, p.Item)
		return tx.PutSession(l)
	})
}

func (s *Service) RemoveSession(ctx context.Context, name ID) error {
	return s.remove(ctx, "session", name, Tx.DeleteSession)
}

func (s *Service) SetResource(ctx context.Context, id ID, p ResourcePatch) error {
	if err := checkID(string(id)); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		r, _, err := tx.Resource(id)
		if err != nil {
			return err
		}
		r.ID = id
		set(&r.Name, p.Name)
		set(&r.Holder, p.Holder)
		set(&r.Queue, p.Queue)
		set(&r.Note, p.Note)
		r.UpdatedAt = s.nowUTC()
		return tx.PutResource(r)
	})
}

func (s *Service) RemoveResource(ctx context.Context, id ID) error {
	return s.remove(ctx, "ressource", id, Tx.DeleteResource)
}

func (s *Service) AddLater(ctx context.Context, l LaterItem) error {
	if err := validate(checkID(string(l.ID)), checkLaterKind(l.Kind), checkTitle(l.Title), checkDue(l.Due)); err != nil {
		return err
	}
	now := s.nowUTC()
	l.CreatedAt, l.UpdatedAt = now, now
	return s.store.Update(ctx, func(tx Tx) error {
		if _, found, err := tx.Later(l.ID); err != nil {
			return err
		} else if found {
			return fmt.Errorf("plus tard %s : %w", l.ID, ErrExists)
		}
		return tx.PutLater(l)
	})
}

func (s *Service) EditLater(ctx context.Context, id ID, p LaterPatch) error {
	var errs []error
	if p.Kind != nil {
		errs = append(errs, checkLaterKind(*p.Kind))
	}
	if p.Title != nil {
		errs = append(errs, checkTitle(*p.Title))
	}
	if p.Due != nil {
		errs = append(errs, checkDue(*p.Due))
	}
	if err := validate(errs...); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		l, err := mustGet(tx.Later, "plus tard", id)
		if err != nil {
			return err
		}
		set(&l.Kind, p.Kind)
		set(&l.Title, p.Title)
		set(&l.Text, p.Text)
		set(&l.When, p.When)
		set(&l.Due, p.Due)
		set(&l.Project, p.Project)
		l.UpdatedAt = s.nowUTC()
		return tx.PutLater(l)
	})
}

func (s *Service) RemoveLater(ctx context.Context, id ID) error {
	return s.remove(ctx, "plus tard", id, Tx.DeleteLater)
}

// SetNote crée ou fusionne la note ; la création exige un titre.
func (s *Service) SetNote(ctx context.Context, id ID, p NotePatch) error {
	if err := validate(checkID(string(id)), checkOptionalTitle(p.Title)); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		n, found, err := tx.Note(id)
		if err != nil {
			return err
		}
		if !found && p.Title == nil {
			return fmt.Errorf("note %s : titre requis à la création", id)
		}
		n.ID = id
		set(&n.Title, p.Title)
		set(&n.Text, p.Text)
		n.UpdatedAt = s.nowUTC()
		return tx.PutNote(n)
	})
}

func (s *Service) RemoveNote(ctx context.Context, id ID) error {
	return s.remove(ctx, "note", id, Tx.DeleteNote)
}

// futureTolerance : une heure arrondie à la minute suivante n'est pas une erreur.
const futureTolerance = 2 * time.Minute

// checkNotFuture refuse une date après now + futureTolerance et ramène à now une date dans la
// tolérance.
func checkNotFuture(what string, at *time.Time, now time.Time) error {
	if at.After(now.Add(futureTolerance)) {
		return fmt.Errorf("%s à %s, après maintenant (%s) : %w", what, at.UTC().Format(time.RFC3339), now.Format(time.RFC3339), ErrFuture)
	}
	if at.After(now) {
		*at = now
	}
	return nil
}

// AddDone ajoute une ligne faite ; At vaut maintenant s'il est zéro.
func (s *Service) AddDone(ctx context.Context, d DoneItem) error {
	if err := validate(checkID(string(d.ID)), checkTitle(d.Title)); err != nil {
		return err
	}
	now := s.nowUTC()
	if d.At.IsZero() {
		d.At = now
	}
	if err := checkNotFuture("fait "+string(d.ID), &d.At, now); err != nil {
		return err
	}
	d.At, d.UpdatedAt = d.At.UTC(), now
	return s.store.Update(ctx, func(tx Tx) error {
		if _, found, err := tx.Done(d.ID); err != nil {
			return err
		} else if found {
			return fmt.Errorf("fait %s : %w", d.ID, ErrExists)
		}
		return tx.PutDone(d)
	})
}

// SetRule crée ou fusionne la consigne ; la création exige un titre.
func (s *Service) SetRule(ctx context.Context, id ID, p RulePatch) error {
	if err := validate(checkID(string(id)), checkOptionalTitle(p.Title)); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		r, found, err := tx.Rule(id)
		if err != nil {
			return err
		}
		if !found && p.Title == nil {
			return fmt.Errorf("consigne %s : titre requis à la création", id)
		}
		r.ID = id
		set(&r.Title, p.Title)
		set(&r.Text, p.Text)
		set(&r.Given, p.Given)
		r.UpdatedAt = s.nowUTC()
		return tx.PutRule(r)
	})
}

func (s *Service) RemoveRule(ctx context.Context, id ID) error {
	return s.remove(ctx, "consigne", id, Tx.DeleteRule)
}

// SetProject crée ou fusionne le projet ; la création exige un titre. Les étapes ne changent pas.
func (s *Service) SetProject(ctx context.Context, id ID, p ProjectPatch) error {
	if err := checkID(string(id)); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		pr, found, err := tx.Project(id)
		if err != nil {
			return err
		}
		if !found && p.Title == nil {
			return fmt.Errorf("projet %s : titre requis à la création", id)
		}
		pr.ID = id
		set(&pr.Title, p.Title)
		set(&pr.Repo, p.Repo)
		set(&pr.Phase, p.Phase)
		set(&pr.Next, p.Next)
		if err := checkProject(pr); err != nil {
			return fmt.Errorf("projet %s : %w", id, err)
		}
		pr.UpdatedAt = s.nowUTC()
		return tx.PutProject(pr)
	})
}

// RemoveProject retire le projet et ses étapes ; il refuse un projet qui a encore des cartes.
func (s *Service) RemoveProject(ctx context.Context, id ID) error {
	return s.store.Update(ctx, func(tx Tx) error {
		items, err := tx.ItemsOf(id)
		if err != nil {
			return err
		}
		if len(items) > 0 {
			return fmt.Errorf("projet %s : %d cartes (chef-board item rm les retire) : %w", id, len(items), ErrHasItems)
		}
		found, err := tx.DeleteProject(id)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("projet %s : %w", id, ErrNotFound)
		}
		return nil
	})
}

// AddProjectStep ajoute st à la fin des étapes du projet : son rang est le plus grand rang + 1.
func (s *Service) AddProjectStep(ctx context.Context, project ID, st ProjectStep) error {
	if err := validate(checkID(string(st.ID)), checkTitle(st.Title)); err != nil {
		return fmt.Errorf("étape %s du projet %s : %w", st.ID, project, err)
	}
	return s.editProject(ctx, project, func(pr *Project) error {
		st.Rank = 1
		for _, o := range pr.Steps {
			if o.ID == st.ID {
				return fmt.Errorf("étape %s du projet %s : %w", st.ID, project, ErrExists)
			}
			st.Rank = max(st.Rank, o.Rank+1)
		}
		pr.Steps = append(slices.Clone(pr.Steps), st)
		return nil
	})
}

// SetProjectStepDone coche (done vrai) ou décoche l'étape ; son rang ne change pas.
func (s *Service) SetProjectStepDone(ctx context.Context, project, step ID, done bool) error {
	return s.editProject(ctx, project, func(pr *Project) error {
		i, err := stepIndex(*pr, step)
		if err != nil {
			return err
		}
		pr.Steps = slices.Clone(pr.Steps)
		pr.Steps[i].Done = done
		return nil
	})
}

// SetProjectStepTitle change le titre de l'étape ; son rang et Done ne changent pas.
func (s *Service) SetProjectStepTitle(ctx context.Context, project, step ID, title Title) error {
	if err := checkTitle(title); err != nil {
		return fmt.Errorf("étape %s du projet %s : %w", step, project, err)
	}
	return s.editProject(ctx, project, func(pr *Project) error {
		i, err := stepIndex(*pr, step)
		if err != nil {
			return err
		}
		pr.Steps = slices.Clone(pr.Steps)
		pr.Steps[i].Title = title
		return nil
	})
}

func (s *Service) RemoveProjectStep(ctx context.Context, project, step ID) error {
	return s.editProject(ctx, project, func(pr *Project) error {
		i, err := stepIndex(*pr, step)
		if err != nil {
			return err
		}
		pr.Steps = slices.Delete(slices.Clone(pr.Steps), i, i+1)
		return nil
	})
}

// editProject applique fn au projet existant id et pose sa date de mise à jour. fn ne modifie
// pas en place les étapes lues : elles peuvent être partagées avec le Store.
func (s *Service) editProject(ctx context.Context, id ID, fn func(*Project) error) error {
	return s.store.Update(ctx, func(tx Tx) error {
		pr, err := mustGet(tx.Project, "projet", id)
		if err != nil {
			return err
		}
		if err := fn(&pr); err != nil {
			return err
		}
		pr.UpdatedAt = s.nowUTC()
		return tx.PutProject(pr)
	})
}

func stepIndex(pr Project, step ID) (int, error) {
	i := slices.IndexFunc(pr.Steps, func(st ProjectStep) bool { return st.ID == step })
	if i < 0 {
		return 0, fmt.Errorf("étape %s du projet %s : %w", step, pr.ID, ErrNotFound)
	}
	return i, nil
}

// AddFriction ajoute une friction ; At vaut maintenant s'il est zéro.
func (s *Service) AddFriction(ctx context.Context, f Friction) error {
	now := s.nowUTC()
	if f.At.IsZero() {
		f.At = now
	}
	if err := checkNotFuture("friction "+string(f.ID), &f.At, now); err != nil {
		return err
	}
	f.At, f.CreatedAt, f.UpdatedAt = f.At.UTC(), now, now
	if err := checkFriction(f); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		if _, found, err := tx.Friction(f.ID); err != nil {
			return err
		} else if found {
			return fmt.Errorf("friction %s : %w", f.ID, ErrExists)
		}
		return tx.PutFriction(f)
	})
}

func (s *Service) RemoveFriction(ctx context.Context, id ID) error {
	return s.remove(ctx, "friction", id, Tx.DeleteFriction)
}

// ImportFrictions verse fs, datées, dans une collection de frictions vide, en une transaction,
// tout ou rien. Le reste du tableau peut être rempli.
func (s *Service) ImportFrictions(ctx context.Context, fs []Friction) error {
	now := s.nowUTC()
	fs = slices.Clone(fs)
	var errs []error
	seen := map[ID]bool{}
	for i := range fs {
		f := &fs[i]
		f.At, f.CreatedAt, f.UpdatedAt = f.At.UTC(), now, now
		err := checkFriction(*f)
		if seen[f.ID] {
			err = errors.Join(err, errors.New("identifiant en double"))
		}
		seen[f.ID] = true
		if err != nil {
			errs = append(errs, fmt.Errorf("friction %q : %w", f.ID, err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("import refusé, rien n'est écrit : %w", err)
	}
	return s.store.Update(ctx, func(tx Tx) error {
		if found, err := tx.AnyFriction(); err != nil {
			return err
		} else if found {
			return ErrFrictionsNotEmpty
		}
		return putAll(fs, tx.PutFriction)
	})
}

func (s *Service) SetChef(ctx context.Context, p ChefPatch) error {
	if err := checkOptionalShortID(p.SessionID); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Chef()
		if err != nil {
			return err
		}
		now := s.nowUTC()
		if p.Word != nil {
			c.Word, c.WordAt = *p.Word, now
			if c.Word == "" {
				c.WordAt = time.Time{}
			}
		}
		if p.Checked {
			c.CheckedAt = now
		}
		set(&c.ChefSessionID, p.SessionID)
		set(&c.Reminders, p.Reminders)
		c.UpdatedAt = now
		return tx.PutChef(c)
	})
}

func (s *Service) Snapshot(ctx context.Context) (Snapshot, error) {
	return s.store.Read(ctx)
}

// onlyItems : snap n'a que des cartes, au moins une. Un tel import se verse dans une base qui a
// déjà ses projets et ses lignes de session, et refuse seulement un id de carte qui existe.
func (s Snapshot) onlyItems() bool {
	return len(s.Items) > 0 && len(s.Points)+len(s.Sessions)+len(s.Resources)+len(s.Later)+len(s.Notes)+
		len(s.Done)+len(s.Rules)+len(s.Projects)+len(s.Frictions) == 0 && s.Chef == (ChefMeta{})
}

// Import verse snap dans une base vide, en une transaction, tout ou rien ; un import de cartes
// seules se verse dans une base qui a des projets (voir onlyItems). L'appelant, qui le lit d'un
// export, nomme chaque entrée invalide ; Import revalide pour ne jamais écrire une ligne qu'une
// commande refuserait. Seul l'import crée une carte dans un autre état que « à valider ».
func (s *Service) Import(ctx context.Context, snap Snapshot) error {
	if err := s.validateSnapshot(snap); err != nil {
		return fmt.Errorf("import refusé, rien n'est écrit : %w", err)
	}
	return s.store.Update(ctx, func(tx Tx) error {
		if !snap.onlyItems() {
			empty, err := tx.Empty()
			if err != nil {
				return err
			}
			if !empty {
				return ErrNotEmpty
			}
		}
		return errors.Join(
			putAll(snap.Points, tx.PutPoint),
			putAll(snap.Sessions, tx.PutSession),
			putAll(snap.Resources, tx.PutResource),
			putAll(snap.Later, tx.PutLater),
			putAll(snap.Notes, tx.PutNote),
			putAll(snap.Done, tx.PutDone),
			putAll(snap.Rules, tx.PutRule),
			putAll(snap.Projects, tx.PutProject),
			putAll(snap.Frictions, tx.PutFriction),
			s.importItems(tx, snap.Items), // après les projets et les lignes de session qu'il consulte
			putChef(snap.Chef, tx),
		)
	})
}

func (s *Service) validateSnapshot(snap Snapshot) error {
	var errs []error
	now := s.nowUTC()
	entry := func(what string, id ID, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s %q : %w", what, id, err))
		}
	}
	for _, p := range snap.Points {
		entry("point", p.ID, validate(checkID(string(p.ID)), checkKind(p.Kind), checkTitle(p.Title),
			checkOptionalPriority(p.Priority), checkShortID(p.SessionID)))
	}
	for _, l := range snap.Sessions {
		var state error
		if l.State != "" {
			_, state = ParseSessionState(string(l.State))
		}
		_, role := ParseRole(string(l.Role))
		entry("session", l.Name, validate(checkID(string(l.Name)), state, checkShortID(l.SessionID), role))
	}
	for _, r := range snap.Resources {
		entry("ressource", r.ID, checkID(string(r.ID)))
	}
	for _, l := range snap.Later {
		entry("plus tard", l.ID, validate(checkID(string(l.ID)), checkLaterKind(l.Kind), checkTitle(l.Title),
			checkDue(l.Due)))
	}
	for _, n := range snap.Notes {
		entry("note", n.ID, validate(checkID(string(n.ID)), checkTitle(n.Title)))
	}
	for _, d := range snap.Done {
		var at error
		if d.At.IsZero() {
			// Sans date, la ligne ne serait jamais « faite aujourd'hui » ni purgée.
			at = errors.New("at absent")
		}
		entry("fait", d.ID, validate(checkID(string(d.ID)), checkTitle(d.Title), at))
	}
	for _, r := range snap.Rules {
		entry("consigne", r.ID, validate(checkID(string(r.ID)), checkTitle(r.Title)))
	}
	for _, p := range snap.Projects {
		entry("projet", p.ID, checkProject(p))
	}
	for _, f := range snap.Frictions {
		entry("friction", f.ID, checkFriction(f))
	}
	for _, it := range snap.Items {
		entry("carte", it.ID, s.checkImportedItem(it, now))
	}
	entry("meta", Chef, checkShortID(snap.Chef.ChefSessionID))
	return errors.Join(errs...)
}

func putAll[V any](vs []V, put func(V) error) error {
	for _, v := range vs {
		if err := put(v); err != nil {
			return err
		}
	}
	return nil
}

func putChef(c ChefMeta, tx Tx) error {
	if c == (ChefMeta{}) {
		return nil
	}
	return tx.PutChef(c)
}

func (s *Service) remove(ctx context.Context, what string, id ID, del func(Tx, ID) (bool, error)) error {
	return s.store.Update(ctx, func(tx Tx) error {
		found, err := del(tx, id)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("%s %s : %w", what, id, ErrNotFound)
		}
		return nil
	})
}

func mustGet[V any](get func(ID) (V, bool, error), what string, id ID) (V, error) {
	v, found, err := get(id)
	if err == nil && !found {
		err = fmt.Errorf("%s %s : %w", what, id, ErrNotFound)
	}
	return v, err
}

// Les valeurs typées peuvent aussi naître d'une conversion qui ne passe pas par Parse… : le
// service les revalide avant d'écrire.
// validate joint les refus des vérifications faites avant la base, marqués ErrInvalid sans changer
// leur message.
func validate(errs ...error) error {
	if err := errors.Join(errs...); err != nil {
		return invalidError{err}
	}
	return nil
}

type invalidError struct{ err error }

func (e invalidError) Error() string   { return e.err.Error() }
func (e invalidError) Unwrap() []error { return []error{e.err, ErrInvalid} }

func checkID(s string) error {
	_, err := ParseID(s)
	return err
}

func checkKind(k PointKind) error {
	_, err := ParsePointKind(string(k))
	return err
}

func checkLaterKind(k LaterKind) error {
	_, err := ParseLaterKind(string(k))
	return err
}

func checkTitle(t Title) error {
	_, err := ParseTitle(string(t))
	return err
}

func checkOptionalTitle(t *Title) error {
	if t == nil {
		return nil
	}
	return checkTitle(*t)
}

// checkOptionalPriority accepte aussi 0 : pas encore triée.
func checkOptionalPriority(p Priority) error {
	if p == 0 {
		return nil
	}
	_, err := ParsePriority(int(p))
	return err
}

func checkShortID(id sessions.ShortID) error {
	_, err := sessions.ParseShortID(string(id))
	return err
}

func checkOptionalShortID(id *sessions.ShortID) error {
	if id == nil {
		return nil
	}
	return checkShortID(*id)
}

func checkProject(p Project) error {
	errs := []error{checkID(string(p.ID)), checkTitle(p.Title), checkLine("phase", p.Phase),
		checkLine("next", p.Next)}
	seen := map[ID]bool{}
	for _, st := range p.Steps {
		err := validate(checkID(string(st.ID)), checkTitle(st.Title))
		if seen[st.ID] {
			err = errors.Join(err, errors.New("identifiant en double"))
		}
		seen[st.ID] = true
		if err != nil {
			errs = append(errs, fmt.Errorf("étape %q : %w", st.ID, err))
		}
	}
	return validate(errs...)
}

// checkFriction exige une date : sans elle, la friction n'aurait pas de jour sur la page.
func checkFriction(f Friction) error {
	var at error
	if f.At.IsZero() {
		at = errors.New("at absent")
	}
	return validate(checkID(string(f.ID)), checkRequiredLine("auteur", f.Author),
		checkRequiredLine("texte", f.Text), at)
}

// checkRequiredLine refuse, comme ParseTitle, une valeur vide ou sur plusieurs lignes.
func checkRequiredLine(field, s string) error {
	if s == "" {
		return fmt.Errorf("%s vide", field)
	}
	return checkLine(field, Line(s))
}

func checkLine(field string, l Line) error {
	if _, err := ParseLine(string(l)); err != nil {
		return fmt.Errorf("%s : %w", field, err)
	}
	return nil
}

func checkDue(d Due) error {
	_, err := ParseDue(string(d))
	return err
}
