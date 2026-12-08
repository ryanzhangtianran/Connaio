//go:build server

package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateLegacyDataDir(t *testing.T) {
	base := t.TempDir()
	legacy := filepath.Join(base, "connaio-web")
	target := filepath.Join(base, "connaio-server")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "web-token"), []byte("tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	migrateLegacyDataDir(target)

	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy dir still exists: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(target, "web-token"))
	if err != nil || string(b) != "tok\n" {
		t.Fatalf("migrated web-token = %q, %v", b, err)
	}
}
