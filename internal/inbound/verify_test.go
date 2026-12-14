package inbound

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	standardwebhooks "github.com/standard-webhooks/standard-webhooks/libraries/go"

	"github.com/pflege-de-labs/teamster/internal/models"
)

var pinned = time.Unix(1_800_000_000, 0)

func swHeaders(t *testing.T, secret, id string, ts time.Time, body []byte) http.Header {
	t.Helper()
	wh, err := standardwebhooks.NewWebhook(secret)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := wh.Sign(id, ts, body)
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	h.Set("webhook-id", id)
	h.Set("webhook-timestamp", strconv.FormatInt(ts.Unix(), 10))
	h.Set("webhook-signature", sig)
	return h
}

func TestVerifyStandardWebhooks(t *testing.T) {
	t.Parallel()
	// Anthropic Go SDK test secret; same library code path as its Unwrap.
	const anthropicSecret = "whsec_c2VjcmV0Cg=="
	const second = "whsec_c2Vjb25kCg=="
	body := []byte(`{ "type":  "x" }`)
	spec := models.VerifierSpec{Type: "standard-webhooks"}
	sec := func(v ...string) map[string][]string { return map[string][]string{"signing_secret": v} }

	tests := []struct {
		name    string
		secrets map[string][]string
		header  func() http.Header
		body    []byte
		ok      bool
	}{
		{"anthropic vector", sec(anthropicSecret), func() http.Header { return swHeaders(t, anthropicSecret, "msg_1", pinned, body) }, body, true},
		{"body changed", sec(anthropicSecret), func() http.Header { return swHeaders(t, anthropicSecret, "msg_1", pinned, body) }, []byte(`{ "type":  "y" }`), false},
		{"second secret matches", sec(anthropicSecret, second), func() http.Header { return swHeaders(t, second, "msg_1", pinned, body) }, body, true},
		{"wrong secret", sec(second), func() http.Header { return swHeaders(t, anthropicSecret, "msg_1", pinned, body) }, body, false},
		{"6 min old", sec(anthropicSecret), func() http.Header { return swHeaders(t, anthropicSecret, "msg_1", pinned.Add(-6*time.Minute), body) }, body, false},
		{"6 min future", sec(anthropicSecret), func() http.Header { return swHeaders(t, anthropicSecret, "msg_1", pinned.Add(6*time.Minute), body) }, body, false},
		{"4 min old", sec(anthropicSecret), func() http.Header { return swHeaders(t, anthropicSecret, "msg_1", pinned.Add(-4*time.Minute), body) }, body, true},
		{"missing headers", sec(anthropicSecret), func() http.Header { return http.Header{} }, body, false},
		{"no secrets", nil, func() http.Header { return swHeaders(t, anthropicSecret, "msg_1", pinned, body) }, body, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := verify(spec, tt.secrets, tt.header(), tt.body, pinned)
			if tt.ok && err != nil {
				t.Fatalf("want pass, got %v", err)
			}
			if !tt.ok && !errors.Is(err, ErrUnverified) {
				t.Fatalf("want ErrUnverified, got %v", err)
			}
		})
	}
}

func TestVerifyHMAC(t *testing.T) {
	t.Parallel()
	body := []byte(`{"a": 1}`)
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write(body)
	raw := mac.Sum(nil)
	secrets := map[string][]string{"secret": {"old", "s3cret"}}
	hexSpec := models.VerifierSpec{Type: "hmac-sha256", Header: "X-Hub-Signature-256", Prefix: "sha256=", Encoding: "hex"}
	b64Spec := models.VerifierSpec{Type: "hmac-sha256", Header: "X-Sig", Encoding: "base64"}
	hdr := func(k, v string) http.Header { h := http.Header{}; h.Set(k, v); return h }

	tests := []struct {
		name   string
		spec   models.VerifierSpec
		header http.Header
		ok     bool
	}{
		{"hex ok", hexSpec, hdr("X-Hub-Signature-256", "sha256="+hex.EncodeToString(raw)), true},
		{"hex wrong", hexSpec, hdr("X-Hub-Signature-256", "sha256="+hex.EncodeToString(raw[1:])), false},
		{"prefix missing", hexSpec, hdr("X-Hub-Signature-256", hex.EncodeToString(raw)), false},
		{"header missing", hexSpec, http.Header{}, false},
		{"not hex", hexSpec, hdr("X-Hub-Signature-256", "sha256=zz"), false},
		{"base64 ok", b64Spec, hdr("X-Sig", base64.StdEncoding.EncodeToString(raw)), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := Verify(tt.spec, secrets, tt.header, body)
			if tt.ok && err != nil {
				t.Fatalf("want pass, got %v", err)
			}
			if !tt.ok && !errors.Is(err, ErrUnverified) {
				t.Fatalf("want ErrUnverified, got %v", err)
			}
		})
	}
	if err := Verify(models.VerifierSpec{Type: "nope"}, secrets, nil, body); err == nil {
		t.Fatal("unknown type must error")
	}
}

func TestSecretNamesAndSignatureHeaders(t *testing.T) {
	t.Parallel()
	if got := SecretNames("standard-webhooks"); len(got) != 1 || got[0] != "signing_secret" {
		t.Fatal(got)
	}
	if got := SecretNames("hmac-sha256"); len(got) != 1 || got[0] != "secret" {
		t.Fatal(got)
	}
	if SecretNames("bearer") != nil {
		t.Fatal("bearer needs none")
	}
	if got := SignatureHeaders(models.VerifierSpec{Type: "hmac-sha256", Header: "X-Sig"}); len(got) != 1 || got[0] != "x-sig" {
		t.Fatal(got)
	}
	if got := SignatureHeaders(models.VerifierSpec{Type: "standard-webhooks"}); len(got) != 3 {
		t.Fatal(got)
	}
	if got := SignatureHeaders(models.VerifierSpec{Type: "bearer"}); len(got) != 1 || got[0] != "authorization" {
		t.Fatal(got)
	}
}
