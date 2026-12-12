package api

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

func TestAccessLogOmitsQueryTokensAndFirmwareSecret(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	h := middleware.RequestID(middleware.RequestLogger(accessLogFormatter{log: logger})(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }),
	))

	for _, target := range []string{
		"/api/v1/ws?token=eyJSECRET",
		"/ota/fw/s3cr3ttoken",
	} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, target, nil))
	}

	out := buf.String()
	for _, secret := range []string{"eyJSECRET", "s3cr3ttoken", "token="} {
		if strings.Contains(out, secret) {
			t.Errorf("access log leaked %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, "/ota/fw/***") {
		t.Errorf("firmware path not masked: %s", out)
	}
	if !strings.Contains(out, "/api/v1/ws") || !strings.Contains(out, "status=418") {
		t.Errorf("expected path and status in access log: %s", out)
	}
}

// A stalled database has to be readable from platform.log alone: requests past
// the threshold move to WARN so they survive a log level set above INFO.
func TestAccessLogEscalatesSlowRequests(t *testing.T) {
	for _, tc := range []struct {
		name       string
		slowMS     int64
		elapsed    time.Duration
		wantLevel  string
		wantPhrase string
	}{
		{"fast request stays info", 2000, 40 * time.Millisecond, "level=INFO", "msg=request"},
		{"slow request warns", 2000, 2500 * time.Millisecond, "level=WARN", `msg="slow request"`},
		{"threshold at exactly the latency warns", 2000, 2 * time.Second, "level=WARN", `msg="slow request"`},
		{"unset threshold never warns", 0, 60 * time.Second, "level=INFO", "msg=request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			f := accessLogFormatter{log: slog.New(slog.NewTextHandler(&buf, nil)), slowMS: tc.slowMS}
			req := httptest.NewRequest(http.MethodGet, "/api/v1/devices", nil)
			f.NewLogEntry(req).Write(http.StatusOK, 128, nil, tc.elapsed, nil)

			out := buf.String()
			if !strings.Contains(out, tc.wantLevel) || !strings.Contains(out, tc.wantPhrase) {
				t.Errorf("log=%q want %s %s", out, tc.wantLevel, tc.wantPhrase)
			}
			if !strings.Contains(out, fmt.Sprintf("ms=%d", tc.elapsed.Milliseconds())) {
				t.Errorf("log=%q missing latency ms=%d", out, tc.elapsed.Milliseconds())
			}
		})
	}
}
