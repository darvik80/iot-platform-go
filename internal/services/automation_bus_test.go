package services

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"cogitor-iot-platform/internal/config"
)

func TestEnsureAutomationBus(t *testing.T) {
	p := newTestPlatform(t, config.Config{})
	if p.EnsureAutomationBus("", ":1883") != nil {
		t.Fatal("empty path should be a no-op")
	}

	path := filepath.Join(t.TempDir(), "automation.env")
	if err := p.EnsureAutomationBus(path, ":1883"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	first := readAutomationEnv(t, path)
	if first["IOT_MQTT_USER"] != "extplg_default_nodered" {
		t.Fatalf("user %q", first["IOT_MQTT_USER"])
	}
	if first["IOT_MQTT_PASS"] == "" || first["ACCOUNT_SLUG"] != "default" {
		t.Fatalf("env = %#v", first)
	}
	if first["MQTT_BROKER_HOST"] != "127.0.0.1" || first["MQTT_BROKER_PORT"] != "1883" {
		t.Fatalf("broker = %s:%s", first["MQTT_BROKER_HOST"], first["MQTT_BROKER_PORT"])
	}
	if first["NODERED_CREDENTIAL_SECRET"] == "" {
		t.Fatal("credential secret was not generated")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o", info.Mode().Perm())
	}

	if err := p.EnsureAutomationBus(path, "127.0.0.1:1884"); err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	second := readAutomationEnv(t, path)
	if second["IOT_MQTT_PASS"] != first["IOT_MQTT_PASS"] {
		t.Fatal("password was rotated while the file was complete")
	}
	if second["MQTT_BROKER_PORT"] != "1883" {
		t.Fatal("existing file was rewritten")
	}

	delete(second, "IOT_MQTT_PASS")
	if err := writeEnvFile(path, second); err != nil {
		t.Fatal(err)
	}
	if err := p.EnsureAutomationBus(path, "127.0.0.1:1884"); err != nil {
		t.Fatalf("reissue: %v", err)
	}
	third := readAutomationEnv(t, path)
	if third["IOT_MQTT_PASS"] == "" || third["IOT_MQTT_PASS"] == first["IOT_MQTT_PASS"] {
		t.Fatal("expected a new password")
	}
	if third["MQTT_BROKER_PORT"] != "1884" {
		t.Fatalf("port %q", third["MQTT_BROKER_PORT"])
	}
	if third["NODERED_CREDENTIAL_SECRET"] != first["NODERED_CREDENTIAL_SECRET"] {
		t.Fatal("credential secret was replaced")
	}
	if _, ok := p.ExternalPlugins.ValidateMQTTCreds(third["IOT_MQTT_USER"], third["IOT_MQTT_PASS"]); !ok {
		t.Fatal("reissued password does not match the plugin")
	}
}

func readAutomationEnv(t *testing.T, path string) map[string]string {
	t.Helper()
	env, err := readEnvFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "IOT_MQTT_PASS=") {
		t.Fatalf("file missing password line:\n%s", raw)
	}
	return env
}
