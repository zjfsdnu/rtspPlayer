package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHistoryKeepsPreferencesAndDropsCredentials(t *testing.T) {
	input, err := Parse("rtsp://operator:p%40ss@camera.local/live?channel=2&token=private-token")
	if err != nil {
		t.Fatal(err)
	}
	if input.Username != "operator" || input.Password != "p@ss" ||
		input.URL != "rtsp://camera.local/live?channel=2" || !input.RequiresFullURL {
		t.Fatal("stream credentials or query were parsed incorrectly")
	}
	cfg := Defaults()
	cfg.Volume, cfg.Muted = 24, true
	cfg.Record(input.Stream)
	cfg.Record(input.Stream)
	filename := filepath.Join(t.TempDir(), "config.json")
	if err := Save(filename, cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"p%40ss", "p@ss", "private-token"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("config contains a playback secret")
		}
	}
	reloaded, err := Load(filename)
	if err != nil {
		t.Fatal(err)
	}
	last, ok := reloaded.LastStream()
	if !ok || last.Username != "operator" || !last.RequiresPassword || !last.RequiresFullURL ||
		reloaded.Volume != 24 || !reloaded.Muted || !reloaded.AutoPlay || len(reloaded.History) != 1 {
		t.Fatalf("wrong settings restored: %+v", reloaded)
	}
	reloaded.Forget(last.URL)
	if _, ok := reloaded.LastStream(); ok {
		t.Fatal("deleted address could still autoplay")
	}
}

func TestInvalidConfigIsPreserved(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(filename, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	settings, err := Load(filename)
	backups, _ := filepath.Glob(filename + ".invalid-*")
	if err == nil || settings.Volume != 80 || len(backups) != 1 {
		t.Fatalf("invalid config did not recover: %+v, %v, %v", settings, err, backups)
	}
}
