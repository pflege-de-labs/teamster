package config

import (
	"encoding/base64"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/kong"
	kongyaml "github.com/alecthomas/kong-yaml"

	"github.com/pflege-de-labs/teamster/internal/cryptutil"
)

// testCLI mirrors the flag layout of cmd/teamster so the tests exercise the real
// kong wiring, including how kong-yaml maps nested YAML onto prefixed flags.
type testCLI struct {
	ConfigFile kong.ConfigFlag `name:"config" short:"c"`

	Config Config `embed:""`
}

func parse(t *testing.T, args []string, paths ...string) Config {
	t.Helper()

	cli := testCLI{}
	parser, err := kong.New(&cli,
		kong.Configuration(kongyaml.Loader, paths...),
		kong.DefaultEnvars("TEAMSTER"),
		kong.Writers(io.Discard, io.Discard),
		kong.Exit(func(int) { t.Fatal("kong exited") }),
	)
	if err != nil {
		t.Fatalf("kong.New: %v", err)
	}
	if _, err := parser.Parse(args); err != nil {
		t.Fatalf("parse %v: %v", args, err)
	}
	return cli.Config
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestParseExampleConfig(t *testing.T) {
	t.Parallel()

	got := parse(t, nil, "../../config.example.yaml")
	want := Config{
		Server: ServerConfig{
			Addr:            ":8080",
			ShutdownTimeout: 15 * time.Second,
			ReadTimeout:     15 * time.Second,
			WriteTimeout:    time.Minute,
			IdleTimeout:     2 * time.Minute,
		},
		UI: UIConfig{Language: "en"},
		Metrics: MetricsConfig{
			Addr:            "127.0.0.1:9090",
			Path:            "/metrics",
			Prometheus:      true,
			OTLPProtocol:    "http",
			OTLPInterval:    time.Minute,
			ShutdownTimeout: 5 * time.Second,
			ServiceName:     "teamster",
		},
		Database: DatabaseConfig{
			Driver: "sqlite", Path: "teamster.db", Migrate: "auto",
			Postgres:       PostgresConfig{Port: 5432, DBName: "teamster", User: "teamster", SSLMode: "require"},
			ConnectTimeout: 10 * time.Second,
		},
		Admin: AdminConfig{Username: "admin", Password: "change-me"},
		Auth: AuthConfig{
			OIDCDiscoveryURL: "https://login.example/auth/realms/internal/.well-known/openid-configuration",
			OIDCClientID:     "teamster",
			OIDCRedirectURL:  "https://teamster.example/admin/auth/callback",
			OIDCScopes:       []string{"profile", "email", "roles"},
			Claim:            "realm_access.roles",
			GroupsClaim:      "groups",
			ObjectIDClaim:    "oid",
			DefaultRole:      "viewer",
			SessionTTL:       12 * time.Hour,
			Broker:           BrokerConfig{IdPAlias: "microsoft"},
		},
		Graph: GraphConfig{
			TenantID:     "your-tenant-id",
			ClientID:     "your-client-id",
			ClientSecret: "your-client-secret",
			BaseURL:      "https://graph.microsoft.com/v1.0",
			Scope:        "https://graph.microsoft.com/.default",
			TimeoutSec:   10,
		},
		Bot: BotConfig{
			Pacing:      defaultPacing(),
			TenantType:  "single",
			Scope:       "https://api.botframework.com/.default",
			MetadataURL: "https://login.botframework.com/v1/.well-known/openidconfiguration",
			ServiceURL:  "https://smba.trafficmanager.net/teams/",
			TimeoutSec:  10,

			ReconcileInterval:   6 * time.Hour,
			ReverifyInterval:    168 * time.Hour,
			InstallConcurrency:  4,
			InlineInstallBudget: 5,
			DirectoryTTL:        24 * time.Hour,
		},
		Webhook: WebhookConfig{MaxRecipients: 100, FanoutConcurrency: 8, TransformTimeout: 200 * time.Millisecond, MaxTransformOutputs: 20},
		Samples: SamplesConfig{
			Enabled:         true,
			Retention:       720 * time.Hour,
			MaxValuesPerKey: 50,
			MaxValueLength:  200,
			LRUSize:         4096,
			FlushInterval:   5 * time.Minute,
		},
		Audit: AuditConfig{
			Database:       true,
			RetentionAge:   2160 * time.Hour,
			RetentionCount: 100000,
			PruneInterval:  time.Hour,
			QueueSize:      1024,
			NATS: AuditNATSConfig{
				SubjectPrefix: "teamster.audit", Stream: "TEAMSTER_AUDIT", Timeout: 5 * time.Second,
				BackfillInterval: 2 * time.Second, BackfillSettle: 5 * time.Second,
			},
		},
		Log: LogConfig{Level: "info", Format: "text"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parsed example config = %+v, want %+v", got, want)
	}
	if err := Validate(got); err != nil {
		t.Errorf("example config must be valid: %v", err)
	}
}

// TestParseExampleConfig cannot catch a misspelled bot: key or a broken
// prefix: every field config.example.yaml sets under bot: is either the zero
// value or kong's own tag default, so a mapping that reached nowhere would
// parse identically. Non-default values here prove bot- and its key names
// actually reach BotConfig.
func TestParseBotConfigFieldsMap(t *testing.T) {
	t.Parallel()

	body := strings.Join([]string{
		"bot:",
		"  tenant-id: bot-tenant",
		"  client-id: bot-client",
		"  client-secret: bot-secret",
		"  tenant-type: multi",
		"  token-url: https://login.example/bot-token",
		"  scope: https://bot.example/.default",
		"  metadata-url: https://bot.example/.well-known/openidconfiguration",
		"  timeout-sec: 42",
		"  global-install: true",
		"  app-id: app-1",
		"  catalog-app-id: cat-1",
		"  reconcile-interval: 1h",
		"  reverify-interval: 48h",
		"  install-concurrency: 2",
		"  inline-install-budget: 3",
		"  welcome-message: Hello",
		"  directory-ttl: 2h",
		"webhook:",
		"  token: t",
	}, "\n")

	got := parse(t, nil, writeConfig(t, body)).Bot
	want := BotConfig{
		Pacing:       defaultPacing(),
		TenantID:     "bot-tenant",
		ClientID:     "bot-client",
		ClientSecret: "bot-secret",
		TenantType:   "multi",
		TokenURL:     "https://login.example/bot-token",
		Scope:        "https://bot.example/.default",
		MetadataURL:  "https://bot.example/.well-known/openidconfiguration",
		ServiceURL:   "https://smba.trafficmanager.net/teams/",
		TimeoutSec:   42,

		GlobalInstall:       true,
		AppID:               "app-1",
		CatalogAppID:        "cat-1",
		ReconcileInterval:   time.Hour,
		ReverifyInterval:    48 * time.Hour,
		InstallConcurrency:  2,
		InlineInstallBudget: 3,
		WelcomeMessage:      "Hello",
		DirectoryTTL:        2 * time.Hour,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parsed Bot config = %+v, want %+v", got, want)
	}
}

func TestParseMCP(t *testing.T) {
	t.Parallel()

	if got := parse(t, nil, writeConfig(t, "webhook:\n  token: t\n")); got.MCP != (MCPConfig{}) {
		t.Errorf("MCP = %+v, want off by default", got.MCP)
	}
	got := parse(t, nil, writeConfig(t, "webhook:\n  token: t\nmcp:\n  enabled: true\n  read-only: true\n"))
	if want := (MCPConfig{Enabled: true, ReadOnly: true}); got.MCP != want {
		t.Errorf("MCP = %+v, want %+v", got.MCP, want)
	}
}

func TestParseAppliesTagDefaults(t *testing.T) {
	t.Parallel()

	got := parse(t, nil, writeConfig(t, "webhook:\n  token: t\n"))
	if got.Server.Addr != ":8080" {
		t.Errorf("Server.Addr = %q, want %q", got.Server.Addr, ":8080")
	}
	if got.Server.ShutdownTimeout != 15*time.Second {
		t.Errorf("Server.ShutdownTimeout = %s, want 15s", got.Server.ShutdownTimeout)
	}
	if got.Database.Path != "teamster.db" {
		t.Errorf("Database.Path = %q, want %q", got.Database.Path, "teamster.db")
	}
	if got.Graph.BaseURL != "https://graph.microsoft.com/v1.0" {
		t.Errorf("Graph.BaseURL = %q, want the Graph v1.0 endpoint", got.Graph.BaseURL)
	}
	if got.Graph.TimeoutSec != 10 {
		t.Errorf("Graph.TimeoutSec = %d, want 10", got.Graph.TimeoutSec)
	}
	wantSamples := SamplesConfig{
		Enabled: true, Retention: 720 * time.Hour, MaxValuesPerKey: 50,
		MaxValueLength: 200, LRUSize: 4096, FlushInterval: 5 * time.Minute,
	}
	if got.Samples != wantSamples {
		t.Errorf("Samples = %+v, want %+v", got.Samples, wantSamples)
	}
}

// Guards the ordering contract SearchPaths relies on: kong keeps the value from
// the last matching resolver, so later paths must be the more specific ones.
func TestParsePrecedence(t *testing.T) {
	t.Parallel()

	system := writeConfig(t, "server:\n  addr: \":1111\"\n")
	user := writeConfig(t, "server:\n  addr: \":2222\"\n")
	explicit := writeConfig(t, "server:\n  addr: \":3333\"\n")

	tests := []struct {
		name  string
		args  []string
		paths []string
		want  string
	}{
		{name: "later search path wins", paths: []string{system, user}, want: ":2222"},
		{name: "missing paths are skipped", paths: []string{"does-not-exist.yaml", system}, want: ":1111"},
		{name: "config flag beats search paths", args: []string{"--config", explicit}, paths: []string{system, user}, want: ":3333"},
		{name: "command line beats every file", args: []string{"--server-addr", ":4444"}, paths: []string{system, user}, want: ":4444"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := parse(t, tt.args, tt.paths...).Server.Addr; got != tt.want {
				t.Errorf("Server.Addr = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()

	valid := Config{
		Database: DatabaseConfig{Driver: "sqlite", Path: "teamster.db"},
		Webhook:  WebhookConfig{Token: "token", MaxRecipients: 100, FanoutConcurrency: 8, TransformTimeout: time.Second, MaxTransformOutputs: 20},
		Admin:    AdminConfig{Username: "admin", Password: "secret"},
		Graph:    GraphConfig{TenantID: "tenant", ClientID: "client", ClientSecret: "secret"},
	}

	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{name: "complete config", mutate: func(*Config) {}},
		{name: "missing tenant", mutate: func(c *Config) { c.Graph.TenantID = "" }, wantErr: "graph config is required"},
		{name: "missing client id", mutate: func(c *Config) { c.Graph.ClientID = "" }, wantErr: "graph config is required"},
		{name: "missing client secret", mutate: func(c *Config) { c.Graph.ClientSecret = "" }, wantErr: "graph config is required"},
		{name: "missing admin user", mutate: func(c *Config) { c.Admin.Username = "" }, wantErr: "admin username/password is required"},
		{name: "missing admin password", mutate: func(c *Config) { c.Admin.Password = "" }, wantErr: "admin username/password is required"},
		{name: "no webhook token", mutate: func(c *Config) { c.Webhook.Token = "" }},
		{name: "an external URL", mutate: func(c *Config) { c.Server.ExternalURL = "https://teamster.example.com" }},
		{name: "a relative external URL", mutate: func(c *Config) { c.Server.ExternalURL = "/admin" }, wantErr: `server-external-url must be an absolute http or https URL, not "/admin"`},
		{name: "an external URL of another scheme", mutate: func(c *Config) { c.Server.ExternalURL = "ftp://teamster.example.com" }, wantErr: `server-external-url must be an absolute http or https URL, not "ftp://teamster.example.com"`},
		{name: "a webhook URL", mutate: func(c *Config) { c.Server.WebhookURL = "https://teamster.example.com" }},
		{name: "a relative webhook URL", mutate: func(c *Config) { c.Server.WebhookURL = "/teamsv2" }, wantErr: `server-webhook-url must be an absolute http or https URL, not "/teamsv2"`},
		{name: "a webhook URL of another scheme", mutate: func(c *Config) { c.Server.WebhookURL = "ftp://teamster.example.com" }, wantErr: `server-webhook-url must be an absolute http or https URL, not "ftp://teamster.example.com"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := valid
			tt.mutate(&cfg)

			err := Validate(cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want nil", err)
			case tt.wantErr != "" && err == nil:
				t.Errorf("Validate() = nil, want %q", tt.wantErr)
			case tt.wantErr != "" && err.Error() != tt.wantErr:
				t.Errorf("Validate() = %q, want %q", err, tt.wantErr)
			}
		})
	}
}

// Documents where environment variables sit in the precedence chain: kong
// resolvers run before defaults, so a config file wins over $TEAMSTER_*.
func TestParseEnvPrecedence(t *testing.T) {
	file := writeConfig(t, "server:\n  addr: \":1111\"\n")
	t.Setenv("TEAMSTER_SERVER_ADDR", ":9999")

	if got := parse(t, nil, file).Server.Addr; got != ":1111" {
		t.Errorf("config file lost to the environment: Server.Addr = %q, want %q", got, ":1111")
	}
	if got := parse(t, nil).Server.Addr; got != ":9999" {
		t.Errorf("environment ignored without a config file: Server.Addr = %q, want %q", got, ":9999")
	}
	if got := parse(t, []string{"--server-addr", ":4444"}, file).Server.Addr; got != ":4444" {
		t.Errorf("command line lost: Server.Addr = %q, want %q", got, ":4444")
	}
}

// Failing closed: an issuer without accepted values would admit everyone the
// provider will authenticate.
// completeConfig is the smallest configuration Validate accepts, so a test can
// break one thing and see only that break.
func completeConfig() Config {
	return Config{
		Database: DatabaseConfig{Driver: "sqlite", Path: "teamster.db"},
		Webhook:  WebhookConfig{Token: "token", MaxRecipients: 100, FanoutConcurrency: 8, TransformTimeout: time.Second, MaxTransformOutputs: 20},
		Admin:    AdminConfig{Username: "admin", Password: "secret"},
		Graph:    GraphConfig{TenantID: "tenant", ClientID: "client", ClientSecret: "secret"},
		Auth: AuthConfig{
			OIDCDiscoveryURL: "https://login.example/auth/realms/internal/.well-known/openid-configuration",
			OIDCClientID:     "teamster",
			OIDCRedirectURL:  "https://teamster.example/admin/auth/callback",
			Claim:            "realm_access.roles",
		},
	}
}

// Metrics validation is gated on Enabled, so a deployment that wants none
// configures none — and one that wants them is refused a listener nobody could
// scrape.
func TestValidateMetrics(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{name: "disabled, and nothing else set", mutate: func(*Config) {}},
		{
			name: "enabled with the Prometheus exporter",
			mutate: func(c *Config) {
				c.Metrics = MetricsConfig{Enabled: true, Addr: "127.0.0.1:9090", Path: "/metrics", Prometheus: true}
			},
		},
		{
			name: "enabled with OTLP alone",
			mutate: func(c *Config) {
				c.Metrics = MetricsConfig{Enabled: true, OTLPEndpoint: "localhost:4318", OTLPInterval: time.Minute}
			},
		},
		{
			// Enabled and exporting nowhere is a listener nobody reads.
			name:    "enabled with no exporter at all",
			mutate:  func(c *Config) { c.Metrics = MetricsConfig{Enabled: true} },
			wantErr: "neither the Prometheus exporter nor an OTLP endpoint",
		},
		{
			name: "enabled without an address",
			mutate: func(c *Config) {
				c.Metrics = MetricsConfig{Enabled: true, Prometheus: true, Path: "/metrics"}
			},
			wantErr: "metrics addr is required",
		},
		{
			// Both listeners would bind, and the second would fail with an
			// error naming neither of them.
			name: "sharing the server's address",
			mutate: func(c *Config) {
				c.Server.Addr = ":8080"
				c.Metrics = MetricsConfig{Enabled: true, Prometheus: true, Addr: ":8080", Path: "/metrics"}
			},
			wantErr: "the address the server already listens on",
		},
		{
			// Port 0 is picked by the kernel per listener, so the two never clash.
			name: "both on an ephemeral port",
			mutate: func(c *Config) {
				c.Server.Addr = "127.0.0.1:0"
				c.Metrics = MetricsConfig{Enabled: true, Prometheus: true, Addr: "127.0.0.1:0", Path: "/metrics"}
			},
		},
		{
			name: "a path that is not one",
			mutate: func(c *Config) {
				c.Metrics = MetricsConfig{Enabled: true, Prometheus: true, Addr: "127.0.0.1:9090", Path: "metrics"}
			},
			wantErr: "must start with a slash",
		},
		{
			name: "an OTLP interval that never elapses",
			mutate: func(c *Config) {
				c.Metrics = MetricsConfig{Enabled: true, OTLPEndpoint: "localhost:4318"}
			},
			wantErr: "otlp-interval must be positive",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := completeConfig()
			tt.mutate(&cfg)

			err := Validate(cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want it accepted", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("Validate() = %v, want an error containing %q", err, tt.wantErr)
			}
		})
	}
}

// Bot validation is gated on all three credentials, mirroring metrics'
// Enabled gate: a deployment that wants no chat delivery configures none of
// them, and one that wants it may not configure only part of it.
func TestValidateBot(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{name: "disabled, and nothing else set", mutate: func(*Config) {}},
		{
			name: "all three credentials set",
			mutate: func(c *Config) {
				c.Bot = BotConfig{
					Pacing:   defaultPacing(),
					TenantID: "tenant", ClientID: "client", ClientSecret: "secret", TimeoutSec: 10,
					MetadataURL: "https://bot.example/.well-known/openidconfiguration", DirectoryTTL: time.Hour,
				}
			},
		},
		{
			name:    "tenant id alone",
			mutate:  func(c *Config) { c.Bot = BotConfig{Pacing: defaultPacing(), TenantID: "tenant"} },
			wantErr: "bot-client-id is required",
		},
		{
			name:    "client id alone",
			mutate:  func(c *Config) { c.Bot = BotConfig{Pacing: defaultPacing(), ClientID: "client"} },
			wantErr: "bot-client-secret is required",
		},
		{
			name: "single tenant without a tenant id",
			mutate: func(c *Config) {
				c.Bot = BotConfig{Pacing: defaultPacing(), ClientID: "client", ClientSecret: "secret", TimeoutSec: 10}
			},
			wantErr: "bot-tenant-id is required",
		},
		// A multi-tenant registration authenticates through the shared
		// botframework.com tenant, so its own tenant id carries no meaning
		// there and must not be demanded.
		{
			name: "multi tenant needs no tenant id",
			mutate: func(c *Config) {
				c.Bot = BotConfig{
					Pacing:   defaultPacing(),
					ClientID: "client", ClientSecret: "secret", TenantType: "multi", TimeoutSec: 10,
					MetadataURL: "https://bot.example/.well-known/openidconfiguration", DirectoryTTL: time.Hour,
				}
			},
		},
		{
			name: "an unknown tenant type",
			mutate: func(c *Config) {
				c.Bot = BotConfig{Pacing: defaultPacing(), TenantID: "tenant", ClientID: "client", ClientSecret: "secret", TenantType: "contoso", TimeoutSec: 10}
			},
			wantErr: "bot-tenant-type must be single or multi",
		},
		{
			name: "multi tenant is accepted",
			mutate: func(c *Config) {
				c.Bot = BotConfig{
					Pacing:   defaultPacing(),
					TenantID: "tenant", ClientID: "client", ClientSecret: "secret", TenantType: "multi", TimeoutSec: 10,
					MetadataURL: "https://bot.example/.well-known/openidconfiguration", DirectoryTTL: time.Hour,
				}
			},
		},
		// A zero timeout is http.Client{Timeout: 0}: no timeout at all, so a
		// send that never gets an answer hangs forever.
		{
			name: "timeout not configured",
			mutate: func(c *Config) {
				c.Bot = BotConfig{Pacing: defaultPacing(), TenantID: "tenant", ClientID: "client", ClientSecret: "secret"}
			},
			wantErr: "bot-timeout-sec must be positive",
		},
		{
			name: "a negative timeout",
			mutate: func(c *Config) {
				c.Bot = BotConfig{Pacing: defaultPacing(), TenantID: "tenant", ClientID: "client", ClientSecret: "secret", TimeoutSec: -1}
			},
			wantErr: "bot-timeout-sec must be positive",
		},
		{
			name: "metadata url not configured",
			mutate: func(c *Config) {
				c.Bot = BotConfig{Pacing: defaultPacing(), TenantID: "tenant", ClientID: "client", ClientSecret: "secret", TimeoutSec: 10}
			},
			wantErr: "bot-metadata-url is required",
		},
		{
			name: "metadata url not https",
			mutate: func(c *Config) {
				c.Bot = BotConfig{
					Pacing:   defaultPacing(),
					TenantID: "tenant", ClientID: "client", ClientSecret: "secret", TimeoutSec: 10,
					MetadataURL: "http://bot.example/.well-known/openidconfiguration",
				}
			},
			wantErr: "bot-metadata-url must be an https URL",
		},
		{
			name: "service url not https",
			mutate: func(c *Config) {
				c.Bot = BotConfig{
					Pacing:   defaultPacing(),
					TenantID: "tenant", ClientID: "client", ClientSecret: "secret", TimeoutSec: 10,
					MetadataURL: "https://bot.example/.well-known/openidconfiguration", DirectoryTTL: time.Hour,
					ServiceURL: "http://smba.example/",
				}
			},
			wantErr: "bot-service-url must be an https URL",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := completeConfig()
			tt.mutate(&cfg)

			err := Validate(cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want it accepted", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("Validate() = %v, want an error containing %q", err, tt.wantErr)
			}
		})
	}
}

// Broker validation is gated on Broker.Enabled, mirroring TestValidateBot: a
// deployment that wants no delegated Teams/Channels configures nothing.
func TestValidateAuthBroker(t *testing.T) {
	t.Parallel()

	validKey := base64.StdEncoding.EncodeToString(make([]byte, cryptutil.KeySize))

	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{name: "disabled, and nothing else set", mutate: func(*Config) {}},
		{
			name: "enabled and fully configured",
			mutate: func(c *Config) {
				c.Auth.Broker = BrokerConfig{Enabled: true, IdPAlias: "entra", TokenEncryptionKey: validKey}
			},
		},
		{
			name: "enabled without an idp alias",
			mutate: func(c *Config) {
				c.Auth.Broker = BrokerConfig{Enabled: true, TokenEncryptionKey: validKey}
			},
			wantErr: "auth-broker-idp-alias is required",
		},
		{
			name: "enabled without a discovery url",
			mutate: func(c *Config) {
				c.Auth.OIDCDiscoveryURL = ""
				c.Auth.Broker = BrokerConfig{Enabled: true, IdPAlias: "entra", TokenEncryptionKey: validKey}
			},
			wantErr: "auth-oidc-discovery-url is required",
		},
		{
			name: "the key is not base64",
			mutate: func(c *Config) {
				c.Auth.Broker = BrokerConfig{Enabled: true, IdPAlias: "entra", TokenEncryptionKey: "not base64!!"}
			},
			wantErr: "must be base64",
		},
		{
			name: "the key decodes to the wrong length",
			mutate: func(c *Config) {
				short := base64.StdEncoding.EncodeToString(make([]byte, 16))
				c.Auth.Broker = BrokerConfig{Enabled: true, IdPAlias: "entra", TokenEncryptionKey: short}
			},
			wantErr: "must decode to 32 bytes",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := completeConfig()
			tt.mutate(&cfg)

			err := Validate(cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want it accepted", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("Validate() = %v, want an error containing %q", err, tt.wantErr)
			}
		})
	}
}

// Configured is the gate the HTTP layer and ServeCmd share for whether the
// bot feature is on at all -- registering routes and the nav link, and
// whether to construct a bot.Client in the first place. It is deliberately
// its own check rather than a byproduct of Validate: a caller may hold a
// BotConfig that never went through Validate (most of this package's own
// tests do), and Configured must still answer sensibly.
func TestBotConfigConfigured(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cfg  BotConfig
		want bool
	}{
		{name: "zero value", cfg: BotConfig{}, want: false},
		{
			name: "fully configured, single tenant",
			cfg: BotConfig{
				Pacing:   defaultPacing(),
				TenantID: "tenant", ClientID: "client", ClientSecret: "secret",
				MetadataURL: "https://bot.example/.well-known/openidconfiguration",
			},
			want: true,
		},
		{
			name: "multi tenant needs no tenant id",
			cfg: BotConfig{
				Pacing:   defaultPacing(),
				ClientID: "client", ClientSecret: "secret", TenantType: "multi",
				MetadataURL: "https://bot.example/.well-known/openidconfiguration",
			},
			want: true,
		},
		{
			name: "single tenant without a tenant id is not configured",
			cfg: BotConfig{
				Pacing:   defaultPacing(),
				ClientID: "client", ClientSecret: "secret",
				MetadataURL: "https://bot.example/.well-known/openidconfiguration",
			},
			want: false,
		},
		{
			name: "missing client id",
			cfg: BotConfig{
				Pacing:   defaultPacing(),
				TenantID: "tenant", ClientSecret: "secret",
				MetadataURL: "https://bot.example/.well-known/openidconfiguration",
			},
			want: false,
		},
		{
			name: "missing client secret",
			cfg: BotConfig{
				Pacing:   defaultPacing(),
				TenantID: "tenant", ClientID: "client",
				MetadataURL: "https://bot.example/.well-known/openidconfiguration",
			},
			want: false,
		},
		{
			name: "missing metadata url",
			cfg:  BotConfig{Pacing: defaultPacing(), TenantID: "tenant", ClientID: "client", ClientSecret: "secret"},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.cfg.Configured(); got != tt.want {
				t.Errorf("Configured() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestValidateRefusesIncompleteOIDC(t *testing.T) {
	t.Parallel()

	complete := completeConfig()

	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{name: "complete", mutate: func(*Config) {}},
		{name: "no issuer means no OIDC, and the rest is ignored", mutate: func(c *Config) { c.Auth = AuthConfig{} }},
		{
			// No default role is a deployment where only the claim decides, and
			// a user it says nothing about gets nothing.
			name:   "no default role is allowed",
			mutate: func(c *Config) { c.Auth.DefaultRole = "" },
		},
		{
			name:    "a default role that is not a role",
			mutate:  func(c *Config) { c.Auth.DefaultRole = "superuser" },
			wantErr: "auth default-role must be admin, editor, viewer or empty",
		},
		{name: "issuer without a claim", mutate: func(c *Config) { c.Auth.Claim = "" }, wantErr: "auth claim is required"},
		{name: "issuer without a client id", mutate: func(c *Config) { c.Auth.OIDCClientID = "" }, wantErr: "oidc-client-id is required"},
		{name: "issuer without a redirect url", mutate: func(c *Config) { c.Auth.OIDCRedirectURL = "" }, wantErr: "oidc-redirect-url is required"},
		{name: "a public client needs no secret", mutate: func(c *Config) { c.Auth.OIDCClientSecret = "" }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := complete
			tt.mutate(&cfg)

			err := Validate(cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("Validate() = %v, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}

// A path alone reaches the provider verbatim and is refused there, far from the
// configuration that caused it.
func TestValidateRequiresAnAbsoluteRedirectURL(t *testing.T) {
	t.Parallel()

	base := Config{
		Database: DatabaseConfig{Driver: "sqlite", Path: "teamster.db"},
		Webhook:  WebhookConfig{Token: "token", MaxRecipients: 100, FanoutConcurrency: 8, TransformTimeout: time.Second, MaxTransformOutputs: 20},
		Admin:    AdminConfig{Username: "admin", Password: "secret"},
		Graph:    GraphConfig{TenantID: "tenant", ClientID: "client", ClientSecret: "secret"},
		Auth: AuthConfig{
			OIDCDiscoveryURL: "https://login.example/auth/realms/internal/.well-known/openid-configuration",
			OIDCClientID:     "teamster",
			Claim:            "realm_access.roles",
		},
	}

	tests := []struct {
		name     string
		redirect string
		wantErr  bool
	}{
		{name: "absolute https", redirect: "https://teamster.example/admin/auth/callback"},
		{name: "absolute http for local development", redirect: "http://localhost:8080/admin/auth/callback"},
		{name: "a path alone", redirect: "/admin/auth/callback", wantErr: true},
		{name: "host without a scheme", redirect: "teamster.example/admin/auth/callback", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := base
			cfg.Auth.OIDCRedirectURL = tt.redirect

			err := Validate(cfg)
			if tt.wantErr && err == nil {
				t.Errorf("Validate() = nil, want %q refused", tt.redirect)
			}
			if !tt.wantErr && err != nil {
				t.Errorf("Validate() = %v, want %q accepted", err, tt.redirect)
			}
		})
	}
}

func TestValidateSamples(t *testing.T) {
	t.Parallel()

	valid := SamplesConfig{
		Enabled: true, Retention: time.Hour, MaxValuesPerKey: 1,
		MaxValueLength: 1, LRUSize: 1, FlushInterval: time.Minute,
	}
	tests := []struct {
		name    string
		mutate  func(*SamplesConfig)
		wantErr string
	}{
		{name: "valid", mutate: func(*SamplesConfig) {}},
		{name: "disabled ignores the bounds", mutate: func(c *SamplesConfig) { *c = SamplesConfig{} }},
		{name: "retention", mutate: func(c *SamplesConfig) { c.Retention = 0 }, wantErr: "samples-retention"},
		{name: "values per key", mutate: func(c *SamplesConfig) { c.MaxValuesPerKey = 0 }, wantErr: "samples-max-values-per-key"},
		{name: "value length", mutate: func(c *SamplesConfig) { c.MaxValueLength = -1 }, wantErr: "samples-max-value-length"},
		{name: "lru size", mutate: func(c *SamplesConfig) { c.LRUSize = 0 }, wantErr: "samples-lru-size"},
		{name: "flush interval", mutate: func(c *SamplesConfig) { c.FlushInterval = 0 }, wantErr: "samples-flush-interval"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := valid
			tt.mutate(&cfg)
			err := validateSamples(cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("validateSamples() = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("validateSamples() = %v, want an error naming %s", err, tt.wantErr)
			}
		})
	}
}

func TestValidateAudit(t *testing.T) {
	t.Parallel()

	natsOK := AuditNATSConfig{URL: "nats://nats:4222", SubjectPrefix: "teamster.audit", Stream: "AUDIT", CreateStream: true, Timeout: time.Second}
	valid := AuditConfig{File: "-", Database: true, RetentionAge: time.Hour, PruneInterval: time.Minute, QueueSize: 1}
	tests := []struct {
		name    string
		mutate  func(*AuditConfig)
		wantErr string
	}{
		{name: "valid", mutate: func(*AuditConfig) {}},
		{name: "no limits", mutate: func(c *AuditConfig) { c.RetentionAge, c.RetentionCount = 0, 0 }},
		{name: "count only", mutate: func(c *AuditConfig) { c.RetentionAge, c.RetentionCount = 0, 10 }},
		{name: "negative age", mutate: func(c *AuditConfig) { c.RetentionAge = -time.Hour }, wantErr: "audit-retention-age"},
		{name: "negative count", mutate: func(c *AuditConfig) { c.RetentionCount = -1 }, wantErr: "audit-retention-count"},
		{name: "prune interval", mutate: func(c *AuditConfig) { c.PruneInterval = 0 }, wantErr: "audit-prune-interval"},
		{name: "queue size", mutate: func(c *AuditConfig) { c.QueueSize = 0 }, wantErr: "audit-queue-size"},
		{name: "unused bounds are not checked", mutate: func(c *AuditConfig) { *c = AuditConfig{} }},
		{name: "nats", mutate: func(c *AuditConfig) { c.NATS = natsOK }},
		{name: "nats without a prefix", mutate: func(c *AuditConfig) { c.NATS = natsOK; c.NATS.SubjectPrefix = "" }, wantErr: "audit-nats-subject-prefix"},
		{name: "nats wildcard prefix", mutate: func(c *AuditConfig) { c.NATS = natsOK; c.NATS.SubjectPrefix = "audit.>" }, wantErr: "audit-nats-subject-prefix"},
		{name: "nats trailing dot", mutate: func(c *AuditConfig) { c.NATS = natsOK; c.NATS.SubjectPrefix = "audit." }, wantErr: "audit-nats-subject-prefix"},
		{name: "nats stream to create", mutate: func(c *AuditConfig) { c.NATS = natsOK; c.NATS.Stream = "" }, wantErr: "audit-nats-stream"},
		{name: "nats timeout", mutate: func(c *AuditConfig) { c.NATS = natsOK; c.NATS.Timeout = 0 }, wantErr: "audit-nats-timeout"},
		{name: "backfill", mutate: func(c *AuditConfig) {
			c.NATS = natsOK
			c.NATS.Backfill, c.NATS.BackfillInterval, c.NATS.BackfillSettle = true, time.Second, time.Second
		}},
		{name: "backfill without the database", mutate: func(c *AuditConfig) {
			c.NATS = natsOK
			c.Database, c.NATS.Backfill, c.NATS.BackfillInterval = false, true, time.Second
		}, wantErr: "audit-nats-backfill needs audit-database"},
		{name: "backfill that never runs", mutate: func(c *AuditConfig) { c.NATS = natsOK; c.NATS.Backfill = true }, wantErr: "audit-nats-backfill-interval"},
		{name: "nats needs a queue", mutate: func(c *AuditConfig) { c.File = ""; c.NATS = natsOK; c.QueueSize = 0 }, wantErr: "audit-queue-size"},
		{name: "no retention needs no interval", mutate: func(c *AuditConfig) { c.RetentionAge, c.PruneInterval = 0, 0 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := valid
			tt.mutate(&cfg)
			err := validateAudit(cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("validateAudit() = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("validateAudit() = %v, want an error naming %s", err, tt.wantErr)
			}
		})
	}
}

func TestValidateGlobalInstall(t *testing.T) {
	t.Parallel()

	// bot is a configured bot with every global-install setting valid.
	bot := func(mutate func(*BotConfig)) func(*Config) {
		return func(c *Config) {
			c.Bot = BotConfig{
				Pacing:   defaultPacing(),
				TenantID: "tenant", ClientID: "client", ClientSecret: "secret", TimeoutSec: 10,
				MetadataURL:   "https://bot.example/.well-known/openidconfiguration",
				GlobalInstall: true, AppID: "app-1",
				ReconcileInterval: 6 * time.Hour, ReverifyInterval: 168 * time.Hour,
				InstallConcurrency: 4, InlineInstallBudget: 5, DirectoryTTL: 24 * time.Hour,
			}
			mutate(&c.Bot)
		}
	}

	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{name: "off, and nothing else set", mutate: func(*Config) {}},
		{name: "fully configured", mutate: bot(func(*BotConfig) {})},
		{name: "found by catalog id alone", mutate: bot(func(b *BotConfig) { b.AppID, b.CatalogAppID = "", "cat-1" })},
		{name: "only on request", mutate: bot(func(b *BotConfig) { b.ReconcileInterval = 0 })},
		{name: "no inline installs", mutate: bot(func(b *BotConfig) { b.InlineInstallBudget = 0 })},
		{name: "off ignores the install settings", mutate: bot(func(b *BotConfig) { b.GlobalInstall, b.AppID, b.InstallConcurrency = false, "", 0 })},
		{
			name:    "without a bot",
			mutate:  func(c *Config) { c.Bot = BotConfig{Pacing: defaultPacing(), GlobalInstall: true, AppID: "app-1"} },
			wantErr: "bot-global-install needs the bot configured",
		},
		{name: "no way to find the app", mutate: bot(func(b *BotConfig) { b.AppID = "" }), wantErr: "bot-app-id or bot-catalog-app-id"},
		{name: "reconciling back to back", mutate: bot(func(b *BotConfig) { b.ReconcileInterval = time.Minute }), wantErr: "bot-reconcile-interval must be 0 or at least"},
		{name: "a negative reconcile interval", mutate: bot(func(b *BotConfig) { b.ReconcileInterval = -time.Hour }), wantErr: "bot-reconcile-interval"},
		{name: "never reverified", mutate: bot(func(b *BotConfig) { b.ReverifyInterval = 0 }), wantErr: "bot-reverify-interval must be positive"},
		{name: "no install workers", mutate: bot(func(b *BotConfig) { b.InstallConcurrency = 0 }), wantErr: "bot-install-concurrency must be between"},
		{name: "too many install workers", mutate: bot(func(b *BotConfig) { b.InstallConcurrency = 17 }), wantErr: "bot-install-concurrency must be between"},
		{name: "a negative inline budget", mutate: bot(func(b *BotConfig) { b.InlineInstallBudget = -1 }), wantErr: "bot-inline-install-budget"},
		{name: "a bot without a directory ttl", mutate: bot(func(b *BotConfig) { b.GlobalInstall, b.DirectoryTTL = false, 0 }), wantErr: "bot-directory-ttl must be positive"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := completeConfig()
			tt.mutate(&cfg)

			err := Validate(cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want it accepted", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("Validate() = %v, want an error containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateWebhookFanout(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		webhook WebhookConfig
		wantErr string
	}{
		{name: "defaults", webhook: WebhookConfig{MaxRecipients: 100, FanoutConcurrency: 8, TransformTimeout: time.Second, MaxTransformOutputs: 20}},
		{name: "the cap itself", webhook: WebhookConfig{MaxRecipients: 1000, FanoutConcurrency: 1, TransformTimeout: time.Second, MaxTransformOutputs: 20}},
		{name: "nobody", webhook: WebhookConfig{MaxRecipients: 0, FanoutConcurrency: 8, TransformTimeout: time.Second, MaxTransformOutputs: 20}, wantErr: "webhook-max-recipients must be between"},
		{name: "a broadcast", webhook: WebhookConfig{MaxRecipients: 1001, FanoutConcurrency: 8, TransformTimeout: time.Second, MaxTransformOutputs: 20}, wantErr: "webhook-max-recipients must be between"},
		{name: "no workers", webhook: WebhookConfig{MaxRecipients: 100}, wantErr: "webhook-fanout-concurrency must be positive"},
		{name: "no transform time", webhook: WebhookConfig{MaxRecipients: 100, FanoutConcurrency: 8, MaxTransformOutputs: 20}, wantErr: "webhook-transform-timeout must be positive"},
		{name: "no transform outputs", webhook: WebhookConfig{MaxRecipients: 100, FanoutConcurrency: 8, TransformTimeout: time.Second}, wantErr: "webhook-max-transform-outputs must be positive"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := completeConfig()
			cfg.Webhook = tt.webhook
			cfg.Webhook.Token = "token"

			err := Validate(cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want it accepted", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("Validate() = %v, want an error containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateWebhookSecretKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		key     string
		wantErr string
	}{
		{name: "empty", key: ""},
		{name: "32 bytes", key: base64.StdEncoding.EncodeToString(make([]byte, cryptutil.KeySize))},
		{name: "not base64", key: "not base64!!", wantErr: "webhook-secret-key must be base64"},
		{name: "wrong length", key: base64.StdEncoding.EncodeToString(make([]byte, 16)), wantErr: "must decode to 32 bytes"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := completeConfig()
			cfg.Webhook = WebhookConfig{MaxRecipients: 100, FanoutConcurrency: 8, TransformTimeout: time.Second, MaxTransformOutputs: 20, Token: "token", SecretKey: tt.key}

			err := Validate(cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want it accepted", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("Validate() = %v, want an error containing %q", err, tt.wantErr)
			}
		})
	}
}

// defaultPacing is the pacing the tag defaults give, which a valid bot needs.
func defaultPacing() PacingConfig {
	return PacingConfig{
		Strategy: "process", Rate: 20, Burst: 20, ConversationRate: 0.5, ConversationBurst: 7,
		Retries: 3, MaxRetryWait: 30 * time.Second,
	}
}

func TestValidatePacing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mutate  func(*PacingConfig)
		wantErr string
	}{
		{name: "the defaults", mutate: func(*PacingConfig) {}},
		{name: "never retried", mutate: func(p *PacingConfig) { p.Retries = 0 }},
		{name: "no rate", mutate: func(p *PacingConfig) { p.Rate = 0 }, wantErr: "bot-pacing-rate"},
		{name: "no burst", mutate: func(p *PacingConfig) { p.Burst = 0 }, wantErr: "bot-pacing-burst"},
		{name: "no conversation rate", mutate: func(p *PacingConfig) { p.ConversationRate = -1 }, wantErr: "bot-pacing-conversation-rate"},
		{name: "no conversation burst", mutate: func(p *PacingConfig) { p.ConversationBurst = 0 }, wantErr: "bot-pacing-conversation-burst"},
		{name: "negative retries", mutate: func(p *PacingConfig) { p.Retries = -1 }, wantErr: "bot-pacing-retries"},
		{name: "no retry wait", mutate: func(p *PacingConfig) { p.MaxRetryWait = 0 }, wantErr: "bot-pacing-max-retry-wait"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := defaultPacing()
			tt.mutate(&cfg)
			err := validatePacing(cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("validatePacing() = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("validatePacing() = %v, want an error naming %s", err, tt.wantErr)
			}
		})
	}
}
