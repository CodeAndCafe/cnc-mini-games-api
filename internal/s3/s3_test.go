package s3

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/config"
)

func sampleS3Config(endpoint string) config.S3Config {
	return config.S3Config{
		Endpoint:        endpoint,
		PublicURL:       endpoint + "/cnc-mini-games",
		Bucket:          "cnc-mini-games",
		Region:          "us-east-1",
		AccessKeyID:     "AKIAIOSFODNN7EXAMPLE",
		SecretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
	}
}

func TestHMACSHA256RFC4231(t *testing.T) {
	k1 := bytes.Repeat([]byte{0x0b}, 20)
	if d := HMACSHA256(k1, []byte("Hi There")); HexEncode(d[:]) != "b0344c61d8db38535ca8afceaf0bf12b881dc200c9833da726e9376c2e32cff7" {
		t.Fatalf("tc1 = %s", HexEncode(d[:]))
	}
	if d := HMACSHA256([]byte("Jefe"), []byte("what do ya want for nothing?")); HexEncode(d[:]) != "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843" {
		t.Fatalf("tc2 = %s", HexEncode(d[:]))
	}
	k6 := bytes.Repeat([]byte{0xaa}, 131)
	if d := HMACSHA256(k6, []byte("Test Using Larger Than Block-Size Key - Hash Key First")); HexEncode(d[:]) != "60e431591ee0b67f0d8a26aacbf5b77f8e0bc6213728c5140546040f0ee37f54" {
		t.Fatalf("tc6 = %s", HexEncode(d[:]))
	}
}

func TestAWSURIEncodeAndSigV4(t *testing.T) {
	if got := AWSURIEncode("releases/android/cnc mini_~1.apk", false); got != "releases/android/cnc%20mini_~1.apk" {
		t.Fatalf("got %q", got)
	}
	if got := AWSURIEncode("a/b+c%20d", true); got != "a%2Fb%2Bc%2520d" {
		t.Fatalf("got %q", got)
	}
	if got := AWSURIEncode("releases/bản.json", false); got != "releases/b%E1%BA%A3n.json" {
		t.Fatalf("got %q", got)
	}

	// Official AWS SigV4 derived signing key vector.
	kDate := HMACSHA256([]byte("AWS4wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"), []byte("20130524"))
	kRegion := HMACSHA256(kDate[:], []byte("us-east-1"))
	kService := HMACSHA256(kRegion[:], []byte("s3"))
	kSigning := HMACSHA256(kService[:], []byte("aws4_request"))
	if HexEncode(kSigning[:]) != "dbb893acc010964918f1fd433add87c70e8b0db6be30c1fbeafefa5ec6ba8378" {
		t.Fatalf("kSigning = %s", HexEncode(kSigning[:]))
	}

	cfg := sampleS3Config("https://s3.codeandcafe.com")
	now := time.Date(2026, 12, 30, 7, 30, 0, 0, time.UTC)
	host, basePath, err := parseEndpointHostAndBasePath(cfg.Endpoint)
	if err != nil || host != "s3.codeandcafe.com" || basePath != "" {
		t.Fatalf("parse = (%q, %q, %v)", host, basePath, err)
	}
	signed := SignS3Request(&cfg, host, basePath, http.MethodGet, "cnc-mini-games", "releases/android/latest.json", nil, nil, now)
	if signed.URL != "https://s3.codeandcafe.com/cnc-mini-games/releases/android/latest.json" ||
		signed.CanonicalURI != "/cnc-mini-games/releases/android/latest.json" ||
		signed.AmzDate != "20261230T073000Z" ||
		signed.PayloadHash != awsEmptySHA256 {
		t.Fatalf("signed = %+v", signed)
	}
	wantPrefix := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20261230/us-east-1/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature="
	if !strings.HasPrefix(signed.Authorization, wantPrefix) || strings.Contains(signed.Authorization, "user-agent") {
		t.Fatalf("Authorization = %s", signed.Authorization)
	}

	ct := "application/json"
	signedWithCT := SignS3Request(&cfg, host, basePath, http.MethodGet, "cnc-mini-games", "releases/android/latest.json", []byte("{}"), &ct, now)
	sum := sha256.Sum256([]byte("{}"))
	if signedWithCT.PayloadHash != HexEncode(sum[:]) || !strings.Contains(signedWithCT.Authorization, "SignedHeaders=content-type;host;x-amz-content-sha256;x-amz-date") {
		t.Fatalf("signedWithCT = %+v", signedWithCT)
	}

	localHost, bp, err := parseEndpointHostAndBasePath("http://127.0.0.1:8333/s3-prefix/")
	if err != nil || localHost != "127.0.0.1:8333" || bp != "/s3-prefix" {
		t.Fatalf("localHost = (%q, %q, %v)", localHost, bp, err)
	}
	if got := BuildPathStyleURI(bp, "cnc-mini-games", "/releases/android/latest.json"); got != "/s3-prefix/cnc-mini-games/releases/android/latest.json" {
		t.Fatalf("BuildPathStyleURI = %q", got)
	}
}

func TestS3ClientGetHeadRedirectAndRedaction(t *testing.T) {
	var (
		mu       sync.Mutex
		seenUA   string
		seenAuth string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenUA = r.Header.Get("User-Agent")
		seenAuth = r.Header.Get("Authorization")
		mu.Unlock()

		switch r.URL.Path {
		case "/cnc-mini-games/releases/android/latest.json":
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("ETag", `"v1"`)
			w.Header().Set("Accept-Ranges", "bytes")
			if r.Method == http.MethodHead {
				w.Header().Set("Content-Length", "22")
				w.WriteHeader(http.StatusOK)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"versionName":"1.0.0"}`)
		case "/cnc-mini-games/releases/android/redirect.json":
			w.Header().Set("Location", "https://example.com/evil.json")
			w.WriteHeader(http.StatusFound)
		case "/cnc-mini-games/releases/android/error.json":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, "upstream failure")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := sampleS3Config(srv.URL)
	client, err := NewS3Client(cfg)
	if err != nil {
		t.Fatalf("NewS3Client: %v", err)
	}
	if client.Bucket() != "cnc-mini-games" {
		t.Fatalf("Bucket = %q", client.Bucket())
	}
	if got := client.PublicObjectURL("/releases/android/cnc mini.apk"); got != srv.URL+"/cnc-mini-games/releases/android/cnc%20mini.apk" {
		t.Fatalf("PublicObjectURL = %q", got)
	}
	if !strings.Contains(fmt.Sprintf("%s", client), "[REDACTED]") || strings.Contains(fmt.Sprintf("%s", client), "wJalrXUtnFEMI") {
		t.Fatalf("secret redaction failed: %s", client)
	}

	ctx := context.Background()

	// GetObjectStream 200
	stream, err := client.GetObjectStream(ctx, client.Bucket(), "releases/android/latest.json")
	if err != nil {
		t.Fatalf("GetObjectStream: %v", err)
	}
	body, _ := io.ReadAll(stream.Body)
	_ = stream.Body.Close()
	if string(body) != `{"versionName":"1.0.0"}` || stream.Status != http.StatusOK {
		t.Fatalf("unexpected GetObjectStream result: status=%d body=%q", stream.Status, string(body))
	}

	mu.Lock()
	ua := seenUA
	auth := seenAuth
	mu.Unlock()
	if ua != S3UserAgent {
		t.Fatalf("User-Agent = %q, want %q", ua, S3UserAgent)
	}
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 ") || strings.Contains(auth, "user-agent") {
		t.Fatalf("unexpected Authorization header: %q", auth)
	}

	// HeadObject 200
	head, err := client.HeadObject(ctx, client.Bucket(), "releases/android/latest.json")
	if err != nil {
		t.Fatalf("HeadObject: %v", err)
	}
	if head.ETag == nil || *head.ETag != `"v1"` || head.ContentLength == nil || *head.ContentLength != 22 {
		t.Fatalf("unexpected HeadObject result: %+v", head)
	}

	// 404 -> ErrNotFound
	if _, err := client.GetObjectStream(ctx, client.Bucket(), "releases/android/missing.json"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on GET 404, got %v", err)
	}
	if _, err := client.HeadObject(ctx, client.Bucket(), "releases/android/missing.json"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on HEAD 404, got %v", err)
	}

	// 302 redirect must NOT be followed
	if _, err := client.GetObjectStream(ctx, client.Bucket(), "releases/android/redirect.json"); err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("expected 302 rejection without following redirect, got %v", err)
	}

	// 500 error includes status
	if _, err := client.GetObjectStream(ctx, client.Bucket(), "releases/android/error.json"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("expected 500 error, got %v", err)
	}
}
