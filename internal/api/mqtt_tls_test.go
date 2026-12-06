package api

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cogitor-iot-platform/internal/services"
)

// downloadCA fetches /api/v1/mqtt/ca.pem anonymously, as a device would, and returns the body.
func downloadCA(t *testing.T, e *testEnv, want int) []byte {
	t.Helper()
	rec := e.do(http.MethodGet, "/api/v1/mqtt/ca.pem", "", nil)
	e.expect(rec, want, "GET /api/v1/mqtt/ca.pem")
	if want == http.StatusOK {
		if ct := rec.Header().Get("Content-Type"); ct != "application/x-pem-file" {
			t.Fatalf("Content-Type = %q", ct)
		}
	}
	return rec.Body.Bytes()
}

// checkDownloadedCA verifies that the downloaded body is one CA certificate, no key, and
// that it validates the server certificate at certPath for the broker name.
func checkDownloadedCA(t *testing.T, body []byte, certPath, name string) {
	t.Helper()
	if strings.Contains(string(body), "PRIVATE KEY") {
		t.Fatal("downloaded CA must not contain key material")
	}
	if n := strings.Count(string(body), "BEGIN CERTIFICATE"); n != 1 {
		t.Fatalf("downloaded CA holds %d certificates, want 1", n)
	}
	block, _ := pem.Decode(body)
	if block == nil {
		t.Fatal("downloaded CA is not PEM")
	}
	ca, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if !ca.IsCA {
		t.Fatal("downloaded certificate is not a CA")
	}
	raw, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	leafBlock, _ := pem.Decode(raw)
	leaf, err := x509.ParseCertificate(leafBlock.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: name}); err != nil {
		t.Fatalf("downloaded CA does not validate the broker certificate for %s: %v", name, err)
	}
}

// Regression: the reissue endpoint is platform-admin only and reports no key material.
func TestRegenerateMQTTTLSEndpoint(t *testing.T) {
	e := newTestEnv(t)
	admin := e.user("root")
	e.makePlatformAdmin(admin)
	e.user("bob") // admin of his own account, not a platform admin

	dir := t.TempDir()
	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")
	caPath := filepath.Join(dir, "ca.pem")
	caKeyPath := filepath.Join(dir, "ca-key.pem")
	if _, err := services.IssueMQTTTLS(services.MQTTTLSIssue{
		CertPath: certPath, KeyPath: keyPath, CAPath: caPath, CAKeyPath: caKeyPath,
		Names: []string{"old.example.com"}, NewCA: true,
	}); err != nil {
		t.Fatal(err)
	}
	e.plat.Cfg.MQTT.TLSCert = certPath
	e.plat.Cfg.MQTT.TLSKey = keyPath
	e.plat.Cfg.MQTT.TLSCA = caPath
	e.plat.Cfg.Platform.BrokerHostPublic = "iot-mqtt.example.com"

	const path = "/api/v1/mqtt/tls/regenerate"

	e.expect(e.do(http.MethodPost, path, "bob", map[string]any{}), http.StatusForbidden, "non-platform admin")
	e.expect(e.do(http.MethodPost, path, "", map[string]any{}), http.StatusUnauthorized, "anonymous")

	rec := e.do(http.MethodPost, path, "root", map[string]any{"hosts": []string{"extra.example.com"}})
	e.expect(rec, http.StatusOK, "same-CA reissue")
	body := decode[map[string]any](t, rec)
	if body["restart_required"] != true || body["new_ca"] != false {
		t.Fatalf("unexpected body: %v", body)
	}
	if _, ok := body["key_path"]; !ok {
		t.Fatal("response should name the key file path")
	}
	for k, v := range body {
		if s, ok := v.(string); ok && len(s) > 0 && s[0] == '-' {
			t.Fatalf("field %s looks like PEM material", k)
		}
	}
	sameCA := body["ca_sha256"]

	rec = e.do(http.MethodPost, path, "root", map[string]any{"new_ca": true})
	e.expect(rec, http.StatusOK, "new CA")
	body = decode[map[string]any](t, rec)
	if body["ca_sha256"] == sameCA {
		t.Fatal("new_ca must change the CA fingerprint")
	}
	if w, _ := body["warning"].(string); w == "" {
		t.Fatal("new CA response must carry a warning for devices")
	}

	if err := os.Remove(caKeyPath); err != nil {
		t.Fatal(err)
	}
	e.expect(e.do(http.MethodPost, path, "root", map[string]any{}), http.StatusBadRequest, "reissue without ca-key")
}

// The CA a device downloads must keep validating the broker certificate through every
// regeneration mode, and disappear (404) when MQTT_TLS_CA is not configured.
func TestDownloadedCAMatchesBrokerCertificate(t *testing.T) {
	e := newTestEnv(t)
	e.makePlatformAdmin(e.user("root"))

	dir := t.TempDir()
	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")
	caPath := filepath.Join(dir, "ca.pem")
	caKeyPath := filepath.Join(dir, "ca-key.pem")
	if _, err := services.IssueMQTTTLS(services.MQTTTLSIssue{
		CertPath: certPath, KeyPath: keyPath, CAPath: caPath, CAKeyPath: caKeyPath,
		Names: []string{"old.example.com"}, NewCA: true,
	}); err != nil {
		t.Fatal(err)
	}
	e.plat.Cfg.MQTT.TLSCert = certPath
	e.plat.Cfg.MQTT.TLSKey = keyPath
	e.plat.Cfg.MQTT.TLSCA = caPath
	e.plat.Cfg.Platform.BrokerHostPublic = "iot-mqtt.example.com"

	const name = "iot-mqtt.example.com"
	const regen = "/api/v1/mqtt/tls/regenerate"

	before := downloadCA(t, e, http.StatusOK)
	checkDownloadedCA(t, before, certPath, "old.example.com")

	e.expect(e.do(http.MethodPost, regen, "root", map[string]any{}), http.StatusOK, "same-CA reissue")
	sameCA := downloadCA(t, e, http.StatusOK)
	if !bytes.Equal(before, sameCA) {
		t.Fatal("same-CA reissue must keep serving the same ca.pem")
	}
	checkDownloadedCA(t, sameCA, certPath, name)

	e.expect(e.do(http.MethodPost, regen, "root", map[string]any{"new_ca": true}), http.StatusOK, "new CA")
	newCA := downloadCA(t, e, http.StatusOK)
	if bytes.Equal(sameCA, newCA) {
		t.Fatal("new CA must be served after rotation")
	}
	checkDownloadedCA(t, newCA, certPath, name)

	e.plat.Cfg.MQTT.TLSCA = ""
	downloadCA(t, e, http.StatusNotFound)
}
