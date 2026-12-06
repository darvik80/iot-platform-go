package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
