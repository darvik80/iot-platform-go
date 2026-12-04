package services

import (
	"crypto/x509"
	"encoding/pem"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func readLeafAndCA(t *testing.T, res *MQTTTLSResult) (*x509.Certificate, *x509.Certificate) {
	t.Helper()
	parse := func(path string) *x509.Certificate {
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
	return parse(res.CertPath), parse(res.CAPath)
}

func TestGenerateMQTTTLSCoversBrokerHost(t *testing.T) {
	svc := NewSetupService(slog.New(slog.NewTextHandler(io.Discard, nil)))
	// Relative dir: validateCertDir accepts only the default dir or a relative path.
	dir := filepath.Join("mqtt-tls-test-out")
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	res, err := svc.GenerateMQTTTLS([]string{
		"mqtts://IOT-MQTT.cogitor.dev:8883/",
		"iot.cogitor.dev",
		"iot-mqtt.cogitor.dev",
	}, dir)
	if err != nil {
		t.Fatal(err)
	}
	leaf, ca := readLeafAndCA(t, res)
	fi, err := os.Stat(res.CAKey)
	if err != nil {
		t.Fatalf("CA key not written: %v", err)
	}
	// Windows does not store Unix permission bits, so the mode is checked elsewhere only.
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("CA key mode = %v, want 0600", fi.Mode().Perm())
	}

	if leaf.Subject.CommonName != "iot-mqtt.cogitor.dev" {
		t.Fatalf("CN = %q, want the first requested name", leaf.Subject.CommonName)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	for _, name := range []string{"iot-mqtt.cogitor.dev", "iot.cogitor.dev", "localhost", "127.0.0.1"} {
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: name, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
			t.Errorf("certificate does not verify for %s: %v", name, err)
		}
	}
	if err := leaf.VerifyHostname("other.cogitor.dev"); err == nil {
		t.Error("certificate must not match an unrequested name")
	}
}

func TestGenerateMQTTTLSDefaultsToLocalhost(t *testing.T) {
	svc := NewSetupService(slog.New(slog.NewTextHandler(io.Discard, nil)))
	dir := filepath.Join("mqtt-tls-test-default")
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	res, err := svc.GenerateMQTTTLS(nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := readLeafAndCA(t, res)
	if leaf.Subject.CommonName != "localhost" {
		t.Fatalf("CN = %q, want localhost", leaf.Subject.CommonName)
	}
}

func TestMQTTCertNamesRejectsInvalidHosts(t *testing.T) {
	if _, err := mqttCertNames([]string{"bad name!"}); err == nil {
		t.Fatal("expected an error for a name with spaces")
	}
	if _, err := mqttCertNames([]string{"-leading-dash.example"}); err == nil {
		t.Fatal("expected an error for a label starting with a dash")
	}
	names, err := mqttCertNames([]string{" ", "", "Example.com", "example.com:1883"})
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != "example.com" {
		t.Fatalf("names = %v, want [example.com]", names)
	}
}
