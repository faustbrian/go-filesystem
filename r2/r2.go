// Package r2 provides a first-class Cloudflare R2 adapter profile over the S3
// transport. It exposes R2's configuration and capability differences instead
// of treating R2 as generic Amazon S3. Load validates configuration and builds
// a transport; it does not open a persistent R2 session or own supplied HTTP
// transport shutdown. SDK concurrency/ownership and publication caveats apply.
// Config contains raw secrets and is not a redacted logging/serialization value.
package r2

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"reflect"
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	filesystem "github.com/faustbrian/go-filesystem/v2"
	"github.com/faustbrian/go-filesystem/v2/internal/redact"
	filesystemS3 "github.com/faustbrian/go-filesystem/v2/s3"
)

var accountIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// Config contains the credentials and bucket identity required by R2.
type Config struct {
	// AccountID is the 32-hex-character Cloudflare account identifier.
	AccountID string
	// Bucket is the R2 bucket name.
	Bucket string
	// AccessKeyID is a scoped R2 S3 API access key.
	AccessKeyID string
	// SecretAccessKey is the matching R2 S3 API secret.
	SecretAccessKey string
	// Prefix places every logical path beneath one normalized key prefix.
	Prefix string
}

// Profile documents transport and semantic differences from Amazon S3.
type Profile struct {
	// Endpoint is the validated account S3 endpoint.
	Endpoint string
	// Region is the R2 SigV4 signing region, always auto.
	Region string
	// PathStyle reports that bucket names are encoded in URL paths.
	PathStyle bool
	// SupportsACL reports R2's ACL support policy.
	SupportsACL bool
	// SupportsCopyChecksums reports checksum support on copy operations.
	SupportsCopyChecksums bool
	// MultipartRequiresUniformPartSize records R2's service constraint, not
	// validation of every caller-supplied transfer option.
	MultipartRequiresUniformPartSize bool
}

// Option configures an R2 adapter.
type Option func(*settings)

type settings struct {
	endpoint            string
	developmentEndpoint bool
	maxListEntries      int
	maxMetadataEntries  int
	maxMetadataBytes    int64
	transferOptions     []func(*transfermanager.Options)
	httpClient          aws.HTTPClient
	httpClientSet       bool
}

type configurationLoader func(
	context.Context,
	...func(*awsconfig.LoadOptions) error,
) (aws.Config, error)

type transportConstructor func(*awss3.Client, string, ...filesystemS3.Option) (*filesystemS3.Adapter, error)

// WithEndpoint overrides the account endpoint with an HTTPS S3-compatible
// endpoint. The URL may not contain credentials, a path, query, or fragment.
func WithEndpoint(endpoint string) Option {
	return func(configuration *settings) {
		configuration.endpoint = endpoint
		configuration.developmentEndpoint = false
	}
}

// WithDevelopmentEndpoint permits HTTP for a loopback literal or localhost
// hostname spelling. No DNS-resolution or redirect confinement is enforced.
// It is intended for local integration tests.
func WithDevelopmentEndpoint(endpoint string) Option {
	return func(configuration *settings) {
		configuration.endpoint = endpoint
		configuration.developmentEndpoint = true
	}
}

// WithMaxListEntries bounds returned entries from one List call. The default
// is 10,000 entries.
func WithMaxListEntries(limit int) Option {
	return func(configuration *settings) {
		configuration.maxListEntries = limit
	}
}

// WithMetadataLimits bounds user metadata accepted from callers and returned
// by R2. Defaults are 128 entries and 64 KiB of keys plus values.
func WithMetadataLimits(maxEntries int, maxBytes int64) Option {
	return func(configuration *settings) {
		configuration.maxMetadataEntries = maxEntries
		configuration.maxMetadataBytes = maxBytes
	}
}

// WithTransferOptions customizes the AWS transfer manager. R2 requires
// multipart parts to use uniform sizes except for the final part; callers must
// preserve that requirement because arbitrary supplied options are not validated.
func WithTransferOptions(options ...func(*transfermanager.Options)) Option {
	return func(configuration *settings) {
		configuration.transferOptions = append(configuration.transferOptions, options...)
	}
}

// WithHTTPClient supplies an HTTP client with caller-owned transport and
// timeout policy.
func WithHTTPClient(client aws.HTTPClient) Option {
	return func(configuration *settings) {
		configuration.httpClient = client
		configuration.httpClientSet = true
	}
}

// Adapter is a Cloudflare R2 filesystem.
type Adapter struct {
	*filesystemS3.Adapter
	client  *awss3.Client
	profile Profile
}

// New creates an R2 adapter using explicit credentials and the required auto
// signing region.
//
// Deprecated: use Load, which names the external AWS configuration load.
func New(ctx context.Context, configuration Config, options ...Option) (*Adapter, error) {
	return Load(ctx, configuration, options...)
}

// Load loads AWS configuration and creates an R2 adapter using explicit
// credentials and the required auto signing region.
func Load(ctx context.Context, configuration Config, options ...Option) (*Adapter, error) {
	return newWithLoader(ctx, configuration, awsconfig.LoadDefaultConfig, options...)
}

func newWithLoader(
	ctx context.Context,
	configuration Config,
	loader configurationLoader,
	options ...Option,
) (*Adapter, error) {
	return newWithLoaderAndTransport(ctx, configuration, loader, filesystemS3.NewR2Transport, options...)
}

func newWithLoaderAndTransport(
	ctx context.Context,
	configuration Config,
	loader configurationLoader,
	newTransport transportConstructor,
	options ...Option,
) (*Adapter, error) {
	if ctx == nil {
		return nil, filesystem.ErrContextRequired
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !accountIDPattern.MatchString(configuration.AccountID) {
		return nil, errors.New("r2: account ID must be 32 hexadecimal characters")
	}
	if strings.TrimSpace(configuration.Bucket) == "" {
		return nil, errors.New("r2: bucket is required")
	}
	if configuration.AccessKeyID == "" {
		return nil, errors.New("r2: access key ID is required")
	}
	if configuration.SecretAccessKey == "" {
		return nil, errors.New("r2: secret access key is required")
	}

	configurationOptions := settings{
		maxListEntries:     10_000,
		maxMetadataEntries: 128,
		maxMetadataBytes:   64 * 1024,
	}
	for _, option := range options {
		if option == nil {
			return nil, errors.New("r2: option must not be nil")
		}
		option(&configurationOptions)
	}
	for _, option := range configurationOptions.transferOptions {
		if option == nil {
			return nil, errors.New("r2: transfer option must not be nil")
		}
	}
	if configurationOptions.httpClientSet && isNilHTTPClient(configurationOptions.httpClient) {
		return nil, errors.New("r2: HTTP client must not be nil")
	}
	endpoint := configurationOptions.endpoint
	if endpoint == "" {
		endpoint = "https://" + strings.ToLower(configuration.AccountID) + ".r2.cloudflarestorage.com"
	}
	endpoint, err := validateEndpoint(endpoint, configurationOptions.developmentEndpoint)
	if err != nil {
		return nil, err
	}
	if err := validateLimits(configurationOptions); err != nil {
		return nil, err
	}
	if configuration.Prefix != "" {
		if _, err := filesystem.ParsePath(configuration.Prefix); err != nil {
			return nil, fmt.Errorf("r2: invalid prefix: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	loadOptions := []func(*awsconfig.LoadOptions) error{
		awsconfig.WithRegion("auto"),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			configuration.AccessKeyID,
			configuration.SecretAccessKey,
			"",
		)),
	}
	if configurationOptions.httpClient != nil {
		loadOptions = append(loadOptions, awsconfig.WithHTTPClient(configurationOptions.httpClient))
	}
	awsConfiguration, err := loader(ctx, loadOptions...)
	if err != nil {
		return nil, fmt.Errorf(
			"r2: load AWS configuration: %w",
			redact.Error(err, configuration.AccessKeyID, configuration.SecretAccessKey),
		)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	client := awss3.NewFromConfig(awsConfiguration, func(options *awss3.Options) {
		options.BaseEndpoint = aws.String(endpoint)
		options.UsePathStyle = true
	})
	transportOptions := []filesystemS3.Option{
		filesystemS3.WithMaxListEntries(configurationOptions.maxListEntries),
		filesystemS3.WithMetadataLimits(
			configurationOptions.maxMetadataEntries,
			configurationOptions.maxMetadataBytes,
		),
	}
	if configuration.Prefix != "" {
		transportOptions = append(transportOptions, filesystemS3.WithPrefix(configuration.Prefix))
	}
	transportOptions = append(transportOptions, filesystemS3.WithTransferOptions(configurationOptions.transferOptions...))
	transport, err := newTransport(client, configuration.Bucket, transportOptions...)
	if err != nil {
		return nil, err
	}
	return &Adapter{
		Adapter: transport,
		client:  client,
		profile: Profile{
			Endpoint:                         endpoint,
			Region:                           "auto",
			PathStyle:                        true,
			SupportsACL:                      false,
			SupportsCopyChecksums:            false,
			MultipartRequiresUniformPartSize: true,
		},
	}, nil
}

func isNilHTTPClient(client aws.HTTPClient) bool {
	if client == nil {
		return true
	}
	value := reflect.ValueOf(client)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	case reflect.Invalid, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128, reflect.Array, reflect.String,
		reflect.Struct, reflect.UnsafePointer:
		fallthrough
	default:
		return false
	}
}

func validateLimits(configuration settings) error {
	if configuration.maxListEntries <= 0 {
		return errors.New("r2: maximum list entries must be positive")
	}
	if configuration.maxMetadataEntries <= 0 {
		return errors.New("r2: maximum metadata entries must be positive")
	}
	if configuration.maxMetadataBytes <= 0 {
		return errors.New("r2: maximum metadata bytes must be positive")
	}
	return nil
}

// Profile returns a value copy of configured transport and service expectations,
// not live conformance evidence or enforcement of arbitrary transfer options.
func (a *Adapter) Profile() Profile {
	return a.profile
}

// Capabilities delegates to the R2-profiled S3 transport.
func (a *Adapter) Capabilities() filesystem.CapabilitySet {
	return a.Adapter.Capabilities()
}

func validateEndpoint(raw string, development bool) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" {
		return "", errors.New("r2: endpoint must be an absolute URL")
	}
	if parsed.User != nil {
		return "", errors.New("r2: endpoint must not contain credentials")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("r2: endpoint must not contain a query or fragment")
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", errors.New("r2: endpoint must not contain a path")
	}
	if development {
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return "", errors.New("r2: development endpoint must use HTTP or HTTPS")
		}
		if !isLoopback(parsed.Hostname()) {
			return "", errors.New("r2: development endpoint must use loopback")
		}
	} else if parsed.Scheme != "https" {
		return "", errors.New("r2: endpoint must use HTTPS")
	}
	parsed.Path = ""
	return strings.TrimSuffix(parsed.String(), "/"), nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	address := net.ParseIP(host)
	return address != nil && address.IsLoopback()
}
