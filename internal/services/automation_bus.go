package services

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"strings"
)

const automationPluginID = "nodered"

// EnsureAutomationBus creates the external plugin the packaged editor uses and
// writes its MQTT credentials to path. An empty path does nothing. A file that
// already contains IOT_MQTT_USER and IOT_MQTT_PASS is left as-is. Delete
// IOT_MQTT_PASS to issue a new password on the next start.
func (p *Platform) EnsureAutomationBus(path, mqttAddr string) error {
	path = strings.TrimSpace(path)
	if path == "" || p == nil || p.ExternalPlugins == nil {
		return nil
	}
	env, err := readEnvFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if env["IOT_MQTT_USER"] != "" && env["IOT_MQTT_PASS"] != "" {
		return nil
	}

	p.ExternalPlugins.Start(context.Background())

	var accountID int64
	var slug string
	err = p.DB.QueryRow(`SELECT id, slug FROM accounts WHERE status='active' ORDER BY id LIMIT 1`).Scan(&accountID, &slug)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	slug = strings.TrimSpace(slug)
	if accountID <= 0 || slug == "" {
		return nil
	}

	user, pass, err := p.automationPluginCreds(accountID, slug)
	if err != nil {
		return err
	}
	if env["NODERED_CREDENTIAL_SECRET"] == "" {
		secret, err := randomHex(32)
		if err != nil {
			return err
		}
		env["NODERED_CREDENTIAL_SECRET"] = secret
	}
	env["MQTT_BROKER_HOST"] = "127.0.0.1"
	env["MQTT_BROKER_PORT"] = mqttListenPort(mqttAddr)
	env["ACCOUNT_SLUG"] = slug
	env["IOT_MQTT_USER"] = user
	env["IOT_MQTT_PASS"] = pass
	if err := writeEnvFile(path, env); err != nil {
		return err
	}
	if p.Log != nil {
		p.Log.Info("automation credentials written", "path", path, "account", slug, "mqtt_user", user)
	}
	return nil
}

func (p *Platform) automationPluginCreds(accountID int64, slug string) (string, string, error) {
	if existing, ok := p.ExternalPlugins.GetPlugin(automationPluginID); ok {
		if existing.AccountID != accountID {
			return "", "", fmt.Errorf("automation plugin belongs to another account")
		}
		pass, err := p.ExternalPlugins.RegenerateMQTTPassword(automationPluginID)
		if err != nil {
			return "", "", err
		}
		return existing.MQTTUser, pass, nil
	}
	plugin, pass, err := p.ExternalPlugins.Register(RegisterExternalPluginInput{
		ID:          automationPluginID,
		AccountID:   accountID,
		AccountSlug: slug,
		Name:        "Automation",
		Description: "Node-RED editor shipped with the platform package",
	})
	if err != nil {
		return "", "", err
	}
	return plugin.MQTTUser, pass, nil
}

func mqttListenPort(addr string) string {
	_, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil || port == "" {
		return "1883"
	}
	return port
}

func readEnvFile(path string) (map[string]string, error) {
	out := map[string]string{}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out, err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		out[key] = strings.TrimSpace(val)
	}
	return out, nil
}

func writeEnvFile(path string, env map[string]string) error {
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# Written by iot-platform for the packaged automation editor.\n")
	b.WriteString("# Delete IOT_MQTT_PASS to issue a new bus password on the next start.\n")
	for _, key := range keys {
		fmt.Fprintf(&b, "%s=%s\n", key, env[key])
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
