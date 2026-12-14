package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pflege-de-labs/teamster/internal/config"
	"github.com/pflege-de-labs/teamster/internal/models"
	"github.com/pflege-de-labs/teamster/internal/store"
)

func validConfig(t *testing.T) *config.Config {
	t.Helper()

	return &config.Config{
		Server:   config.ServerConfig{Addr: "127.0.0.1:0", ShutdownTimeout: 5 * time.Second},
		Database: config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "serve.db")},
		Webhook:  config.WebhookConfig{Token: "token", MaxRecipients: 100, FanoutConcurrency: 8, TransformTimeout: time.Second, MaxTransformOutputs: 20},
		Admin:    config.AdminConfig{Username: "admin", Password: "pass"},
		Audit:    config.AuditConfig{Database: true, PruneInterval: time.Hour, QueueSize: 16},
		Graph: config.GraphConfig{
			TenantID:     "tenant",
			ClientID:     "client",
			ClientSecret: "secret",
			BaseURL:      "http://127.0.0.1:1",
			TimeoutSec:   1,
		},
	}
}

// serve runs the command on the ports cfg names, port 0 in these tests, and
// returns the addresses it bound: picking a free port first races with
// parallel tests that pick the same one.
func serve(ctx context.Context, t *testing.T, cfg *config.Config) (server, metrics string, done <-chan error) {
	t.Helper()

	bound := make(chan [2]string, 1)
	errs := make(chan error, 1)
	cmd := &ServeCmd{ready: func(server, metrics string) { bound <- [2]string{server, metrics} }}
	go func() { errs <- cmd.Run(ctx, cfg) }()

	select {
	case addrs := <-bound:
		return addrs[0], addrs[1], errs
	case err := <-errs:
		t.Fatalf("Run() returned before listening: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the server never listened")
	}
	return "", "", errs
}

func TestServeShutsDownWhenTheContextIsCancelled(t *testing.T) {
	t.Parallel()

	cfg := validConfig(t)
	cfg.Server.Addr = "127.0.0.1:0"

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	addr, _, done := serve(ctx, t, cfg)

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Get(fmt.Sprintf("http://%s/admin", addr))
	if err != nil {
		t.Fatalf("GET /admin: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Errorf("GET /admin = %d, want a redirect to the login page", resp.StatusCode)
	}

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run() = %v, want a clean shutdown", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run() did not return after the context was cancelled")
	}

	// An HTTP answer, not a TCP connect: a parallel test may already have bound the freed port.
	probe := &http.Client{Timeout: time.Second}
	if resp, err := probe.Get(fmt.Sprintf("http://%s/healthz", addr)); err == nil {
		_ = resp.Body.Close()
		t.Error("the server still answers after shutdown")
	}
}

// bot.NewClient is only reached once cfg.Bot.Configured() reports true; this
// pins that ServeCmd actually takes that branch, and that the anonymous
// botSender-shaped interface variable it assigns the client through compiles
// and serves without error, rather than only ever exercising the "bot left
// nil" path every other serve test uses.
func TestServeConstructsABotClientWhenConfigured(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		global bool
	}{
		{name: "bot only"},
		// The reconciler starts too, and stops with the process.
		{name: "installing for everyone", global: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := validConfig(t)
			cfg.Server.Addr = "127.0.0.1:0"
			cfg.Bot = config.BotConfig{
				TenantID:     "tenant",
				ClientID:     "bot-client",
				ClientSecret: "secret",
				TimeoutSec:   10,
				MetadataURL:  "https://bot.invalid/.well-known/openid-configuration",
				DirectoryTTL: 24 * time.Hour,
				Pacing: config.PacingConfig{
					Strategy: "process", Rate: 20, Burst: 20, ConversationRate: 0.5, ConversationBurst: 7,
					Retries: 3, MaxRetryWait: 30 * time.Second,
				},
			}
			if tt.global {
				cfg.Bot.GlobalInstall, cfg.Bot.AppID = true, "app"
				cfg.Bot.ReconcileInterval, cfg.Bot.ReverifyInterval = time.Hour, 24*time.Hour
				cfg.Bot.InstallConcurrency = 1
			}

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			addr, _, done := serve(ctx, t, cfg)

			resp, err := http.Get(fmt.Sprintf("http://%s/healthz", addr))
			if err != nil {
				t.Fatalf("GET /healthz: %v", err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("GET /healthz = %d, want 200", resp.StatusCode)
			}

			cancel()

			select {
			case err := <-done:
				if err != nil {
					t.Errorf("Run() = %v, want a clean shutdown", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("Run() did not return after the context was cancelled")
			}
		})
	}
}

func TestServeReturnsImmediatelyOnAnAlreadyCancelledContext(t *testing.T) {
	t.Parallel()

	cfg := validConfig(t)
	cfg.Server.Addr = "127.0.0.1:0"

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := (&ServeCmd{}).Run(ctx, cfg); err != nil {
		t.Errorf("Run() = %v, want nil", err)
	}
}

func TestServeErrors(t *testing.T) {
	t.Parallel()

	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("occupy port: %v", err)
	}
	t.Cleanup(func() { _ = occupied.Close() })

	tests := []struct {
		name    string
		mutate  func(*config.Config)
		wantErr string
	}{
		{
			name:    "incomplete config",
			mutate:  func(cfg *config.Config) { cfg.Admin.Password = "" },
			wantErr: "config validation",
		},
		{
			name:    "database cannot be opened",
			mutate:  func(cfg *config.Config) { cfg.Database.Path = filepath.Join(t.TempDir(), "missing", "serve.db") },
			wantErr: "open db",
		},
		{
			name:    "address is already in use",
			mutate:  func(cfg *config.Config) { cfg.Server.Addr = occupied.Addr().String() },
			wantErr: "listen on",
		},
		{
			name:    "address is not parseable",
			mutate:  func(cfg *config.Config) { cfg.Server.Addr = "not-an-address" },
			wantErr: "listen on",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := validConfig(t)
			tt.mutate(cfg)

			err := (&ServeCmd{}).Run(context.Background(), cfg)
			if err == nil {
				t.Fatalf("Run() = nil error, want %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Run() = %v, want an error containing %q", err, tt.wantErr)
			}
		})
	}
}

// Metrics run beside the service: their own listener, scrapeable while it
// serves, gone when it stops. The OTLP interval is an hour, so the only export
// that can reach the collector is the one shutdown forces — which is what makes
// this a test of the shutdown order and not just of the wiring.
func TestServeExportsMetricsAndStopsThem(t *testing.T) {
	t.Parallel()

	var (
		mu       sync.Mutex
		exports  int
		received = func() int { mu.Lock(); defer mu.Unlock(); return exports }
	)
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		exports++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer collector.Close()

	cfg := validConfig(t)
	cfg.Server.Addr = "127.0.0.1:0"
	cfg.Metrics = config.MetricsConfig{
		Enabled:         true,
		Addr:            "127.0.0.1:0",
		Path:            "/metrics",
		Prometheus:      true,
		OTLPEndpoint:    strings.TrimPrefix(collector.URL, "http://"),
		OTLPProtocol:    "http",
		OTLPInsecure:    true,
		OTLPInterval:    time.Hour,
		ShutdownTimeout: 5 * time.Second,
		ServiceName:     "teamster-test",
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	addr, metricsAddr, done := serve(ctx, t, cfg)

	// Drive one request so there is something to export, then scrape it.
	if resp, err := http.Get(fmt.Sprintf("http://%s/healthz", addr)); err == nil {
		_ = resp.Body.Close()
	}

	resp, err := http.Get(fmt.Sprintf("http://%s/metrics", metricsAddr))
	if err != nil {
		t.Fatalf("scrape: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /metrics = %d, want 200", resp.StatusCode)
	}
	// The gauge reads the store, so its presence proves the callback was
	// registered against a database that is still open.
	if !strings.Contains(string(body), "teamster_active_events") {
		t.Errorf("the exposition carries no active events gauge:\n%s", body)
	}

	if got := received(); got != 0 {
		t.Fatalf("the collector received %d exports before shutdown, want none", got)
	}

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run() = %v, want a clean shutdown", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Run() did not return after the context was cancelled")
	}

	if got := received(); got == 0 {
		t.Error("shutting down exported nothing, so the last window of metrics is lost")
	}
	// As in TestServeShutsDownWhenTheContextIsCancelled: ask for an answer, not a connect.
	probe := &http.Client{Timeout: time.Second}
	if resp, err := probe.Get("http://" + metricsAddr + cfg.Metrics.Path); err == nil {
		_ = resp.Body.Close()
		t.Error("the metrics listener still answers after shutdown")
	}
}

func TestWebhookTokenWarning(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		configToken string
		issue       bool
		wantWarning bool
	}{
		{name: "config token", configToken: "token"},
		{name: "issued token", issue: true},
		{name: "neither", wantWarning: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := validConfig(t)
			cfg.Webhook.Token = tt.configToken
			st, err := store.Open(t.Context(), storeOptions(cfg, store.MigrateAuto))
			if err != nil {
				t.Fatalf("open store: %v", err)
			}
			t.Cleanup(func() { _ = st.Close() })
			if tt.issue {
				if _, err := st.CreateAccessToken(t.Context(), models.AccessToken{Name: "a", TokenHash: "h"}); err != nil {
					t.Fatalf("CreateAccessToken: %v", err)
				}
			}

			if got := webhookTokenWarning(t.Context(), cfg, st); (got != "") != tt.wantWarning {
				t.Errorf("webhookTokenWarning() = %q, want a warning: %v", got, tt.wantWarning)
			}
		})
	}
}

// A root route without a selector used to match nothing and now takes every
// alert, so startup names it (ADR 0095).
func TestWarnCatchAllRoutes(t *testing.T) {
	t.Parallel()

	cfg := validConfig(t)
	st, err := store.Open(t.Context(), storeOptions(cfg, store.MigrateAuto))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	dest, err := st.CreateDestination(t.Context(), models.Destination{Name: "d", TeamID: "t", ChannelID: "c"})
	if err != nil {
		t.Fatalf("CreateDestination: %v", err)
	}
	parent, err := st.CreateRoute(t.Context(), models.Route{Name: "catch-all", DestinationID: dest.ID})
	if err != nil {
		t.Fatalf("CreateRoute: %v", err)
	}
	for _, route := range []models.Route{
		{Name: "fallback", IsDefault: true, DestinationID: dest.ID},
		{Name: "critical", LabelSelector: map[string]string{"severity": "critical"}, DestinationID: dest.ID},
		{Name: "child", ParentID: parent.ID, DestinationID: dest.ID, TemplateID: "other"},
	} {
		if _, err := st.CreateRoute(t.Context(), route); err != nil {
			t.Fatalf("CreateRoute(%s): %v", route.Name, err)
		}
	}

	var out strings.Builder
	warnCatchAllRoutes(t.Context(), slog.New(slog.NewTextHandler(&out, nil)), st)
	if got := strings.Count(out.String(), "receives every alert"); got != 1 || !strings.Contains(out.String(), "route=catch-all") {
		t.Errorf("warnings = %q, want exactly one, naming catch-all", out.String())
	}
}

// A new installation starts with one default template per webhook, once.
func TestSeedPresets(t *testing.T) {
	t.Parallel()

	cfg := validConfig(t)
	st, err := store.Open(t.Context(), storeOptions(cfg, store.MigrateAuto))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	logger := slog.New(slog.DiscardHandler)

	for range 2 {
		if err := seedPresets(t.Context(), logger, st); err != nil {
			t.Fatalf("seedPresets: %v", err)
		}
	}
	templates, _ := st.ListTemplates(t.Context())
	if len(templates) != len(models.AllSources()) {
		t.Errorf("templates = %d, want one per source", len(templates))
	}
	defaults, _ := st.SourceDefaultTemplates(t.Context())
	for _, source := range models.AllSources() {
		if defaults[source] == "" {
			t.Errorf("%s has no default after seeding", source)
		}
	}

	_ = st.Close()
	if err := seedPresets(t.Context(), logger, st); err == nil {
		t.Error("seedPresets on a closed store reported no error")
	}
}

type fakeInboundSweeper struct{ cutoffs chan time.Time }

func (f fakeInboundSweeper) DeleteInboundDeliveriesBefore(_ context.Context, before time.Time) error {
	f.cutoffs <- before
	return nil
}

func TestSweepInboundDeliveriesDeletesOlderThanADay(t *testing.T) {
	t.Parallel()

	sw := fakeInboundSweeper{cutoffs: make(chan time.Time, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		sweepInboundDeliveries(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), sw)
	}()

	select {
	case got := <-sw.cutoffs:
		if d := time.Since(got) - 24*time.Hour; d < -time.Minute || d > time.Minute {
			t.Errorf("cutoff %v is not 24h before now", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no sweep ran")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("sweeper did not return after cancel")
	}
}
