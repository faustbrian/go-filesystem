# Decorator guide

[Documentation index](README.md) · [Repository entry](../README.md)

The `decorator` package composes optional policies around any initial adapter.
It preserves the backend capability set unless an option explicitly removes or
adds a guarantee.

```go
store, err := decorator.New(
    backend,
    decorator.WithPrefix("tenants/acme"),
    decorator.ReadOnly(),
    decorator.WithObserver(observeFilesystem),
)
```

## Prefix isolation

`WithPrefix` maps every caller-visible path beneath one normalized backend
prefix and removes it from returned metadata and listings. Invalid or escaped
listing entries fail with `filesystem.ErrInvalidPath`; they are never exposed
to the caller. A prefix is an isolation boundary, not an authorization system,
so credentials should still be scoped to the smallest backend namespace.

## Read-only access

`ReadOnly` returns typed unsupported-capability errors for write, streaming
write, delete, copy, move, metadata mutation, visibility mutation, and
temporary upload URLs, because a signed upload writes. It removes those
capabilities, plus multipart upload, from `Capabilities()`.
Metadata and visibility are compound read/write contracts in the initial API,
so their capability flags are removed even though ordinary `Stat` results may
still contain metadata fields.

## Streaming checksums

`WithChecksums` adds MD5, SHA-256, and CRC-32C by opening and streaming the
complete object. It is useful when a backend has no portable native checksum,
but it incurs a full read and the object can change during calculation. The
returned algorithm is always explicit; ETags are never treated as checksums.

## Safe retries

`WithRetry` requires a caller-provided error classifier and attempt bound:

```go
store, err := decorator.New(backend, decorator.WithRetry(decorator.RetryPolicy{
    Attempts: 3,
    Retryable: func(err error) bool {
        return errors.Is(err, errTemporaryTransport)
    },
    Backoff: func(attempt int) time.Duration {
        return time.Duration(attempt) * 50 * time.Millisecond
    },
}))
```

Calls to `Open`, `OpenRange`, `List`, `Stat`, `Checksum`, `TemporaryURL`,
`TemporaryUploadURL`, and `Visibility` can be retried. Signing an upload
request does not write, so retrying it cannot duplicate an object. Stream reads after a successful open and
every mutation are never replayed. A retryable `Checksum` failure can restart
a complete checksum read and close, including `WithChecksums`. Context
cancellation and deadlines always stop retrying. Classifier and backoff
callbacks must be concurrency-safe.

## Instrumentation

`WithObserver` synchronously reports operation, logical paths, start time,
duration, and returned error. Events do not add content, metadata values or
signed URLs as separate fields, but raw errors and logical paths can contain
sensitive data. They are not a general credential-redaction boundary. Open
and list events measure setup only; callers must instrument stream reads,
iterator consumption, and writer `Close`
separately when full transfer timing is required. Observer callbacks must be
fast, concurrency-safe, and return normally: panics are not contained, even
after completed mutations or resource acquisition.

Choose the next guide in the [documentation index](README.md)
or return to the [repository entry](../README.md) for installation and ownership.
