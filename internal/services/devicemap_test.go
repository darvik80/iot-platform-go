package services

import (
	"testing"

	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/protocol"
)

// The per-device refresh must keep the broker lookup in step with create,
// disable, enable and delete, without a full reload.
func TestRefreshDeviceMapFollowsLifecycle(t *testing.T) {
	p := newTestPlatform(t, config.Config{})
	prod, err := p.CreateProduct(1, ProductInput{ProductID: "esp", Name: "ESP"})
	if err != nil {
		t.Fatal(err)
	}
	dev, _, err := p.CreateDevice(1, DeviceInput{ProductID: prod.ProductID, DeviceID: "dev1", Name: "Dev 1", TopicStyle: protocol.StyleFull})
	if err != nil {
		t.Fatal(err)
	}
	usernames := protocol.DialectFor(dev.TopicStyle).Usernames(dev)
	if len(usernames) == 0 {
		t.Fatal("dialect returned no usernames")
	}
	u := usernames[0]
	if p.ResolveByClientID(u) == nil {
		t.Fatalf("created device %q not resolvable", u)
	}

	if err := p.SetDeviceEnabled(dev.ID, false); err != nil {
		t.Fatal(err)
	}
	if p.ResolveByClientID(u) != nil {
		t.Error("disabled device still resolvable")
	}

	if err := p.SetDeviceEnabled(dev.ID, true); err != nil {
		t.Fatal(err)
	}
	if p.ResolveByClientID(u) == nil {
		t.Error("re-enabled device not resolvable")
	}

	if err := p.DeleteDevice(dev.ID); err != nil {
		t.Fatal(err)
	}
	if p.ResolveByClientID(u) != nil {
		t.Error("deleted device still resolvable")
	}
}
