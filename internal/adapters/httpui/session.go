package httpui

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	sessionCookie  = "__Host-chef_session" // préfixe : sessionCookieName ajoute le port
	signingKeyFile = "session-signing.key"
	signingKeySize = 32
	sessionVersion = 1
)

// sessionClaims est le contenu du cookie de session. Il ne porte ni jeton ni secret : la clé de
// page n'y figure que par son empreinte.
type sessionClaims struct {
	V       int    `json:"v"`
	User    string `json:"user"`
	Sub     string `json:"sub"`
	Method  string `json:"method"` // oidc ou basic
	LoginAt int64  `json:"login_at"`
	// AuthAt : l'heure où Gabriel s'est authentifié chez Authelia (claim auth_time), qui ouvre le
	// verrou du terminal ; 0 si Authelia ne l'a pas rendue ou si la preuve du second facteur manque.
	AuthAt  int64  `json:"auth_at,omitempty"`
	IAT     int64  `json:"iat"`
	EXP     int64  `json:"exp"`
	KeyHash string `json:"key_hash"`
	// PW (method=basic) lie la session au hash bcrypt courant : changer le mot de passe coupe
	// les sessions ouvertes avec l'ancien.
	PW string `json:"pw,omitempty"`
}

// sessionCodec signe et ouvre le cookie de session, avec une clé dérivée de la clé de signature
// pour cet usage seul.
type sessionCodec struct{ key []byte }

func newSessionCodec(signingKey []byte) *sessionCodec {
	return &sessionCodec{key: derive(signingKey, "session")}
}

func derive(key []byte, purpose string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(purpose))
	return m.Sum(nil)
}

// Strict : les bits de bourrage du dernier caractère doivent être nuls, pour qu'une signature n'ait
// qu'une écriture.
var b64 = base64.RawURLEncoding.Strict()

func (c *sessionCodec) sign(payload string) []byte {
	m := hmac.New(sha256.New, c.key)
	m.Write([]byte(payload))
	return m.Sum(nil)
}

// seal rend base64url(JSON).base64url(HMAC-SHA-256).
func (c *sessionCodec) seal(cl sessionClaims) string {
	raw, err := json.Marshal(cl)
	if err != nil { // une structure de chaînes et d'entiers ne s'encode pas en échec
		panic(err)
	}
	payload := b64.EncodeToString(raw)
	return payload + "." + b64.EncodeToString(c.sign(payload))
}

// open vérifie la signature puis lit le contenu ; reason vaut malformed ou bad_signature quand le
// cookie est refusé.
func (c *sessionCodec) open(value string) (cl sessionClaims, reason string) {
	payload, sig, ok := strings.Cut(value, ".")
	if !ok {
		return cl, "malformed"
	}
	got, err := b64.DecodeString(sig)
	if err != nil {
		return cl, "malformed"
	}
	if !hmac.Equal(got, c.sign(payload)) {
		return cl, "bad_signature"
	}
	raw, err := b64.DecodeString(payload)
	if err != nil || json.Unmarshal(raw, &cl) != nil || cl.V != sessionVersion {
		return sessionClaims{}, "malformed"
	}
	return cl, ""
}

// newPageKey tire la clé de page (32 octets, 43 caractères) et rend aussi son empreinte.
func newPageKey() (key, hash string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	key = b64.EncodeToString(raw)
	return key, keyHash(key), nil
}

func keyHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return b64.EncodeToString(sum[:])
}

// keyMatches compare en temps constant l'empreinte du cookie à celle de la clé reçue.
func keyMatches(keyHashInCookie, key string) bool {
	return subtle.ConstantTimeCompare([]byte(keyHashInCookie), []byte(keyHash(key))) == 1
}

// LoadSigningKey lit la clé de signature des sessions dans dir, et la crée en 0600 si elle
// n'existe pas : les sessions survivent ainsi aux redémarrages. Un fichier lisible par le groupe
// ou les autres, ou d'une autre taille, est refusé. Supprimer le fichier coupe toutes les sessions.
func LoadSigningKey(dir string) ([]byte, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, signingKeyFile)
	key := make([]byte, signingKeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	switch err := createKeyFile(path, key); {
	case err == nil:
		return key, nil
	case !errors.Is(err, fs.ErrExist):
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return nil, fmt.Errorf("%s est en %#o, lisible par d'autres : 0600 attendu", path, perm)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(got) != signingKeySize {
		return nil, fmt.Errorf("%s fait %d octets, %d attendus", path, len(got), signingKeySize)
	}
	return got, nil
}

// createKeyFile écrit key dans un fichier temporaire synchronisé puis le lie à path : le fichier n'apparaît
// qu'entier, et jamais par-dessus un autre (fs.ErrExist). Un arrêt en cours d'écriture ne laisse
// pas de clé vide qui bloquerait le démarrage suivant.
func createKeyFile(path string, key []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), signingKeyFile+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(key); err != nil {
		_ = tmp.Close()
		return err
	}
	// Sans sync, une coupure de courant peut laisser un lien vers un fichier de 0 octet.
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Link(tmp.Name(), path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	if err := d.Sync(); err != nil {
		_ = d.Close()
		return err
	}
	return d.Close()
}

// invalidLog journalise les sessions refusées : une ligne en Info quand la raison change pour une
// même adresse, les répétitions en Debug (la page interroge toutes les 3 s).
type invalidLog struct {
	mu   sync.Mutex
	last map[string]string
}

// maxInvalidAddrs borne la mémoire : des adresses en nombre n'ont pas à la faire grossir.
const maxInvalidAddrs = 1024

func (l *invalidLog) note(msg, addr, reason string, attrs ...any) {
	l.mu.Lock()
	if l.last == nil || len(l.last) >= maxInvalidAddrs {
		l.last = map[string]string{}
	}
	repeat := l.last[addr+"\x00"+msg] == reason
	l.last[addr+"\x00"+msg] = reason
	l.mu.Unlock()
	attrs = append([]any{"reason", reason, "adresse", addr}, attrs...)
	if repeat {
		slog.Debug(msg, attrs...)
		return
	}
	slog.Info(msg, attrs...)
}

// hostOf rend l'hôte d'une adresse host:port, sans le port.
func hostOf(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return addr
}
