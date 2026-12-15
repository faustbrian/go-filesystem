package filesystem_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"testing"

	filesystem "github.com/faustbrian/go-filesystem/v2"
	"github.com/faustbrian/go-filesystem/v2/memory"
)

func TestReadAllReturnsContentsWithinLimit(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.New()
	path := filesystem.MustParsePath("notes/today.txt")
	if _, err := filesystem.WriteBytes(ctx, store, path, []byte("exactly"), filesystem.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int64{7, 8, 1 << 20} {
		data, err := filesystem.ReadAll(ctx, store, path, limit)
		if err != nil || string(data) != "exactly" {
			t.Fatalf("ReadAll(limit %d) = %q, %v", limit, data, err)
		}
	}

	empty := filesystem.MustParsePath("notes/empty.txt")
	if _, err := filesystem.WriteBytes(ctx, store, empty, nil, filesystem.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	data, err := filesystem.ReadAll(ctx, store, empty, 1)
	if err != nil || len(data) != 0 {
		t.Fatalf("ReadAll(empty) = %q, %v", data, err)
	}
}

func TestReadAllRejectsOversizedObjectWithoutBufferingIt(t *testing.T) {
	t.Parallel()

	const limit = 4096
	stream := &endlessStream{}
	reader := readerFunc(func(context.Context, filesystem.Path) (io.ReadCloser, error) {
		return stream, nil
	})
	data, err := filesystem.ReadAll(context.Background(), reader, filesystem.MustParsePath("huge.bin"), limit)
	if !errors.Is(err, filesystem.ErrResourceLimit) {
		t.Fatalf("ReadAll() error = %v, want ErrResourceLimit", err)
	}
	if data != nil {
		t.Fatalf("ReadAll() returned %d bytes on failure", len(data))
	}
	if stream.read != limit+1 {
		t.Fatalf("ReadAll() consumed %d bytes, want %d", stream.read, limit+1)
	}
	if !stream.closed {
		t.Fatal("ReadAll() did not close the stream")
	}
	if !strings.Contains(err.Error(), "huge.bin") {
		t.Fatalf("ReadAll() error = %q, want path", err)
	}
}

func TestReadAllOneByteOverLimit(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.New()
	path := filesystem.MustParsePath("eight.txt")
	if _, err := filesystem.WriteBytes(ctx, store, path, []byte("12345678"), filesystem.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := filesystem.ReadAll(ctx, store, path, 7); !errors.Is(err, filesystem.ErrResourceLimit) {
		t.Fatalf("ReadAll(limit 7) error = %v, want ErrResourceLimit", err)
	}
}

func TestReadAllFailures(t *testing.T) {
	t.Parallel()

	path := filesystem.MustParsePath("file.txt")
	store := memory.New()
	errRead := errors.New("read failed")
	errClose := errors.New("close failed")

	//nolint:staticcheck // A nil context is the rejected input under test.
	if _, err := filesystem.ReadAll(nil, store, path, 1); !errors.Is(err, filesystem.ErrContextRequired) {
		t.Fatalf("ReadAll(nil context) error = %v", err)
	}
	if _, err := filesystem.ReadAll(context.Background(), nil, path, 1); err == nil {
		t.Fatal("ReadAll(nil reader) error = nil")
	}
	for _, limit := range []int64{0, -1} {
		if _, err := filesystem.ReadAll(context.Background(), store, path, limit); err == nil || !strings.Contains(err.Error(), "positive") {
			t.Fatalf("ReadAll(limit %d) error = %v", limit, err)
		}
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	opened := false
	if _, err := filesystem.ReadAll(canceled, readerFunc(func(context.Context, filesystem.Path) (io.ReadCloser, error) {
		opened = true
		return nil, errors.New("unexpected open")
	}), path, 1); !errors.Is(err, context.Canceled) || opened {
		t.Fatalf("ReadAll(canceled) error = %v, opened = %t", err, opened)
	}
	if _, err := filesystem.ReadAll(context.Background(), store, path, 1); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ReadAll(missing) error = %v, want fs.ErrNotExist", err)
	}

	tests := map[string]struct {
		stream *scriptedStream
		want   []error
	}{
		"read error within limit":   {stream: &scriptedStream{content: "ab", readErr: errRead}, want: []error{errRead}},
		"read error at probe":       {stream: &scriptedStream{content: "abcd", readErr: errRead}, want: []error{errRead}},
		"close error after success": {stream: &scriptedStream{content: "ab", closeErr: errClose}, want: []error{errClose}},
		"read and close errors":     {stream: &scriptedStream{content: "ab", readErr: errRead, closeErr: errClose}, want: []error{errRead, errClose}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			data, err := filesystem.ReadAll(context.Background(), readerFunc(func(context.Context, filesystem.Path) (io.ReadCloser, error) {
				return test.stream, nil
			}), path, 4)
			for _, want := range test.want {
				if !errors.Is(err, want) {
					t.Fatalf("ReadAll() error = %v, want %v", err, want)
				}
			}
			if data != nil || !test.stream.closed {
				t.Fatalf("ReadAll() data = %q, closed = %t", data, test.stream.closed)
			}
		})
	}
}

func TestWriteBytesPublishesData(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.New()
	path := filesystem.MustParsePath("out/data.json")
	metadata, err := filesystem.WriteBytes(ctx, store, path, []byte(`{"ok":true}`), filesystem.WriteOptions{ContentType: "application/json"})
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Size != 11 || metadata.ContentType != "application/json" {
		t.Fatalf("WriteBytes() metadata = %+v", metadata)
	}
	data, err := filesystem.ReadAll(ctx, store, path, 64)
	if err != nil || !bytes.Equal(data, []byte(`{"ok":true}`)) {
		t.Fatalf("ReadAll() = %q, %v", data, err)
	}

	if _, err := filesystem.WriteBytes(ctx, store, path, []byte("again"), filesystem.WriteOptions{IfNoneMatch: true}); !errors.Is(err, filesystem.ErrPreconditionFailed) {
		t.Fatalf("WriteBytes(IfNoneMatch existing) error = %v, want ErrPreconditionFailed", err)
	}
	//nolint:staticcheck // A nil context is the rejected input under test.
	if _, err := filesystem.WriteBytes(nil, store, path, nil, filesystem.WriteOptions{}); !errors.Is(err, filesystem.ErrContextRequired) {
		t.Fatalf("WriteBytes(nil context) error = %v", err)
	}
	if _, err := filesystem.WriteBytes(ctx, nil, path, nil, filesystem.WriteOptions{}); err == nil {
		t.Fatal("WriteBytes(nil writer) error = nil")
	}
}

func ExampleReadAll() {
	ctx := context.Background()
	store := memory.New()
	path := filesystem.MustParsePath("config/settings.json")
	if _, err := filesystem.WriteBytes(ctx, store, path, []byte(`{"debug":false}`), filesystem.WriteOptions{}); err != nil {
		panic(err)
	}
	data, err := filesystem.ReadAll(ctx, store, path, 1<<20)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(data))
	_, err = filesystem.ReadAll(ctx, store, path, 4)
	fmt.Println(errors.Is(err, filesystem.ErrResourceLimit))
	// Output:
	// {"debug":false}
	// true
}

type endlessStream struct {
	read   int
	closed bool
}

func (s *endlessStream) Read(buffer []byte) (int, error) {
	s.read += len(buffer)
	return len(buffer), nil
}

func (s *endlessStream) Close() error {
	s.closed = true
	return nil
}

type scriptedStream struct {
	content  string
	offset   int
	readErr  error
	closeErr error
	closed   bool
}

func (s *scriptedStream) Read(buffer []byte) (int, error) {
	if s.offset >= len(s.content) {
		if s.readErr != nil {
			return 0, s.readErr
		}
		return 0, io.EOF
	}
	read := copy(buffer, s.content[s.offset:])
	s.offset += read
	return read, nil
}

func (s *scriptedStream) Close() error {
	s.closed = true
	return s.closeErr
}
