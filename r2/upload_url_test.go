package r2

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	filesystem "github.com/faustbrian/go-filesystem/v2"
)

// TestTemporaryUploadURLSignsForR2 signs offline: presigning needs no network,
// so it proves the R2 endpoint, bucket path, prefix and auto region are signed.
func TestTemporaryUploadURLSignsForR2(t *testing.T) {
	t.Parallel()

	adapter, err := Load(context.Background(), Config{
		AccountID:       "0123456789abcdef0123456789abcdef",
		Bucket:          "assets",
		AccessKeyID:     "access-key",
		SecretAccessKey: "secret-key",
		Prefix:          "tenant",
	})
	if err != nil {
		t.Fatal(err)
	}
	request, err := adapter.TemporaryUploadURL(
		context.Background(),
		filesystem.MustParsePath("images/logo.png"),
		5*time.Minute,
		filesystem.TemporaryUploadURLOptions{ContentLength: 1024, ContentType: "image/png"},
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
	if parsed.Host != "0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com" || parsed.Path != "/assets/tenant/images/logo.png" {
		t.Fatalf("URL = %q", request.URL)
	}
	query := parsed.Query()
	if !strings.Contains(query.Get("X-Amz-Credential"), "/auto/s3/aws4_request") {
		t.Fatalf("X-Amz-Credential = %q, want auto region scope", query.Get("X-Amz-Credential"))
	}
	if query.Get("X-Amz-Expires") != "300" || !strings.Contains(query.Get("X-Amz-SignedHeaders"), "content-length") {
		t.Fatalf("query = %v", query)
	}
	if request.Header.Get("Content-Length") != "1024" || request.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("Header = %v", request.Header)
	}
	if strings.Contains(request.URL, "secret-key") {
		t.Fatal("URL contains the secret access key")
	}
}
