package secrets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

func TestLoadAndGet(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.env")
	text := "# comment\n\nCURSOR_API_KEY=secret-value\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	value, ok := file.Get("CURSOR_API_KEY")
	if !ok || value != "secret-value" {
		t.Fatalf("get %q %v", value, ok)
	}
	if _, ok := file.Get("MISSING"); ok {
		t.Fatal("missing key")
	}
	if _, ok := (File{}).Get("CURSOR_API_KEY"); ok {
		t.Fatal("nil map")
	}

	missing, err := Load(filepath.Join(dir, "absent.env"))
	if err != nil || len(missing.Values) != 0 {
		t.Fatalf("missing %#v %v", missing, err)
	}
}

func TestLoadErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if _, err := Load(dir); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("directory: %v", err)
	}

	bad := filepath.Join(dir, "bad.env")
	if err := os.WriteFile(bad, []byte("NOVALUE\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("no value: %v", err)
	}

	emptyKey := filepath.Join(dir, "empty.env")
	if err := os.WriteFile(emptyKey, []byte("=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(emptyKey); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("empty key: %v", err)
	}

	repeat := filepath.Join(dir, "repeat.env")
	if err := os.WriteFile(repeat, []byte("A=1\nA=2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(repeat); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("repeat: %v", err)
	}
}

func TestLoadTooLongLine(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "long.env")
	line := "KEY=" + strings.Repeat("a", 70*1024)
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("long line: %v", err)
	}
}

func TestCheckoutEnvIsNotLoaded(t *testing.T) {
	t.Parallel()

	checkout := t.TempDir()
	envPath := CheckoutEnvPath(checkout)
	if err := os.WriteFile(envPath, []byte("CURSOR_API_KEY=from-checkout\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := Load(filepath.Join(t.TempDir(), "secrets.env"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := file.Get("CURSOR_API_KEY"); ok {
		t.Fatal("checkout .env leaked into instance secrets")
	}
}
