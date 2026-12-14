package httpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/pflege-de-labs/teamster/internal/graph"
	"github.com/pflege-de-labs/teamster/internal/models"
	"github.com/pflege-de-labs/teamster/internal/routing"
)

const maxMatchBytes = 1 << 16

type graphNode struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	Detail   string `json:"detail,omitempty"`
	Selector string `json:"selector,omitempty"`
	Priority int    `json:"priority,omitempty"`
	Default  bool   `json:"default,omitempty"`
	Greedy   bool   `json:"greedy,omitempty"`
	Missing  bool   `json:"missing,omitempty"`
	// AppMissing marks a destination whose team lacks the bot's app, so
	// nothing routed there arrives (ADR 0045).
	AppMissing bool `json:"app_missing,omitempty"`
	// Synthetic marks the global default route, which is built in rather than
	// stored.
	Synthetic bool `json:"synthetic,omitempty"`

	// A route renders with a template, but a template is not somewhere an alert
	// goes, so it is a label on the route rather than a node of its own.
	Template          string `json:"template,omitempty"`
	TemplateInherited bool   `json:"template_inherited,omitempty"`
	TemplateMissing   bool   `json:"template_missing,omitempty"`

	X int `json:"x"`
	Y int `json:"y"`
}

// Alerts flow left to right: what arrives, what decides, where it lands. The
// layout is computed here so it is deterministic and the tests can see it,
// leaving the browser to draw and to handle dragging.
const (
	columnGap = 300
	rowGap    = 104
	groupGap  = 64
)

// Every edge means "an alert can go this way". The kind says which step it is,
// so the drawing can say whether a child delivers as well as its parent or
// instead of it.
const (
	linkEnters   = "enters"
	linkRefines  = "refines"
	linkDelivers = "delivers"
	// linkDirect is the fallback for a Teams V2 endpoint without a linked
	// route: it posts to its channel, which no route decides (ADR 0094).
	linkDirect = "direct"
)

// Kinds of node an alert starts from: a routed webhook, or a Teams V2
// endpoint, which goes through its linked route when it has one.
const (
	nodeSource   = "source"
	nodeEndpoint = "endpoint"
)

// sourceNodeID is the node for a routed webhook.
func sourceNodeID(source string) string {
	return "source:" + source
}

// routedSources are the webhooks whose messages go through the router.
func routedSources() []string {
	return []string{models.SourceAlertmanager, models.SourceUniversal}
}

type graphLink struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"`
	Greedy bool   `json:"greedy,omitempty"`
}

func (s *Server) handleRoutingGraph(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	cfg, err := s.routingConfiguration(w, r)
	if err != nil {
		return
	}

	nodes, links := buildGraph(cfg, s.channelNamer(cfg.destinations))
	s.markMissingApps(ctx, nodes, cfg.destinations)
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes, "links": links})
}

func (s *Server) markMissingApps(ctx context.Context, nodes []graphNode, destinations []models.Destination) {
	teams := make([]string, len(destinations))
	teamOf := make(map[string]string, len(destinations))
	for i, d := range destinations {
		teams[i] = d.TeamID
		teamOf["destination:"+d.ID] = d.TeamID
	}
	states := s.installStates(ctx, teams)
	for i := range nodes {
		if teamID, ok := teamOf[nodes[i].ID]; ok && states[teamID] == installMissing {
			nodes[i].AppMissing = true
		}
	}
}

// handleTemplateGraph answers the second, smaller picture: which routes render
// with which template. It is a separate graph because "renders with" is not a
// step an alert takes, and drawing it over the flow made one arrow mean two
// things.
func (s *Server) handleTemplateGraph(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	cfg, err := s.routingConfiguration(w, r)
	if err != nil {
		return
	}

	nodes, links := buildTemplateGraph(cfg.routes, cfg.templates, cfg.sourceDefaults)
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes, "links": links})
}

// routingConfiguration reads what both pictures are drawn from, reporting the
// failure itself so each handler stays about its own graph.
type routingConfig struct {
	routes         []models.Route
	destinations   []models.Destination
	recipients     []models.Recipient
	templates      []models.Template
	endpoints      []models.WebhookEndpoint
	sourceDefaults map[string]string
}

func (s *Server) routingConfiguration(w http.ResponseWriter, r *http.Request) (routingConfig, error) {
	ctx := r.Context()
	var cfg routingConfig

	routes, err := s.store.ListRoutes(ctx)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err)
		return cfg, err
	}
	destinations, err := s.store.ListDestinations(ctx)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err)
		return cfg, err
	}
	recipients, err := s.store.ListRecipients(ctx)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err)
		return cfg, err
	}
	templates, err := s.store.ListTemplates(ctx)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err)
		return cfg, err
	}
	endpoints, err := s.store.ListWebhookEndpoints(ctx)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err)
		return cfg, err
	}
	// The same narrowing the admin page applies: an endpoint in a channel this
	// session may not see is not theirs to read.
	if endpoints, err = s.visibleWebhookEndpoints(r, endpoints); err != nil {
		writeError(w, r, http.StatusInternalServerError, err)
		return cfg, err
	}
	sourceDefaults, err := s.store.SourceDefaultTemplates(ctx)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err)
		return cfg, err
	}
	cfg = routingConfig{
		routes: routes, destinations: destinations, recipients: recipients, templates: templates,
		endpoints: endpoints, sourceDefaults: sourceDefaults,
	}
	return cfg, nil
}

// buildGraph draws the path an alert can take: the webhook it arrived at, the
// routes in evaluation order with children hanging off their parents, and the
// channels they deliver to. A route pointing at something deleted becomes a
// node marked missing rather than a dropped link, because that broken state is
// exactly what the view exists to show.
func buildGraph(cfg routingConfig, channelName func(teamID, channelID string) string) ([]graphNode, []graphLink) {
	routes, destinations, recipients, templates := cfg.routes, cfg.destinations, cfg.recipients, cfg.templates
	nodes := []graphNode{}
	links := []graphLink{}
	index := map[string]bool{}

	add := func(node graphNode) {
		if !index[node.ID] {
			index[node.ID] = true
			nodes = append(nodes, node)
		}
	}

	// One origin per routed webhook: a route that pins teamster_source is
	// reached from that one only (ADR 0052).
	for i, source := range routedSources() {
		add(graphNode{
			ID:     sourceNodeID(source),
			Kind:   nodeSource,
			Label:  sourceLabel(source),
			Detail: "POST /webhook/" + source,
			Y:      i * rowGap,
		})
	}

	ordered := evaluationOrder(routes)
	known := map[string]bool{}
	byID := map[string]models.Route{}
	for _, route := range ordered {
		known[route.ID] = true
		byID[route.ID] = route
	}

	templateNames := map[string]string{}
	for _, template := range templates {
		templateNames[template.ID] = template.Name
	}

	// A child sits one column right of its parent, so depth in the tree reads as
	// distance from the webhook.
	depths := routeDepths(ordered)
	effective := inheritedTargets(ordered)
	rows := map[int]int{}
	maxDepth := 0

	for _, route := range ordered {
		depth := depths[route.ID]
		if depth > maxDepth {
			maxDepth = depth
		}

		targets := effective[route.ID]
		node := graphNode{
			ID:       "route:" + route.ID,
			Kind:     "route",
			Label:    route.Name,
			Selector: selectorSummary(route.LabelSelector),
			Priority: route.Priority,
			Default:  route.IsDefault,
			Greedy:   route.Replaces(byID[route.ParentID]),
			X:        (1 + depth) * columnGap,
			Y:        rows[depth] * rowGap,
		}
		if targets.templateID != "" {
			node.TemplateInherited = route.TemplateID == ""
			if name, ok := templateNames[targets.templateID]; ok {
				node.Template = name
			} else {
				node.Template = targets.templateID
				node.TemplateMissing = true
			}
		}
		// A root pinned to a source no router input carries can never match.
		if route.ParentID == "" && len(enteredFrom(route)) == 0 {
			node.Detail = "unreachable: no routed webhook sends " + models.SourceLabel + "=" + route.LabelSelector[models.SourceLabel]
		}
		add(node)
		rows[depth]++

		// A child hangs off its parent, because that is the order it is
		// evaluated in; only a root is reached straight from the webhook.
		if route.ParentID != "" && known[route.ParentID] {
			links = append(links, graphLink{
				Source: "route:" + route.ParentID,
				Target: "route:" + route.ID,
				Kind:   linkRefines,
				Greedy: route.Replaces(byID[route.ParentID]),
			})
			continue
		}
		for _, source := range enteredFrom(route) {
			links = append(links, graphLink{Source: sourceNodeID(source), Target: "route:" + route.ID, Kind: linkEnters})
		}
	}

	// The global default is evaluated last, after every root, default included.
	var fallback string
	for _, destination := range destinations {
		if destination.IsDefault {
			fallback = destination.ID
		}
	}
	if fallback != "" {
		add(graphNode{
			ID:        "route:" + routing.GlobalDefaultRouteID,
			Kind:      "route",
			Label:     "Global default",
			Detail:    "built in — catches what no route claims",
			Synthetic: true,
			X:         columnGap,
			Y:         rows[0] * rowGap,
		})
		for _, source := range routedSources() {
			links = append(links, graphLink{Source: sourceNodeID(source), Target: "route:" + routing.GlobalDefaultRouteID, Kind: linkEnters})
		}
	}

	sinkColumn := (2 + maxDepth) * columnGap
	row := 0
	for _, destination := range destinations {
		add(graphNode{
			ID:     "destination:" + destination.ID,
			Kind:   "destination",
			Label:  destination.Name,
			Detail: channelName(destination.TeamID, destination.ChannelID),
			X:      sinkColumn,
			Y:      row * rowGap,
		})
		row++
	}

	// A person is a sink like a channel is, and a separate kind because it is
	// reached through a different transport and drawn differently.
	for _, recipient := range recipients {
		add(graphNode{
			ID:     "recipient:" + recipient.ID,
			Kind:   "recipient",
			Label:  recipientLabel(recipient),
			Detail: recipient.Subject,
			X:      sinkColumn,
			Y:      row * rowGap,
		})
		row++
	}

	// One node stands for everyone a message may name: who they are is only
	// known per message (ADR 0062).
	for _, route := range ordered {
		if effective[route.ID].addressed {
			add(graphNode{
				ID:     addressedNodeID,
				Kind:   nodeAddressed,
				Label:  "Any person named in the message",
				Detail: "recipients, or the teamster_recipient label",
				X:      sinkColumn,
				Y:      row * rowGap,
			})
			row++
			break
		}
	}

	if fallback != "" {
		links = append(links, graphLink{
			Source: "route:" + routing.GlobalDefaultRouteID,
			Target: "destination:" + fallback,
			Kind:   linkDelivers,
		})
	}

	missingTop := row*rowGap + groupGap
	missing := 0

	// Teams V2 endpoints sit under the routed webhooks; one with a linked route
	// enters it, one without posts straight to its channel (ADR 0094).
	linkedRoute := map[string]string{}
	for _, route := range ordered {
		if route.WebhookEndpointID != "" {
			linkedRoute[route.WebhookEndpointID] = "route:" + route.ID
		}
	}
	endpointTop := len(routedSources())*rowGap + groupGap
	for i, endpoint := range endpoints(cfg) {
		node := graphNode{
			ID:     "endpoint:" + endpoint.ID,
			Kind:   nodeEndpoint,
			Label:  "/teamsv2/" + endpoint.TeamSlug + "/" + endpoint.ChannelSlug,
			Detail: "POST, bypasses routing",
			Y:      endpointTop + i*rowGap,
		}
		routeNode, routed := linkedRoute[endpoint.ID]
		if routed {
			node.Detail = "POST, routed"
		}
		if endpoint.TemplateID != "" {
			if name, ok := templateNames[endpoint.TemplateID]; ok {
				node.Template = name
			} else {
				node.Template = endpoint.TemplateID
				node.TemplateMissing = true
			}
		}
		add(node)
		if routed {
			links = append(links, graphLink{Source: node.ID, Target: routeNode, Kind: linkEnters})
			continue
		}
		target := "destination:" + endpoint.DestinationID
		if !index[target] {
			add(graphNode{
				ID: target, Kind: "destination", Label: "missing destination", Detail: endpoint.DestinationID,
				Missing: true, X: sinkColumn, Y: missingTop + missing*rowGap,
			})
			missing++
		}
		links = append(links, graphLink{Source: node.ID, Target: target, Kind: linkDirect})
	}
	// One route can now deliver twice, so both targets are walked and each
	// draws its own link -- the same fan-out routing.collect produces.
	for _, route := range ordered {
		targets := effective[route.ID]
		for _, target := range []struct{ prefix, id, label string }{
			{"destination:", targets.destinationID, "missing destination"},
			{"recipient:", targets.recipientID, "missing recipient"},
		} {
			if target.id == "" {
				continue
			}
			nodeID := target.prefix + target.id
			if !index[nodeID] {
				add(graphNode{
					ID:      nodeID,
					Kind:    strings.TrimSuffix(target.prefix, ":"),
					Label:   target.label,
					Detail:  target.id,
					Missing: true,
					X:       sinkColumn,
					Y:       missingTop + missing*rowGap,
				})
				missing++
			}
			links = append(links, graphLink{Source: "route:" + route.ID, Target: nodeID, Kind: linkDelivers})
		}
		if targets.addressed {
			links = append(links, graphLink{Source: "route:" + route.ID, Target: addressedNodeID, Kind: linkDelivers})
		}
	}

	return nodes, links
}

// endpoints orders the Teams V2 endpoints by URL, so the drawing is stable.
func endpoints(cfg routingConfig) []models.WebhookEndpoint {
	out := append([]models.WebhookEndpoint(nil), cfg.endpoints...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].TeamSlug != out[j].TeamSlug {
			return out[i].TeamSlug < out[j].TeamSlug
		}
		return out[i].ChannelSlug < out[j].ChannelSlug
	})
	return out
}

// enteredFrom lists the routed webhooks whose messages a root route can see:
// the one its selector pins, or all of them.
func enteredFrom(route models.Route) []string {
	pinned := route.LabelSelector[models.SourceLabel]
	if pinned == "" {
		return routedSources()
	}
	if slices.Contains(routedSources(), pinned) {
		return []string{pinned}
	}
	return nil
}

// sourceLabel names a routed webhook in the picture.
func sourceLabel(source string) string {
	switch source {
	case models.SourceAlertmanager:
		return "Alertmanager webhook"
	case models.SourceUniversal:
		return "Universal webhook"
	}
	return source
}

// recipientLabel is what a person is called in the picture. Name is what an
// operator recognises, but it comes from Teams and nothing guarantees it is
// set, so the subject that identifies them is the fallback.
func recipientLabel(recipient models.Recipient) string {
	if recipient.Name != "" {
		return recipient.Name
	}
	return recipient.Subject
}

// buildTemplateGraph pairs each template with what renders with it: the routes
// that name it, and the webhooks it is the default of. A template nothing
// references has no edges, which is how an orphan shows up now that templates
// are not nodes in the flow.
func buildTemplateGraph(routes []models.Route, templates []models.Template, sourceDefaults map[string]string) ([]graphNode, []graphLink) {
	nodes := []graphNode{}
	links := []graphLink{}
	index := map[string]bool{}

	add := func(node graphNode) {
		if !index[node.ID] {
			index[node.ID] = true
			nodes = append(nodes, node)
		}
	}

	ordered := evaluationOrder(routes)
	effective := inheritedTargets(ordered)

	type user struct {
		node graphNode
		kind string
	}
	users := map[string][]user{}
	for _, route := range ordered {
		if target := effective[route.ID].templateID; target != "" {
			users[target] = append(users[target], user{kind: "renders", node: graphNode{
				ID:       "route:" + route.ID,
				Kind:     "route",
				Label:    route.Name,
				Selector: selectorSummary(route.LabelSelector),
				Priority: route.Priority,
				Default:  route.IsDefault,
			}})
		}
	}
	for _, source := range models.AllSources() {
		if id := sourceDefaults[source]; id != "" {
			users[id] = append(users[id], user{kind: "default", node: graphNode{
				ID:     "default:" + source,
				Kind:   nodeSource,
				Label:  sourceDefaultLabel(source),
				Detail: "default for messages nothing else renders",
			}})
		}
	}

	known := map[string]bool{}
	for _, template := range templates {
		known[template.ID] = true
	}

	row := 0
	drawTemplate := func(id, label string, isMissing bool) {
		node := graphNode{
			ID:      "template:" + id,
			Kind:    "template",
			Label:   label,
			Missing: isMissing,
			X:       0,
			Y:       row * rowGap,
		}
		if len(users[id]) == 0 {
			node.Detail = "nothing renders with it"
		}
		add(node)

		for _, u := range users[id] {
			u.node.X, u.node.Y = columnGap, row*rowGap
			add(u.node)
			links = append(links, graphLink{Source: "template:" + id, Target: u.node.ID, Kind: u.kind})
			row++
		}
		if len(users[id]) == 0 {
			row++
		}
	}

	for _, template := range templates {
		drawTemplate(template.ID, template.Name, false)
	}

	// A route rendering with a template that was deleted belongs here too: the
	// flow graph shows it delivering, and this one shows what it renders with.
	missing := make([]string, 0, len(users))
	for id := range users {
		if !known[id] {
			missing = append(missing, id)
		}
	}
	sort.Strings(missing)
	for _, id := range missing {
		drawTemplate(id, "missing template", true)
	}

	return nodes, links
}

// sourceDefaultLabel names a webhook's default in the template picture.
func sourceDefaultLabel(source string) string {
	if source == models.SourceTeamsV2 {
		return "Teams V2 webhooks"
	}
	return sourceLabel(source)
}

// evaluationOrder is the order the router reads routes in, so both pictures list
// them the way they are tried: highest priority first, the default last.
func evaluationOrder(routes []models.Route) []models.Route {
	ordered := append([]models.Route(nil), routes...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].IsDefault != ordered[j].IsDefault {
			return !ordered[i].IsDefault
		}
		if ordered[i].Priority != ordered[j].Priority {
			return ordered[i].Priority > ordered[j].Priority
		}
		return ordered[i].Name < ordered[j].Name
	})
	return ordered
}

// channelNamer resolves the ids a destination stores into the names an
// operator recognises. Graph is best effort here: the picture is still worth
// drawing when the directory is unreachable, so a failed lookup falls back to
// the raw ids rather than failing the request.
func (s *Server) channelNamer(destinations []models.Destination) func(teamID, channelID string) string {
	teamNames := map[string]string{}
	if teams, err := s.directory.Teams(s.graph.ListTeams); err == nil {
		for _, team := range teams {
			teamNames[team.ID] = team.Name
		}
	}

	channelNames := map[string]string{}
	fetched := map[string]bool{}
	for _, destination := range destinations {
		if destination.TeamID == "" || fetched[destination.TeamID] {
			continue
		}
		fetched[destination.TeamID] = true

		channels, err := s.directory.Channels(destination.TeamID, func() ([]graph.Channel, error) {
			return s.graph.ListChannels(destination.TeamID)
		})
		if err != nil {
			continue
		}
		for _, channel := range channels {
			channelNames[destination.TeamID+"/"+channel.ID] = channel.Name
		}
	}

	return func(teamID, channelID string) string {
		team := teamNames[teamID]
		if team == "" {
			team = teamID
		}
		channel := channelNames[teamID+"/"+channelID]
		if channel == "" {
			channel = channelID
		}
		return team + " › " + channel
	}
}

// routeDepths counts how far each route sits below a root, stopping at MaxDepth
// so a tree broken by a cycle still produces a drawing.
func routeDepths(routes []models.Route) map[string]int {
	byID := map[string]models.Route{}
	for _, route := range routes {
		byID[route.ID] = route
	}

	depths := map[string]int{}
	for _, route := range routes {
		depth := 0
		for parent, ok := byID[route.ParentID]; ok && depth < routing.MaxDepth; parent, ok = byID[parent.ParentID] {
			depth++
		}
		depths[route.ID] = depth
	}
	return depths
}

type routeTargets struct {
	destinationID string
	recipientID   string
	addressed     bool
	templateID    string
}

// addressedNodeID and nodeAddressed name the node for the people messages name.
const (
	addressedNodeID = "addressed"
	nodeAddressed   = "addressed"
)

// setsTarget reports whether a route names a target of its own, which replaces
// an inherited target of every kind (ADR 0047).
func setsTarget(route models.Route) bool {
	return route.DestinationID != "" || route.RecipientID != "" || route.Addressed
}

// inheritedTargets resolves every route's destination, recipient and template
// through its ancestors, stopping at a parent that is missing or at MaxDepth so
// a broken tree cannot loop here.
//
// This is the second implementation of the walk routing.collect does, because
// the picture is drawn from the whole tree rather than from one alert's path
// through it. The two have to agree: a graph that disagrees with routing is a
// picture of a system nobody is running.
func inheritedTargets(routes []models.Route) map[string]routeTargets {
	byID := map[string]models.Route{}
	for _, route := range routes {
		byID[route.ID] = route
	}

	effective := map[string]routeTargets{}
	for _, route := range routes {
		targets := routeTargets{templateID: route.TemplateID}
		// The nearest route that names a target decides all of it, as in
		// routing.collect; the template is inherited on its own.
		from, found := route, setsTarget(route)
		parent, ok := byID[route.ParentID]
		for depth := 0; ok && depth < routing.MaxDepth && (!found || targets.templateID == ""); depth++ {
			if !found && setsTarget(parent) {
				from, found = parent, true
			}
			if targets.templateID == "" {
				targets.templateID = parent.TemplateID
			}
			parent, ok = byID[parent.ParentID]
		}
		if found {
			targets.destinationID, targets.recipientID, targets.addressed = from.DestinationID, from.RecipientID, from.Addressed
			if from.Addressed {
				targets.destinationID, targets.recipientID = "", ""
			}
		}
		effective[route.ID] = targets
	}
	return effective
}

// selectorSummary renders a selector the way an operator writes it. Unlike the
// views version it leaves an empty selector empty, because a graph node shows
// nothing rather than prose about matching nothing.
func selectorSummary(selector map[string]string) string {
	if len(selector) == 0 {
		return ""
	}

	keys := make([]string, 0, len(selector))
	for key := range selector {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	pairs := make([]string, 0, len(keys))
	for _, key := range keys {
		pairs = append(pairs, key+"="+selector[key])
	}
	return strings.Join(pairs, ", ")
}

// matchRequest is the body of POST /api/routing/match; the MCP tool reuses it.
type matchRequest struct {
	Labels map[string]string `json:"labels"`
}

func (s *Server) handleRoutingMatch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxMatchBytes)

	var req matchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	answer, err := s.matchAnswer(ctx, req.Labels)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, answer)
}

// matchAnswer says which routes labels would take, and why; the endpoint preview reuses it.
func (s *Server) matchAnswer(ctx context.Context, labels map[string]string) (map[string]any, error) {
	result, err := s.router.Plan(ctx, labels)
	if err != nil {
		return nil, err
	}

	routes, err := s.store.ListRoutes(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[string]models.Route{}
	for _, route := range routes {
		byID[route.ID] = route
	}

	answer := map[string]any{
		"reason":      result.Reason,
		"explanation": explainResult(result, byID),
		"deliveries":  deliveryAnswers(result, byID),
		"nodes":       matchedNodes(result, labels),
	}
	// Every root whose selector matched, not just the first — nothing says two
	// independent routes cannot both name `severity=critical`, and both fire.
	if len(result.Roots) > 0 {
		routes := make([]map[string]any, 0, len(result.Roots))
		for _, id := range result.Roots {
			if root, ok := byID[id]; ok {
				routes = append(routes, routeAnswer(root))
			}
		}
		answer["routes"] = routes
	}
	return answer, nil
}

func routeAnswer(route models.Route) map[string]any {
	return map[string]any{
		"id":       route.ID,
		"name":     route.Name,
		"node":     "route:" + route.ID,
		"selector": selectorSummary(route.LabelSelector),
		"priority": route.Priority,
	}
}

func deliveryAnswers(result routing.Result, byID map[string]models.Route) []map[string]any {
	answers := make([]map[string]any, 0, len(result.Deliveries))
	for _, delivery := range result.Deliveries {
		route, ok := byID[delivery.RouteID]
		if !ok && delivery.RouteID == routing.GlobalDefaultRouteID {
			route = models.Route{ID: delivery.RouteID, Name: delivery.RouteName}
		}
		answer := map[string]any{
			"route":       routeAnswer(route),
			"kind":        delivery.Kind,
			"template_id": delivery.TemplateID,
			"reason":      delivery.Reason,
		}
		// Only the one its kind names: a chat delivery has no destination, and
		// reporting an empty one reads as "delivers nowhere".
		if delivery.DestinationID != "" {
			answer["destination_id"] = delivery.DestinationID
		}
		if delivery.RecipientID != "" {
			answer["recipient_id"] = delivery.RecipientID
		}
		answers = append(answers, answer)
	}
	return answers
}

// Every node on the path an alert takes, so the picture can highlight the whole
// fan-out rather than one route of it. The origin is the webhook the labels
// name, or every routed one when they name none.
func matchedNodes(result routing.Result, labels map[string]string) []string {
	nodes := make([]string, 0, len(result.Deliveries)*2+len(routedSources()))
	if len(result.Deliveries) > 0 {
		for _, source := range routedSources() {
			if pinned := labels[models.SourceLabel]; pinned == "" || pinned == source {
				nodes = append(nodes, sourceNodeID(source))
			}
		}
	}
	for _, delivery := range result.Deliveries {
		nodes = append(nodes, "route:"+delivery.RouteID)
		if delivery.DestinationID != "" {
			nodes = append(nodes, "destination:"+delivery.DestinationID)
		}
		if delivery.RecipientID != "" {
			nodes = append(nodes, "recipient:"+delivery.RecipientID)
		}
		if delivery.Kind == routing.DeliveryAddressed {
			nodes = append(nodes, addressedNodeID)
		}
	}
	return nodes
}

// explainResult is the human-readable half of a match: the machine-readable
// half is "reason" plus "deliveries", each carrying its own reason already.
// One matched root is by far the common case, so it keeps the exact wording
// this had before more than one root could match at all; two or more get
// their own paragraph rather than picking one to feature over the rest, since
// none of them is more the answer than another.
func explainResult(result routing.Result, byID map[string]models.Route) string {
	switch result.Reason {
	case routing.ReasonNoRoutes:
		return "no routes and no destinations are configured, so this alert would be rejected"
	case routing.ReasonNone:
		return "no route delivers this alert and there is no global default destination, so it would be rejected"
	case routing.ReasonGlobalDefault:
		return "no route claimed this alert, so it goes to the global default destination"
	}

	names := make([]string, 0, len(result.Deliveries))
	for _, delivery := range result.Deliveries {
		names = append(names, fmt.Sprintf("%q", delivery.RouteName))
	}

	if len(result.Roots) == 1 {
		root := byID[result.Roots[0]]
		opening := fmt.Sprintf("%q matched on %s, at priority %d", root.Name, selectorSummary(root.LabelSelector), root.Priority)
		switch {
		case result.Reason == routing.ReasonDefault:
			opening = fmt.Sprintf("no selector matched, so the default route %q takes it", root.Name)
		case len(root.LabelSelector) == 0:
			opening = fmt.Sprintf("%q has no selector, so it takes every alert, at priority %d", root.Name, root.Priority)
		}

		rootDelivers := false
		for _, delivery := range result.Deliveries {
			if delivery.RouteID == result.Roots[0] {
				rootDelivers = true
				break
			}
		}
		switch {
		case len(result.Deliveries) == 1 && rootDelivers:
			return opening
		case rootDelivers:
			return fmt.Sprintf("%s, and %d messages go out — from %s", opening, len(result.Deliveries), strings.Join(names, ", "))
		default:
			return fmt.Sprintf("%s, but a child route delivers instead of it — from %s", opening, strings.Join(names, ", "))
		}
	}

	rootNames := make([]string, 0, len(result.Roots))
	for _, id := range result.Roots {
		rootNames = append(rootNames, fmt.Sprintf("%q", byID[id].Name))
	}
	return fmt.Sprintf("%d routes matched — %s — and %d messages go out: %s",
		len(result.Roots), strings.Join(rootNames, ", "), len(result.Deliveries), strings.Join(names, ", "))
}
