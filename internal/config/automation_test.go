package config

import "testing"

func TestAutomationUpstream(t *testing.T) {
	t.Setenv("NODERED_UPSTREAM", "http://nodered:1880/")
	t.Setenv("AUTOMATION_ENV_FILE", "/opt/iot-platform/etc/automation.env")
	cfg := Load().Automation
	if cfg.Upstream != "http://nodered:1880" {
		t.Fatalf("upstream %q", cfg.Upstream)
	}
	if cfg.EnvFile != "/opt/iot-platform/etc/automation.env" {
		t.Fatalf("env file %q", cfg.EnvFile)
	}
}
