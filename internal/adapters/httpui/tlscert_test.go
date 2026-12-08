package httpui

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCertCreatedReusedAndRenewed(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "tls")
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	names := CertNames([]string{"127.0.0.1:8743"}, "desktop-gab")

	c, err := NewCertStore(dir, names, clock)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := c.GetCertificate(nil)
	leaf := first.Leaf
	if leaf.IsCA || !slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageServerAuth) {
		t.Fatalf("IsCA %v, usages %v", leaf.IsCA, leaf.ExtKeyUsage)
	}
	if got := leaf.NotAfter.Sub(now); got > 825*24*time.Hour {
		t.Fatalf("validité %v au-delà de 825 jours", got)
	}
	if !slices.Contains(leaf.DNSNames, "localhost") || !slices.Contains(leaf.DNSNames, "desktop-gab") || len(leaf.IPAddresses) != 2 {
		t.Fatalf("noms : %v %v", leaf.DNSNames, leaf.IPAddresses)
	}
	if err := leaf.VerifyHostname("localhost"); err != nil {
		t.Fatal(err)
	}
	assertMode(t, dir, 0o700)
	assertMode(t, filepath.Join(dir, "key.pem"), 0o600)

	// Redémarrage : le même certificat, pour que l'exception du navigateur tienne.
	c2, err := NewCertStore(dir, names, clock)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := c2.GetCertificate(nil); again.Leaf.SerialNumber.Cmp(leaf.SerialNumber) != 0 {
		t.Fatal("certificat régénéré sans raison")
	}

	// Noms changés (autre adresse d'écoute) : nouveau certificat.
	c3, err := NewCertStore(dir, CertNames([]string{"192.168.1.5:8743"}, "desktop-gab"), clock)
	if err != nil {
		t.Fatal(err)
	}
	renamed, _ := c3.GetCertificate(nil)
	if renamed.Leaf.SerialNumber.Cmp(leaf.SerialNumber) == 0 || renamed.Leaf.VerifyHostname("192.168.1.5") != nil {
		t.Fatal("certificat non régénéré pour un nouveau nom")
	}

	// Expiration dans moins de 30 jours : renouvelé par Refresh, sans redémarrage.
	now = now.Add(800 * 24 * time.Hour)
	if err := c3.Refresh(); err != nil {
		t.Fatal(err)
	}
	if renewed, _ := c3.GetCertificate(nil); renewed.Leaf.SerialNumber.Cmp(renamed.Leaf.SerialNumber) == 0 {
		t.Fatal("certificat proche de l'expiration non renouvelé")
	}
}

func TestCertRegeneratedWhenUnreadable(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "tls")
	names := CertNames([]string{"127.0.0.1:8743"}, "")
	if _, err := NewCertStore(dir, names, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cert.pem"), []byte("pas du pem"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := NewCertStore(dir, names, nil)
	if err != nil {
		t.Fatalf("certificat illisible non remplacé : %v", err)
	}
	if _, err := tls.LoadX509KeyPair(filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.GetCertificate(nil); got == nil {
		t.Fatal("pas de certificat")
	}
}

func TestCertNames(t *testing.T) {
	t.Parallel()
	cases := []struct {
		listen string
		want   []string
	}{
		{"127.0.0.1:8743", []string{"localhost", "127.0.0.1", "::1", "h"}},
		{"0.0.0.0:8743", []string{"localhost", "127.0.0.1", "::1", "h"}},
		{":8743", []string{"localhost", "127.0.0.1", "::1", "h"}},
		{"192.168.1.5:8743", []string{"localhost", "127.0.0.1", "::1", "h", "192.168.1.5"}},
	}
	for _, c := range cases {
		if got := CertNames([]string{c.listen}, "h"); !slices.Equal(got, c.want) {
			t.Errorf("%q : %v, attendu %v", c.listen, got, c.want)
		}
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != want {
		t.Errorf("%s en %#o, %#o attendu", path, info.Mode().Perm(), want)
	}
}

func TestCertReuseTightensPermissions(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "tls")
	names := CertNames([]string{"127.0.0.1:8743"}, "")
	first, err := NewCertStore(dir, names, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "key.pem"), 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := NewCertStore(dir, names, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := first.GetCertificate(nil)
	b, _ := again.GetCertificate(nil)
	if a.Leaf.SerialNumber.Cmp(b.Leaf.SerialNumber) != 0 {
		t.Fatal("certificat régénéré au lieu d'être réutilisé")
	}
	assertMode(t, dir, 0o700)
	assertMode(t, filepath.Join(dir, "key.pem"), 0o600)
}

func TestCertNamesExtra(t *testing.T) {
	t.Parallel()
	got := CertNames([]string{"0.0.0.0:21761"}, "h", "sdev.g4b.ovh", "5.196.197.1")
	want := []string{"localhost", "127.0.0.1", "::1", "h", "sdev.g4b.ovh", "5.196.197.1"}
	if !slices.Equal(got, want) {
		t.Fatalf("%v, attendu %v", got, want)
	}
	c, err := NewCertStore(filepath.Join(t.TempDir(), "tls"), got, nil)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := c.GetCertificate(nil)
	for _, n := range []string{"sdev.g4b.ovh", "5.196.197.1", "localhost"} {
		if err := cert.Leaf.VerifyHostname(n); err != nil {
			t.Errorf("%s : %v", n, err)
		}
	}
}

func TestValidCertName(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"sdev.g4b.ovh", "SDEV.g4b.ovh", "localhost", "5.196.197.1", "::1", "desktop-gab", "a_b.fr"} {
		if err := ValidCertName(ok); err != nil {
			t.Errorf("%q refusé : %v", ok, err)
		}
	}
	long := strings.Repeat("a", 64)
	for _, bad := range []string{"", "sdev.g4b.ovh:21761", "https://sdev.g4b.ovh", "*.g4b.ovh", "a b", ".g4b.ovh", "g4b.ovh.",
		"x/y", "a..b", "-a.fr", "a-.fr", "café.fr", "fe80::1%eth0", "a\nb", "x?y", long + ".fr", strings.Repeat("a.", 130)} {
		if err := ValidCertName(bad); err == nil {
			t.Errorf("%q accepté", bad)
		}
	}
}

func TestCertRebuiltWhenExtraNameAddedOrRemovedButNotWhenRepeated(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "tls")
	serial := func(names []string) string {
		t.Helper()
		c, err := NewCertStore(dir, names, nil)
		if err != nil {
			t.Fatal(err)
		}
		cert, _ := c.GetCertificate(nil)
		return cert.Leaf.SerialNumber.String()
	}
	base := serial(CertNames([]string{"0.0.0.0:21761"}, "h"))
	if again := serial(CertNames([]string{"0.0.0.0:21761"}, "h", "LOCALHOST", "::ffff:127.0.0.1", "h")); again != base {
		t.Fatal("noms déjà présents (casse, IPv4 mappée, doublon) : certificat refait")
	}
	withExtra := serial(CertNames([]string{"0.0.0.0:21761"}, "h", "sdev.g4b.ovh"))
	if withExtra == base {
		t.Fatal("nom ajouté : certificat conservé")
	}
	if again := serial(CertNames([]string{"0.0.0.0:21761"}, "h", "SDEV.G4B.OVH")); again != withExtra {
		t.Fatal("même nom en majuscules : certificat refait")
	}
	if removed := serial(CertNames([]string{"0.0.0.0:21761"}, "h")); removed == withExtra {
		t.Fatal("nom retiré : certificat conservé")
	}
}

func TestCertNamesFromEveryListenAddress(t *testing.T) {
	t.Parallel()
	got := CertNames([]string{"10.0.0.5:21761", "127.0.0.1:21761", "0.0.0.0:9", "192.168.1.5:21761"}, "h")
	want := []string{"localhost", "127.0.0.1", "::1", "h", "10.0.0.5", "192.168.1.5"}
	if !slices.Equal(got, want) {
		t.Fatalf("%v, attendu %v", got, want)
	}
}
