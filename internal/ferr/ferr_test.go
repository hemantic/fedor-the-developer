package ferr

import (
	"errors"
	"testing"
)

func TestErrorStringAndUnwrap(t *testing.T) {
	t.Parallel()

	if (*Error)(nil).Error() != "" {
		t.Fatal("nil error string")
	}
	if (*Error)(nil).Unwrap() != nil {
		t.Fatal("nil unwrap")
	}

	plain := New(KindUsage, "bad flag")
	if plain.Error() != "bad flag" {
		t.Fatalf("plain %q", plain.Error())
	}
	if plain.Unwrap() != nil {
		t.Fatal("plain unwrap")
	}

	cause := errors.New("disk")
	wrapped := Wrap(KindIO, "write failed", cause)
	if wrapped.Error() != "write failed: disk" {
		t.Fatalf("wrapped %q", wrapped.Error())
	}
	if !errors.Is(wrapped, cause) {
		t.Fatal("unwrap cause")
	}
}

func TestConfigfAndIsKind(t *testing.T) {
	t.Parallel()

	err := Configf("unknown setting %q", "nope")
	if err.Error() != `unknown setting "nope"` {
		t.Fatalf("config %q", err.Error())
	}
	if !IsKind(err, KindConfig) {
		t.Fatal("expected config kind")
	}
	if IsKind(err, KindUsage) {
		t.Fatal("wrong kind")
	}
	if IsKind(errors.New("plain"), KindConfig) {
		t.Fatal("plain error")
	}
	if IsKind(nil, KindConfig) {
		t.Fatal("nil error")
	}
}
