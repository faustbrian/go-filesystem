package s3

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	filesystem "github.com/faustbrian/go-filesystem/v2"
)

func TestTemporaryUploadURLSignsDeclaredPut(t *testing.T) {
	t.Parallel()

	backend := newFakeBackend()
	adapter := mustAdapter(t, backend, config{adapterName: "s3", bucket: "bucket", prefix: "tenant", maxList: 100})
	request, err := adapter.TemporaryUploadURL(
		context.Background(),
		filesystem.MustParsePath("uploads/avatar.png"),
		10*time.Minute,
		filesystem.TemporaryUploadURLOptions{ContentLength: 2048, ContentType: "image/png"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if request.Method != http.MethodPut || request.URL != "https://signed.example/tenant/uploads/avatar.png" {
		t.Fatalf("TemporaryUploadURL() = %s %q", request.Method, request.URL)
	}
	if request.Header == nil {
		t.Fatal("TemporaryUploadURL() header = nil, want empty header")
	}
	if backend.presignExpiry != 10*time.Minute || backend.presignKey != "tenant/uploads/avatar.png" {
		t.Fatalf("presign expiry = %v, key = %q", backend.presignExpiry, backend.presignKey)
	}
	input := backend.presignPut
	if aws.ToString(input.Bucket) != "bucket" || aws.ToInt64(input.ContentLength) != 2048 || aws.ToString(input.ContentType) != "image/png" {
		t.Fatalf("presigned input = bucket %q, length %d, type %q", aws.ToString(input.Bucket), aws.ToInt64(input.ContentLength), aws.ToString(input.ContentType))
	}

	if _, err := adapter.TemporaryUploadURL(
		context.Background(),
		filesystem.MustParsePath("plain.bin"),
		time.Minute,
		filesystem.TemporaryUploadURLOptions{ContentLength: 1},
	); err != nil {
		t.Fatal(err)
	}
	if got := aws.ToString(backend.presignPut.ContentType); got != "application/octet-stream" {
		t.Fatalf("unset content type signed as %q, want application/octet-stream", got)
	}
}

func TestTemporaryUploadURLRejectsInvalidRequestsBeforeSigning(t *testing.T) {
	t.Parallel()

	path := filesystem.MustParsePath("upload.bin")
	valid := filesystem.TemporaryUploadURLOptions{ContentLength: 10}
	tests := map[string]struct {
		path     filesystem.Path
		lifetime time.Duration
		options  filesystem.TemporaryUploadURLOptions
		want     string
	}{
		"root path":         {path: filesystem.Path{}, lifetime: time.Minute, options: valid, want: "root"},
		"zero lifetime":     {path: path, lifetime: 0, options: valid, want: "lifetime"},
		"negative lifetime": {path: path, lifetime: -time.Second, options: valid, want: "lifetime"},
		"lifetime too long": {path: path, lifetime: maximumTemporaryURLLifetime + time.Nanosecond, options: valid, want: "lifetime"},
		"missing length":    {path: path, lifetime: time.Minute, options: filesystem.TemporaryUploadURLOptions{}, want: "content length"},
		"negative length":   {path: path, lifetime: time.Minute, options: filesystem.TemporaryUploadURLOptions{ContentLength: -1}, want: "content length"},
		"length too large":  {path: path, lifetime: time.Minute, options: filesystem.TemporaryUploadURLOptions{ContentLength: maximumSingleUploadSize + 1}, want: "content length"},
		"control in type":   {path: path, lifetime: time.Minute, options: filesystem.TemporaryUploadURLOptions{ContentLength: 1, ContentType: "text/plain\r\nX-Evil: 1"}, want: "control character"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			backend := newFakeBackend()
			adapter := mustAdapter(t, backend, config{adapterName: "s3", bucket: "bucket", maxList: 1})
			_, err := adapter.TemporaryUploadURL(context.Background(), test.path, test.lifetime, test.options)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("TemporaryUploadURL() error = %v, want containing %q", err, test.want)
			}
			if backend.presignPut != nil {
				t.Fatal("invalid request reached the presigner")
			}
		})
	}

	backend := newFakeBackend()
	adapter := mustAdapter(t, backend, config{adapterName: "s3", bucket: "bucket", maxList: 1})
	if _, err := adapter.TemporaryUploadURL(context.Background(), path, maximumTemporaryURLLifetime, filesystem.TemporaryUploadURLOptions{ContentLength: maximumSingleUploadSize}); err != nil {
		t.Fatalf("TemporaryUploadURL(at limits) error = %v", err)
	}
}

func TestTemporaryUploadURLMapsSigningFailures(t *testing.T) {
	t.Parallel()

	backend := newFakeBackend()
	backend.presignErr = &smithy.GenericAPIError{Code: "NoSuchBucket", Message: "missing"}
	adapter := mustAdapter(t, backend, config{adapterName: "s3", bucket: "bucket", maxList: 1})
	_, err := adapter.TemporaryUploadURL(context.Background(), filesystem.MustParsePath("a.bin"), time.Minute, filesystem.TemporaryUploadURLOptions{ContentLength: 1})
	if !errors.Is(err, filesystem.ErrNotFound) {
		t.Fatalf("TemporaryUploadURL() error = %v, want ErrNotFound", err)
	}
}

// TestTemporaryUploadURLWithSDKPresigner signs offline with the real SDK
// presigner to prove the declared length and content type are signed headers
// and that Host, which clients derive from the URL, is not returned.
func TestTemporaryUploadURLWithSDKPresigner(t *testing.T) {
	t.Parallel()

	client := awss3.New(awss3.Options{
		Region:       "us-east-1",
		BaseEndpoint: aws.String("https://storage.example"),
		UsePathStyle: true,
		Credentials:  credentials.NewStaticCredentialsProvider("AKIDEXAMPLE", "secret-example", ""),
	})
	backend := newFakeBackend()
	adapter, err := newAdapter(backend, backend, awss3.NewPresignClient(client), config{adapterName: "s3", bucket: "bucket", maxList: 1})
	if err != nil {
		t.Fatal(err)
	}
	request, err := adapter.TemporaryUploadURL(
		context.Background(),
		filesystem.MustParsePath("docs/report.pdf"),
		15*time.Minute,
		filesystem.TemporaryUploadURLOptions{ContentLength: 4096, ContentType: "application/pdf"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if request.Method != http.MethodPut {
		t.Fatalf("Method = %q, want PUT", request.Method)
	}
	parsed, err := url.Parse(request.URL)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != "storage.example" || parsed.Path != "/bucket/docs/report.pdf" {
		t.Fatalf("URL = %q", request.URL)
	}
	query := parsed.Query()
	if query.Get("X-Amz-Expires") != "900" {
		t.Fatalf("X-Amz-Expires = %q, want 900", query.Get("X-Amz-Expires"))
	}
	signed := strings.Split(query.Get("X-Amz-SignedHeaders"), ";")
	for _, want := range []string{"content-length", "content-type", "host"} {
		if !contains(signed, want) {
			t.Fatalf("X-Amz-SignedHeaders = %v, want %q", signed, want)
		}
	}
	if got := request.Header.Get("Content-Length"); got != "4096" {
		t.Fatalf("Header Content-Length = %q, want 4096", got)
	}
	if got := request.Header.Get("Content-Type"); got != "application/pdf" {
		t.Fatalf("Header Content-Type = %q, want application/pdf", got)
	}
	if _, present := request.Header["Host"]; present {
		t.Fatalf("Header contains Host: %v", request.Header)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
