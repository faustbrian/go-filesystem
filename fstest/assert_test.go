package fstest_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"

	filesystem "github.com/faustbrian/go-filesystem/v2"
	filesystemtest "github.com/faustbrian/go-filesystem/v2/fstest"
	"github.com/faustbrian/go-filesystem/v2/memory"
)

func TestAssertionsPassForMatchingState(t *testing.T) {
	t.Parallel()

	store := memory.New()
	path := filesystem.MustParsePath("reports/daily.csv")
	filesystemtest.AssertMissing(t, store, path)
	if _, err := filesystem.WriteBytes(context.Background(), store, path, []byte("day,total\n"), filesystem.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	filesystemtest.AssertExists(t, store, path)
	filesystemtest.AssertContents(t, store, path, []byte("day,total\n"))

	empty := filesystem.MustParsePath("empty.txt")
	if _, err := filesystem.WriteBytes(context.Background(), store, empty, nil, filesystem.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	filesystemtest.AssertContents(t, store, empty, nil)
}

func TestAssertionsFailForMismatchedState(t *testing.T) {
	t.Parallel()

	store := memory.New()
	present := filesystem.MustParsePath("present.txt")
	missing := filesystem.MustParsePath("missing.txt")
	if _, err := filesystem.WriteBytes(context.Background(), store, present, []byte("actual"), filesystem.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	broken := failingStatReader{err: errors.New("permission denied")}

	tests := map[string]struct {
		assert func(testing.TB)
		want   string
	}{
		"exists on missing":          {assert: func(tb testing.TB) { filesystemtest.AssertExists(tb, store, missing) }, want: "does not exist"},
		"missing on present":         {assert: func(tb testing.TB) { filesystemtest.AssertMissing(tb, store, present) }, want: "exists, want it missing"},
		"missing on other error":     {assert: func(tb testing.TB) { filesystemtest.AssertMissing(tb, broken, present) }, want: "permission denied"},
		"contents differ":            {assert: func(tb testing.TB) { filesystemtest.AssertContents(tb, store, present, []byte("expect")) }, want: `contents = "actual"`},
		"contents shorter than want": {assert: func(tb testing.TB) { filesystemtest.AssertContents(tb, store, present, []byte("actual!")) }, want: "contents"},
		"contents one byte larger":   {assert: func(tb testing.TB) { filesystemtest.AssertContents(tb, store, present, []byte("actua")) }, want: "larger than the expected 5 bytes"},
		"contents larger than want":  {assert: func(tb testing.TB) { filesystemtest.AssertContents(tb, store, present, []byte("act")) }, want: "larger than the expected 3 bytes"},
		"contents on missing":        {assert: func(tb testing.TB) { filesystemtest.AssertContents(tb, store, missing, []byte("x")) }, want: "read"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			recorder := &fatalRecorder{TB: t}
			recorder.run(test.assert)
			if !recorder.failed || !strings.Contains(recorder.message, test.want) {
				t.Fatalf("assertion failed = %t, message = %q, want containing %q", recorder.failed, recorder.message, test.want)
			}
		})
	}
}

type failingStatReader struct {
	err error
}

func (r failingStatReader) Stat(context.Context, filesystem.Path) (filesystem.Metadata, error) {
	return filesystem.Metadata{}, r.err
}

// fatalRecorder captures Fatalf and stops the assertion goroutine the way
// testing.T does, so failure paths can be asserted without failing t.
type fatalRecorder struct {
	testing.TB
	failed  bool
	message string
}

func (r *fatalRecorder) Helper() {}

func (r *fatalRecorder) Fatalf(format string, arguments ...any) {
	r.failed = true
	r.message = fmt.Sprintf(format, arguments...)
	runtime.Goexit()
}

func (r *fatalRecorder) run(assert func(testing.TB)) {
	var done sync.WaitGroup
	done.Go(func() { assert(r) })
	done.Wait()
}
