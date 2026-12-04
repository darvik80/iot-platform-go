package logs

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecordsGoToComponentFiles(t *testing.T) {
	dir := t.TempDir()
	var stdout bytes.Buffer
	s, err := New(Options{Dir: dir, Level: slog.LevelInfo, Stdout: &stdout})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	s.Web.Info("web line", "path", "/api/v1/devices")
	s.MQTT.Info("mqtt line")
	s.Platform.Info("platform line")

	for component, want := range map[string]string{
		Web:      "web line",
		MQTT:     "mqtt line",
		Platform: "platform line",
	} {
		data, err := os.ReadFile(filepath.Join(dir, component+".log"))
		if err != nil {
			t.Fatalf("%s: %v", component, err)
		}
		text := string(data)
		if !strings.Contains(text, want) {
			t.Errorf("%s file missing %q: %s", component, want, text)
		}
		if !strings.Contains(text, "component="+component) {
			t.Errorf("%s file missing component attr: %s", component, text)
		}
		for _, other := range []string{"web line", "mqtt line", "platform line"} {
			if other != want && strings.Contains(text, other) {
				t.Errorf("%s file contains foreign record %q", component, other)
			}
		}
	}

	out := stdout.String()
	for _, want := range []string{"web line", "mqtt line", "platform line"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q", want)
		}
	}
}

func TestStdoutOnlyWhenDirEmpty(t *testing.T) {
	var stdout bytes.Buffer
	s, err := New(Options{Level: slog.LevelInfo, Stdout: &stdout})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if len(s.files) != 0 {
		t.Fatalf("expected no files, got %d", len(s.files))
	}
	s.Web.Info("hello")
	if !strings.Contains(stdout.String(), "component=web") {
		t.Errorf("stdout missing web record: %s", stdout.String())
	}
}

func TestLevelFiltersRecords(t *testing.T) {
	dir := t.TempDir()
	s, err := New(Options{Dir: dir, Level: slog.LevelWarn, Stdout: &bytes.Buffer{}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.MQTT.Info("quiet")
	s.MQTT.Warn("loud")
	data, err := os.ReadFile(filepath.Join(dir, MQTT+".log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "quiet") || !strings.Contains(string(data), "loud") {
		t.Errorf("level filter failed: %s", data)
	}
}

func TestRotationKeepsNewestBackups(t *testing.T) {
	dir := t.TempDir()
	s, err := New(Options{Dir: dir, Level: slog.LevelInfo, MaxBytes: 400, MaxBackups: 2, Stdout: &bytes.Buffer{}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	for i := 0; i < 30; i++ {
		s.Web.Info("record", "seq", i)
	}

	base := filepath.Join(dir, Web+".log")
	for _, name := range []string{base, base + ".1", base + ".2"} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatalf("expected %s: %v", name, err)
		}
		if info.Size() > 400 {
			t.Errorf("%s is %d bytes, over the 400 byte limit", name, info.Size())
		}
	}
	if _, err := os.Stat(base + ".3"); !os.IsNotExist(err) {
		t.Errorf("backup .3 should not exist (MaxBackups=2), err=%v", err)
	}

	// The current file holds the newest records; the oldest were dropped.
	cur, _ := os.ReadFile(base)
	if !strings.Contains(string(cur), "seq=29") {
		t.Errorf("current file lacks the newest record: %s", cur)
	}
	oldest, _ := os.ReadFile(base + ".2")
	if strings.Contains(string(oldest), "seq=0 ") {
		t.Errorf("oldest record should have been rotated out of .2")
	}
}

func TestRotationRemovesFilesAfterLimit(t *testing.T) {
	dir := t.TempDir()
	s, err := New(Options{Dir: dir, Level: slog.LevelInfo, MaxBytes: 300, MaxBackups: 1, Stdout: &bytes.Buffer{}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i := 0; i < 20; i++ {
		s.MQTT.Info("record", "seq", i)
	}
	base := filepath.Join(dir, MQTT+".log")
	if _, err := os.Stat(base + ".2"); !os.IsNotExist(err) {
		t.Errorf("backup .2 should not exist with MaxBackups=1, err=%v", err)
	}
	if _, err := os.Stat(base + ".1"); err != nil {
		t.Errorf("expected backup .1: %v", err)
	}
}
