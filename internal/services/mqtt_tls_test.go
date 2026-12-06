package services

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cogitor-iot-platform/internal/config"
)

type tlsPaths struct {
	cert, key, ca, caKey string
}

func tlsPathsIn(dir string) tlsPaths {
	return tlsPaths{
		cert:  filepath.Join(dir, "cert.pem"),
		key:   filepath.Join(dir, "key.pem"),
		ca:    filepath.Join(dir, "ca.pem"),
		caKey: filepath.Join(dir, "ca-key.pem"),
	}
}

func parseCertFile(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		t.Fatalf("%s: no PEM block", path)
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestIssueMQTTTLSReissueUnderSameCA(t *testing.T) {
	dir := t.TempDir()
	p := tlsPathsIn(dir)
	if _, err := IssueMQTTTLS(MQTTTLSIssue{
		CertPath: p.cert, KeyPath: p.key, CAPath: p.ca, CAKeyPath: p.caKey,
		Names: []string{"old.example.com"}, NewCA: true,
	}); err != nil {
		t.Fatal(err)
	}
	caBefore, _ := os.ReadFile(p.ca)
	caKeyBefore, _ := os.ReadFile(p.caKey)

	res, err := IssueMQTTTLS(MQTTTLSIssue{
		CertPath: p.cert, KeyPath: p.key, CAPath: p.ca, CAKeyPath: p.caKey,
		Names: []string{"iot-mqtt.example.com", "old.example.com"}, NewCA: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(caBefore, mustRead(t, p.ca)) || !bytes.Equal(caKeyBefore, mustRead(t, p.caKey)) {
		t.Fatal("reissue under the same CA must not touch ca.pem or ca-key.pem")
	}
	leaf := parseCertFile(t, p.cert)
	ca := parseCertFile(t, p.ca)
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	for _, name := range []string{"iot-mqtt.example.com", "old.example.com"} {
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: name}); err != nil {
			t.Errorf("reissued certificate does not verify for %s: %v", name, err)
		}
	}
	if res.CASHA256 == "" {
		t.Error("result must carry the CA fingerprint")
	}
	if strings.Contains(res.CASHA256, ":") {
		t.Errorf("fingerprint %q should be plain hex", res.CASHA256)
	}
}

func TestReissueWithoutCAKeyNeedsNewCA(t *testing.T) {
	dir := t.TempDir()
	p := tlsPathsIn(dir)
	if _, err := IssueMQTTTLS(MQTTTLSIssue{
		CertPath: p.cert, KeyPath: p.key, CAPath: p.ca, CAKeyPath: p.caKey,
		Names: []string{"a.example.com"}, NewCA: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p.caKey); err != nil {
		t.Fatal(err)
	}
	_, err := IssueMQTTTLS(MQTTTLSIssue{
		CertPath: p.cert, KeyPath: p.key, CAPath: p.ca, CAKeyPath: p.caKey,
		Names: []string{"a.example.com"}, NewCA: false,
	})
	if err == nil || !strings.Contains(err.Error(), "new_ca") {
		t.Fatalf("err = %v, want a hint to use new_ca", err)
	}
	// A failed run must leave the existing certificate in place.
	if _, statErr := os.Stat(p.cert); statErr != nil {
		t.Fatalf("certificate was removed by a failed run: %v", statErr)
	}
}

func TestRegenerateKeepsCurrentNamesAndRejectsRelativePaths(t *testing.T) {
	dir := t.TempDir()
	p := tlsPathsIn(dir)
	if _, err := IssueMQTTTLS(MQTTTLSIssue{
		CertPath: p.cert, KeyPath: p.key, CAPath: p.ca, CAKeyPath: p.caKey,
		Names: []string{"keep.example.com"}, NewCA: true,
	}); err != nil {
		t.Fatal(err)
	}

	plat := &Platform{Cfg: config.Config{MQTT: config.MQTTConfig{
		TLSCert: p.cert, TLSKey: p.key, TLSCA: p.ca,
	}, Platform: config.PlatformConfig{BrokerHostPublic: "iot-mqtt.example.com"}}}
	if _, err := plat.RegenerateMQTTTLS([]string{"extra.example.com"}, false); err != nil {
		t.Fatal(err)
	}
	leaf := parseCertFile(t, p.cert)
	for _, want := range []string{"keep.example.com", "iot-mqtt.example.com", "extra.example.com"} {
		if !contains(leaf.DNSNames, want) {
			t.Errorf("SAN %v lacks %s", leaf.DNSNames, want)
		}
	}

	relative := &Platform{Cfg: config.Config{MQTT: config.MQTTConfig{
		TLSCert: "certs/cert.pem", TLSKey: p.key, TLSCA: p.ca,
	}}}
	if _, err := relative.RegenerateMQTTTLS(nil, false); err == nil {
		t.Fatal("relative MQTT_TLS_CERT must be rejected")
	}
	unset := &Platform{}
	if _, err := unset.RegenerateMQTTTLS(nil, false); err == nil {
		t.Fatal("unset MQTT TLS paths must be rejected")
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
