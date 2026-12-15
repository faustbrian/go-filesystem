package decorator

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	filesystem "github.com/faustbrian/go-filesystem/v2"
	"github.com/faustbrian/go-filesystem/v2/memory"
)

func TestTemporaryUploadURLDelegatesPrefixAndRetriesSetup(t *testing.T) {
	injected := errors.New("signer unavailable")
	underlying := newUploadBackend(1, injected)
	adapter, err := New(underlying, WithPrefix("tenant"), WithRetry(RetryPolicy{
		Attempts:  2,
		Retryable: func(err error) bool { return errors.Is(err, injected) },
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !adapter.Capabilities().Supports(filesystem.CapabilityTemporaryUploadURL) {
		t.Fatal("decorator dropped the backend's upload URL capability")
	}
	options := filesystem.TemporaryUploadURLOptions{ContentLength: 12, ContentType: "text/plain"}
	request, err := adapter.TemporaryUploadURL(context.Background(), filesystem.MustParsePath("inbox/a.txt"), time.Minute, options)
	if err != nil {
		t.Fatal(err)
	}
	if request.Method != http.MethodPut || request.URL != "https://example.test/upload" || request.Header.Get("Content-Length") != "12" {
		t.Fatalf("TemporaryUploadURL() = %+v", request)
	}
	if underlying.path != filesystem.MustParsePath("tenant/inbox/a.txt") || underlying.calls != 2 {
		t.Fatalf("signer path = %q, calls = %d", underlying.path, underlying.calls)
	}
	if underlying.lifetime != time.Minute || underlying.options != options {
		t.Fatalf("signer lifetime = %v, options = %+v", underlying.lifetime, underlying.options)
	}
}

func TestTemporaryUploadURLRejections(t *testing.T) {
	path := filesystem.MustParsePath("object.txt")
	options := filesystem.TemporaryUploadURLOptions{ContentLength: 1}

	plain, err := New(memory.New())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plain.TemporaryUploadURL(context.Background(), path, time.Minute, options); !errors.Is(err, filesystem.ErrUnsupportedCapability) {
		t.Fatalf("TemporaryUploadURL(unsupported backend) = %v", err)
	}

	underlying := newUploadBackend(0, nil)
	readOnly, err := New(underlying, ReadOnly())
	if err != nil {
		t.Fatal(err)
	}
	if readOnly.Capabilities().Supports(filesystem.CapabilityTemporaryUploadURL) {
		t.Fatal("read-only decorator advertises upload URLs")
	}
	if !readOnly.Capabilities().Supports(filesystem.CapabilityTemporaryURL) {
		t.Fatal("read-only decorator dropped read URLs")
	}
	_, err = readOnly.TemporaryUploadURL(context.Background(), path, time.Minute, options)
	var capabilityError *filesystem.CapabilityError
	if !errors.As(err, &capabilityError) || capabilityError.Capability != filesystem.CapabilityTemporaryUploadURL ||
		capabilityError.Operation != filesystem.OperationTemporaryUploadURL {
		t.Fatalf("TemporaryUploadURL(read-only) = %v", err)
	}

	writable, err := New(underlying)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writable.TemporaryUploadURL(context.Background(), filesystem.Path{}, time.Minute, options); !errors.Is(err, filesystem.ErrInvalidPath) {
		t.Fatalf("TemporaryUploadURL(root) = %v", err)
	}
	if underlying.calls != 0 {
		t.Fatalf("rejected requests reached the signer %d times", underlying.calls)
	}
}

func TestTemporaryUploadURLIsObserved(t *testing.T) {
	var events []Event
	adapter, err := New(newUploadBackend(0, nil), WithObserver(func(event Event) { events = append(events, event) }))
	if err != nil {
		t.Fatal(err)
	}
	path := filesystem.MustParsePath("observed.txt")
	if _, err := adapter.TemporaryUploadURL(context.Background(), path, time.Minute, filesystem.TemporaryUploadURLOptions{ContentLength: 1}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Operation != filesystem.OperationTemporaryUploadURL || events[0].Path != path {
		t.Fatalf("events = %+v", events)
	}
}

type uploadBackend struct {
	*memory.Adapter
	failures int
	err      error
	calls    int
	path     filesystem.Path
	lifetime time.Duration
	options  filesystem.TemporaryUploadURLOptions
}

func newUploadBackend(failures int, err error) *uploadBackend {
	return &uploadBackend{Adapter: memory.New(), failures: failures, err: err}
}

func (b *uploadBackend) Capabilities() filesystem.CapabilitySet {
	return filesystem.NewCapabilitySet(append(
		b.Adapter.Capabilities().List(),
		filesystem.CapabilityTemporaryURL,
		filesystem.CapabilityTemporaryUploadURL,
	)...)
}

func (b *uploadBackend) TemporaryUploadURL(
	_ context.Context,
	path filesystem.Path,
	lifetime time.Duration,
	options filesystem.TemporaryUploadURLOptions,
) (filesystem.TemporaryUploadRequest, error) {
	b.calls++
	b.path = path
	b.lifetime = lifetime
	b.options = options
	if b.calls <= b.failures {
		return filesystem.TemporaryUploadRequest{}, b.err
	}
	return filesystem.TemporaryUploadRequest{
		Method: http.MethodPut,
		URL:    "https://example.test/upload",
		Header: http.Header{"Content-Length": {"12"}},
	}, nil
}
