package inbound

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"testing"
	"time"

	standardwebhooks "github.com/standard-webhooks/standard-webhooks/libraries/go"

	"github.com/pflege-de-labs/teamster/internal/models"
)

var pinned = time.Unix(1_800_000_000, 0)

func swSign(t *testing.T, key []byte, id string, ts time.Time, body []byte) string {
	t.Helper()
	if len(key) == 0 {
		// The library refuses an empty key, but an attacker can still sign with one.
		m := hmac.New(sha256.New, nil)
		fmt.Fprintf(m, "%s.%d.%s", id, ts.Unix(), body)
		return "v1," + base64.StdEncoding.EncodeToString(m.Sum(nil))
	}
	wh, err := standardwebhooks.NewWebhookRaw(key)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := wh.Sign(id, ts, body)
	if err != nil {
		t.Fatal(err)
	}
	return sig
}

func swHeaders(id string, ts time.Time, sig string, setKey func(h http.Header, k, v string)) http.Header {
	h := http.Header{}
	setKey(h, "webhook-id", id)
	setKey(h, "webhook-timestamp", strconv.FormatInt(ts.Unix(), 10))
	setKey(h, "webhook-signature", sig)
	return h
}

func setCanonical(h http.Header, k, v string) { h.Set(k, v) }
func setUpper(h http.Header, k, v string)     { h.Set(string(upper(k)), v) }

func upper(s string) []byte {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 32
		}
	}
	return b
}

func wantResult(t *testing.T, err error, ok bool) {
	t.Helper()
	if ok && err != nil {
		t.Fatalf("want pass, got %v", err)
	}
	if !ok && !errors.Is(err, ErrUnverified) {
		t.Fatalf("want ErrUnverified, got %v", err)
	}
}

func TestVerifyStandardWebhooks(t *testing.T) {
	t.Parallel()
	// Anthropic Go SDK test secret; same library code path as its Unwrap.
	const anthropicSecret = "whsec_c2VjcmV0Cg=="
	const second = "whsec_c2Vjb25kCg=="
	key := func(s string) []byte {
		k, err := base64.StdEncoding.DecodeString(s[len("whsec_"):])
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	body := []byte(`{ "type":  "x" }`)
	spec := models.VerifierSpec{Type: "standard-webhooks"}
	sec := func(v ...string) map[string][]string { return map[string][]string{"signing_secret": v} }
	signed := func(t *testing.T, k []byte, ts time.Time, set func(http.Header, string, string)) http.Header {
		return swHeaders("msg_1", ts, swSign(t, k, "msg_1", ts, body), set)
	}

	tests := []struct {
		name    string
		secrets map[string][]string
		header  func(t *testing.T) http.Header
		body    []byte
		now     time.Time
		ok      bool
	}{
		{"anthropic vector", sec(anthropicSecret), func(t *testing.T) http.Header { return signed(t, key(anthropicSecret), pinned, setCanonical) }, body, pinned, true},
		{"upper-case header names", sec(anthropicSecret), func(t *testing.T) http.Header { return signed(t, key(anthropicSecret), pinned, setUpper) }, body, pinned, true},
		{"body changed", sec(anthropicSecret), func(t *testing.T) http.Header { return signed(t, key(anthropicSecret), pinned, setCanonical) }, []byte(`{ "type":  "y" }`), pinned, false},
		{"second secret matches", sec(anthropicSecret, second), func(t *testing.T) http.Header { return signed(t, key(second), pinned, setCanonical) }, body, pinned, true},
		{"wrong secret", sec(second), func(t *testing.T) http.Header { return signed(t, key(anthropicSecret), pinned, setCanonical) }, body, pinned, false},
		{"6 min old", sec(anthropicSecret), func(t *testing.T) http.Header {
			return signed(t, key(anthropicSecret), pinned.Add(-6*time.Minute), setCanonical)
		}, body, pinned, false},
		{"6 min future", sec(anthropicSecret), func(t *testing.T) http.Header {
			return signed(t, key(anthropicSecret), pinned.Add(6*time.Minute), setCanonical)
		}, body, pinned, false},
		{"4 min old", sec(anthropicSecret), func(t *testing.T) http.Header {
			return signed(t, key(anthropicSecret), pinned.Add(-4*time.Minute), setCanonical)
		}, body, pinned, true},
		{"missing headers", sec(anthropicSecret), func(*testing.T) http.Header { return http.Header{} }, body, pinned, false},
		{"no secrets", nil, func(t *testing.T) http.Header { return signed(t, key(anthropicSecret), pinned, setCanonical) }, body, pinned, false},
		{"empty secret, empty-key signature", sec(""), func(t *testing.T) http.Header { return signed(t, nil, pinned, setCanonical) }, body, pinned, false},
		{"whsec_ only, empty-key signature", sec("whsec_"), func(t *testing.T) http.Header { return signed(t, nil, pinned, setCanonical) }, body, pinned, false},
		{"empty then valid secret", sec("", anthropicSecret), func(t *testing.T) http.Header { return signed(t, key(anthropicSecret), pinned, setCanonical) }, body, pinned, true},
		{"library known answer", sec("whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"), func(*testing.T) http.Header {
			return swHeaders("msg_p5jXN8AQM9LWM0D4loKWxJek", time.Unix(1614265330, 0), "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE=", setCanonical)
		}, []byte(`{"test": 2432232314}`), time.Unix(1614265330, 0).Add(time.Minute), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantResult(t, verify(spec, tt.secrets, tt.header(t), tt.body, tt.now), tt.ok)
		})
	}
}

func TestVerifyHMAC(t *testing.T) {
	t.Parallel()
	body := []byte(`{"a": 1}`)
	sign := func(k string) []byte {
		m := hmac.New(sha256.New, []byte(k))
		m.Write(body)
		return m.Sum(nil)
	}
	raw := sign("s3cret")
	secrets := map[string][]string{"secret": {"old", "s3cret"}}
	hexSpec := models.VerifierSpec{Type: "hmac-sha256", Header: "X-Hub-Signature-256", Prefix: "sha256=", Encoding: "hex"}
	b64Spec := models.VerifierSpec{Type: "hmac-sha256", Header: "X-Sig", Encoding: "base64"}
	lowerSpec := models.VerifierSpec{Type: "hmac-sha256", Header: "x-signature", Encoding: "hex"}
	hdr := func(k, v string) http.Header { h := http.Header{}; h.Set(k, v); return h }

	tests := []struct {
		name    string
		spec    models.VerifierSpec
		secrets map[string][]string
		header  http.Header
		ok      bool
	}{
		{"hex ok", hexSpec, secrets, hdr("X-Hub-Signature-256", "sha256="+hex.EncodeToString(raw)), true},
		{"hex wrong", hexSpec, secrets, hdr("X-Hub-Signature-256", "sha256="+hex.EncodeToString(raw[1:])), false},
		{"same length, other key", hexSpec, secrets, hdr("X-Hub-Signature-256", "sha256="+hex.EncodeToString(sign("other"))), false},
		{"prefix missing", hexSpec, secrets, hdr("X-Hub-Signature-256", hex.EncodeToString(raw)), false},
		{"header missing", hexSpec, secrets, http.Header{}, false},
		{"not hex", hexSpec, secrets, hdr("X-Hub-Signature-256", "sha256=zz"), false},
		{"base64 ok", b64Spec, secrets, hdr("X-Sig", base64.StdEncoding.EncodeToString(raw)), true},
		{"lower-case spec header", lowerSpec, secrets, hdr("X-SIGNATURE", hex.EncodeToString(raw)), true},
		{"upper-case request header", lowerSpec, secrets, hdr("x-signature", hex.EncodeToString(raw)), true},
		{"empty secret, empty-key signature", hexSpec, map[string][]string{"secret": {""}}, hdr("X-Hub-Signature-256", "sha256="+hex.EncodeToString(sign(""))), false},
		{"empty then valid secret", hexSpec, map[string][]string{"secret": {"", "s3cret"}}, hdr("X-Hub-Signature-256", "sha256="+hex.EncodeToString(raw)), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantResult(t, Verify(tt.spec, tt.secrets, tt.header, body), tt.ok)
		})
	}
}

func TestVerifyConfigErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		spec models.VerifierSpec
	}{
		{"unknown type", models.VerifierSpec{Type: "nope"}},
		{"unknown encoding", models.VerifierSpec{Type: "hmac-sha256", Header: "X-Sig", Encoding: "base32"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := Verify(tt.spec, map[string][]string{"secret": {"s"}}, http.Header{"X-Sig": {"aa"}}, nil)
			if err == nil || errors.Is(err, ErrUnverified) {
				t.Fatalf("want config error, got %v", err)
			}
		})
	}
}

func TestSecretNames(t *testing.T) {
	t.Parallel()
	tests := []struct {
		typ  string
		want []string
	}{
		{"standard-webhooks", []string{"signing_secret"}},
		{"hmac-sha256", []string{"secret"}},
		{"bearer", nil},
	}
	for _, tt := range tests {
		t.Run(tt.typ, func(t *testing.T) {
			t.Parallel()
			if got := SecretNames(tt.typ); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSignatureHeaders(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		spec models.VerifierSpec
		want []string
	}{
		{"standard", models.VerifierSpec{Type: "standard-webhooks"}, []string{"webhook-signature"}},
		{"hmac", models.VerifierSpec{Type: "hmac-sha256", Header: "X-Sig"}, []string{"x-sig"}},
		{"hmac empty header", models.VerifierSpec{Type: "hmac-sha256"}, nil},
		{"bearer", models.VerifierSpec{Type: "bearer"}, []string{"authorization"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := SignatureHeaders(tt.spec); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
