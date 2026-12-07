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
	store    Store
	now      func() time.Time
	cooldown time.Duration
}

func New(store Store, now func() time.Time, opts ...Option) *Service {
	s := &Service{store: store, now: now, cooldown: DefaultHandoverCooldown}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Les correctifs ne changent que leurs champs non nil.
type (
	PointEdit struct {
		Title          *Title
		Context, Where *string
		// Item rattache le point à une carte ; "" le détache.
		Item *ID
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
	}
	ChefPatch struct {
		// Word "" efface le mot et sa date.
		Word *string
		// Checked pose CheckedAt à maintenant.
		Checked   bool
		SessionID *sessions.ShortID
		Reminders *string
		Pause     *PauseLevel
		// SessionLimit pose la limite de sessions en cours, sans geste (voir SetSessionLimit).
		SessionLimit *int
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
		checkOptionalPriority(p.Priority), checkShortID(p.SessionID), checkOptionalID(p.Item)); err != nil {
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
	p.ClosedAt, p.Outcome, p.Replies = time.Time{}, "", nil
	return s.store.Update(ctx, func(tx Tx) error {
		if _, found, err := tx.Point(p.ID); err != nil {
			return err
		} else if found {
			return fmt.Errorf("point %s : %w", p.ID, ErrExists)
		}
		if p.Item != "" {
			if _, err := mustGet(tx.Item, "carte", p.Item); err != nil {
				return err
			}
		}
		return tx.PutPoint(p)
	})
}

// editOpenPoint applique fn au point ouvert id, si as en est l'auteur ou le chef.
func (s *Service) editOpenPoint(ctx context.Context, id ID, as string, fn func(Tx, *Point, time.Time) error) error {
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
		if err := fn(tx, &p, now); err != nil {
			return err
		}
		p.UpdatedAt = now
		return tx.PutPoint(p)
	})
}

func (s *Service) ClosePoint(ctx context.Context, id ID, as, outcome string) error {
	return s.editOpenPoint(ctx, id, as, func(_ Tx, p *Point, now time.Time) error {
		p.Open, p.ClosedAt, p.Outcome = false, now, outcome
		return nil
	})
}

func (s *Service) EditPoint(ctx context.Context, id ID, as string, e PointEdit) error {
	if err := validate(checkOptionalTitle(e.Title), checkOptionalID(ptrOr(e.Item))); err != nil {
		return err
	}
	return s.editOpenPoint(ctx, id, as, func(tx Tx, p *Point, _ time.Time) error {
		if e.Item != nil && *e.Item != "" {
			if _, err := mustGet(tx.Item, "carte", *e.Item); err != nil {
				return err
			}
		}
		set(&p.Title, e.Title)
		set(&p.Context, e.Context)
		set(&p.Where, e.Where)
		set(&p.Item, e.Item)
		return nil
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

// SetProject crée ou fusionne le projet ; la création exige un titre.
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
		if err := checkProject(pr); err != nil {
			return fmt.Errorf("projet %s : %w", id, err)
		}
		pr.UpdatedAt = s.nowUTC()
		return tx.PutProject(pr)
	})
}

// AddProject crée un projet, et refuse un identifiant déjà pris : Gabriel le crée depuis la page,
// où SetProject écraserait en silence le projet du même nom.
func (s *Service) AddProject(ctx context.Context, as string, p Project) error {
	if err := validate(checkProject(p), checkLine("dépôt", Line(p.Repo))); err != nil {
		return fmt.Errorf("projet %s : %w", p.ID, err)
	}
	return s.store.Update(ctx, func(tx Tx) error {
		if _, found, err := tx.Project(p.ID); err != nil {
			return err
		} else if found {
			return fmt.Errorf("projet %s : %w", p.ID, ErrExists)
		}
		p.UpdatedAt = s.nowUTC()
		if err := tx.PutProject(p); err != nil {
			return err
		}
		return pageWrite(tx, as, p.UpdatedAt)
	})
}

// RemoveProject retire le projet ; il refuse un projet qui a encore des cartes.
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

// SetPause pose le niveau de pause au nom de as. Depuis la page (Gabriel), un niveau qui change
// s'écrit aussi au journal des gestes, et toute écriture pose PageWriteAt. À niveau identique,
// UpdatedAt ne bouge pas.
func (s *Service) SetPause(ctx context.Context, as string, p PauseLevel) error {
	if err := validate(checkID(as), checkPause(p)); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Chef()
		if err != nil {
			return err
		}
		now := s.nowUTC()
		from := c.Pause
		if applyPause(&c, p, now) {
			c.UpdatedAt = now
			if err := journal(tx, as, Gesture{At: now, Kind: GesturePause, PauseFrom: from, PauseTo: p}); err != nil {
				return err
			}
		}
		stampPageWrite(&c, as, now)
		return tx.PutChef(c)
	})
}

// applyPause pose le niveau et son heure ; faux quand il ne change pas.
func applyPause(c *ChefMeta, p PauseLevel, now time.Time) bool {
	if p == c.Pause {
		return false
	}
	c.Pause, c.PauseAt = p, now
	if p == PauseNone {
		c.PauseAt = time.Time{}
	}
	return true
}

func (s *Service) SetChef(ctx context.Context, p ChefPatch) error {
	var pause, limit error
	if p.Pause != nil {
		pause = checkPause(*p.Pause)
	}
	if p.SessionLimit != nil {
		limit = checkSessionLimit(*p.SessionLimit)
	}
	if err := validate(checkOptionalShortID(p.SessionID), pause, limit); err != nil {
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
		if p.Pause != nil {
			applyPause(&c, *p.Pause, now)
		}
		set(&c.SessionLimit, p.SessionLimit)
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
	return len(s.Items) > 0 && len(s.Points)+len(s.Sessions)+len(s.Resources)+len(s.Notes)+
		len(s.Done)+len(s.Rules)+len(s.Projects)+len(s.Frictions)+len(s.Gestures) == 0 && s.Chef == (ChefMeta{})
}

// Import verse snap dans une base vide, en une transaction, tout ou rien ; un import de cartes
// seules se verse dans une base qui a des projets (voir onlyItems). L'appelant, qui le lit d'un
// export, nomme chaque entrée invalide ; Import revalide pour ne jamais écrire une ligne qu'une
// commande refuserait. Seul l'import crée une carte dans un autre état que « à valider ».
func (s *Service) Import(ctx context.Context, snap Snapshot) error {
	if err := s.validateSnapshot(snap); err != nil {
		return fmt.Errorf("import refusé, rien n'est écrit : %w", validate(err))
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
			checkOptionalPriority(p.Priority), checkShortID(p.SessionID), checkOptionalID(p.Item), checkReplies(p.Replies)))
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
	var pauseAt error
	if snap.Chef.Pause != PauseNone && snap.Chef.PauseAt.IsZero() {
		pauseAt = errors.New("pauseAt absent : la pause ne dit pas depuis quand")
	}
	var limit error
	if snap.Chef.SessionLimit != 0 {
		limit = checkSessionLimit(snap.Chef.SessionLimit)
	}
	entry("meta", Chef, errors.Join(checkShortID(snap.Chef.ChefSessionID), checkPause(snap.Chef.Pause), pauseAt, limit))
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
	errs := []error{checkID(string(p.ID)), checkTitle(p.Title), checkLine("phase", p.Phase)}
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
