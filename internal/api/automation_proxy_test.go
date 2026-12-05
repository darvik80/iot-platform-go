package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEditorCookieRoundTrip(t *testing.T) {
	exp := time.Unix(2_000_000_000, 0)
	value := editorCookieValue("secret", 7, exp)
	id, ok := editorCookieAccount("secret", value, exp.Add(-time.Second))
	if !ok || id != 7 {
		t.Fatalf("account %d ok=%v", id, ok)
	}
	if _, ok := editorCookieAccount("secret", value, exp); ok {
		t.Fatal("expired cookie accepted")
	}
	if _, ok := editorCookieAccount("other", value, exp.Add(-time.Second)); ok {
		t.Fatal("wrong secret accepted")
	}
}

func TestEditorProxyRequiresCookie(t *testing.T) {
	var seen string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.Path
		w.Header().Set("X-Frame-Options", "DENY")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("editor"))
	}))
	t.Cleanup(backend.Close)

	handler := editorProxy(backend.URL, "secret")
	req := httptest.NewRequest(http.MethodGet, "/automation/ui/red/red.min.js", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing cookie: %d", rec.Code)
	}

	req.AddCookie(&http.Cookie{Name: editorCookieName, Value: editorCookieValue("secret", 4, time.Now().Add(time.Hour))})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "editor" || seen != "/automation/ui/red/red.min.js" {
		t.Fatalf("proxied %d %q path %s", rec.Code, rec.Body.String(), seen)
	}
	if rec.Header().Get("X-Frame-Options") != "SAMEORIGIN" || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "frame-ancestors 'self'") {
		t.Fatalf("frame headers: %#v", rec.Header())
	}
}
