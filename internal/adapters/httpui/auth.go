package httpui

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// AuthConfig règle la basic auth. User et Hash (bcrypt) sont obligatoires.
type AuthConfig struct {
	User string
	Hash []byte
	// MaxFailures : au-delà d'autant de mots de passe refusés par fenêtre, les nouvelles
	// tentatives reçoivent 429 sans calcul. Défaut 10.
	MaxFailures int
	// Window : durée de la fenêtre de comptage. Défaut une minute.
	Window time.Duration
	// Now : horloge de la fenêtre. Défaut time.Now.
	Now func() time.Time
	// minCost : coût bcrypt minimal accepté. Zéro vaut minHashCost ; seuls les tests le baissent,
	// pour que leurs hash se vérifient vite.
	minCost int
}

// Auth vérifie la basic auth. Le hash bcrypt est coûteux (coût 14 : environ une seconde) : le
// dernier couple accepté est gardé en mémoire sous forme d'empreinte, et un seul bcrypt tourne à
// la fois.
type Auth struct {
	user        []byte
	hash        []byte
	maxFailures int
	window      time.Duration
	now         func() time.Time
	// compare vaut bcrypt.CompareHashAndPassword ; les tests le remplacent.
	compare func(hash, password []byte) error
	key     []byte // clé de l'empreinte, tirée au démarrage

	verify sync.Mutex // un bcrypt à la fois

	mu          sync.Mutex
	accepted    []byte   // empreinte du dernier couple accepté
	refused     [][]byte // empreintes des derniers couples refusés, le plus ancien en tête
	windowStart time.Time
	failures    int
}

// NewAuth refuse un hash qui n'est pas du bcrypt ou un utilisateur vide.
func NewAuth(c AuthConfig) (*Auth, error) {
	if c.User == "" {
		return nil, errors.New("utilisateur vide")
	}
	minCost := c.minCost
	if minCost == 0 {
		minCost = minHashCost
	}
	if err := checkHash(c.Hash, minCost); err != nil {
		return nil, fmt.Errorf("hash bcrypt invalide : %w", err)
	}
	a := &Auth{
		user:        []byte(c.User),
		hash:        c.Hash,
		maxFailures: c.MaxFailures,
		window:      c.Window,
		now:         c.Now,
		compare:     bcrypt.CompareHashAndPassword,
		key:         make([]byte, 32),
	}
	if a.maxFailures <= 0 {
		a.maxFailures = 10
	}
	if a.window <= 0 {
		a.window = time.Minute
	}
	if a.now == nil {
		a.now = time.Now
	}
	if _, err := rand.Read(a.key); err != nil {
		return nil, err
	}
	return a, nil
}

// minHashCost : en dessous, un hash se devine trop vite (le coût 14 est le réglage voulu).
const minHashCost = 10

// checkHash refuse un hash qui ne pourrait jamais correspondre ou qui est trop faible : un hash
// tronqué ou au sel illisible laisserait démarrer un serveur où plus personne ne se connecte.
func checkHash(hash []byte, minCost int) error {
	if len(hash) != 60 {
		return fmt.Errorf("%d caractères, 60 attendus", len(hash))
	}
	cost, err := bcrypt.Cost(hash)
	if err != nil {
		return err
	}
	if cost < minCost {
		return fmt.Errorf("coût %d, au moins %d attendu", cost, minCost)
	}
	switch err := bcrypt.CompareHashAndPassword(hash, []byte("x")); {
	case err == nil:
		return errors.New("hash du mot de passe « x », trop faible")
	case !errors.Is(err, bcrypt.ErrMismatchedHashAndPassword):
		return fmt.Errorf("hash inutilisable : %w", err)
	}
	return nil
}

// outcome est le sort d'une requête devant la basic auth.
type outcome int

const (
	outcomeAbsent  outcome = iota // pas d'en-tête Authorization
	outcomeOK                     // bon couple
	outcomeRefused                // mauvais couple, ou en-tête illisible
	outcomeBlocked                // limite globale atteinte
)

// check examine l'en-tête Authorization sans rien écrire. Pour un blocage, wait est le temps
// restant de la fenêtre.
func (a *Auth) check(r *http.Request) (out outcome, wait time.Duration) {
	if _, ok := r.Header["Authorization"]; !ok {
		return outcomeAbsent, 0
	}
	user, pass, ok := r.BasicAuth()
	if !ok {
		if wait, blocked := a.blocked(); blocked {
			return outcomeBlocked, wait
		}
		a.recordFailure()
		a.logRefused(r, "en-tête Authorization illisible")
		return outcomeRefused, 0
	}
	fp := a.fingerprint(user, pass)
	if a.isAccepted(fp) {
		return outcomeOK, 0
	}
	if wait, blocked := a.blocked(); blocked {
		return outcomeBlocked, wait
	}
	out = a.verifyOne(r, user, pass, fp)
	if out == outcomeBlocked {
		wait, _ = a.blocked()
	}
	return out, wait
}

// Wrap refuse toute requête sans le bon couple. Une requête sans en-tête Authorization (le
// navigateur en envoie une à chaque nouvelle origine) reçoit 401 sans compter comme un échec.
// La limite est globale : derrière tailscale serve, tout arrive de 127.0.0.1. Les en-têtes de
// sécurité sont ceux de guard, qui entoure toujours l'authentification.
func (a *Auth) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out, wait := a.check(r)
		switch out {
		case outcomeOK:
			noteAuth(r, a.User(), "basic")
			next.ServeHTTP(w, r)
		case outcomeBlocked:
			a.tooMany(w, wait)
		default:
			a.challenge(w)
		}
	})
}

// User est l'utilisateur de la basic auth.
func (a *Auth) User() string { return string(a.user) }

// refusedKept : combien de couples refusés sont retenus. Deux ou trois clients aux identifiants
// périmés se relaient sans épuiser la limite ; au-delà, c'est une devinette qui compte.
const refusedKept = 8

// verifyOne vérifie un couple, un bcrypt à la fois. Les requêtes en file derrière le verrou
// revérifient : l'état a pu changer pendant l'attente (couple accepté entre-temps, seuil atteint).
// Un couple déjà refusé récemment est refusé sans bcrypt, sans être recompté ni rejournalisé.
func (a *Auth) verifyOne(r *http.Request, user, pass string, fp []byte) outcome {
	a.verify.Lock()
	defer a.verify.Unlock()
	if a.isAccepted(fp) {
		return outcomeOK
	}
	if _, blocked := a.blocked(); blocked {
		return outcomeBlocked
	}
	if a.wasRefused(fp) {
		return outcomeRefused
	}
	userOK := subtle.ConstantTimeCompare([]byte(user), a.user) == 1
	// Le bcrypt tourne même pour un mauvais utilisateur : même durée dans les deux cas.
	passErr := a.compare(a.hash, []byte(pass))
	if userOK && passErr == nil {
		a.mu.Lock()
		a.accepted = fp
		a.mu.Unlock()
		return outcomeOK
	}
	a.recordFailure()
	a.remember(fp)
	a.logRefused(r, "mot de passe refusé")
	return outcomeRefused
}

func (a *Auth) challenge(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="claude-chef-ui", charset="UTF-8"`)
	http.Error(w, "authentification requise", http.StatusUnauthorized)
}

// logRefused journalise le refus, jamais l'en-tête Authorization.
func (a *Auth) logRefused(r *http.Request, why string) {
	slog.Warn("authentification refusée", "raison", why, "adresse", r.RemoteAddr, "hote", r.Host, "chemin", r.URL.Path)
}

// tooMany répond 429 ; le journal d'accès garde la ligne de chaque requête, le seuil atteint est
// journalisé une fois par recordFailure.
func (a *Auth) tooMany(w http.ResponseWriter, wait time.Duration) {
	w.Header().Set("Retry-After", retryAfter(wait))
	http.Error(w, "trop d'essais, réessaie plus tard", http.StatusTooManyRequests)
}

func retryAfter(wait time.Duration) string {
	return strconv.Itoa(int(math.Ceil(wait.Seconds())))
}

// fingerprint : HMAC du couple, avec la clé de ce processus ; rien de rejouable au-delà de lui.
func (a *Auth) fingerprint(user, pass string) []byte {
	m := hmac.New(sha256.New, a.key)
	m.Write([]byte(user))
	m.Write([]byte{0})
	m.Write([]byte(pass))
	return m.Sum(nil)
}

func (a *Auth) isAccepted(fp []byte) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.accepted != nil && subtle.ConstantTimeCompare(fp, a.accepted) == 1
}

// blocked dit si la fenêtre courante a atteint le seuil, et dans combien de temps elle finit.
func (a *Auth) blocked() (time.Duration, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if a.failures == 0 || !now.Before(a.windowStart.Add(a.window)) {
		return 0, false
	}
	return a.windowStart.Add(a.window).Sub(now), a.failures >= a.maxFailures
}

func (a *Auth) recordFailure() {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if a.failures == 0 || !now.Before(a.windowStart.Add(a.window)) {
		a.windowStart, a.failures = now, 0
	}
	a.failures++
	if a.failures == a.maxFailures {
		slog.Warn("trop d'échecs d'authentification : nouvelles connexions refusées jusqu'à la fin de la fenêtre", "echecs", a.failures, "fenetre", a.window)
	}
}

// wasRefused dit si le couple fait partie des refusedKept derniers refusés.
func (a *Auth) wasRefused(fp []byte) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.ContainsFunc(a.refused, func(r []byte) bool { return subtle.ConstantTimeCompare(fp, r) == 1 })
}

// remember retient le couple refusé, le plus ancien sortant quand l'ensemble est plein.
func (a *Auth) remember(fp []byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.refused = append(a.refused, fp)
	if len(a.refused) > refusedKept {
		a.refused = a.refused[1:]
	}
}
