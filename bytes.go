package filesystem

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
)

// ReadAll opens path and returns its complete contents when they fit within
// limit bytes. A larger object fails with ErrResourceLimit after reading at
// most limit+1 bytes, so the caller's bound also bounds memory. limit must be
// positive. The stream is closed on every path and a close failure is returned.
func ReadAll(ctx context.Context, reader Reader, path Path, limit int64) (data []byte, err error) {
	if ctx == nil {
		return nil, ErrContextRequired
	}
	if reader == nil {
		return nil, errors.New("filesystem: reader is required")
	}
	if limit <= 0 {
		return nil, fmt.Errorf("filesystem: read limit must be positive, got %d", limit)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stream, err := reader.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, stream.Close())
		if err != nil {
			data = nil
		}
	}()
	data, err = io.ReadAll(io.LimitReader(stream, limit))
	if err != nil {
		return nil, err
	}
	var probe [1]byte
	read, err := io.ReadAtLeast(stream, probe[:], 1)
	if read > 0 {
		return nil, fmt.Errorf("%w: %s exceeds %d bytes", ErrResourceLimit, path, limit)
	}
	if !errors.Is(err, io.EOF) {
		return nil, err
	}
	return data, nil
}

// WriteBytes publishes data at path through writer. It borrows data until it
// returns and has the same publication and error semantics as writer.Write.
func WriteBytes(ctx context.Context, writer Writer, path Path, data []byte, options WriteOptions) (Metadata, error) {
	if ctx == nil {
		return Metadata{}, ErrContextRequired
	}
	if writer == nil {
		return Metadata{}, errors.New("filesystem: writer is required")
	}
	return writer.Write(ctx, path, bytes.NewReader(data), options)
}
