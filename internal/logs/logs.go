// Package logs builds one slog logger per component. Every record goes to
// stdout. When a log directory is configured, a record is also appended to
// <dir>/<component>.log (web.log, mqtt.log, platform.log). A file is rotated
// when it would exceed MaxBytes: <component>.log.1 is the newest backup and
// MaxBackups is the number kept.
package logs

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

// Component names. They are used as the "component" attribute and as the
// log file base name.
const (
	Platform = "platform" // everything that is not web or MQTT
	Web      = "web"      // HTTP access log, setup wizard
	MQTT     = "mqtt"     // broker and its client hooks
)

// Defaults for rotation: 50 MiB per file, 5 backups (about 300 MiB per component).
const (
	DefaultMaxBytes   int64 = 50 << 20
	DefaultMaxBackups       = 5
)

// Options configures the loggers.
type Options struct {
	// Dir holds the log files. Empty means stdout only.
	Dir   string
	Level slog.Leveler
	JSON  bool
	// MaxBytes and MaxBackups default to DefaultMaxBytes and DefaultMaxBackups
	// when zero.
	MaxBytes   int64
	MaxBackups int
	// Stdout defaults to os.Stdout. Tests can pass a buffer.
	Stdout io.Writer
}

// Set holds the loggers. Close releases the log files.
type Set struct {
	Platform *slog.Logger
	Web      *slog.Logger
	MQTT     *slog.Logger

	files []io.Closer
}

// New creates the three component loggers. On error, files that were already
// opened are closed.
func New(opts Options) (*Set, error) {
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = DefaultMaxBytes
	}
	switch {
	case opts.MaxBackups == 0:
		opts.MaxBackups = DefaultMaxBackups
	case opts.MaxBackups < 0:
		opts.MaxBackups = 0 // keep no backups: the file is truncated on rotation
	}
	if opts.Dir != "" {
		if err := os.MkdirAll(opts.Dir, 0o750); err != nil {
			return nil, fmt.Errorf("create log directory %s: %w", opts.Dir, err)
		}
	}

	s := &Set{}
	var err error
	if s.Platform, err = s.build(opts, Platform); err != nil {
		s.Close()
		return nil, err
	}
	if s.Web, err = s.build(opts, Web); err != nil {
		s.Close()
		return nil, err
	}
	if s.MQTT, err = s.build(opts, MQTT); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the log files. It is safe to call on a nil Set.
func (s *Set) Close() {
	if s == nil {
		return
	}
	for _, f := range s.files {
		_ = f.Close()
	}
	s.files = nil
}

func (s *Set) build(opts Options, component string) (*slog.Logger, error) {
	var w io.Writer = opts.Stdout
	if opts.Dir != "" {
		f, err := openRotatingFile(filepath.Join(opts.Dir, component+".log"), opts.MaxBytes, opts.MaxBackups)
		if err != nil {
			return nil, err
		}
		s.files = append(s.files, f)
		w = io.MultiWriter(opts.Stdout, f)
	}
	hopts := &slog.HandlerOptions{Level: opts.Level}
	var h slog.Handler
	if opts.JSON {
		h = slog.NewJSONHandler(w, hopts)
	} else {
		h = slog.NewTextHandler(w, hopts)
	}
	return slog.New(h).With("component", component), nil
}
