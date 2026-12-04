package services

import (
	"encoding/hex"
	"testing"

	"cogitor-iot-platform/internal/auth"
	"cogitor-iot-platform/internal/config"
)

func dtlsTestPlatform(t *testing.T) *Platform {
	t.Helper()
	return newTestPlatform(t, config.Config{
		Platform: config.PlatformConfig{BrokerHostPublic: "192.168.1.100"},
		CoAP:     config.CoAPConfig{Enabled: true, DTLSAddr: ":5684"},
	})
}

func TestDTLSPSKIssuedOnCreateAndRotated(t *testing.T) {
	p := dtlsTestPlatform(t)
	if _, err := p.CreateProduct(1, ProductInput{ProductID: "embed", Name: "Embed"}); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}

	dev, creds, err := p.CreateDevice(1, DeviceInput{ProductID: "embed", DeviceID: "esp-1", DTLSPSK: true})
	if err != nil {
		t.Fatalf("CreateDevice: %v", err)
	}
	if creds.DTLS == nil || len(creds.DTLS.PSK) != 64 {
		t.Fatalf("dtls psk missing from credentials: %+v", creds.DTLS)
	}
	if _, err := hex.DecodeString(creds.DTLS.PSK); err != nil {
		t.Fatalf("dtls psk is not hex: %v", err)
	}
	if creds.DTLS.PSK == auth.HashToken(creds.AccessToken) {
		t.Fatal("separate dtls psk must not equal the token-derived key")
	}
	stored, err := p.GetDevice(dev.ID)
	if err != nil {
		t.Fatalf("GetDevice: %v", err)
	}
	if !stored.DTLSPSKEnabled || stored.DTLSPSK != creds.DTLS.PSK {
		t.Fatalf("stored psk mismatch: enabled=%v", stored.DTLSPSKEnabled)
	}

	rotated, err := p.RotateDeviceToken(dev.ID)
	if err != nil {
		t.Fatalf("RotateDeviceToken: %v", err)
	}
	if rotated.DTLS == nil || rotated.DTLS.PSK == creds.DTLS.PSK {
		t.Fatal("rotate must issue a new dtls psk")
	}
	after, _ := p.GetDevice(dev.ID)
	if after.DTLSPSK != rotated.DTLS.PSK {
		t.Fatal("rotated psk must be the stored one")
	}
}

func TestDTLSPSKDefaultsToLegacyTokenKey(t *testing.T) {
	p := dtlsTestPlatform(t)
	if _, err := p.CreateProduct(1, ProductInput{ProductID: "stm", Name: "STM"}); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	dev, creds, err := p.CreateDevice(1, DeviceInput{ProductID: "stm", DeviceID: "stm-1"})
	if err != nil {
		t.Fatalf("CreateDevice: %v", err)
	}
	if creds.DTLS == nil || creds.DTLS.PSK != auth.HashToken(creds.AccessToken) {
		t.Fatal("device without dtls_psk must keep the token-derived key (STM32 firmware)")
	}
	stored, _ := p.GetDevice(dev.ID)
	if stored.DTLSPSKEnabled || stored.DTLSPSK != "" {
		t.Fatal("no separate psk must be stored")
	}

	rotated, err := p.RotateDeviceToken(dev.ID)
	if err != nil {
		t.Fatalf("RotateDeviceToken: %v", err)
	}
	if rotated.DTLS.PSK != auth.HashToken(rotated.AccessToken) {
		t.Fatal("rotate must keep the token-derived key for legacy devices")
	}
}
