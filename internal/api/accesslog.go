package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

// accessLogFormatter writes one structured record per HTTP request to the web
// logger. It logs URL.Path rather than RequestURI, so query strings (the
// WebSocket ?token=) are not written to disk, and it masks the firmware
// download token in /ota/fw/{token}.
type accessLogFormatter struct {
	log *slog.Logger
}

func (f accessLogFormatter) NewLogEntry(r *http.Request) middleware.LogEntry {
	return &accessLogEntry{
		log:    f.log,
		method: r.Method,
		path:   redactPath(r.URL.Path),
		reqID:  middleware.GetReqID(r.Context()),
		ip:     accessClientIP(r),
	}
}

type accessLogEntry struct {
	log    *slog.Logger
	method string
	path   string
	reqID  string
	ip     string
}

func (e *accessLogEntry) Write(status, bytes int, _ http.Header, elapsed time.Duration, _ any) {
	e.log.Info("request",
		"method", e.method,
		"path", e.path,
		"status", status,
		"bytes", bytes,
		"ms", elapsed.Milliseconds(),
		"ip", e.ip,
		"req_id", e.reqID,
	)
}

func (e *accessLogEntry) Panic(v any, stack []byte) {
	e.log.Error("panic",
		"method", e.method,
		"path", e.path,
		"req_id", e.reqID,
		"panic", fmt.Sprint(v),
		"stack", string(stack),
	)
}

// redactPath hides the secret segment of firmware download URLs.
func redactPath(p string) string {
	if strings.HasPrefix(p, "/ota/fw/") {
		return "/ota/fw/***"
	}
	return p
}

func accessClientIP(r *http.Request) string {
	if ip := middleware.GetClientIP(r.Context()); ip != "" {
		return ip
	}
	return r.RemoteAddr
}
