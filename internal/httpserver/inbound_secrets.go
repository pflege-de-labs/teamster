package httpserver

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/pflege-de-labs/teamster/internal/config"
	"github.com/pflege-de-labs/teamster/internal/cryptutil"
	"github.com/pflege-de-labs/teamster/internal/models"
)

var errNoSecretKey = errors.New("webhook.secret-key is not set")

// newInboundSealer returns nil without a key; callers answer errNoSecretKey.
func newInboundSealer(cfg config.WebhookConfig) (*cryptutil.Sealer, error) {
	if cfg.SecretKey == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(cfg.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("webhook secret key: %w", err)
	}
	sealer, err := cryptutil.NewSealer(key)
	if err != nil {
		return nil, fmt.Errorf("webhook secret sealer: %w", err)
	}
	return sealer, nil
}

// secretsAAD binds the ciphertext to its endpoint, so a copied column fails to open.
func secretsAAD(endpointID string) []byte {
	return []byte("universal-endpoint:" + endpointID)
}

func (s *Server) sealSecrets(endpointID string, secrets map[string][]string) ([]byte, error) {
	if s.inboundSealer == nil {
		return nil, errNoSecretKey
	}
	plain, err := json.Marshal(secrets)
	if err != nil {
		return nil, fmt.Errorf("encode endpoint secrets: %w", err)
	}
	return s.inboundSealer.Seal(plain, secretsAAD(endpointID))
}

func (s *Server) openSecrets(e models.UniversalEndpoint) (map[string][]string, error) {
	if len(e.Secrets) == 0 {
		return map[string][]string{}, nil
	}
	if s.inboundSealer == nil {
		return nil, errNoSecretKey
	}
	plain, err := s.inboundSealer.Open(e.Secrets, secretsAAD(e.ID))
	if err != nil {
		return nil, fmt.Errorf("open endpoint secrets: %w", err)
	}
	var secrets map[string][]string
	if err := json.Unmarshal(plain, &secrets); err != nil {
		return nil, fmt.Errorf("decode endpoint secrets: %w", err)
	}
	return secrets, nil
}
