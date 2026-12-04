package coap

import (
	"bytes"
	"encoding/hex"
	"testing"

	"cogitor-iot-platform/internal/models"
)

func TestPSKForDevicePrefersSeparateKey(t *testing.T) {
	const psk = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	key, err := pskForDevice(&models.Device{Enabled: true, DTLSPSK: psk, AlinkSecret: "alink", AccessTokenHash: "hash"})
	if err != nil {
		t.Fatalf("pskForDevice: %v", err)
	}
	want, _ := hex.DecodeString(psk)
	if !bytes.Equal(key, want) || len(key) != 32 {
		t.Fatalf("key = %x, want 32 decoded bytes of the dtls psk", key)
	}
}

func TestPSKForDeviceLegacyFallbacks(t *testing.T) {
	key, err := pskForDevice(&models.Device{Enabled: true, AlinkSecret: "alink", AccessTokenHash: "hash"})
	if err != nil || string(key) != "alink" {
		t.Fatalf("alink fallback: key=%q err=%v", key, err)
	}
	key, err = pskForDevice(&models.Device{Enabled: true, AccessTokenHash: "hash"})
	if err != nil || string(key) != "hash" {
		t.Fatalf("token hash fallback: key=%q err=%v", key, err)
	}
}

func TestPSKForDeviceRejectsUnknownAndInvalid(t *testing.T) {
	if _, err := pskForDevice(nil); err == nil {
		t.Fatal("unknown identity must be rejected")
	}
	if _, err := pskForDevice(&models.Device{Enabled: false, AccessTokenHash: "hash"}); err == nil {
		t.Fatal("disabled device must be rejected")
	}
	if _, err := pskForDevice(&models.Device{Enabled: true, DTLSPSK: "zz"}); err == nil {
		t.Fatal("malformed dtls psk must be rejected")
	}
	if _, err := pskForDevice(&models.Device{Enabled: true, DTLSPSK: "0011"}); err == nil {
		t.Fatal("dtls psk shorter than 32 bytes must be rejected")
	}
}
