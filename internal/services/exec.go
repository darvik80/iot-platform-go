package services

import (
	"log/slog"
	"strings"
)

// execBestEffort runs a write whose failure must not fail the caller (for
// example a last-seen update on the ingest path). The error is logged with a
// short statement prefix instead of being silently dropped, so a locked
// database or a broken schema shows up in the logs.
func (p *Platform) execBestEffort(query string, args ...any) {
	if _, err := p.DB.Exec(query, args...); err != nil {
		p.logger().Error("best-effort write failed",
			"stmt", statementPrefix(query), "err", err)
	}
}

func (p *Platform) logger() *slog.Logger {
	if p.Log != nil {
		return p.Log
	}
	return slog.Default()
}

// statementPrefix returns the first words of a SQL statement for log lines,
// collapsing whitespace so multi-line statements stay on one line.
func statementPrefix(query string) string {
	s := strings.Join(strings.Fields(query), " ")
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}
