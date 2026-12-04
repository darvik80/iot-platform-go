package mqtt

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cogitor-iot-platform/internal/config"
)

// writeTLSFiles writes a CA, a server certificate and its key into dir and returns the paths.
func writeTLSFiles(t *testing.T, dir string) (certPath, keyPath, caPath string) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	srvTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "localhost"},
		DNSNames:     []string{"localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caCert, &srvKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(srvKey)
	if err != nil {
		t.Fatal(err)
	}
	certPath = filepath.Join(dir, "cert.pem")
	keyPath = filepath.Join(dir, "key.pem")
	caPath = filepath.Join(dir, "ca.pem")
	write := func(path, typ string, der []byte) {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := pem.Encode(f, &pem.Block{Type: typ, Bytes: der}); err != nil {
			t.Fatal(err)
		}
	}
	write(certPath, "CERTIFICATE", srvDER)
	write(keyPath, "EC PRIVATE KEY", keyDER)
	write(caPath, "CERTIFICATE", caDER)
	return certPath, keyPath, caPath
}

func TestClientAuthModeMapping(t *testing.T) {
	cases := map[string]tls.ClientAuthType{
		"":        tls.NoClientCert,
		"none":    tls.NoClientCert,
		"request": tls.VerifyClientCertIfGiven,
		"require": tls.RequireAndVerifyClientCert,
	}
	for in, want := range cases {
		got, err := clientAuthMode(in)
		if err != nil || got != want {
			t.Errorf("clientAuthMode(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := clientAuthMode("always"); err == nil {
		t.Error("unknown mode must be rejected")
	}
}

func TestCAAloneDoesNotRequireClientCertificates(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath, caPath := writeTLSFiles(t, dir)

	mk := func(mode string) *Broker {
		return &Broker{cfg: config.Config{MQTT: config.MQTTConfig{
			TLSCert: certPath, TLSKey: keyPath, TLSCA: caPath, TLSClientAuth: mode,
		}}}
	}

	// MQTT_TLS_CA alone publishes the CA to devices and must not turn on mTLS.
	tlsCfg, err := mk("").loadTLSConfig()
	if err != nil {
		t.Fatal(err)
	}
	if tlsCfg.ClientAuth != tls.NoClientCert {
		t.Fatalf("ClientAuth = %v with only MQTT_TLS_CA set, want NoClientCert", tlsCfg.ClientAuth)
	}

	tlsCfg, err = mk("require").loadTLSConfig()
	if err != nil {
		t.Fatal(err)
	}
	if tlsCfg.ClientAuth != tls.RequireAndVerifyClientCert {
		t.Fatalf("ClientAuth = %v with require, want RequireAndVerifyClientCert", tlsCfg.ClientAuth)
	}

	tlsCfg, err = mk("request").loadTLSConfig()
	if err != nil {
		t.Fatal(err)
	}
	if tlsCfg.ClientAuth != tls.VerifyClientCertIfGiven {
		t.Fatalf("ClientAuth = %v with request, want VerifyClientCertIfGiven", tlsCfg.ClientAuth)
	}
}

func TestClientAuthNeedsCA(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath, _ := writeTLSFiles(t, dir)
	b := &Broker{cfg: config.Config{MQTT: config.MQTTConfig{
		TLSCert: certPath, TLSKey: keyPath, TLSClientAuth: "require",
	}}}
	if _, err := b.loadTLSConfig(); err == nil {
		t.Fatal("require without MQTT_TLS_CA must fail at startup")
	}
}
