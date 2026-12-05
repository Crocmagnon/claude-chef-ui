package board

import "context"

// Store garde le tableau.
type Store interface {
	// Read rend tout le tableau, lu dans une seule transaction.
	Read(ctx context.Context) (Snapshot, error)
	// Update exécute fn dans une transaction d'écriture, validée seulement si fn réussit. Deux
	// Update simultanés s'attendent : la lecture et l'écriture d'une ligne dans fn ne perdent pas
	// une écriture concurrente.
	Update(ctx context.Context, fn func(Tx) error) error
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
	// AnyFriction : la collection des frictions a au moins une ligne.
	AnyFriction() (bool, error)

	// Une carte se lit et s'écrit avec ses PR : PutItem remplace aussi ses PR, DeleteItem les
	// retire. ItemsOf rend les cartes d'un projet par rang croissant, tous états confondus.
	Item(ID) (Item, bool, error)
	PutItem(Item) error
	DeleteItem(ID) (bool, error)
	ItemsOf(project ID) ([]Item, error)

	// Chef rend la valeur zéro tant que rien n'a été écrit.
	Chef() (ChefMeta, error)
	PutChef(ChefMeta) error

	// Empty : aucune ligne dans aucune collection, meta du chef comprise.
	Empty() (bool, error)
}
