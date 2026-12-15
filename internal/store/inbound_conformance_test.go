package store_test

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/pflege-de-labs/teamster/internal/models"
	"github.com/pflege-de-labs/teamster/internal/store"
)

func TestUniversalEndpointConformance(t *testing.T) {
	t.Parallel()

	eachBackend(t, func(t *testing.T, open func(t *testing.T) store.Store) {
		st := open(t)
		ctx := t.Context()

		secrets := []byte{0, 1, 2, 0xff, 0}
		created, err := st.CreateUniversalEndpoint(ctx, models.UniversalEndpoint{
			Name:      "anthropic-prod",
			Enabled:   true,
			Transform: ".",
			Verifier:  models.VerifierSpec{Type: "hmac-sha256", Header: "x-sig", Prefix: "sha256=", Encoding: "hex"},
			Settings:  map[string]string{"k": "v"},
			Secrets:   secrets,
			CreatedBy: "tester",
		})
		if err != nil {
			t.Fatalf("CreateUniversalEndpoint: %v", err)
		}
		if created.ID == "" || created.CreatedAt.IsZero() {
			t.Errorf("CreateUniversalEndpoint() = %+v, want an id and a creation time", created)
		}

		byID, err := st.GetUniversalEndpoint(ctx, created.ID)
		if err != nil {
			t.Fatalf("GetUniversalEndpoint: %v", err)
		}
		byName, err := st.GetUniversalEndpointByName(ctx, "anthropic-prod")
		if err != nil {
			t.Fatalf("GetUniversalEndpointByName: %v", err)
		}
		if byID.ID != byName.ID || !byID.Enabled || byID.Verifier.Prefix != "sha256=" || byID.Settings["k"] != "v" {
			t.Errorf("get = %+v / %+v, want the same endpoint with its fields", byID, byName)
		}
		if !bytes.Equal(byID.Secrets, secrets) {
			t.Errorf("Secrets = %v, want %v", byID.Secrets, secrets)
		}

		if _, err := st.CreateUniversalEndpoint(ctx, models.UniversalEndpoint{Name: "anthropic-prod", Verifier: models.VerifierSpec{Type: "bearer"}}); !errors.Is(err, store.ErrConflict) {
			t.Errorf("duplicate name = %v, want ErrConflict", err)
		}

		byID.Name = "renamed"
		byID.Enabled = false
		byID.Secrets = nil
		updated, err := st.UpdateUniversalEndpoint(ctx, byID)
		if err != nil {
			t.Fatalf("UpdateUniversalEndpoint: %v", err)
		}
		if updated.Name != "anthropic-prod" || updated.Enabled || updated.Secrets != nil {
			t.Errorf("UpdateUniversalEndpoint() = %+v, want name kept, disabled, no secrets", updated)
		}
		if list, err := st.ListUniversalEndpoints(ctx); err != nil || len(list) != 1 || !reflect.DeepEqual(list[0].Settings, map[string]string{"k": "v"}) {
			t.Errorf("ListUniversalEndpoints() = %v, %v, want the one endpoint", list, err)
		}

		if _, err := st.UpdateUniversalEndpoint(ctx, models.UniversalEndpoint{ID: "missing", Verifier: models.VerifierSpec{Type: "bearer"}}); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("update missing = %v, want ErrNotFound", err)
		}
		if err := st.DeleteUniversalEndpoint(ctx, created.ID); err != nil {
			t.Fatalf("DeleteUniversalEndpoint: %v", err)
		}
		if _, err := st.GetUniversalEndpointByName(ctx, "anthropic-prod"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("get after delete = %v, want ErrNotFound", err)
		}
		if err := st.DeleteUniversalEndpoint(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("second delete = %v, want ErrNotFound", err)
		}
	})
}

func TestInboundDeliveryClaims(t *testing.T) {
	t.Parallel()

	eachBackend(t, func(t *testing.T, open func(t *testing.T) store.Store) {
		st := open(t)
		ctx := t.Context()
		now := time.Now().UTC()

		claim := func(key string, at time.Time) models.DeliveryClaim {
			t.Helper()
			got, err := st.ClaimInboundDelivery(ctx, "ep", key, at)
			if err != nil {
				t.Fatalf("ClaimInboundDelivery(%s): %v", key, err)
			}
			return got
		}
		step := func(what string, got, want models.DeliveryClaim) {
			t.Helper()
			if got != want {
				t.Errorf("%s = %v, want %v", what, got, want)
			}
		}

		step("first claim", claim("a", now), models.ClaimTaken)
		step("second claim", claim("a", now), models.ClaimInFlight)
		if err := st.FinishInboundDelivery(ctx, "ep", "a"); err != nil {
			t.Fatalf("Finish: %v", err)
		}
		step("claim after finish", claim("a", now), models.ClaimDone)

		step("claim b", claim("b", now), models.ClaimTaken)
		if err := st.ReleaseInboundDelivery(ctx, "ep", "b"); err != nil {
			t.Fatalf("Release: %v", err)
		}
		step("claim after release", claim("b", now), models.ClaimTaken)

		step("claim c", claim("c", now.Add(-11*time.Minute)), models.ClaimTaken)
		step("takeover of abandoned claim", claim("c", now), models.ClaimTaken)
		step("claim after takeover", claim("c", now), models.ClaimInFlight)

		step("claim d", claim("d", now.Add(-time.Hour)), models.ClaimTaken)
		if err := st.DeleteInboundDeliveriesBefore(ctx, now); err != nil {
			t.Fatalf("DeleteInboundDeliveriesBefore: %v", err)
		}
		step("claim after sweep", claim("d", now), models.ClaimTaken)
		step("recent claim survives sweep", claim("c", now), models.ClaimInFlight)
	})
}
