package metrics

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"time"
)

// Start launches the scrape listener in the background. The caller owns
// shutdown; a failed bind is logged and retried by systemd/docker restart.
func Start(addr string, log *slog.Logger, withPProf bool) *http.Server {
	srv := &http.Server{
		Addr:              addr,
		Handler:           listenerHandler(log, withPProf),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		log.Info("metrics listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("metrics listener failed", "addr", addr, "err", err)
		}
	}()
	return srv
}

// listenerHandler is the scrape endpoint, optionally with the Go runtime profiler.
// pprof stays opt-in: the metrics port is frequently reachable beyond loopback, and
// a goroutine dump is not something to hand to a scanner.
func listenerHandler(log *slog.Logger, withPProf bool) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/metrics", Handler())
	if !withPProf {
		return mux
	}
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	log.Info("pprof enabled", "path", "/debug/pprof/")
	return mux
}
