package models_test

import (
	"strings"
	"testing"

	"github.com/pflege-de-labs/teamster/internal/models"
)

func TestValidEndpointName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"plain", "anthropic-prod", true},
		{"single char", "a", true},
		{"63 chars", strings.Repeat("a", 63), true},
		{"64 chars", strings.Repeat("a", 64), false},
		{"upper case", "Anthropic", false},
		{"leading dash", "-x", false},
		{"trailing dash", "x-", false},
		{"underscore", "a_b", false},
		{"empty", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := models.ValidEndpointName(tt.in); got != tt.want {
				t.Errorf("ValidEndpointName(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestWithSourceLabelStripsInboundLabel(t *testing.T) {
	t.Parallel()

	got := models.WithSourceLabel(map[string]string{models.InboundLabel: "x", "a": "b"}, "universal")
	if _, ok := got[models.InboundLabel]; ok {
		t.Errorf("labels = %v, want no %s", got, models.InboundLabel)
	}
	if got["a"] != "b" {
		t.Errorf("labels = %v, want a=b kept", got)
	}
}
