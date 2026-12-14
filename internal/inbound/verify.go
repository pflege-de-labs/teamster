package inbound

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	standardwebhooks "github.com/standard-webhooks/standard-webhooks/libraries/go"

	"github.com/pflege-de-labs/teamster/internal/models"
)

// ErrUnverified means the request did not prove it comes from the sender.
var ErrUnverified = errors.New("sender not verified")

// timestampTolerance matches the Standard Webhooks reference library.
const timestampTolerance = 5 * time.Minute

// Verify reports whether a signed request comes from the sender. It is not
// called for "bearer": the handler runs the existing token check instead.
// secrets is the opened map: "signing_secret" for standard-webhooks, "secret"
// for hmac-sha256, each with one or two values (rotation: any match passes).
// header must come from net/http (canonical keys, e.g. r.Header).
func Verify(spec models.VerifierSpec, secrets map[string][]string, header http.Header, body []byte) error {
	return verify(spec, secrets, header, body, time.Now())
}

func verify(spec models.VerifierSpec, secrets map[string][]string, header http.Header, body []byte, now time.Time) error {
	switch spec.Type {
	case "standard-webhooks":
		return verifyStandard(secrets["signing_secret"], header, body, now)
	case "hmac-sha256":
		return verifyHMAC(spec, secrets["secret"], header, body)
	}
	return fmt.Errorf("unknown verifier type %q", spec.Type)
}

func verifyStandard(secrets []string, header http.Header, body []byte, now time.Time) error {
	// The library's Verify uses time.Now, so the tolerance is checked here to keep tests pinned.
	sec, err := strconv.ParseInt(header.Get("webhook-timestamp"), 10, 64)
	if err != nil {
		return fmt.Errorf("%w: bad webhook-timestamp", ErrUnverified)
	}
	if d := now.Sub(time.Unix(sec, 0)); d > timestampTolerance || d < -timestampTolerance {
		return fmt.Errorf("%w: timestamp outside tolerance", ErrUnverified)
	}
	for _, s := range secrets {
		// Decode here: NewWebhook accepts "" and "whsec_" as an empty key, which anyone can sign with.
		key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, "whsec_"))
		if err != nil || len(key) == 0 {
			continue
		}
		wh, err := standardwebhooks.NewWebhookRaw(key)
		if err != nil {
			continue
		}
		if wh.VerifyIgnoringTimestamp(body, header) == nil {
			return nil
		}
	}
	return fmt.Errorf("%w: no matching signature", ErrUnverified)
}

func verifyHMAC(spec models.VerifierSpec, secrets []string, header http.Header, body []byte) error {
	if spec.Encoding != "" && spec.Encoding != "hex" && spec.Encoding != "base64" {
		return fmt.Errorf("unknown encoding %q", spec.Encoding)
	}
	got := header.Get(spec.Header)
	if got == "" || !strings.HasPrefix(got, spec.Prefix) {
		return fmt.Errorf("%w: signature header missing", ErrUnverified)
	}
	got = strings.TrimPrefix(got, spec.Prefix)
	var sig []byte
	var err error
	switch spec.Encoding {
	case "base64":
		sig, err = base64.StdEncoding.DecodeString(got)
	default:
		sig, err = hex.DecodeString(got)
	}
	if err != nil {
		return fmt.Errorf("%w: undecodable signature", ErrUnverified)
	}
	for _, s := range secrets {
		if s == "" {
			continue // an empty key is forgeable by anyone
		}
		m := hmac.New(sha256.New, []byte(s))
		m.Write(body)
		if hmac.Equal(m.Sum(nil), sig) {
			return nil
		}
	}
	return fmt.Errorf("%w: no matching signature", ErrUnverified)
}

// SecretNames is the secret settings a verifier needs, for API validation.
func SecretNames(verifierType string) []string {
	switch verifierType {
	case "standard-webhooks":
		return []string{"signing_secret"}
	case "hmac-sha256":
		return []string{"secret"}
	}
	return nil
}

// SignatureHeaders is what the handler removes before jq sees the headers.
func SignatureHeaders(spec models.VerifierSpec) []string {
	switch spec.Type {
	case "standard-webhooks":
		return []string{"webhook-id", "webhook-timestamp", "webhook-signature"}
	case "hmac-sha256":
		if spec.Header == "" {
			return nil
		}
		return []string{strings.ToLower(spec.Header)}
	case "bearer":
		return []string{"authorization"}
	}
	return nil
}
