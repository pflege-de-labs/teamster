package httpserver

import (
	"encoding/base64"
	"errors"
	"reflect"
	"testing"

	"github.com/pflege-de-labs/teamster/internal/config"
	"github.com/pflege-de-labs/teamster/internal/cryptutil"
	"github.com/pflege-de-labs/teamster/internal/models"
)

func secretsServer(t *testing.T, key string) *Server {
	t.Helper()

	sealer, err := newInboundSealer(config.WebhookConfig{SecretKey: key})
	if err != nil {
		t.Fatalf("newInboundSealer: %v", err)
	}
	return &Server{inboundSealer: sealer}
}

func validSecretKey() string {
	return base64.StdEncoding.EncodeToString(make([]byte, cryptutil.KeySize))
}

func TestSealedSecretsRoundTrip(t *testing.T) {
	t.Parallel()

	s := secretsServer(t, validSecretKey())
	want := map[string][]string{"signing": {"a", "b"}, "other": {"c"}}

	sealed, err := s.sealSecrets("ep", want)
	if err != nil {
		t.Fatalf("sealSecrets: %v", err)
	}
	got, err := s.openSecrets(models.UniversalEndpoint{ID: "ep", Secrets: sealed})
	if err != nil {
		t.Fatalf("openSecrets: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("openSecrets = %v, want %v", got, want)
	}
}

func TestSealedSecretsBoundToEndpoint(t *testing.T) {
	t.Parallel()

	s := secretsServer(t, validSecretKey())
	sealed, err := s.sealSecrets("a", map[string][]string{"k": {"v"}})
	if err != nil {
		t.Fatalf("sealSecrets: %v", err)
	}
	if _, err := s.openSecrets(models.UniversalEndpoint{ID: "b", Secrets: sealed}); err == nil {
		t.Error("openSecrets for another endpoint succeeded, want an error")
	}
}

func TestSecretsWithoutKey(t *testing.T) {
	t.Parallel()

	s := secretsServer(t, "")

	if _, err := s.sealSecrets("ep", map[string][]string{"k": {"v"}}); !errors.Is(err, errNoSecretKey) {
		t.Errorf("sealSecrets err = %v, want errNoSecretKey", err)
	}
	if _, err := s.openSecrets(models.UniversalEndpoint{ID: "ep", Secrets: []byte("x")}); !errors.Is(err, errNoSecretKey) {
		t.Errorf("openSecrets err = %v, want errNoSecretKey", err)
	}
	got, err := s.openSecrets(models.UniversalEndpoint{ID: "ep"})
	if err != nil || len(got) != 0 {
		t.Errorf("openSecrets(nil secrets) = %v, %v, want empty map and no error", got, err)
	}
}

func TestNewInboundSealerRejectsBadKey(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"not base64!!", base64.StdEncoding.EncodeToString(make([]byte, 16))} {
		if _, err := newInboundSealer(config.WebhookConfig{SecretKey: key}); err == nil {
			t.Errorf("newInboundSealer(%q) succeeded, want an error", key)
		}
	}
}
