package models

import (
	"regexp"
	"time"
)

// InboundLabel marks an event that arrived through a universal endpoint. The
// server sets it, so WithSourceLabel strips it from sender labels.
const InboundLabel = "teamster_inbound"

// VerifierSpec says how an endpoint authenticates its sender.
type VerifierSpec struct {
	Type     string `json:"type"`               // "bearer" | "standard-webhooks" | "hmac-sha256"
	Header   string `json:"header,omitempty"`   // hmac-sha256 only
	Prefix   string `json:"prefix,omitempty"`   // hmac-sha256 only, e.g. "sha256="
	Encoding string `json:"encoding,omitempty"` // hmac-sha256 only: "hex" | "base64"
}

// UniversalEndpoint is a named inbound URL that verifies a foreign sender and
// transforms its body into a universal payload.
type UniversalEndpoint struct {
	ID, Name                  string
	Enabled                   bool
	PluginName, PluginVersion string // empty until plugins exist
	Transform                 string // inline jq
	Verifier                  VerifierSpec
	Settings                  map[string]string // non-secret
	Secrets                   []byte            `json:"-"` // sealed JSON map[string][]string, nil if none; kept out of audit snapshots
	CreatedBy                 string
	CreatedAt, UpdatedAt      time.Time
}

var endpointName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidEndpointName reports whether name is a DNS-label-shaped endpoint name.
func ValidEndpointName(name string) bool { return endpointName.MatchString(name) }

// DeliveryClaim is the outcome of claiming an inbound delivery key.
type DeliveryClaim int

const (
	ClaimTaken    DeliveryClaim = iota // caller delivers
	ClaimDone                          // already delivered, skip
	ClaimInFlight                      // another request is delivering
)
