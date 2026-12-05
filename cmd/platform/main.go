package main

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"cogitor-iot-platform/internal/api"
	coapserver "cogitor-iot-platform/internal/coap"
	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/db"
	"cogitor-iot-platform/internal/logs"
	"cogitor-iot-platform/internal/metrics"
	mqttbroker "cogitor-iot-platform/internal/mqtt"
	"cogitor-iot-platform/internal/services"
	"cogitor-iot-platform/internal/webui"
	"cogitor-iot-platform/internal/ws"
)

// Build-time injection via -ldflags.
var (
	Version = "dev"
	Commit  = "unknown"
)

func main() {
	cfg, ls := initConfig()
	defer ls.Close()

	database, plat, setupService := initDatabase(cfg, ls)
	defer database.Close()

	startPlatform(cfg, ls, database, plat, setupService)
}

// initConfig loads YAML configs, builds Config and creates the component loggers.
func initConfig() (config.Config, *logs.Set) {
	loaded, errs := config.LoadFiles(false)
	cfg := config.Load()

	ls, err := logs.New(logs.Options{
		Dir:   cfg.LogDir,
		Level: cfg.SlogLevel(),
		JSON:  cfg.LogFormat == "json",
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "logging setup failed:", err)
		os.Exit(1)
	}
	log := ls.Platform
	slog.SetDefault(log)

	for _, err := range errs {
		log.Error("config file ignored", "err", err)
	}

	log.Info("config sources",
		"files", configSources(loaded),
		"db_driver", cfg.Database.Driver,
		"db_dsn", config.RedactDSN(cfg.Database.DSN),
		"http_addr", cfg.HTTP.Addr,
		"metrics_addr", cfg.Metrics.Addr,
		"mqtt_addr", cfg.MQTT.Addr,
		"data_dir", cfg.DataDir,
		"log_dir", cfg.LogDir,
		"email_mode", cfg.Email.EffectiveMode(),
		"smtp_host", cfg.Email.SMTPHost,
		"version", Version,
		"commit", Commit,
	)
	if cfg.GoogleEnabled() {
		log.Info("google oauth enabled", "redirect", cfg.GoogleCallbackURL())
	} else {
		log.Info("google oauth disabled — configure via setup wizard or config.yml")
	}
	return cfg, ls
}

// initDatabase opens the database or runs the setup wizard if needed.
// Returns the database, platform service, and optionally the setup service.
func initDatabase(cfg config.Config, ls *logs.Set) (*db.DB, *services.Platform, *services.SetupService) {
	log := ls.Platform
	if cfg.Database.Driver != "" && cfg.Database.DSN != "" {
		database, err := db.Open(cfg.Database.Driver, cfg.Database.DSN)
		if err != nil {
			log.Error("database open failed", "driver", cfg.Database.Driver, "err", err)
			os.Exit(1)
		}

		if dbIsEmpty(database) {
			database.Close()
			log.Info("empty database detected, enabling setup wizard")
			return runSetupWizard(cfg, ls)
		}

		ensureJWTSecret(database, &cfg, log)
		plat := services.New(database, cfg, log)
		if err := plat.EnsureAdmin(); err != nil {
			log.Error("ensure admin failed", "err", err)
			os.Exit(1)
		}
		return database, plat, nil
	}

	log.Info("no database configured, enabling setup wizard")
	return runSetupWizard(cfg, ls)
}

// dbIsEmpty returns true if the database has no users and no accounts.
func dbIsEmpty(database *db.DB) bool {
	var userCount, accountCount int
	if err := database.QueryRow(`SELECT COUNT(1) FROM users`).Scan(&userCount); err != nil {
		userCount = 0
	}
	if err := database.QueryRow(`SELECT COUNT(1) FROM accounts`).Scan(&accountCount); err != nil {
		accountCount = 0
	}
	return userCount == 0 && accountCount == 0
}

// runSetupWizard starts the setup-only HTTP server, waits for completion,
// reloads config and opens the database configured by the wizard.
func runSetupWizard(cfg config.Config, ls *logs.Set) (*db.DB, *services.Platform, *services.SetupService) {
	log := ls.Platform
	setupService := services.NewSetupService(log)
	srv, httpServer := startSetupHTTP(cfg, setupService, ls)

	waitForSetup(setupService)
	_ = httpServer.Shutdown(context.Background())

	// Reload config (wizard wrote config.yml) — force override any existing env vars
	loaded, errs := config.LoadFiles(true)
	for _, err := range errs {
		log.Error("config file ignored", "err", err)
	}
	cfg = config.Load()
	if cfg.HTTP.Addr == "" {
		cfg.HTTP.Addr = ":8080"
	}
	if cfg.MQTT.Addr == "" {
		cfg.MQTT.Addr = ":1883"
	}

	log.Info("config reloaded after setup",
		"files", configSources(loaded),
		"db_driver", cfg.Database.Driver,
		"db_dsn", config.RedactDSN(cfg.Database.DSN),
		"email_mode", cfg.Email.EffectiveMode(),
		"smtp_host", cfg.Email.SMTPHost,
	)

	database, err := db.Open(cfg.Database.Driver, cfg.Database.DSN)
	if err != nil {
		log.Error("database open failed after setup", "err", err)
		os.Exit(1)
	}
	ensureJWTSecret(database, &cfg, log)
	plat := services.New(database, cfg, log)
	_ = srv // setup server already shut down
	return database, plat, setupService
}

// ensureJWTSecret refuses to sign tokens with the publicly known dev secret.
func ensureJWTSecret(database *db.DB, cfg *config.Config, log *slog.Logger) {
	if config.DevJWTSecretConfigured() {
		log.Error("JWT_SECRET is set to the public development value; refusing to start. Unset it (a secret is then generated and stored) or set a strong secret")
		os.Exit(1)
	}
	src, err := services.EnsureJWTSecret(database, cfg)
	if err != nil {
		log.Error("jwt secret unavailable", "err", err)
		os.Exit(1)
	}
	switch src {
	case "settings":
		log.Warn("JWT_SECRET not configured — using the secret stored by the setup wizard in the database")
	case "generated":
		log.Warn("JWT_SECRET not configured — generated a random secret and stored it in the database; set JWT_SECRET to manage it explicitly")
	}
}

// startSetupHTTP creates and starts the setup-only HTTP server.
func startSetupHTTP(cfg config.Config, setupService *services.SetupService, ls *logs.Set) (*api.Server, *http.Server) {
	log := ls.Platform
	var spa fs.FS
	if embedded, err := webui.FS(); err == nil {
		spa = embedded
	} else if disk := os.DirFS(filepath.Clean("web/dist")); fileExists("web/dist/index.html") {
		spa = disk
	}

	srv := &api.Server{Setup: setupService, SpaFS: spa, Log: ls.Web}
	httpServer := &http.Server{Addr: cfg.HTTP.Addr, Handler: srv.Router()}

	log.Info("setup wizard listening", "addr", cfg.HTTP.Addr)
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("http server failed", "err", err)
			os.Exit(1)
		}
	}()
	return srv, httpServer
}

// waitForSetup polls the setup service until it reports completion.
func waitForSetup(s *services.SetupService) {
	for {
		time.Sleep(1 * time.Second)
		if s.Completed() {
			break
		}
	}
}

// startPlatform boots the MQTT broker, plugins, retention loop and HTTP server,
// then blocks until a shutdown signal is received.
func startPlatform(cfg config.Config, ls *logs.Set, database *db.DB, plat *services.Platform, setupService *services.SetupService) {
	log := ls.Platform
	_ = plat.ReloadDeviceMaps()

	metrics.SetBuildInfo(Version, Commit)
	metrics.RegisterDB(database.Raw)
	metrics.RegisterDomain(database, log)
	metricsServer := metrics.Start(cfg.Metrics.Addr, log)

	hub := ws.NewHub()
	plat.SetHub(hub)

	brk := mqttbroker.New(cfg, plat, ls.MQTT)
	plat.SetPublisher(brk)
	plat.SetMQTTSession(brk)
	if err := brk.Start(); err != nil {
		log.Error("mqtt broker failed", "addr", cfg.MQTT.Addr, "err", err)
		os.Exit(1)
	}

	var coapSrv *coapserver.Server
	if cfg.CoAP.Enabled {
		coapSrv = coapserver.New(cfg.CoAP, plat, log)
		plat.CoAP = coapSrv
		if err := coapSrv.Start(context.Background()); err != nil {
			log.Error("coap server failed", "addr", cfg.CoAP.Addr, "dtls_addr", cfg.CoAP.DTLSAddr, "err", err)
			os.Exit(1)
		}
	}
	metrics.SetMQTTClientProvider(func() map[string]int {
		out := map[string]int{}
		for _, c := range brk.Status().Clients {
			out[c.Kind]++
		}
		return out
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go plat.RetentionLoop(ctx)
	monitoringDone := make(chan struct{})
	go func() {
		defer close(monitoringDone)
		plat.MonitoringLoop(ctx)
	}()
	plat.StartPlugins(ctx)
	if err := plat.EnsureAutomationBus(cfg.Automation.EnvFile, cfg.MQTT.Addr); err != nil {
		log.Error("automation credentials", "err", err)
	}

	var spa fs.FS
	if embedded, err := webui.FS(); err == nil {
		spa = embedded
		log.Info("serving embedded dashboard")
	} else if disk := os.DirFS(filepath.Clean("web/dist")); fileExists("web/dist/index.html") {
		spa = disk
		log.Info("serving dashboard from web/dist")
	}

	if u, err := url.Parse(cfg.Platform.PublicBaseURL); err == nil && u.Host != "" {
		hub.AllowedHosts = append(hub.AllowedHosts, u.Host)
	}
	srv := &api.Server{Plat: plat, Hub: hub, SpaFS: spa, Setup: setupService, Version: Version, Commit: Commit, Log: ls.Web}
	httpServer := &http.Server{
		Addr:         cfg.HTTP.Addr,
		Handler:      srv.Router(),
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		log.Info("platform listening",
			"addr", cfg.HTTP.Addr,
			"mqtt", cfg.MQTT.Addr,
			"public", cfg.Platform.PublicBaseURL,
			"name", cfg.Platform.Name,
			"tz", cfg.TimezoneOrUTC(),
			"log", cfg.LogLevel,
		)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("http server failed", "err", err)
			os.Exit(1)
		}
	}()

	waitForShutdown()
	log.Info("shutting down...")
	shutdownCtx, c2 := context.WithTimeout(context.Background(), 10*time.Second)
	defer c2()

	// Stop background workers
	cancel()

	// Shutdown HTTP server (stops accepting new requests, waits for in-flight)
	_ = httpServer.Shutdown(shutdownCtx)
	_ = metricsServer.Shutdown(shutdownCtx)

	// Close MQTT broker and CoAP server
	if coapSrv != nil {
		coapSrv.Close()
	}
	brk.Close()
	select {
	case <-monitoringDone:
	case <-shutdownCtx.Done():
		log.Warn("monitoring shutdown timed out")
	}

	log.Info("shutdown complete")
}

// waitForShutdown blocks until SIGINT or SIGTERM is received.
func waitForShutdown() {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
}

// configSources renders the loaded config files for the startup log.
func configSources(loaded []string) string {
	if len(loaded) == 0 {
		return "none (env only; looked for " + strings.Join(config.Files, ", ") + ")"
	}
	return strings.Join(loaded, ", ")
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
