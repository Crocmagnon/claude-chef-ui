package httpui

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

const (
	certValidity = 825 * 24 * time.Hour
	// certRenewBefore : un certificat qui expire dans moins de temps est régénéré.
	certRenewBefore = 30 * 24 * time.Hour
)

// CertStore garde un certificat auto-signé sous dir (cert.pem, key.pem), créé au premier
// démarrage puis réutilisé : l'exception que le navigateur a acceptée tient d'un redémarrage à
// l'autre. Il est régénéré s'il manque, est illisible, si ses noms changent ou s'il expire bientôt.
type CertStore struct {
	dir   string
	names []string // DNS ou IP, triés, sans doublon
	now   func() time.Time
	cert  atomic.Pointer[tls.Certificate]
}

// NewCertStore charge ou crée le certificat. names : noms DNS et adresses IP à couvrir.
func NewCertStore(dir string, names []string, now func() time.Time) (*CertStore, error) {
	if now == nil {
		now = time.Now
	}
	n := make([]string, len(names))
	for i, name := range names {
		n[i] = strings.ToLower(name)
		if ip := net.ParseIP(name); ip != nil {
			n[i] = ip.String()
		}
	}
	slices.Sort(n)
	c := &CertStore{dir: dir, names: slices.Compact(n), now: now}
	if err := c.Refresh(); err != nil {
		return nil, err
	}
	return c, nil
}

// GetCertificate sert le certificat courant (tls.Config.GetCertificate).
func (c *CertStore) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	return c.cert.Load(), nil
}

// Run revérifie le certificat à chaque période, jusqu'à la fin de ctx.
func (c *CertStore) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := c.Refresh(); err != nil {
				slog.Error("certificat TLS non renouvelé", "erreur", err)
			}
		}
	}
}

// Refresh recharge le certificat du disque, ou en crée un si celui-ci ne convient plus.
func (c *CertStore) Refresh() error {
	certPath, keyPath := filepath.Join(c.dir, "cert.pem"), filepath.Join(c.dir, "key.pem")
	pair, reason := c.load(certPath, keyPath)
	if reason == "" {
		// Un certificat réutilisé peut venir d'un dossier ou d'une clé créés plus ouverts.
		if err := os.Chmod(c.dir, 0o700); err != nil {
			return err
		}
		if err := os.Chmod(keyPath, 0o600); err != nil {
			return err
		}
		c.cert.Store(pair)
		return nil
	}
	pair, err := c.generate(certPath, keyPath)
	if err != nil {
		return err
	}
	c.cert.Store(pair)
	slog.Warn("certificat TLS créé : le navigateur demandera une nouvelle exception", "raison", reason, "dossier", c.dir, "noms", c.names)
	return nil
}

// load rend le certificat du disque s'il convient, sinon la raison de le refaire.
func (c *CertStore) load(certPath, keyPath string) (*tls.Certificate, string) {
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "aucun certificat"
	}
	if err != nil {
		return nil, fmt.Sprintf("certificat illisible : %v", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, fmt.Sprintf("certificat illisible : %v", err)
	}
	if !leaf.NotAfter.After(c.now().Add(certRenewBefore)) {
		return nil, "certificat bientôt expiré"
	}
	if !slices.Equal(certNames(leaf), c.names) {
		return nil, "liste des noms changée"
	}
	pair.Leaf = leaf
	return &pair, ""
}

func certNames(leaf *x509.Certificate) []string {
	names := slices.Clone(leaf.DNSNames)
	for _, ip := range leaf.IPAddresses {
		names = append(names, ip.String())
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func (c *CertStore) generate(certPath, keyPath string) (*tls.Certificate, error) {
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(c.dir, 0o700); err != nil {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, err
	}
	now := c.now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "claude-chef-ui"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(certValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		// Pas une autorité (IsCA false) : Firefox refuse « CA used as end-entity ».
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	for _, n := range c.names {
		if ip := net.ParseIP(n); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, n)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	if err := writeFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})); err != nil {
		return nil, err
	}
	if err := writeFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, nil
}

// CertNames : les noms que le certificat couvre : localhost, les adresses de boucle, le nom de la
// machine (vide ignoré), les hôtes des adresses d'écoute quand ce ne sont ni vides ni la « toute
// adresse » (0.0.0.0, ::), et extra (les noms d'accès que les adresses d'écoute ne donnent pas, par
// exemple le nom DNS d'un port NATé).
func CertNames(listens []string, hostname string, extra ...string) []string {
	names := []string{"localhost", "127.0.0.1", "::1"}
	if hostname != "" {
		names = append(names, hostname)
	}
	for _, listen := range listens {
		if host, _, err := net.SplitHostPort(listen); err == nil && host != "" {
			if ip := net.ParseIP(host); (ip == nil || !ip.IsUnspecified()) && !slices.Contains(names, host) {
				names = append(names, host)
			}
		}
	}
	return append(names, extra...)
}

// ValidCertName n'accepte qu'une adresse IP ou un nom DNS en ASCII (étiquettes de 1 à 63 caractères
// parmi a-z, 0-9, « - » et « _ », sans tiret en bordure, séparées par des points) : un port, un
// chemin, un joker ou un caractère non ASCII ne ferait jamais correspondre le certificat, ou
// ferait échouer sa création.
func ValidCertName(name string) error {
	if net.ParseIP(name) != nil {
		return nil
	}
	if len(name) > 253 {
		return errors.New("plus de 253 caractères")
	}
	for label := range strings.SplitSeq(strings.ToLower(name), ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") ||
			strings.ContainsFunc(label, func(r rune) bool {
				return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_'
			}) {
			return errors.New("ni une adresse IP ni un nom DNS ASCII")
		}
	}
	return nil
}

// writeFile écrit en 0600 par un fichier temporaire renommé : jamais un fichier à moitié écrit.
func writeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
