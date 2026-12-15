package filesystem

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"
)

func TestContextRequiredError(t *testing.T) {
	t.Parallel()

	if ErrContextRequired.Error() != "filesystem: context required" {
		t.Fatalf("ErrContextRequired = %q", ErrContextRequired)
	}
}

func TestSentinelsMatchStandardLibraryEquivalents(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		sentinel error
		standard error
		message  string
	}{
		{name: "not found", sentinel: ErrNotFound, standard: fs.ErrNotExist, message: "filesystem path not found"},
		{name: "already exists", sentinel: ErrAlreadyExists, standard: fs.ErrExist, message: "filesystem path already exists"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			wrapped := fmt.Errorf("%w: documents/report.txt", test.sentinel)
			if !errors.Is(wrapped, test.standard) {
				t.Fatalf("errors.Is(%v, %v) = false", wrapped, test.standard)
			}
			if !errors.Is(wrapped, test.sentinel) {
				t.Fatalf("errors.Is(%v, sentinel) = false", wrapped)
			}
			if test.sentinel.Error() != test.message {
				t.Fatalf("Error() = %q, want %q", test.sentinel.Error(), test.message)
			}
		})
	}

	for _, unrelated := range []error{fs.ErrPermission, fs.ErrInvalid, fs.ErrClosed} {
		if errors.Is(ErrNotFound, unrelated) || errors.Is(ErrAlreadyExists, unrelated) {
			t.Fatalf("sentinel matches unrelated %v", unrelated)
		}
	}
	if errors.Is(ErrNotFound, fs.ErrExist) || errors.Is(ErrAlreadyExists, fs.ErrNotExist) {
		t.Fatal("sentinels match the opposite io/fs error")
	}
	for _, other := range []error{ErrInvalidRange, ErrPreconditionFailed, ErrResourceLimit, ErrUnsupportedCapability} {
		if errors.Is(other, fs.ErrNotExist) || errors.Is(other, fs.ErrExist) {
			t.Fatalf("%v matches an io/fs existence error", other)
		}
	}
}
