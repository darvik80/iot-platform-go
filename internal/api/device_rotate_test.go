package api

import (
	"net/http"
	"testing"
)

// Rotation turns on a device's separate DTLS-PSK key (embed firmware) and stays scoped to the owner.
func TestRotateTokenEnablesDTLSPSK(t *testing.T) {
	e := newTestEnv(t)
	e.user("alice")
	e.user("bob")
	e.plat.Cfg.CoAP.Enabled = true
	e.plat.Cfg.CoAP.DTLSAddr = ":5684"
	dev := e.device("bob", "home", "esp")
	path := "/api/v1/devices/" + itoa(dev.ID) + "/token/rotate"

	e.expect(e.do(http.MethodPost, path, "alice", map[string]any{"dtls_psk": true}),
		http.StatusNotFound, "other account rotates")

	e.expect(e.do(http.MethodPost, path, "bob", map[string]any{}), http.StatusOK, "plain rotate")
	if d, _ := e.plat.GetDevice(dev.ID); d.DTLSPSKEnabled {
		t.Fatal("plain rotation must not enable the DTLS-PSK key")
	}

	rec := e.do(http.MethodPost, path, "bob", map[string]any{"dtls_psk": true})
	e.expect(rec, http.StatusOK, "rotate with dtls_psk")
	body := decode[map[string]any](t, rec)
	dtls, _ := body["dtls"].(map[string]any)
	psk, _ := dtls["psk"].(string)
	if len(psk) != 64 {
		t.Fatalf("response must carry a 64-hex DTLS-PSK, got %q", psk)
	}
	if d, _ := e.plat.GetDevice(dev.ID); !d.DTLSPSKEnabled || d.DTLSPSK != psk {
		t.Fatal("enabled key must be stored on the device and match the response")
	}
}
