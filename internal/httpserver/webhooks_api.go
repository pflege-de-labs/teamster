package httpserver

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/pflege-de-labs/teamster/internal/authz"
	"github.com/pflege-de-labs/teamster/internal/models"
	"github.com/pflege-de-labs/teamster/internal/store"
)

// webhookEndpointResponse is an endpoint as the API returns it. Creating one
// answers with the token as well, because that is the only moment it exists in
// the clear; every later read leaves the field empty.
type webhookEndpointResponse struct {
	models.WebhookEndpoint
	Token string `json:"token,omitempty"`
	URL   string `json:"url,omitempty"`
}

func (s *Server) handleWebhookEndpoints(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	switch r.Method {
	case http.MethodGet:
		items, err := s.store.ListWebhookEndpoints(ctx)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, err)
			return
		}
		visible, err := s.listEndpoints(r, items)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, visible)
	case http.MethodPost:
		if err := s.mayRecord(r, authz.ActionCreate, typeWebhookEndpoint, ""); err != nil {
			writeRecordError(w, r, err)
			return
		}
		endpoint, ok := s.decodeWebhookEndpoint(w, r, "")
		if !ok {
			return
		}

		token, err := newWebhookToken()
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, err)
			return
		}
		endpoint.TokenHash = hashToken(token)

		created, err := s.createEndpoint(r, endpoint)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusCreated, webhookEndpointResponse{
			WebhookEndpoint: created,
			Token:           token,
			URL:             s.webhookURL(r, created, token),
		})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleWebhookEndpointByID(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimPrefix(r.URL.Path, "/api/webhooks/")
	rotate := strings.HasSuffix(id, "/rotate")
	if rotate {
		id = strings.TrimSuffix(id, "/rotate")
	}
	if id == "" || strings.Contains(id, "/") {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	action := recordAction(r.Method)
	if rotate {
		action = authz.ActionUpdate
	}
	if err := s.mayRecord(r, action, typeWebhookEndpoint, id); err != nil {
		writeRecordError(w, r, err)
		return
	}
	// Before anything else: a write checks only its new destination, not the one it moves away from.
	if _, err := s.endpointInScope(r, id, action); err != nil {
		writeError(w, r, notFoundOrInternal(err), err)
		return
	}
	if rotate {
		s.rotateWebhookEndpointToken(w, r, id)
		return
	}

	switch r.Method {
	case http.MethodGet:
		item, err := s.store.GetWebhookEndpoint(ctx, id)
		if err != nil {
			writeError(w, r, notFoundOrInternal(err), err)
			return
		}
		writeJSON(w, http.StatusOK, webhookEndpointResponse{WebhookEndpoint: item})
	case http.MethodPut:
		endpoint, ok := s.decodeWebhookEndpoint(w, r, id)
		if !ok {
			return
		}
		updated, err := s.updateEndpoint(r, endpoint)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, webhookEndpointResponse{WebhookEndpoint: updated})
	case http.MethodDelete:
		if _, ok := s.authorizedEndpoint(w, r, id); !ok {
			return
		}
		if err := s.deleteEndpoint(r, id); err != nil {
			writeRouteError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// rotateWebhookEndpointToken is a POST rather than a PUT: it does not replace
// the endpoint, it mints a secret, and repeating it does not leave the same
// state behind.
func (s *Server) rotateWebhookEndpointToken(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	endpoint, ok := s.authorizedEndpoint(w, r, id)
	if !ok {
		return
	}

	token, err := newWebhookToken()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err)
		return
	}
	if err := s.store.RotateWebhookEndpointToken(r.Context(), id, hashToken(token)); err != nil {
		writeError(w, r, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, webhookEndpointResponse{
		WebhookEndpoint: endpoint,
		Token:           token,
		URL:             s.webhookURL(r, endpoint, token),
	})
}

// decodeWebhookEndpoint reads and vets the body of a write. It answers the
// request itself on every refusal, so a caller only has to stop.
func (s *Server) decodeWebhookEndpoint(w http.ResponseWriter, r *http.Request, id string) (models.WebhookEndpoint, bool) {
	var endpoint models.WebhookEndpoint
	if err := json.NewDecoder(r.Body).Decode(&endpoint); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return models.WebhookEndpoint{}, false
	}
	endpoint.ID = id
	endpoint.TeamSlug = strings.ToLower(strings.TrimSpace(endpoint.TeamSlug))
	endpoint.ChannelSlug = strings.ToLower(strings.TrimSpace(endpoint.ChannelSlug))

	if err := validateWebhookEndpoint(endpoint); err != nil {
		writeError(w, r, http.StatusBadRequest, err)
		return models.WebhookEndpoint{}, false
	}

	allowed, err := s.mayDeliverToDestination(r, endpoint.DestinationID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err)
		return models.WebhookEndpoint{}, false
	}
	if !allowed {
		writeError(w, r, http.StatusForbidden, errDeliveryRefused)
		return models.WebhookEndpoint{}, false
	}
	if !s.mayAttachTemplate(r, endpoint.TemplateID) {
		writeError(w, r, http.StatusForbidden, errTemplateRefused)
		return models.WebhookEndpoint{}, false
	}
	if err := s.endpointTemplateExists(r.Context(), endpoint); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, errUnknownTemplate) {
			status = http.StatusBadRequest
		}
		writeError(w, r, status, err)
		return models.WebhookEndpoint{}, false
	}
	return endpoint, true
}

// authorizedEndpoint loads an endpoint and checks that this session may reach
// the channel behind it, for the writes that name no destination of their own.
func (s *Server) authorizedEndpoint(w http.ResponseWriter, r *http.Request, id string) (models.WebhookEndpoint, bool) {
	endpoint, err := s.store.GetWebhookEndpoint(r.Context(), id)
	if err != nil {
		writeError(w, r, notFoundOrInternal(err), err)
		return models.WebhookEndpoint{}, false
	}

	allowed, err := s.mayDeliverToDestination(r, endpoint.DestinationID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err)
		return models.WebhookEndpoint{}, false
	}
	if !allowed {
		writeError(w, r, http.StatusForbidden, errDeliveryRefused)
		return models.WebhookEndpoint{}, false
	}
	return endpoint, true
}

func notFoundOrInternal(err error) int {
	if errors.Is(err, store.ErrNotFound) {
		return http.StatusNotFound
	}
	return http.StatusInternalServerError
}
