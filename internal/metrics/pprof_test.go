package metrics

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// pprof answers goroutine and heap dumps, so it must stay behind the operator's
// explicit METRICS_PPROF switch, while /metrics keeps working either way.
func TestListenerHandlerPProfIsOptIn(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, tc := range []struct {
		name    string
		enabled bool
		want    int
	}{
		{"disabled by default", false, http.StatusNotFound},
		{"enabled when configured", true, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := listenerHandler(log, tc.enabled)

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/pprof/goroutine?debug=1", nil))
			if rec.Code != tc.want {
				t.Errorf("pprof status = %d, want %d", rec.Code, tc.want)
			}
			if tc.enabled && !strings.Contains(rec.Body.String(), "goroutine profile") {
				t.Errorf("pprof body = %.80q, want a goroutine profile", rec.Body.String())
			}

			scrape := httptest.NewRecorder()
			h.ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/metrics", nil))
			if scrape.Code != http.StatusOK || !strings.Contains(scrape.Body.String(), "go_goroutines") {
				t.Errorf("scrape status = %d, body missing go_goroutines", scrape.Code)
			}
		})
	}
}
