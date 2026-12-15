package httpserver

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/pflege-de-labs/teamster/internal/authz"
	"github.com/pflege-de-labs/teamster/internal/bot"
	"github.com/pflege-de-labs/teamster/internal/config"
	"github.com/pflege-de-labs/teamster/internal/cryptutil"
	"github.com/pflege-de-labs/teamster/internal/graph"
	"github.com/pflege-de-labs/teamster/internal/i18n"
	"github.com/pflege-de-labs/teamster/internal/routing"
	"github.com/pflege-de-labs/teamster/internal/store"
)

// messenger is the slice of the Graph client the handlers depend on. It only
// reads: Graph cannot post to a channel as an application (ADR 0045).
type messenger interface {
	ListTeams() ([]graph.Team, error)
	HasInstalledApp(teamID, botID string) (bool, error)
	ListChannels(teamID string) ([]graph.Channel, error)
}

// brokerGraph is the slice of graph.BrokerClient the delegated Teams/Channels
// handlers depend on -- Graph calls made per admin, with a bearer token this
// service obtained through Keycloak's broker endpoint, rather than with the
// app-only credential messenger uses. See ADR 0037 and broker.go.
type brokerGraph interface {
	EntraToken(ctx context.Context, issuer, alias, keycloakAccessToken string) (string, error)
	MyTeams(ctx context.Context, entraToken string) ([]graph.Team, error)
	MyChannels(ctx context.Context, entraToken, teamID string) ([]graph.Channel, error)
}

// botSender is the slice of the Bot Connector client the inbound handlers and
// chat delivery depend on: replying in the same chat a code or an install came
// from, and sending or editing the message an alert produces. Taking an
// interface rather than *bot.Client keeps this package depending on the shape
// of a reply, not on how it is authenticated or sent.
type botSender interface {
	SendMessage(ctx context.Context, ref bot.ConversationReference, msg bot.Message) (string, error)
	UpdateMessage(ctx context.Context, ref bot.ConversationReference, activityID string, msg bot.Message) error
}

// telemetry is what this server records against. It is an interface so the
// package depends on the shape rather than the pipeline, and so a test can hand
// it one that remembers what it was told.
//
// ClientTransport is the same method internal/graph's own instrumentation
// interface declares, needed here so the broker client -- Graph calls made on
// an admin's own behalf, see broker.go -- is measured the same way as one
// made with the service's app-only credential.
type telemetry interface {
	ServerMiddleware(operation string) func(http.Handler) http.Handler
	RouteTag(next http.Handler) http.Handler
	DeliveryRecorded(ctx context.Context, route, outcome string)
	WebhookReceived(ctx context.Context, source, status string)
	InboundReceived(ctx context.Context, endpoint, state string)
	RenderFailed(ctx context.Context, templateID, stage string)
	MCPToolCalled(ctx context.Context, tool, outcome string)
	ClientTransport(base http.RoundTripper) http.RoundTripper
}

// sampler is what processEvent tells about every event it sees, so the admin
// UI can complete label keys and values (ADR 0041). It must not block.
type sampler interface {
	Observe(labels, annotations map[string]string)
}

type Server struct {
	// whoPageSize is how many users "Who can?" reads at a time.
	whoPageSize int
	log         *slog.Logger
	cfg         config.Config
	store       store.Store
	graph       messenger
	bot         botSender
	channels    ChannelTransport
	router      *routing.Router
	draining    atomic.Bool
	engine      *authz.Engine
	// unchecked counts deferred requests answered without a record check.
	unchecked  atomic.Int64
	metrics    telemetry
	text       *i18n.Bundle
	directory  *directoryCache
	installs   *installCache
	oidc       *oidcProvider
	botAuth    *botAuthenticator
	httpServer *http.Server

	// broker and sealer are nil unless auth.broker.enabled: a deployment that
	// wants no delegated Teams/Channels constructs neither, and every code
	// path that would use them checks the config flag first. See broker.go.
	broker brokerGraph
	sealer *cryptutil.Sealer

	// inboundSealer seals universal-endpoint secrets; nil without webhook.secret-key.
	inboundSealer *cryptutil.Sealer

	// samples is nil when nothing samples, as in most tests.
	samples sampler

	// adminAPI is /api behind authorization, which MCP tools call in-process.
	adminAPI http.Handler
	// adminRoutes is the bare mux behind adminAPI, asked which pattern a path reaches.
	adminRoutes *http.ServeMux

	// people is nil unless the bot is configured: messages then cannot name
	// the people an addressed route delivers to (ADR 0063).
	people peopleFinder

	// now is the clock delivery stamps claims from. It is a field so a test
	// can move time forward past a claim's staleness cutoff without waiting.
	now func() time.Time
}

// headerGrace bounds how long a client may dawdle over request headers, which
// is the cheapest slow-client attack to mount.
const headerGrace = 10 * time.Second

func readHeaderTimeout(readTimeout time.Duration) time.Duration {
	if readTimeout > 0 && readTimeout < headerGrace {
		return readTimeout
	}
	return headerGrace
}

// NewServer returns an error rather than starting without an authorizer: a
// policy file that does not parse would otherwise leave every check to fall
// through to whatever the zero value decides.
func NewServer(logger *slog.Logger, cfg config.Config, store store.Store, graphClient messenger, botClient botSender, channels ChannelTransport, tel telemetry, samples sampler, opts ...Option) (*http.Server, error) {
	registerMIMETypes()

	engine, err := authz.NewEngine(authzSource{store})
	if err != nil {
		return nil, err
	}

	text, err := i18n.New(cfg.UI.LocaleDir, i18n.Parse(cfg.UI.Language))
	if err != nil {
		return nil, err
	}

	// Both are nil unless the feature is on: config.Validate already refuses a
	// deployment that enables it without a usable key, but this constructor
	// has its own tests that build a Config by hand, so it checks again rather
	// than trusting a Validate call it cannot see happened.
	var sealer *cryptutil.Sealer
	var brokerClient brokerGraph
	if cfg.Auth.Broker.Enabled {
		key, err := base64.StdEncoding.DecodeString(cfg.Auth.Broker.TokenEncryptionKey)
		if err != nil {
			return nil, fmt.Errorf("auth broker token encryption key: %w", err)
		}
		sealer, err = cryptutil.NewSealer(key)
		if err != nil {
			return nil, fmt.Errorf("auth broker sealer: %w", err)
		}
		brokerClient = graph.NewBrokerClient(cfg.Graph.BaseURL, cfg.Auth.OIDCClientID, cfg.Auth.OIDCClientSecret, tel, time.Duration(cfg.Graph.TimeoutSec)*time.Second)
	}

	inboundSealer, err := newInboundSealer(cfg.Webhook)
	if err != nil {
		return nil, err
	}

	if channels == nil {
		channels = noChannels{}
	}

	api := &Server{
		log:       logger,
		cfg:       cfg,
		store:     store,
		graph:     graphClient,
		bot:       botClient,
		channels:  channels,
		router:    routing.New(store),
		engine:    engine,
		metrics:   tel,
		text:      text,
		now:       func() time.Time { return time.Now().UTC() },
		directory: newDirectoryCache(directoryTTL),
		installs:  newInstallCache(directoryTTL),
		oidc:      &oidcProvider{},
		broker:    brokerClient,
		sealer:    sealer,

		inboundSealer: inboundSealer,
		samples:       samples,
		whoPageSize:   usersPageSize,
	}
	for _, opt := range opts {
		opt(api)
	}

	mux := http.NewServeMux()
	// Probes answer before any authentication: a kubelet carries no credentials,
	// and a probe that needs them reports the wrong thing when they are wrong.
	mux.HandleFunc("/healthz", api.handleLive)
	mux.HandleFunc("/readyz", api.handleReady)
	mux.HandleFunc("/webhook/alertmanager", api.handleAlertmanager)
	mux.HandleFunc("/webhook/universal", api.handleUniversal)
	// A prefix, so the route label stays one string however many endpoints exist.
	mux.HandleFunc("/webhook/universal/", api.handleInbound)
	mux.HandleFunc("/webhook/broadcasts/", api.handleBroadcastStatus)
	// The one wildcard pattern in this server. Everything else registers a
	// prefix and trims it, but this path has two meaningful segments and a
	// secret, and naming them keeps r.Pattern -- and so the route label on
	// every metric -- one string rather than one per endpoint.
	mux.HandleFunc("/teamsv2/{team}/{channel}/{token}", api.handleTeamsV2)
	mux.HandleFunc("/teamsv2/", api.handleTeamsV2Unknown)

	// Registered only when the bot is fully configured, so a deployment that
	// wants no chat delivery exposes no unauthenticated path at all. It sits on
	// the plain mux beside the webhooks, not behind requireSession: Microsoft
	// authenticates this endpoint with its own signed token, and the catch-all
	// "/" route below would otherwise answer with a redirect to the login page
	// instead of a 405 or a 200.
	//
	// Registered without a method in the pattern, like the two webhooks above
	// it and for the same reason: the plain mux's own catch-all "/" (below)
	// matches every method, so "POST /bot/messages" would be the more specific
	// pattern only for a POST -- a GET would match nothing but "/" and would
	// be redirected to the login page after all. A literal, method-less
	// "/bot/messages" is more specific than "/" for every method at that path,
	// which is what lets handleBotMessages answer a GET with 405 itself.
	if botConfigured(cfg.Bot) {
		api.botAuth = newBotAuthenticator(cfg.Bot)
		mux.HandleFunc("/bot/messages", api.handleBotMessages)
	}

	adminMux := http.NewServeMux()
	adminMux.HandleFunc("/api/templates", api.handleTemplates)
	adminMux.HandleFunc("/api/templates/", api.handleTemplateByID)
	adminMux.HandleFunc("/api/destinations", api.handleDestinations)
	adminMux.HandleFunc("/api/destinations/", api.handleDestinationByID)
	adminMux.HandleFunc("/api/routes", api.handleRoutes)
	adminMux.HandleFunc("/api/routes/", api.handleRouteByID)
	adminMux.HandleFunc("/api/routes/global-default", api.handleGlobalDefault)
	adminMux.HandleFunc("/api/webhooks", api.handleWebhookEndpoints)
	adminMux.HandleFunc("/api/webhooks/", api.handleWebhookEndpointByID)
	adminMux.HandleFunc("/api/tokens", api.handleAccessTokens)
	adminMux.HandleFunc("/api/tokens/", api.handleAccessTokenByID)
	adminMux.HandleFunc("/api/universal-endpoints", api.handleUniversalEndpoints)
	adminMux.HandleFunc("/api/universal-endpoints/", api.handleUniversalEndpointByID)
	adminMux.HandleFunc("/api/templates/preview", api.handlePreview)
	adminMux.HandleFunc("/api/templates/source-defaults", api.handleSourceDefaults)
	adminMux.HandleFunc("/api/routing/graph", api.handleRoutingGraph)
	adminMux.HandleFunc("/api/routing/templates", api.handleTemplateGraph)
	adminMux.HandleFunc("/api/routing/match", api.handleRoutingMatch)
	adminMux.HandleFunc("/api/samples", api.handleSamples)
	adminMux.HandleFunc("/admin/principals", api.handlePrincipalSearch)
	adminMux.HandleFunc("/api/config/export", api.handleExport)
	adminMux.HandleFunc("/api/config/import", api.handleImport)
	adminMux.HandleFunc("/api/recipients/link", api.handleLinkRecipient)
	// Unconditional, unlike the self-service page below: turning the bot off
	// does not delete the recipients a deployment already linked, and an admin
	// still has to be able to see and unlink them.
	adminMux.HandleFunc("/api/recipients", api.handleRecipients)
	adminMux.HandleFunc("/api/recipients/", api.handleRecipientByID)
	// Registered only alongside /bot/messages: a code minted here can never be
	// redeemed on a deployment that never registered the endpoint it would be
	// typed into, so offering the page (and the nav link to it, in
	// layout.templ) would tell someone to talk to a bot that does not exist.
	if botConfigured(cfg.Bot) {
		adminMux.HandleFunc("/admin/notifications", api.handleNotificationsPage)
		adminMux.HandleFunc("/admin/notifications/link", api.handleMintLink)
		adminMux.HandleFunc("/admin/notifications/cancel", api.formPostTo("/admin/notifications", api.cancelLink))
		adminMux.HandleFunc("/admin/notifications/unlink", api.formPostTo("/admin/notifications", api.unlinkNotifications))
		adminMux.HandleFunc("/admin/notifications/setup", api.formPostTo("/admin/notifications", api.setupOwnChat))
	}
	// Only where the app is installed for everyone; the page has nothing to
	// show otherwise (ADR 0059).
	if botConfigured(cfg.Bot) && cfg.Bot.GlobalInstall {
		adminMux.HandleFunc("/admin/people", api.handlePeoplePage)
		adminMux.HandleFunc("/admin/people/install", api.formPostTo("/admin/people", api.requestInstallRun))
		adminMux.HandleFunc("/api/people/runs/latest", api.handlePeopleRuns)
		adminMux.HandleFunc("/api/people/install", api.handlePeopleInstall)
	}
	adminMux.HandleFunc("/admin/teams", api.handleTeamsPage)
	adminMux.HandleFunc("/admin/recipients", api.handleRecipientsPage)
	adminMux.HandleFunc("/admin/recipients/delete", api.formPostTo("/admin/recipients", api.deleteRecipientForm))
	adminMux.HandleFunc("/api/grants", api.handleGrants)
	adminMux.HandleFunc("/api/grants/role", api.handleRoleGrants)
	adminMux.HandleFunc("/api/grants/", api.handleGrantByID)
	adminMux.HandleFunc("/api/graph/teams", api.handleGraphTeams)
	adminMux.HandleFunc("/api/graph/teams/", api.handleGraphChannels)
	adminMux.HandleFunc("/api/graph/my-teams", api.handleMyTeams)
	adminMux.HandleFunc("/api/graph/my-teams/", api.handleMyChannels)
	adminMux.HandleFunc("/admin", api.handleAdminPage)
	adminMux.HandleFunc("/admin/routing", api.handleRoutingPage)
	adminMux.HandleFunc("/admin/permissions", api.handlePermissionsPage)
	adminMux.HandleFunc("/admin/templates", methodRoute(api.handleTemplateList, api.handleTemplateSave))
	adminMux.HandleFunc("GET /admin/templates/new", api.handleTemplateNew)
	adminMux.HandleFunc("GET /admin/templates/{id}", api.handleTemplateRecord)
	adminMux.HandleFunc("POST /admin/templates/delete", api.formPostFunc(api.recordTarget("templates", typeTemplate), api.deleteTemplate))
	adminMux.HandleFunc("POST /admin/templates/source-defaults", api.formPost("templates", api.saveSourceDefaults))
	adminMux.HandleFunc("/admin/destinations", methodRoute(api.handleDestinationList, api.handleDestinationSave))
	adminMux.HandleFunc("GET /admin/destinations/new", api.handleDestinationNew)
	adminMux.HandleFunc("GET /admin/destinations/{id}", api.handleDestinationRecord)
	adminMux.HandleFunc("POST /admin/destinations/delete", api.formPostFunc(destinationTarget(true), api.deleteDestination))
	adminMux.HandleFunc("POST /admin/destinations/default", api.formPostFunc(destinationTarget(false), api.setDefaultDestination))
	adminMux.HandleFunc("/admin/routes", api.resourceRoute("routes", api.formPost("routes", api.saveRoute)))
	adminMux.HandleFunc("/admin/routes/delete", api.formPost("routes", api.deleteRoute))
	adminMux.HandleFunc("/admin/routes/global-default", api.formPost("routes", api.saveGlobalDefault))
	adminMux.HandleFunc("/admin/webhooks", methodRoute(api.handleWebhookList, api.handleWebhookSave))
	adminMux.HandleFunc("GET /admin/webhooks/new", api.handleWebhookNew)
	adminMux.HandleFunc("GET /admin/webhooks/{id}", api.handleWebhookRecord)
	adminMux.HandleFunc("POST /admin/webhooks/rotate", api.handleWebhookRotate)
	adminMux.HandleFunc("POST /admin/webhooks/delete", api.formPostFunc(api.recordTarget("webhooks", typeWebhookEndpoint), api.deleteWebhookEndpoint))
	adminMux.HandleFunc("/admin/access", api.handleAccessPage)
	adminMux.HandleFunc("/admin/access/webhooks", api.formPostTo("/admin/access", api.webhookLevelForm))
	adminMux.HandleFunc("/api/access/webhooks", api.handleWebhookLevelAPI)
	adminMux.HandleFunc("/admin/access/messages", api.formPostTo("/admin/access", api.messageLevelForm))
	adminMux.HandleFunc("/admin/broadcasts", api.handleBroadcastsPage)
	adminMux.HandleFunc("/api/broadcasts", api.handleBroadcasts)
	adminMux.HandleFunc("/api/access/messages", api.handleMessageLevelAPI)
	adminMux.HandleFunc("/admin/sharing/grant", api.handleShareForm)
	adminMux.HandleFunc("/admin/sharing/revoke", api.handleUnshareForm)
	adminMux.HandleFunc("/admin/sharing/batch", api.handleShareBatchForm)
	adminMux.HandleFunc("/api/sharing", api.handleSharingAPI)
	adminMux.HandleFunc("/api/sharing/", api.handleSharingAPI)
	adminMux.HandleFunc("/admin/groups", api.handleGroupsPage)
	adminMux.HandleFunc("/admin/groups/save", api.handleGroupSave)
	adminMux.HandleFunc("/admin/groups/delete", api.formPostTo("/admin/groups", api.deleteGroupForm))
	adminMux.HandleFunc("/admin/groups/members/add", api.handleGroupMemberForm(true))
	adminMux.HandleFunc("/admin/groups/members/remove", api.handleGroupMemberForm(false))
	adminMux.HandleFunc("/api/groups", api.handleGroupsAPI)
	adminMux.HandleFunc("/api/groups/", api.handleGroupByID)
	adminMux.HandleFunc("/admin/users", api.handleUsersPage)
	adminMux.HandleFunc("/admin/users/disable", api.formPostTo("/admin/users", api.disableUserForm))
	adminMux.HandleFunc("/admin/users/enable", api.formPostTo("/admin/users", api.enableUserForm))
	adminMux.HandleFunc("/api/users", api.handleUsersAPI)
	adminMux.HandleFunc("/api/users/disabled", api.handleUserDisabledAPI)
	adminMux.HandleFunc("/admin/audit", api.handleAuditPage)
	adminMux.HandleFunc("/api/audit", api.handleAuditAPI)
	adminMux.HandleFunc("/admin/tokens", api.handleTokensPage)
	adminMux.HandleFunc("/admin/tokens/new", api.handleTokenForm)
	adminMux.HandleFunc("/admin/tokens/delete", api.formPostTo("/admin/tokens", api.revokeAccessTokenForm))
	if cfg.MCP.Enabled {
		adminMux.HandleFunc("/admin/tokens/mcp/new", api.handleMCPTokenForm)
		adminMux.HandleFunc("/admin/tokens/mcp/delete", api.formPostTo("/admin/tokens", api.revokeMCPTokenForm))
	}
	adminMux.HandleFunc("/admin/grants", api.resourceRoute("grants", api.formPost("grants", api.saveGrant)))
	adminMux.HandleFunc("/admin/grants/delete", api.formPost("grants", api.deleteGrant))
	adminMux.HandleFunc("/", api.handleAssets)

	authMux := http.NewServeMux()
	authMux.HandleFunc("/admin/login", api.handleLoginPage)
	authMux.HandleFunc("/admin/auth/start", api.handleAuthStart)
	authMux.HandleFunc("/admin/auth/callback", api.handleAuthCallback)
	authMux.HandleFunc("/admin/logout", api.handleLogout)
	// Choosing a language needs no session: the login page is the first thing
	// somebody reads in the wrong one.
	authMux.HandleFunc("/admin/language", api.handleLanguage)
	authMux.HandleFunc("/admin/timezone", api.handleTimeZone)

	// The stylesheet, icons and scripts are public: the login page needs them
	// before anyone has a session, and none of them is sensitive.
	for _, asset := range []string{
		"/favicon.ico", "/site.webmanifest", "/styles.css",
		"/preview.js", "/sources.js", "/pickers.js", "/principal-picker.js", "/tangle.js", "/routing.js", "/language.js", "/timezone.js", "/nav.js", "/record.js", "/tabs.js", "/permissions.js", "/access-check.js", "/editor.js", "/flags/", "/icons/", "/vendor/",
	} {
		mux.HandleFunc(asset, api.handleAssets)
	}

	api.adminRoutes = adminMux
	api.adminAPI = api.authorize(adminMux)
	mux.Handle("/api/", api.apiAuth(api.adminAPI))
	// Method-less like /bot/messages, so a wrong method reaches the handler rather than the login redirect.
	// The SDK guard 403s a loopback hop with a foreign Host (sidecar proxy); /mcp is bearer-only, so rebinding gains nothing.
	if cfg.MCP.Enabled {
		mux.Handle("/mcp", api.mcpAuth(mcp.NewStreamableHTTPHandler(api.mcpServerFor, &mcp.StreamableHTTPOptions{Stateless: true, DisableLocalhostProtection: true})))
	}
	// Clients probe here for OAuth metadata (MCP's after a 401); a login redirect would read as a broken server.
	mux.Handle("/.well-known/", http.NotFoundHandler())
	mux.Handle("/admin/login", authMux)
	mux.Handle("/admin/auth/", authMux)
	mux.Handle("/admin/logout", authMux)
	mux.Handle("/admin/language", authMux)
	mux.Handle("/admin/timezone", authMux)
	// Every signed-in user may read their own user info, role or not.
	mux.Handle("/admin/userinfo", api.requireSession(http.HandlerFunc(api.handleUserInfoPage)))
	mux.Handle("/admin/me", api.requireSession(http.HandlerFunc(api.handleMyAccess)))
	mux.Handle("/admin", api.requireSession(api.authorize(adminMux)))
	mux.Handle("/admin/", api.requireSession(api.authorize(adminMux)))
	mux.Handle("/", api.requireSession(api.authorize(adminMux)))

	// No BaseContext: it would have to be the context that a signal cancels,
	// and cancelling every in-flight request the moment SIGTERM arrives is the
	// opposite of the draining shutdown in ADR 0003.
	api.httpServer = &http.Server{
		Addr: cfg.Server.Addr,
		// RouteTag sits beside the mux on purpose: see its comment. The
		// instrumentation on the outside cannot see a pattern the mux wrote
		// into a request that localized had already copied.
		Handler:           tel.ServerMiddleware("teamster")(api.logging(api.localized(tel.RouteTag(mux)))),
		ReadHeaderTimeout: readHeaderTimeout(cfg.Server.ReadTimeout),
		ReadTimeout:       cfg.Server.ReadTimeout,
		WriteTimeout:      cfg.Server.WriteTimeout,
		IdleTimeout:       cfg.Server.IdleTimeout,
		// TLS handshake and connection errors, which no handler sees.
		ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	// Shutdown flips readiness before it starts draining, so traffic stops
	// arriving while the in-flight requests finish.
	api.httpServer.RegisterOnShutdown(func() { api.draining.Store(true) })

	return api.httpServer, nil
}
