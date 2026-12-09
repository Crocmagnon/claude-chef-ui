package board

import (
	"context"
	"time"
)

// Store garde le tableau.
type Store interface {
	// Read rend tout le tableau, lu dans une seule transaction.
	Read(ctx context.Context) (Snapshot, error)
	// Update exécute fn dans une transaction d'écriture, validée seulement si fn réussit. Deux
	// Update simultanés s'attendent : la lecture et l'écriture d'une ligne dans fn ne perdent pas
	// une écriture concurrente.
	Update(ctx context.Context, fn func(Tx) error) error
	// Purge supprime ce qui a fini avant before : les points fermés (avec leurs réponses), les
	// lignes faites, les gestes traités, les épisodes de blocage fermés et les cartes écartées
	// (avec leurs PR ; les points qu'elles portaient sont détachés).
	Purge(ctx context.Context, before time.Time) (PurgeCounts, error)
}

// Tx lit et écrit les lignes d'une transaction. Les lectures rendent (valeur, trouvée, erreur) ;
// Put crée ou remplace la ligne entière ; Delete rend si la ligne existait.
type Tx interface {
	Point(ID) (Point, bool, error)
	PutPoint(Point) error
	// PointsOf rend les points, ouverts ou fermés, rattachés à la carte.
	PointsOf(item ID) ([]Point, error)

	Session(ID) (SessionLine, bool, error)
	PutSession(SessionLine) error
	DeleteSession(ID) (bool, error)

	Resource(ID) (Resource, bool, error)
	PutResource(Resource) error
	DeleteResource(ID) (bool, error)

	Note(ID) (Note, bool, error)
	PutNote(Note) error
	DeleteNote(ID) (bool, error)

	Done(ID) (DoneItem, bool, error)
	PutDone(DoneItem) error

	Rule(ID) (Rule, bool, error)
	PutRule(Rule) error
	DeleteRule(ID) (bool, error)

	// Un projet se lit et s'écrit avec ses étapes : PutProject remplace aussi ses étapes,
	// DeleteProject les retire.
	Project(ID) (Project, bool, error)
	PutProject(Project) error
	DeleteProject(ID) (bool, error)

	Friction(ID) (Friction, bool, error)
	PutFriction(Friction) error
	DeleteFriction(ID) (bool, error)

	// Une carte se lit et s'écrit avec ses PR : PutItem remplace aussi ses PR, DeleteItem les
	// retire. ItemsOf rend les cartes d'un projet par rang croissant, tous états confondus.
	Item(ID) (Item, bool, error)
	PutItem(Item) error
	DeleteItem(ID) (bool, error)
	ItemsOf(project ID) ([]Item, error)
	// Items rend toutes les cartes, avec leurs PR ; Sessions, toutes les lignes de session.
	Items() ([]Item, error)
	Sessions() ([]SessionLine, error)

	// Le journal des gestes de la page. AddGesture laisse la base poser l'ID (g.ID est ignoré) ; un
	// ID purgé ne revient jamais. PutGesture remplace par ID. PendingGestures rend les gestes non
	// traités par ID croissant ; LastGestureID vaut 0 pour un journal qui n'a jamais eu de geste.
	AddGesture(Gesture) (GestureID, error)
	Gesture(GestureID) (Gesture, bool, error)
	PutGesture(Gesture) error
	PendingGestures() ([]Gesture, error)
	LastGestureID() (GestureID, error)
	// AnyUnforwardedReplyUpTo : une réponse non transmise, d'At au plus at, existe (faux pour at nul).
	AnyUnforwardedReplyUpTo(at time.Time) (bool, error)

	// Les épisodes de blocage. AddBlocker laisse la base poser l'ID (b.ID est ignoré) ; un ID purgé
	// ne revient jamais. OpenBlockers : les épisodes non fermés, par ID croissant.
	AddBlocker(Blocker) (BlockerID, error)
	Blocker(BlockerID) (Blocker, bool, error)
	PutBlocker(Blocker) error
	OpenBlockers() ([]Blocker, error)

	// Les relèves du chef. OpenHandover : la relève ouverte (au plus une). LastHandover : la plus
	// récente dans cet état, par id décroissant. LatestHandoverText : le texte non vide le plus
	// récent, toutes relèves confondues (TextAt, puis id décroissants). LastLaunchStartedAt : le
	// dernier lancement démarré, nul s'il n'y en a pas.
	AddHandover(Handover) (HandoverID, error)
	Handover(HandoverID) (Handover, bool, error)
	PutHandover(Handover) error
	OpenHandover() (Handover, bool, error)
	LastHandover(state HandoverState) (Handover, bool, error)
	LatestHandoverText() (text string, at time.Time, ok bool, err error)
	HandoversFailedSince(t time.Time) ([]Handover, error)
	LastLaunchStartedAt() (time.Time, error)

	// Chef rend la valeur zéro tant que rien n'a été écrit.
	Chef() (ChefMeta, error)
	PutChef(ChefMeta) error
}
