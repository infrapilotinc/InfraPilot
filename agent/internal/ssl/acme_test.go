package ssl

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/go-acme/lego/v4/registration"
	"go.uber.org/zap"
)

func TestIsStagingCert(t *testing.T) {
	staging := &x509.Certificate{Issuer: pkix.Name{Organization: []string{"(STAGING) Let's Encrypt"}}}
	prod := &x509.Certificate{Issuer: pkix.Name{Organization: []string{"Let's Encrypt"}}}
	if !isStagingCert(staging) {
		t.Error("staging cert not detected")
	}
	if isStagingCert(prod) {
		t.Error("production cert detected as staging")
	}
}

func TestRenewalDomainsKeepsAllSANs(t *testing.T) {
	cert := &x509.Certificate{DNSNames: []string{"www.example.com", "example.com", "WWW.example.com"}}
	got := renewalDomains("example.com", cert)
	want := []string{"example.com", "www.example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("renewalDomains = %v, want %v", got, want)
	}
}

// A production account must never be handed to the staging CA (and vice versa).
func TestAccountsAreKeptPerCA(t *testing.T) {
	dir := t.TempDir()
	m := NewCertManager(dir, "", "ops@example.com", false, zap.NewNop())

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	prodUser := &User{Email: m.Email, key: key, Registration: &registration.Resource{
		URI: "https://acme-v02.api.letsencrypt.org/acme/acct/1",
	}}
	if err := m.saveAccount(prodUser, false); err != nil {
		t.Fatal(err)
	}

	if _, err := m.loadAccount(false); err != nil {
		t.Fatalf("production account should load for production: %v", err)
	}
	if _, err := m.loadAccount(true); err == nil {
		t.Fatal("production account was loaded for staging")
	}

	// Older installs may have a staging account in account.json; production must not use it.
	stagingUser := &User{Email: m.Email, key: key, Registration: &registration.Resource{
		URI: "https://acme-staging-v02.api.letsencrypt.org/acme/acct/2",
	}}
	if err := m.saveAccount(stagingUser, false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.loadAccount(false); err == nil {
		t.Fatal("staging account in account.json was loaded for production")
	}
}

func TestRenewCertificateRejectsWildcard(t *testing.T) {
	dir := t.TempDir()
	m := NewCertManager(dir, "", "ops@example.com", false, zap.NewNop())
	writeTestCert(t, filepath.Join(dir, "live", "_wildcard.example.com"), []string{"*.example.com", "example.com"})

	if err := m.RenewCertificate("_wildcard.example.com"); err == nil {
		t.Fatal("expected wildcard renewal to be refused without contacting the CA")
	}
}

func writeTestCert(t *testing.T, dir string, names []string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: names[0]},
		DNSNames:     names,
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(filepath.Join(dir, "fullchain.pem"), pemBytes, 0o644); err != nil {
		t.Fatal(err)
	}
}
