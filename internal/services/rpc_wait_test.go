package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"cogitor-iot-platform/internal/config"
)

func TestRPCWaitTimeout(t *testing.T) {
	for _, tc := range []struct {
		name      string
		def       time.Duration
		max       time.Duration
		requested int
		want      time.Duration
	}{
		{"no request uses platform default", 30 * time.Second, 300 * time.Second, 0, 30 * time.Second},
		{"request under ceiling wins", 30 * time.Second, 300 * time.Second, 5000, 5 * time.Second},
		{"request above ceiling is clamped", 30 * time.Second, 300 * time.Second, 3600000, 300 * time.Second},
		{"negative request is ignored", 30 * time.Second, 300 * time.Second, -1000, 30 * time.Second},
		{"default above ceiling is clamped", 60 * time.Second, 10 * time.Second, 0, 10 * time.Second},
		{"zero ceiling disables clamping", 0, 0, 4000, 4 * time.Second},
		{"nothing configured falls back", 0, 0, 0, defaultRPCWaitTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &Platform{Cfg: config.Config{Platform: config.PlatformConfig{
				RPCDefaultTimeout: tc.def,
				RPCMaxTimeout:     tc.max,
			}}}
			if got := p.rpcWaitTimeout(tc.requested); got != tc.want {
				t.Errorf("rpcWaitTimeout(%d) = %v, want %v", tc.requested, got, tc.want)
			}
		})
	}
}

func TestInvokeRPCWaitClampedToMax(t *testing.T) {
	plat, d, _ := newIngestPlatform(t)
	plat.Cfg.Platform.RPCDefaultTimeout = 30 * time.Second
	plat.Cfg.Platform.RPCMaxTimeout = 250 * time.Millisecond

	start := time.Now()
	call, err := plat.InvokeRPC(context.Background(), d, RPCRequest{Method: "slow", TimeoutMS: 60000}, true)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("waited %v for a call capped at 250ms", elapsed)
	}
	if call.Status != "timeout" {
		t.Errorf("status=%q want timeout", call.Status)
	}
}

// An MCP or dashboard client that hangs up must not leave a goroutine parked on
// the device reply, and the waiter registry must not grow per abandoned call.
func TestInvokeRPCCancelledByCaller(t *testing.T) {
	plat, d, _ := newIngestPlatform(t)
	plat.Cfg.Platform.RPCDefaultTimeout = 30 * time.Second
	plat.Cfg.Platform.RPCMaxTimeout = time.Hour

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	_, err := plat.InvokeRPC(ctx, d, RPCRequest{Method: "long", TimeoutMS: 60000}, true)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v want context.Canceled", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("returned after %v, want prompt cancellation", elapsed)
	}

	plat.mu.Lock()
	waiters := len(plat.rpcWaiters)
	plat.mu.Unlock()
	if waiters != 0 {
		t.Errorf("rpcWaiters left with %d entries after cancellation", waiters)
	}

	rows, err := plat.ListRPC(d.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rpc_calls rows=%d want 1", len(rows))
	}
	// A late device reply can still close the row, so it is left pending rather
	// than being recorded as a timeout the device never caused.
	if rows[0].Status != "pending" {
		t.Errorf("status=%q want pending", rows[0].Status)
	}
}
