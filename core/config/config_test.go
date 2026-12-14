package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadSecretFile(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good")
	open := filepath.Join(dir, "open")
	empty := filepath.Join(dir, "empty")
	for path, mode := range map[string]os.FileMode{good: 0o600, open: 0o644, empty: 0o600} {
		content := " tok3n\n"
		if path == empty {
			content = "\n"
		}
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := ReadSecretFile(good); err != nil || got != "tok3n" {
		t.Errorf("good: %q, %v", got, err)
	}
	if _, err := ReadSecretFile(open); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("open: %v, want a chmod hint", err)
	}
	if _, err := ReadSecretFile(empty); err == nil {
		t.Error("empty: no error")
	}
}

func TestLoadRefusesUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(path, []byte("[server]\ntransprot = \"http\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var c Common
	if err := Load(path, &c); err == nil || !strings.Contains(err.Error(), "server.transprot") {
		t.Errorf("Load: %v, want unknown key server.transprot", err)
	}
}
