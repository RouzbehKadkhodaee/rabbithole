package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testCertificate(t *testing.T) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	certificate := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, certificate, certificate, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile, keyFile := filepath.Join(dir, "certificate.pem"), filepath.Join(dir, "private.key")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile
}

func TestLoadServerTLSConfig(t *testing.T) {
	certFile, keyFile := testCertificate(t)
	_, otherKey := testCertificate(t)
	badFile := filepath.Join(t.TempDir(), "invalid.pem")
	if err := os.WriteFile(badFile, []byte("invalid PEM"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, cert, key    string
		wantTLS, wantError bool
	}{
		{"HTTP default", "", "", false, false},
		{"empty whitespace", " ", "\t", false, false},
		{"valid HTTPS", certFile, keyFile, true, false},
		{"certificate only", certFile, "", false, true},
		{"key only", "", keyFile, false, true},
		{"missing certificate", filepath.Join(t.TempDir(), "missing.pem"), keyFile, false, true},
		{"missing key", certFile, filepath.Join(t.TempDir(), "missing.key"), false, true},
		{"malformed PEM", badFile, keyFile, false, true},
		{"mismatched key", certFile, otherKey, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config, err := loadServerTLSConfig(tc.cert, tc.key)
			if (err != nil) != tc.wantError {
				t.Fatalf("error=%v, expected error=%v", err, tc.wantError)
			}
			if (config != nil) != tc.wantTLS {
				t.Fatalf("TLS config=%v, expected TLS=%v", config, tc.wantTLS)
			}
			if config != nil && (config.MinVersion != tls.VersionTLS12 || len(config.Certificates) != 1) {
				t.Fatal("missing certificate or TLS minimum")
			}
		})
	}
}

func TestProvidedCertificateServesHTTPS(t *testing.T) {
	certFile, keyFile := testCertificate(t)
	config, err := loadServerTLSConfig(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil {
			t.Error("request arrived without TLS")
		}
		io.WriteString(w, "secure blog")
	}))
	server.TLS = config
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer server.Close()

	response, err := server.Client().Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || string(body) != "secure blog" {
		t.Fatalf("response=%d %q", response.StatusCode, body)
	}
	if response.TLS.Version < tls.VersionTLS12 {
		t.Fatal("negotiated obsolete TLS")
	}
	provided, err := x509.ParseCertificate(config.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if !response.TLS.PeerCertificates[0].Equal(provided) {
		t.Fatal("server did not use the supplied certificate")
	}

	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	conn, err := tls.Dial("tcp", server.Listener.Addr().String(), &tls.Config{
		RootCAs: roots, MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11,
	})
	if err == nil {
		conn.Close()
		t.Fatal("server accepted TLS 1.1")
	}
}
