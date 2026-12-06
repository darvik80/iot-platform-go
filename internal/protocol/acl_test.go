package protocol

import "testing"

func TestShortPublishAllowed(t *testing.T) {
	allowed := []string{
		"v1/me/s", "v1/me/t", "v1/me/e", "v1/me/a", "v1/me/a/req", "v1/me/l",
		"v1/me/r/res", "v1/me/r/creq", "v1/me/n/req", "v1/me/o/ver", "v1/me/o/q", "v1/me/o/p",
		"v1/t", // legacy form without "me" is still an uplink
	}
	for _, topic := range allowed {
		if !ShortPublishAllowed(topic) {
			t.Errorf("publish %q must be allowed", topic)
		}
	}
	denied := []string{
		"v1/me/a/upd", "v1/me/a/res", // attribute downlinks
		"v1/me/r/req", "v1/me/r/cres", // RPC downlinks
		"v1/me/n/res", "v1/me/o/upd", "v1/me/o/can", // NTP / OTA downlinks
		"v1/me/#", "v1/me/+", "v1/me/t/#", // wildcards
		"v1/me/unknown", "v1/me/t/extra", "v1/me", "v1/",
		"iot/v1/p/d/up/telemetry/data", // full uplink is handled by FullUpRoot, not here
	}
	for _, topic := range denied {
		if ShortPublishAllowed(topic) {
			t.Errorf("publish %q must be denied", topic)
		}
	}
}

func TestShortSubscribeAllowed(t *testing.T) {
	allowed := []string{
		"v1/me/a/upd", "v1/me/a/res", "v1/me/r/req", "v1/me/r/cres",
		"v1/me/n/res", "v1/me/o/upd", "v1/me/o/can",
		"v1/me/r/req/+", "v1/me/o/upd/#", // beneath a downlink root
	}
	for _, f := range allowed {
		if !ShortSubscribeAllowed(f) {
			t.Errorf("subscribe %q must be allowed", f)
		}
	}
	denied := []string{
		"v1/me/#", "v1/#", "v1/me/+", "v1/me/+/upd", // wildcards over the shared tree
		"v1/me/t", "v1/me/a", "v1/me/e", // other devices' uplinks
		"v1/me/", "$SYS/#", "#", "+",
	}
	for _, f := range denied {
		if ShortSubscribeAllowed(f) {
			t.Errorf("subscribe %q must be denied", f)
		}
	}
}
