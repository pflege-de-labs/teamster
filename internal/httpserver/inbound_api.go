package httpserver

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/pflege-de-labs/teamster/internal/authz"
	"github.com/pflege-de-labs/teamster/internal/inbound"
	"github.com/pflege-de-labs/teamster/internal/models"
	"github.com/pflege-de-labs/teamster/internal/store"
)

// maxSecretValues allows a rotation: the old value and the new one.
const maxSecretValues = 2

var (
	errEndpointNotYours = errors.New("only its creator or a webhook admin may change an endpoint")
	errEndpointRenamed  = errors.New("name: an endpoint keeps its name")
	errEndpointTaken    = errors.New("name: an endpoint with that name already exists")
	// errSealSecrets is the server's failure, not the caller's: it answers 500.
	errSealSecrets = errors.New("seal endpoint secrets")
)

type endpointRequest struct {
	Name      string              `json:"name"` // create only
	Enabled   *bool               `json:"enabled"`
	Transform string              `json:"transform"`
	Verifier  models.VerifierSpec `json:"verifier"`
	Settings  map[string]string   `json:"settings"`
	Secrets   map[string][]string `json:"secrets"` // write-only, omitted on update keeps the stored ones
}

type endpointResponse struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	URL         string              `json:"url"`
	Transform   string              `json:"transform"`
	Enabled     bool                `json:"enabled"`
	Verifier    models.VerifierSpec `json:"verifier"`
	Settings    map[string]string   `json:"settings"`
	SecretNames []string            `json:"secret_names"` // which secrets are set, never values
	CreatedBy   string              `json:"created_by"`
	CreatedAt   time.Time           `json:"created_at"`
	UpdatedAt   time.Time           `json:"updated_at"`
}

type endpointPreviewRequest struct {
	Body    json.RawMessage   `json:"body"`
	Headers map[string]string `json:"headers"`
}

type endpointPreviewResponse struct {
	Payloads []models.UniversalWebhookPayload `json:"payloads"`
	Matches  any                              `json:"matches,omitempty"` // one POST /api/routing/match answer per payload, for callers who may view routing
	Note     string                           `json:"note"`
}

func (s *Server) endpointResponse(r *http.Request, e models.UniversalEndpoint) endpointResponse {
	// Validation stores exactly the verifier's secrets, so the names need no key to read.
	names := []string{}
	if len(e.Secrets) > 0 {
		names = inbound.SecretNames(e.Verifier.Type)
	}
	return endpointResponse{
		ID: e.ID, Name: e.Name, URL: s.webhookBaseURL(r) + "/webhook/universal/" + e.Name,
		Transform: e.Transform, Enabled: e.Enabled, Verifier: e.Verifier, Settings: e.Settings,
		SecretNames: names, CreatedBy: e.CreatedBy, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

// handleUniversalEndpoints is GET and POST /api/universal-endpoints. authorize
// has already required use of the universal webhook.
func (s *Server) handleUniversalEndpoints(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	switch r.Method {
	case http.MethodGet:
		all, err := s.store.ListUniversalEndpoints(ctx)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, err)
			return
		}
		owned := s.tokenOwned(r)
		out := []endpointResponse{}
		for _, e := range all {
			if owned(e.CreatedBy) {
				out = append(out, s.endpointResponse(r, e))
			}
		}
		writeJSON(w, http.StatusOK, out)
	case http.MethodPost:
		req, ok := decodeEndpointRequest(w, r)
		if !ok {
			return
		}
		if !models.ValidEndpointName(req.Name) {
			writeJSONError(w, http.StatusBadRequest, "name: lower-case letters, digits and inner hyphens, at most 63")
			return
		}
		e := models.UniversalEndpoint{ID: uuid.NewString(), Name: req.Name, Enabled: req.Enabled == nil || *req.Enabled, CreatedBy: principalSubject(r)}
		if err := s.applyEndpointRequest(&e, req, true); err != nil {
			writeError(w, r, applyStatus(err), err)
			return
		}
		created, err := s.store.CreateUniversalEndpoint(ctx, e)
		switch {
		case errors.Is(err, store.ErrConflict):
			writeError(w, r, http.StatusConflict, errEndpointTaken)
		case err != nil:
			writeError(w, r, http.StatusInternalServerError, err)
		default:
			writeJSON(w, http.StatusCreated, s.endpointResponse(r, created))
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// handleUniversalEndpointByID is GET, PUT and DELETE /api/universal-endpoints/{id}
// and POST …/{id}/preview, each on an endpoint the caller made, or any for a webhook admin.
func (s *Server) handleUniversalEndpointByID(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, sub, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/universal-endpoints/"), "/")
	if id == "" || sub != "" && sub != "preview" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	allowed := []string{http.MethodGet, http.MethodPut, http.MethodDelete}
	if sub == "preview" {
		allowed = []string{http.MethodPost}
	}
	if !slices.Contains(allowed, r.Method) {
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	e, err := s.store.GetUniversalEndpoint(ctx, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, r, http.StatusNotFound, err)
		return
	case err != nil:
		writeError(w, r, http.StatusInternalServerError, err)
		return
	case !s.tokenOwned(r)(e.CreatedBy):
		writeError(w, r, http.StatusForbidden, errEndpointNotYours)
		return
	}

	switch {
	case sub == "preview":
		s.previewEndpoint(w, r, e)
	case r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, s.endpointResponse(r, e))
	case r.Method == http.MethodPut:
		req, ok := decodeEndpointRequest(w, r)
		if !ok {
			return
		}
		if req.Name != "" && req.Name != e.Name {
			writeError(w, r, http.StatusBadRequest, errEndpointRenamed)
			return
		}
		if req.Enabled != nil {
			e.Enabled = *req.Enabled
		}
		if err := s.applyEndpointRequest(&e, req, false); err != nil {
			writeError(w, r, applyStatus(err), err)
			return
		}
		updated, err := s.store.UpdateUniversalEndpoint(ctx, e)
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, r, http.StatusNotFound, err)
		case err != nil:
			writeError(w, r, http.StatusInternalServerError, err)
		default:
			writeJSON(w, http.StatusOK, s.endpointResponse(r, updated))
		}
	default:
		if err := s.store.DeleteUniversalEndpoint(ctx, id); err != nil {
			writeRecordOrTokenError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	}
}

func decodeEndpointRequest(w http.ResponseWriter, r *http.Request) (endpointRequest, bool) {
	var req endpointRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTransformBytes)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return req, false
	}
	return req, true
}

// applyEndpointRequest validates req onto e. Its errors are the caller's to fix
// and name the field, never a secret's value.
func (s *Server) applyEndpointRequest(e *models.UniversalEndpoint, req endpointRequest, create bool) error {
	if _, err := inbound.Compile(req.Transform); err != nil {
		return fmt.Errorf("transform: %w", err)
	}
	if err := validateVerifier(req.Verifier); err != nil {
		return err
	}
	if req.Secrets == nil && !create && req.Verifier.Type != e.Verifier.Type {
		if len(inbound.SecretNames(req.Verifier.Type)) > 0 {
			return errors.New("secrets: changing verifier.type needs the new verifier's secrets")
		}
		req.Secrets = map[string][]string{} // the stored ones belong to the old verifier
	}
	e.Transform, e.Verifier, e.Settings = req.Transform, req.Verifier, req.Settings
	if req.Secrets == nil && !create {
		return nil
	}
	if err := validateSecrets(req.Verifier, req.Secrets); err != nil {
		return err
	}
	if len(req.Secrets) == 0 {
		e.Secrets = nil
		return nil
	}
	sealed, err := s.sealSecrets(e.ID, req.Secrets)
	if errors.Is(err, errNoSecretKey) {
		return errors.New("secrets: webhook.secret-key must be set before an endpoint can hold secrets")
	}
	if err != nil {
		return fmt.Errorf("%w: %w", errSealSecrets, err)
	}
	e.Secrets = sealed
	return nil
}

// applyStatus answers applyEndpointRequest's errors: the caller's to fix, except a failed seal.
func applyStatus(err error) int {
	if errors.Is(err, errSealSecrets) {
		return http.StatusInternalServerError
	}
	return http.StatusBadRequest
}

func validateVerifier(v models.VerifierSpec) error {
	switch v.Type {
	case "bearer", "standard-webhooks":
		return nil
	case "hmac-sha256":
		if v.Header == "" {
			return errors.New("verifier.header: hmac-sha256 needs the header that carries the signature")
		}
		if v.Encoding != "" && v.Encoding != "hex" && v.Encoding != "base64" {
			return errors.New(`verifier.encoding: "hex" or "base64"`)
		}
		return nil
	}
	return errors.New(`verifier.type: "bearer", "standard-webhooks" or "hmac-sha256"`)
}

// validateSecrets refuses what verification would skip: an empty key is one anyone can sign with.
func validateSecrets(v models.VerifierSpec, secrets map[string][]string) error {
	names := inbound.SecretNames(v.Type)
	for name, values := range secrets {
		field := "secrets." + name
		switch {
		case !slices.Contains(names, name):
			return fmt.Errorf("%s: the %s verifier uses no such secret", field, v.Type)
		case len(values) > maxSecretValues:
			return fmt.Errorf("%s: at most two values, the current one and the next", field)
		}
		for _, value := range values {
			if value == "" {
				return fmt.Errorf("%s: a value is empty", field)
			}
			if v.Type != "standard-webhooks" {
				continue
			}
			key, ok := strings.CutPrefix(value, "whsec_")
			if !ok {
				return fmt.Errorf("%s: a value does not start with whsec_", field)
			}
			if raw, err := base64.StdEncoding.DecodeString(key); err != nil || len(raw) == 0 {
				return fmt.Errorf("%s: a value is not whsec_ followed by a base64 key", field)
			}
		}
	}
	for _, name := range names {
		if len(secrets[name]) == 0 {
			return fmt.Errorf("secrets.%s: the %s verifier needs it", name, v.Type)
		}
	}
	return nil
}

// previewEndpoint runs the stored program on a sample, as the webhook would
// after verification, and asks routing where each result would go. Nothing is
// claimed or delivered.
func (s *Server) previewEndpoint(w http.ResponseWriter, r *http.Request, e models.UniversalEndpoint) {
	ctx := r.Context()
	var req endpointPreviewRequest
	// Room for the headers around a body at the webhook's own limit.
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*maxTransformBytes)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if len(req.Body) == 0 {
		writeJSONError(w, http.StatusBadRequest, "body: a sample body is needed")
		return
	}
	if len(req.Body) > maxTransformBytes {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "body exceeds 1 MiB")
		return
	}
	header := http.Header{}
	for k, v := range req.Headers {
		header.Set(k, v)
	}

	events, err := s.transformInbound(ctx, e, req.Body, header)
	switch {
	case errors.Is(err, inbound.ErrTransform):
		writeJSONError(w, http.StatusUnprocessableEntity, err.Error())
		return
	case err != nil:
		writeError(w, r, http.StatusInternalServerError, err)
		return
	}

	resp := endpointPreviewResponse{Payloads: []models.UniversalWebhookPayload{}, Note: "the preview skips the verifier"}
	// The answer names routes and destinations, so it takes what POST /api/routing/match takes.
	viewRouting := s.allow(r, authz.ActionView, authz.Resource{Type: "Routing"})
	matches := []map[string]any{}
	for _, ev := range events {
		labels := routedLabels(ev)
		resp.Payloads = append(resp.Payloads, previewPayload(ev, labels))
		if !viewRouting {
			continue
		}
		answer, err := s.matchAnswer(ctx, labels)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, err)
			return
		}
		matches = append(matches, answer)
	}
	if viewRouting {
		resp.Matches = matches
	}
	writeJSON(w, http.StatusOK, resp)
}

// previewPayload is the payload as routing sees it, with the labels the server sets.
func previewPayload(ev models.Event, labels map[string]string) models.UniversalWebhookPayload {
	return models.UniversalWebhookPayload{
		Key: ev.Key, State: ev.State, Labels: labels, Title: ev.Title, Text: ev.Text, Card: ev.Card,
		Attributes: ev.Universal.Attributes, Time: ev.Universal.Time, URL: ev.Universal.URL,
	}
}
