package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/pflege-de-labs/teamster/internal/authz"
	"github.com/pflege-de-labs/teamster/internal/inbound"
	"github.com/pflege-de-labs/teamster/internal/logging"
	"github.com/pflege-de-labs/teamster/internal/models"
	"github.com/pflege-de-labs/teamster/internal/store"
)

// Bounds of one inbound request (ADR 0113).
const (
	maxTransformBytes  = 1 << 20
	maxTransformOutput = 256 << 10
)

// hiddenHeaders carry credentials, so jq never sees them whatever the verifier.
var hiddenHeaders = []string{"authorization", "proxy-authorization", "cookie", "x-teamster-token"}

// handleInbound is POST /webhook/universal/{endpoint}: verify a foreign sender,
// transform its body with the endpoint's jq program, and deliver the results
// once each, as /webhook/universal would.
func (s *Server) handleInbound(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	e, ok := s.inboundEndpoint(w, r)
	if !ok {
		return
	}
	log := logging.FromContext(ctx).With("endpoint", e.Name, "verifier", e.Verifier.Type)

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxTransformBytes))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		s.metrics.InboundReceived(ctx, e.Name, "invalid")
		writeJSONError(w, http.StatusRequestEntityTooLarge, "body exceeds 1 MiB")
		return
	case err != nil:
		writeJSONError(w, http.StatusBadRequest, "cannot read body")
		return
	}

	if !s.verifyInbound(w, r, e, body, log) {
		return
	}

	// Validated, not decoded: Run encodes the input itself, and RawMessage passes it through.
	if !json.Valid(body) {
		s.metrics.InboundReceived(ctx, e.Name, "invalid")
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	events, err := s.transformInbound(ctx, e, body, r.Header)
	switch {
	case errors.Is(err, inbound.ErrTransform):
		s.metrics.InboundReceived(ctx, e.Name, "invalid")
		log.Debug("inbound transform failed") // the error can quote the body, so only the sender sees it
		writeJSONError(w, http.StatusUnprocessableEntity, err.Error())
		return
	case err != nil && ctx.Err() != nil:
		log.Debug("inbound sender went away", "err", err)
		return
	case err != nil:
		writeError(w, r, http.StatusInternalServerError, err)
		return
	case len(events) == 0:
		s.metrics.InboundReceived(ctx, e.Name, "ignored")
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
		return
	}
	s.deliverInbound(w, r, e, events, log)
}

// transformInbound runs e's program on a body and its headers, and checks every
// output before any is delivered, so a bad one costs nothing twice. Output the
// server refuses wraps inbound.ErrTransform, as the program's own errors do.
func (s *Server) transformInbound(ctx context.Context, e models.UniversalEndpoint, body []byte, header http.Header) ([]models.Event, error) {
	// shortcut: compiled per request, cache by ID and UpdatedAt once profiles show it matters.
	prog, err := inbound.Compile(e.Transform)
	if err != nil {
		return nil, err // validated on save, so a defect
	}
	payloads, err := prog.Run(ctx, inbound.Input{
		Body:     json.RawMessage(body),
		Headers:  jqHeaders(header, e.Verifier),
		Endpoint: map[string]string{"name": e.Name},
		Settings: e.Settings,
	}, inbound.Limits{
		Timeout:    s.cfg.Webhook.TransformTimeout,
		MaxOutputs: s.cfg.Webhook.MaxTransformOutputs,
		MaxOutput:  maxTransformOutput,
		MaxTotal:   maxTransformBytes,
	})
	if err != nil {
		return nil, err
	}
	events := make([]models.Event, 0, len(payloads))
	for _, pl := range payloads {
		ev, err := s.universalEvent(pl)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", inbound.ErrTransform, err)
		}
		ev.Universal.Endpoint = e.Name
		// Scoped, so two senders that pick the same key never share a card; deriveKey scopes keyless ones.
		if ev.Key != "" {
			ev.Key = e.Name + ":" + ev.Key
		}
		events = append(events, ev)
	}
	return events, nil
}

// inboundEndpoint answers an unknown or disabled endpoint alike, so names cannot be probed.
func (s *Server) inboundEndpoint(w http.ResponseWriter, r *http.Request) (models.UniversalEndpoint, bool) {
	name := strings.TrimPrefix(r.URL.Path, "/webhook/universal/")
	if !models.ValidEndpointName(name) {
		writeJSONError(w, http.StatusNotFound, "unknown endpoint")
		return models.UniversalEndpoint{}, false
	}
	e, err := s.store.GetUniversalEndpointByName(r.Context(), name)
	switch {
	case errors.Is(err, store.ErrNotFound) || err == nil && !e.Enabled:
		writeJSONError(w, http.StatusNotFound, "unknown endpoint")
		return models.UniversalEndpoint{}, false
	case err != nil:
		writeError(w, r, http.StatusInternalServerError, err)
		return models.UniversalEndpoint{}, false
	}
	return e, true
}

// verifyInbound checks the sender and that whoever it speaks for may still use
// the universal webhook, and answers a refusal itself.
func (s *Server) verifyInbound(w http.ResponseWriter, r *http.Request, e models.UniversalEndpoint, body []byte, log *slog.Logger) bool {
	ctx := r.Context()
	if e.Verifier.Type == "bearer" {
		// authorizeWebhook counts and answers its own refusals, the token creator's Cedar check included.
		_, ok := s.authorizeWebhook(w, r, models.SourceUniversal)
		return ok
	}

	secrets, err := s.openSecrets(e)
	if errors.Is(err, errNoSecretKey) {
		log.Error("inbound endpoint has secrets but webhook.secret-key is not set")
		writeJSONError(w, http.StatusServiceUnavailable, "endpoint cannot verify senders right now")
		return false
	}
	if err == nil {
		err = inbound.Verify(e.Verifier, secrets, r.Header, body)
	}
	switch {
	case errors.Is(err, inbound.ErrUnverified):
		s.metrics.InboundReceived(ctx, e.Name, "refused")
		log.Warn("inbound refused", "reason", err)
		writeJSONError(w, http.StatusUnauthorized, "signature not verified")
		return false
	case err != nil:
		writeError(w, r, http.StatusInternalServerError, err)
		return false
	}

	// A signed sender has no token: it speaks for the endpoint's creator, as they are now.
	creator, err := s.tokenCreator(r, e.CreatedBy)
	if err == nil {
		var snapshot *authz.Authorizer
		snapshot, err = s.engine.Authorizer(ctx)
		if err == nil && !snapshot.AllowFor(creator, authz.ActionUse, authz.WebhookResource(authz.WebhookUniversal)) {
			err = errTokenScope
		}
	}
	switch {
	case errors.Is(err, errTokenScope):
		s.metrics.InboundReceived(ctx, e.Name, "forbidden")
		log.Warn("inbound refused", "creator", e.CreatedBy, "reason", "the endpoint's creator may not use the universal webhook")
		writeJSONError(w, http.StatusForbidden, "the endpoint's creator may not use the universal webhook")
		return false
	case err != nil:
		writeError(w, r, http.StatusServiceUnavailable, err)
		return false
	}
	return true
}

// jqHeaders are the request headers, lower-cased, without credentials or signatures.
func jqHeaders(h http.Header, spec models.VerifierSpec) map[string]string {
	hidden := append(slices.Clone(hiddenHeaders), inbound.SignatureHeaders(spec)...)
	out := make(map[string]string, len(h))
	for k, v := range h {
		k = strings.ToLower(k)
		if !slices.Contains(hidden, k) {
			out[k] = strings.Join(v, ", ")
		}
	}
	return out
}

// deliverInbound delivers each event once. A stateless event with a key is
// claimed first, so a sender's retry of it is not posted again; one without a
// key is delivered every time.
func (s *Server) deliverInbound(w http.ResponseWriter, r *http.Request, e models.UniversalEndpoint, events []models.Event, log *slog.Logger) {
	ctx := r.Context()
	// The claim must settle even when the sender hangs up mid-delivery, or its retry waits out the takeover.
	settle := context.WithoutCancel(ctx)
	var total report
	duplicates := 0
	for _, ev := range events {
		key := ev.Key
		// Open and closed share their key with later updates; processEvent's card claims de-duplicate them.
		if ev.State != models.StateNone {
			key = ""
		}
		if key != "" {
			claim, err := s.store.ClaimInboundDelivery(ctx, e.ID, key, s.now())
			switch {
			case err != nil:
				writeError(w, r, http.StatusInternalServerError, err)
				return
			case claim == models.ClaimDone:
				s.metrics.InboundReceived(ctx, e.Name, "duplicate")
				duplicates++
				continue
			case claim == models.ClaimInFlight:
				s.metrics.InboundReceived(ctx, e.Name, "inflight")
				writeJSONError(w, http.StatusConflict, "another request is delivering this event; retry later")
				return
			}
		}

		s.metrics.InboundReceived(ctx, e.Name, "received")
		// On settle too: a post the sender's hang-up cut short would be repeated by its retry.
		rep, err := s.processEvent(settle, ev)
		total.add(rep)
		// Released only when nothing arrived: a retry would post again where it did.
		if err != nil && rep.delivered == 0 {
			if key != "" {
				if rerr := s.store.ReleaseInboundDelivery(settle, e.ID, key); rerr != nil {
					log.Error("release inbound delivery", "err", rerr)
				}
			}
			writeReport(w, r, total, err)
			return
		}
		if key != "" {
			// Delivered already: a failed bookkeeping write costs at most a repeat after the takeover.
			if ferr := s.store.FinishInboundDelivery(settle, e.ID, key); ferr != nil {
				log.Error("finish inbound delivery", "err", ferr)
			}
		}
		if err != nil {
			writeReport(w, r, total, err)
			return
		}
	}
	if duplicates == len(events) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "duplicate"})
		return
	}
	writeReport(w, r, total, nil)
}
