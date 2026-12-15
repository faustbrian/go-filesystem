package fstest

import (
	"bytes"
	"context"
	"errors"
	"testing"

	filesystem "github.com/faustbrian/go-filesystem/v2"
)

// AssertExists fails t unless Stat finds path.
func AssertExists(t testing.TB, adapter filesystem.Statter, path filesystem.Path) {
	t.Helper()
	if _, err := adapter.Stat(context.Background(), path); err != nil {
		t.Fatalf("fstest: %q does not exist: %v", path, err)
	}
}

// AssertMissing fails t unless Stat reports filesystem.ErrNotFound for path.
// Any other Stat error also fails, because it does not prove absence.
func AssertMissing(t testing.TB, adapter filesystem.Statter, path filesystem.Path) {
	t.Helper()
	_, err := adapter.Stat(context.Background(), path)
	if err == nil {
		t.Fatalf("fstest: %q exists, want it missing", path)
	}
	if !errors.Is(err, filesystem.ErrNotFound) {
		t.Fatalf("fstest: Stat(%q) error = %v, want ErrNotFound", path, err)
	}
}

// AssertContents fails t unless path holds exactly want. It reads at most
// len(want)+1 bytes, so a larger object fails without being buffered in full.
func AssertContents(t testing.TB, adapter filesystem.Reader, path filesystem.Path, want []byte) {
	t.Helper()
	got, err := filesystem.ReadAll(context.Background(), adapter, path, max(int64(len(want)), 1))
	if errors.Is(err, filesystem.ErrResourceLimit) {
		t.Fatalf("fstest: %q is larger than the expected %d bytes", path, len(want))
	}
	if err != nil {
		t.Fatalf("fstest: read %q: %v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("fstest: %q contents = %q, want %q", path, got, want)
	}
}
