package coap

import (
	"testing"
	"time"
)

func TestStaleDevicesIgnoresObservers(t *testing.T) {
	now := time.Now()
	states := map[int64]*deviceState{
		1: {lastSeen: now.Add(-4 * time.Minute), observers: map[string]*observer{"v1/r/cmd": nil}},
		2: {lastSeen: now.Add(-10 * time.Second), observers: map[string]*observer{"v1/r/cmd": nil}},
	}
	stale := staleDevices(states, now.Add(-3*time.Minute))
	if len(stale) != 1 {
		t.Fatalf("stale = %d devices, want 1", len(stale))
	}
	if _, ok := states[1]; ok {
		t.Fatal("silent device with an observer must be dropped")
	}
	if _, ok := states[2]; !ok {
		t.Fatal("recently seen device must stay")
	}
}
