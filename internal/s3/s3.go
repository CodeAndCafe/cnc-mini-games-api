// Package s3 implements a pure-Go AWS Signature Version 4 (SigV4) path-style S3 client
// for SeaweedFS / S3-compatible object storage.
//
// IMPORTANT: Every request sends User-Agent: cnc-mini-games-api/1.0 and EXCLUDES user-agent
// from SigV4 SignedHeaders for Cloudflare WAF / Browser Integrity Check compatibility.
package s3

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/config"
)

const (
	s3ConnectTimeout = 10 * time.Second
	s3RequestTimeout = 120 * time.Second
	S3UserAgent      = "cnc-mini-games-api/1.0"
	awsEmptySHA256   = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

// ErrNotFound indicates S3 returned HTTP 404 for GetObject / HeadObject.
var ErrNotFound = errors.New("s3 object not found")

// S3ObjectStream holds a streamed S3 GetObject response and its metadata.
// Callers must close Body when finished.
type S3ObjectStream struct {
	Status        int
	ContentLength *uint64
	ContentType   *string
	AcceptRanges  *string
	Body          io.ReadCloser
}

// S3HeadResult holds metadata returned by HeadObject.
type S3HeadResult struct {
	ContentLength *uint64
	ContentType   *string
	ETag          *string
	AcceptRanges  *string
}

// SignedS3Headers holds the computed SigV4 request metadata produced by SignS3Request.
type SignedS3Headers struct {
	URL           string
	Host          string
	CanonicalURI  string
	AmzDate       string
	PayloadHash   string
	Authorization string
}

// S3Client is a pure-Go path-style S3 client with a dedicated HTTP pool
// (10s connect timeout, 120s request timeout, redirects disabled).
type S3Client struct {
	config     config.S3Config
	httpClient *http.Client
	hostHeader string
	basePath   string
}

func (c *S3Client) String() string {
	if c == nil {
		return "<nil>"
	}
	return fmt.Sprintf("S3Client{Config:%s HostHeader:%q}", c.config.String(), c.hostHeader)
}

func (c *S3Client) GoString() string { return c.String() }

func (c *S3Client) LogValue() slog.Value {
	return slog.StringValue(c.String())
}

// HMACSHA256 computes RFC 2104 HMAC-SHA256.
func HMACSHA256(key, msg []byte) [32]byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(msg)
	var out [32]byte
	mac.Sum(out[:0])
	return out
}

// HexEncode returns the lowercase hexadecimal encoding of bytes.
func HexEncode(data []byte) string {
	return hex.EncodeToString(data)
}

// AWSURIEncode performs AWS SigV4 RFC 3986 percent-encoding (uppercase hex;
// preserves unreserved A-Za-z0-9-_.~, and '/' when encodeSlash is false).
func AWSURIEncode(input string, encodeSlash bool) string {
	const hexUpper = "0123456789ABCDEF"
	var out strings.Builder
	out.Grow(len(input))
	for i := 0; i < len(input); i++ {
		b := input[i]
		isUnreserved := (b >= 'A' && b <= 'Z') ||
			(b >= 'a' && b <= 'z') ||
			(b >= '0' && b <= '9') ||
			b == '-' || b == '_' || b == '.' || b == '~'
		if isUnreserved || (!encodeSlash && b == '/') {
			out.WriteByte(b)
		} else {
			out.WriteByte('%')
			out.WriteByte(hexUpper[b>>4])
			out.WriteByte(hexUpper[b&0x0f])
		}
	}
	return out.String()
}

func sha256Hex(data []byte) string {
	if len(data) == 0 {
		return awsEmptySHA256
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func parseEndpointHostAndBasePath(endpoint string) (string, string, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return "", "", fmt.Errorf("invalid S3_ENDPOINT URL (%s): %w", endpoint, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", "", fmt.Errorf("S3_ENDPOINT must use http:// or https:// (%s)", endpoint)
	}
	host := parsed.Hostname()
	if host == "" {
		return "", "", fmt.Errorf("S3_ENDPOINT is missing host (%s)", endpoint)
	}
	hostDisplay := host
	if strings.Contains(host, ":") {
		hostDisplay = "[" + host + "]"
	}
	hostHeader := hostDisplay
	if port := parsed.Port(); port != "" {
		isDefault := (parsed.Scheme == "http" && port == "80") || (parsed.Scheme == "https" && port == "443")
		if !isDefault {
			hostHeader = hostDisplay + ":" + port
		}
	}
	basePath := strings.TrimRight(parsed.Path, "/")
	return hostHeader, basePath, nil
}

// BuildPathStyleURI builds the path-style canonical URI (/{bucket}/{key}) with RFC 3986 encoding.
func BuildPathStyleURI(basePath, bucket, key string) string {
	encodedBucket := AWSURIEncode(bucket, true)
	trimmedKey := strings.TrimLeft(key, "/")
	encodedKey := AWSURIEncode(trimmedKey, false)
	if basePath == "" {
		return "/" + encodedBucket + "/" + encodedKey
	}
	return basePath + "/" + encodedBucket + "/" + encodedKey
}

// SignS3Request computes AWS SigV4 headers for a path-style S3 request at an explicit UTC timestamp.
// Excludes user-agent from SignedHeaders intentionally for Cloudflare WAF compatibility.
func SignS3Request(
	cfg *config.S3Config,
	hostHeader, basePath, method, bucket, key string,
	payload []byte,
	contentType *string,
	now time.Time,
) SignedS3Headers {
	utcNow := now.UTC()
	amzDate := utcNow.Format("20060102T150405Z")
	dateStamp := utcNow.Format("20060102")
	payloadHash := sha256Hex(payload)

	canonicalURI := BuildPathStyleURI(basePath, bucket, key)
	trimmedEndpoint := strings.TrimRight(cfg.Endpoint, "/")
	origin := strings.TrimSuffix(trimmedEndpoint, basePath)
	reqURL := origin + canonicalURI

	var ch strings.Builder
	var sh []string
	if contentType != nil {
		trimmedCT := strings.TrimSpace(*contentType)
		ch.WriteString("content-type:")
		ch.WriteString(trimmedCT)
		ch.WriteByte('\n')
		sh = append(sh, "content-type")
	}
	ch.WriteString("host:")
	ch.WriteString(hostHeader)
	ch.WriteByte('\n')
	ch.WriteString("x-amz-content-sha256:")
	ch.WriteString(payloadHash)
	ch.WriteByte('\n')
	ch.WriteString("x-amz-date:")
	ch.WriteString(amzDate)
	ch.WriteByte('\n')
	sh = append(sh, "host", "x-amz-content-sha256", "x-amz-date")

	canonicalHeaders := ch.String()
	signedHeaders := strings.Join(sh, ";")

	canonicalRequest := fmt.Sprintf(
		"%s\n%s\n\n%s\n%s\n%s",
		method, canonicalURI, canonicalHeaders, signedHeaders, payloadHash,
	)
	canonicalRequestHash := sha256Hex([]byte(canonicalRequest))
	credentialScope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, cfg.Region)
	stringToSign := fmt.Sprintf(
		"AWS4-HMAC-SHA256\n%s\n%s\n%s",
		amzDate, credentialScope, canonicalRequestHash,
	)

	kDate := HMACSHA256([]byte("AWS4"+cfg.SecretAccessKey), []byte(dateStamp))
	kRegion := HMACSHA256(kDate[:], []byte(cfg.Region))
	kService := HMACSHA256(kRegion[:], []byte("s3"))
	kSigning := HMACSHA256(kService[:], []byte("aws4_request"))
	sig := HMACSHA256(kSigning[:], []byte(stringToSign))
	signature := HexEncode(sig[:])

	authorization := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		cfg.AccessKeyID, credentialScope, signedHeaders, signature,
	)

	return SignedS3Headers{
		URL:           reqURL,
		Host:          hostHeader,
		CanonicalURI:  canonicalURI,
		AmzDate:       amzDate,
		PayloadHash:   payloadHash,
		Authorization: authorization,
	}
}

// NewS3Client builds a dedicated S3 HTTP client (10s connect, 120s timeout, redirects disabled).
func NewS3Client(cfg config.S3Config) (*S3Client, error) {
	hostHeader, basePath, err := parseEndpointHostAndBasePath(cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   s3ConnectTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   s3ConnectTimeout,
		ExpectContinueTimeout: 1 * time.Second,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   s3RequestTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &S3Client{
		config:     cfg,
		httpClient: client,
		hostHeader: hostHeader,
		basePath:   basePath,
	}, nil
}

// Bucket returns the configured default S3 bucket (S3_BUCKET).
func (c *S3Client) Bucket() string {
	return c.config.Bucket
}

// PublicURL returns the configured public S3 base URL without trailing slash.
func (c *S3Client) PublicURL() string {
	return strings.TrimRight(c.config.PublicURL, "/")
}

// PublicObjectURL builds {S3_PUBLIC_URL}/{encoded_key} for an S3 object key.
func (c *S3Client) PublicObjectURL(key string) string {
	encodedKey := AWSURIEncode(strings.TrimLeft(key, "/"), false)
	return strings.TrimRight(c.config.PublicURL, "/") + "/" + encodedKey
}

func newRawRequest(ctx context.Context, method, rawURL, hostHeader string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Host = hostHeader
	req.Header.Set("User-Agent", S3UserAgent)
	return req, nil
}

func readErrorSnippet(r io.Reader) string {
	if r == nil {
		return ""
	}
	data, _ := io.ReadAll(io.LimitReader(r, 1024))
	s := string(data)
	count := 0
	for i := range s {
		if count == 256 {
			return s[:i]
		}
		count++
	}
	return s
}

func optionalHeader(h http.Header, name string) *string {
	v := h.Get(name)
	if v == "" {
		return nil
	}
	cp := v
	return &cp
}

func optionalContentLength(resp *http.Response) *uint64 {
	if resp.ContentLength >= 0 {
		v := uint64(resp.ContentLength)
		return &v
	}
	raw := strings.TrimSpace(resp.Header.Get("Content-Length"))
	if raw == "" {
		return nil
	}
	if parsed, err := strconv.ParseUint(raw, 10, 64); err == nil {
		return &parsed
	}
	return nil
}

// GetObjectStream streams an object via SigV4-signed path-style GET /{bucket}/{key}.
func (c *S3Client) GetObjectStream(ctx context.Context, bucket, key string) (*S3ObjectStream, error) {
	signed := SignS3Request(
		&c.config, c.hostHeader, c.basePath,
		http.MethodGet, bucket, key,
		nil, nil, time.Now(),
	)
	req, err := newRawRequest(ctx, http.MethodGet, signed.URL, signed.Host)
	if err != nil {
		return nil, fmt.Errorf("S3 GET request failed: %w", err)
	}
	req.Header.Set("x-amz-content-sha256", signed.PayloadHash)
	req.Header.Set("x-amz-date", signed.AmzDate)
	req.Header.Set("Authorization", signed.Authorization)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("S3 GET request failed: %w", err)
	}

	if resp.StatusCode == http.StatusNotFound {
		_ = resp.Body.Close()
		return nil, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		snippet := readErrorSnippet(resp.Body)
		_ = resp.Body.Close()
		return nil, fmt.Errorf("S3 GET returned HTTP %s: %s", resp.Status, snippet)
	}

	return &S3ObjectStream{
		Status:        http.StatusOK,
		ContentLength: optionalContentLength(resp),
		ContentType:   optionalHeader(resp.Header, "Content-Type"),
		AcceptRanges:  optionalHeader(resp.Header, "Accept-Ranges"),
		Body:          resp.Body,
	}, nil
}

// HeadObject retrieves object metadata via SigV4-signed path-style HEAD /{bucket}/{key}.
func (c *S3Client) HeadObject(ctx context.Context, bucket, key string) (*S3HeadResult, error) {
	signed := SignS3Request(
		&c.config, c.hostHeader, c.basePath,
		http.MethodHead, bucket, key,
		nil, nil, time.Now(),
	)
	req, err := newRawRequest(ctx, http.MethodHead, signed.URL, signed.Host)
	if err != nil {
		return nil, fmt.Errorf("S3 HEAD request failed: %w", err)
	}
	req.Header.Set("x-amz-content-sha256", signed.PayloadHash)
	req.Header.Set("x-amz-date", signed.AmzDate)
	req.Header.Set("Authorization", signed.Authorization)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("S3 HEAD request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("S3 HEAD returned HTTP %s", resp.Status)
	}
	return &S3HeadResult{
		ContentLength: optionalContentLength(resp),
		ContentType:   optionalHeader(resp.Header, "Content-Type"),
		ETag:          optionalHeader(resp.Header, "ETag"),
		AcceptRanges:  optionalHeader(resp.Header, "Accept-Ranges"),
	}, nil
}
