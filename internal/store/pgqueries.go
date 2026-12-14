package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pflege-de-labs/teamster/internal/store/pgdb"
	"github.com/pflege-de-labs/teamster/internal/store/sqlitedb"
)

// pgQueries presents pgdb's queries as the dialectQueries the adapter speaks.
//
// sqlc emits one package per dialect and Go has no structural satisfaction
// across packages, so the two Querier interfaces can never be one type even
// though they name the same statements. The parameter and row structs are
// generated from the same queries and are field for field identical, which
// makes them convertible -- so this shim is the whole cost of the second
// backend, and the compiler rejects it the moment the two shapes stop
// matching.
//
// It is written by hand, in the order sqlitedb.Querier declares. A statement
// added to the queries needs a method here too; the compiler says so.
type pgQueries struct {
	q *pgdb.Queries
}

func (p pgQueries) ClaimDirectoryRun(ctx context.Context, arg sqlitedb.ClaimDirectoryRunParams) (int64, error) {
	return p.q.ClaimDirectoryRun(ctx, pgdb.ClaimDirectoryRunParams(arg))
}

func (p pgQueries) ClearDefaultDestination(ctx context.Context) error {
	return p.q.ClearDefaultDestination(ctx)
}

func (p pgQueries) ClearDirectoryUserBlocked(ctx context.Context, aadObjectID string) error {
	return p.q.ClearDirectoryUserBlocked(ctx, aadObjectID)
}

func (p pgQueries) ClaimActiveEvent(ctx context.Context, arg sqlitedb.ClaimActiveEventParams) (sqlitedb.ActiveEvent, error) {
	row, err := p.q.ClaimActiveEvent(ctx, pgdb.ClaimActiveEventParams(arg))
	return sqlitedb.ActiveEvent(row), err
}

func (p pgQueries) ClaimActiveEventRecipient(ctx context.Context, arg sqlitedb.ClaimActiveEventRecipientParams) (sqlitedb.ActiveEventRecipient, error) {
	row, err := p.q.ClaimActiveEventRecipient(ctx, pgdb.ClaimActiveEventRecipientParams(arg))
	return sqlitedb.ActiveEventRecipient(row), err
}

func (p pgQueries) CompleteActiveEventClaim(ctx context.Context, arg sqlitedb.CompleteActiveEventClaimParams) (string, error) {
	return p.q.CompleteActiveEventClaim(ctx, pgdb.CompleteActiveEventClaimParams(arg))
}

func (p pgQueries) CompleteActiveEventRecipientClaim(ctx context.Context, arg sqlitedb.CompleteActiveEventRecipientClaimParams) (string, error) {
	return p.q.CompleteActiveEventRecipientClaim(ctx, pgdb.CompleteActiveEventRecipientClaimParams(arg))
}

func (p pgQueries) CountActiveEvents(ctx context.Context) (int64, error) {
	return p.q.CountActiveEvents(ctx)
}

func (p pgQueries) CountDestinations(ctx context.Context) (int64, error) {
	return p.q.CountDestinations(ctx)
}

func (p pgQueries) CountDestinationsWithoutBotTeam(ctx context.Context) (int64, error) {
	return p.q.CountDestinationsWithoutBotTeam(ctx)
}

func (p pgQueries) CountDirectoryUsersByState(ctx context.Context) ([]sqlitedb.CountDirectoryUsersByStateRow, error) {
	rows, err := p.q.CountDirectoryUsersByState(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.CountDirectoryUsersByStateRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.CountDirectoryUsersByStateRow(row))
	}
	return out, nil
}

func (p pgQueries) CreateAccessToken(ctx context.Context, arg sqlitedb.CreateAccessTokenParams) error {
	return p.q.CreateAccessToken(ctx, pgdb.CreateAccessTokenParams(arg))
}

func (p pgQueries) CreateBrokerToken(ctx context.Context, arg sqlitedb.CreateBrokerTokenParams) error {
	return p.q.CreateBrokerToken(ctx, pgdb.CreateBrokerTokenParams(arg))
}

func (p pgQueries) CreateDestination(ctx context.Context, arg sqlitedb.CreateDestinationParams) error {
	return p.q.CreateDestination(ctx, pgdb.CreateDestinationParams(arg))
}

func (p pgQueries) CreateGrant(ctx context.Context, arg sqlitedb.CreateGrantParams) error {
	return p.q.CreateGrant(ctx, pgdb.CreateGrantParams(arg))
}

func (p pgQueries) CreateLinkFlow(ctx context.Context, arg sqlitedb.CreateLinkFlowParams) error {
	return p.q.CreateLinkFlow(ctx, pgdb.CreateLinkFlowParams(arg))
}

func (p pgQueries) CreateLoginFlow(ctx context.Context, arg sqlitedb.CreateLoginFlowParams) error {
	return p.q.CreateLoginFlow(ctx, pgdb.CreateLoginFlowParams(arg))
}

func (p pgQueries) CreateRecipient(ctx context.Context, arg sqlitedb.CreateRecipientParams) error {
	return p.q.CreateRecipient(ctx, pgdb.CreateRecipientParams(arg))
}

func (p pgQueries) CreateRoute(ctx context.Context, arg sqlitedb.CreateRouteParams) error {
	return p.q.CreateRoute(ctx, pgdb.CreateRouteParams(arg))
}

func (p pgQueries) CreateSession(ctx context.Context, arg sqlitedb.CreateSessionParams) error {
	return p.q.CreateSession(ctx, pgdb.CreateSessionParams(arg))
}

func (p pgQueries) CreateTemplate(ctx context.Context, arg sqlitedb.CreateTemplateParams) error {
	return p.q.CreateTemplate(ctx, pgdb.CreateTemplateParams(arg))
}

func (p pgQueries) CreateWebhookEndpoint(ctx context.Context, arg sqlitedb.CreateWebhookEndpointParams) error {
	return p.q.CreateWebhookEndpoint(ctx, pgdb.CreateWebhookEndpointParams(arg))
}

func (p pgQueries) DeleteAccessToken(ctx context.Context, id string) error {
	return p.q.DeleteAccessToken(ctx, id)
}

func (p pgQueries) DeleteActiveEventCard(ctx context.Context, arg sqlitedb.DeleteActiveEventCardParams) error {
	return p.q.DeleteActiveEventCard(ctx, pgdb.DeleteActiveEventCardParams(arg))
}

func (p pgQueries) DeleteActiveEventRecipientCard(ctx context.Context, arg sqlitedb.DeleteActiveEventRecipientCardParams) error {
	return p.q.DeleteActiveEventRecipientCard(ctx, pgdb.DeleteActiveEventRecipientCardParams(arg))
}

func (p pgQueries) DeleteActiveEventRecipientsFor(ctx context.Context, recipientID string) error {
	return p.q.DeleteActiveEventRecipientsFor(ctx, recipientID)
}

func (p pgQueries) DeleteBotTeam(ctx context.Context, teamID string) error {
	return p.q.DeleteBotTeam(ctx, teamID)
}

func (p pgQueries) DeleteBrokerToken(ctx context.Context, sessionID string) error {
	return p.q.DeleteBrokerToken(ctx, sessionID)
}

func (p pgQueries) DeleteDestination(ctx context.Context, id string) error {
	return p.q.DeleteDestination(ctx, id)
}

func (p pgQueries) DeleteExpiredLinkFlows(ctx context.Context, expiresAt time.Time) error {
	return p.q.DeleteExpiredLinkFlows(ctx, expiresAt)
}

func (p pgQueries) DeleteExpiredLoginFlows(ctx context.Context, expiresAt time.Time) error {
	return p.q.DeleteExpiredLoginFlows(ctx, expiresAt)
}

func (p pgQueries) DeleteExpiredSessions(ctx context.Context, expiresAt time.Time) error {
	return p.q.DeleteExpiredSessions(ctx, expiresAt)
}

func (p pgQueries) DeleteGrant(ctx context.Context, id string) error {
	return p.q.DeleteGrant(ctx, id)
}

func (p pgQueries) DeleteGrantsForRole(ctx context.Context, role string) error {
	return p.q.DeleteGrantsForRole(ctx, role)
}

func (p pgQueries) DeleteLinkFlowsForSubject(ctx context.Context, subject string) error {
	return p.q.DeleteLinkFlowsForSubject(ctx, subject)
}

func (p pgQueries) DeleteRecipient(ctx context.Context, id string) error {
	return p.q.DeleteRecipient(ctx, id)
}

func (p pgQueries) DeleteRoute(ctx context.Context, id string) error {
	return p.q.DeleteRoute(ctx, id)
}

func (p pgQueries) DeleteSession(ctx context.Context, id string) error {
	return p.q.DeleteSession(ctx, id)
}

func (p pgQueries) DeleteTemplate(ctx context.Context, id string) error {
	return p.q.DeleteTemplate(ctx, id)
}

func (p pgQueries) DeleteWebhookEndpoint(ctx context.Context, id string) error {
	return p.q.DeleteWebhookEndpoint(ctx, id)
}

func (p pgQueries) FindDirectoryUserByMailKey(ctx context.Context, addressKey string) (sqlitedb.DirectoryUser, error) {
	row, err := p.q.FindDirectoryUserByMailKey(ctx, addressKey)
	return sqlitedb.DirectoryUser(row), err
}

func (p pgQueries) FindDirectoryUserByUPNKey(ctx context.Context, addressKey string) (sqlitedb.DirectoryUser, error) {
	row, err := p.q.FindDirectoryUserByUPNKey(ctx, addressKey)
	return sqlitedb.DirectoryUser(row), err
}

func (p pgQueries) FinishDirectoryRun(ctx context.Context, arg sqlitedb.FinishDirectoryRunParams) (int64, error) {
	return p.q.FinishDirectoryRun(ctx, pgdb.FinishDirectoryRunParams(arg))
}

func (p pgQueries) GetAccessTokenByHash(ctx context.Context, tokenHash string) (sqlitedb.AccessToken, error) {
	row, err := p.q.GetAccessTokenByHash(ctx, tokenHash)
	return sqlitedb.AccessToken(row), err
}

func (p pgQueries) GetActiveEvent(ctx context.Context, arg sqlitedb.GetActiveEventParams) (sqlitedb.ActiveEvent, error) {
	row, err := p.q.GetActiveEvent(ctx, pgdb.GetActiveEventParams(arg))
	return sqlitedb.ActiveEvent(row), err
}

func (p pgQueries) GetActiveEventRecipient(ctx context.Context, arg sqlitedb.GetActiveEventRecipientParams) (sqlitedb.ActiveEventRecipient, error) {
	row, err := p.q.GetActiveEventRecipient(ctx, pgdb.GetActiveEventRecipientParams(arg))
	return sqlitedb.ActiveEventRecipient(row), err
}

func (p pgQueries) GetBotTeam(ctx context.Context, teamID string) (sqlitedb.BotTeam, error) {
	row, err := p.q.GetBotTeam(ctx, teamID)
	return sqlitedb.BotTeam(row), err
}

func (p pgQueries) GetBrokerToken(ctx context.Context, sessionID string) (sqlitedb.BrokerToken, error) {
	row, err := p.q.GetBrokerToken(ctx, sessionID)
	return sqlitedb.BrokerToken(row), err
}

func (p pgQueries) GetDefaultDestination(ctx context.Context) (sqlitedb.Destination, error) {
	row, err := p.q.GetDefaultDestination(ctx)
	return sqlitedb.Destination(row), err
}

func (p pgQueries) GetDestination(ctx context.Context, id string) (sqlitedb.Destination, error) {
	row, err := p.q.GetDestination(ctx, id)
	return sqlitedb.Destination(row), err
}

func (p pgQueries) GetDirectoryRun(ctx context.Context, id string) (sqlitedb.DirectoryRun, error) {
	row, err := p.q.GetDirectoryRun(ctx, id)
	return sqlitedb.DirectoryRun(row), err
}

func (p pgQueries) GetDirectoryUser(ctx context.Context, aadObjectID string) (sqlitedb.DirectoryUser, error) {
	row, err := p.q.GetDirectoryUser(ctx, aadObjectID)
	return sqlitedb.DirectoryUser(row), err
}

func (p pgQueries) GetDirectoryUserByConversation(ctx context.Context, conversationID string) (sqlitedb.DirectoryUser, error) {
	row, err := p.q.GetDirectoryUserByConversation(ctx, conversationID)
	return sqlitedb.DirectoryUser(row), err
}

func (p pgQueries) GetRecipient(ctx context.Context, id string) (sqlitedb.Recipient, error) {
	row, err := p.q.GetRecipient(ctx, id)
	return sqlitedb.Recipient(row), err
}

func (p pgQueries) GetRecipientByConversation(ctx context.Context, conversationID string) (sqlitedb.Recipient, error) {
	row, err := p.q.GetRecipientByConversation(ctx, conversationID)
	return sqlitedb.Recipient(row), err
}

func (p pgQueries) GetRecipientBySubject(ctx context.Context, subject string) (sqlitedb.Recipient, error) {
	row, err := p.q.GetRecipientBySubject(ctx, subject)
	return sqlitedb.Recipient(row), err
}

func (p pgQueries) GetRoute(ctx context.Context, id string) (sqlitedb.Route, error) {
	row, err := p.q.GetRoute(ctx, id)
	return sqlitedb.Route(row), err
}

func (p pgQueries) GetSession(ctx context.Context, id string) (sqlitedb.Session, error) {
	row, err := p.q.GetSession(ctx, id)
	return sqlitedb.Session(row), err
}

func (p pgQueries) GetTemplate(ctx context.Context, id string) (sqlitedb.Template, error) {
	row, err := p.q.GetTemplate(ctx, id)
	return sqlitedb.Template(row), err
}

func (p pgQueries) GetWebhookEndpoint(ctx context.Context, id string) (sqlitedb.WebhookEndpoint, error) {
	row, err := p.q.GetWebhookEndpoint(ctx, id)
	return sqlitedb.WebhookEndpoint(row), err
}

func (p pgQueries) GetWebhookEndpointBySlug(ctx context.Context, arg sqlitedb.GetWebhookEndpointBySlugParams) (sqlitedb.WebhookEndpoint, error) {
	row, err := p.q.GetWebhookEndpointBySlug(ctx, pgdb.GetWebhookEndpointBySlugParams(arg))
	return sqlitedb.WebhookEndpoint(row), err
}

func (p pgQueries) LatestDirectoryRun(ctx context.Context) (sqlitedb.DirectoryRun, error) {
	row, err := p.q.LatestDirectoryRun(ctx)
	return sqlitedb.DirectoryRun(row), err
}

func (p pgQueries) ListAccessTokens(ctx context.Context) ([]sqlitedb.AccessToken, error) {
	rows, err := p.q.ListAccessTokens(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.AccessToken, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.AccessToken(row))
	}
	return out, nil
}

func (p pgQueries) ListActiveEvents(ctx context.Context, key string) ([]sqlitedb.ActiveEvent, error) {
	rows, err := p.q.ListActiveEvents(ctx, key)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.ActiveEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.ActiveEvent(row))
	}
	return out, nil
}

func (p pgQueries) ListActiveEventRecipients(ctx context.Context, key string) ([]sqlitedb.ActiveEventRecipient, error) {
	rows, err := p.q.ListActiveEventRecipients(ctx, key)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.ActiveEventRecipient, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.ActiveEventRecipient(row))
	}
	return out, nil
}

func (p pgQueries) ListBotTeams(ctx context.Context) ([]sqlitedb.BotTeam, error) {
	rows, err := p.q.ListBotTeams(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.BotTeam, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.BotTeam(row))
	}
	return out, nil
}

func (p pgQueries) ListDestinations(ctx context.Context) ([]sqlitedb.Destination, error) {
	rows, err := p.q.ListDestinations(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.Destination, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.Destination(row))
	}
	return out, nil
}

func (p pgQueries) ListGrants(ctx context.Context) ([]sqlitedb.Grant, error) {
	rows, err := p.q.ListGrants(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.Grant, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.Grant(row))
	}
	return out, nil
}

func (p pgQueries) ListRecipients(ctx context.Context) ([]sqlitedb.Recipient, error) {
	rows, err := p.q.ListRecipients(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.Recipient, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.Recipient(row))
	}
	return out, nil
}

func (p pgQueries) ListRoutes(ctx context.Context) ([]sqlitedb.Route, error) {
	rows, err := p.q.ListRoutes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.Route, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.Route(row))
	}
	return out, nil
}

func (p pgQueries) ListTemplates(ctx context.Context) ([]sqlitedb.Template, error) {
	rows, err := p.q.ListTemplates(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.Template, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.Template(row))
	}
	return out, nil
}

func (p pgQueries) ListWebhookEndpoints(ctx context.Context) ([]sqlitedb.WebhookEndpoint, error) {
	rows, err := p.q.ListWebhookEndpoints(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.WebhookEndpoint, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.WebhookEndpoint(row))
	}
	return out, nil
}

func (p pgQueries) MarkDefaultDestination(ctx context.Context, id string) (int64, error) {
	return p.q.MarkDefaultDestination(ctx, id)
}

func (p pgQueries) PruneDirectoryRuns(ctx context.Context, before sql.NullTime) (int64, error) {
	return p.q.PruneDirectoryRuns(ctx, before)
}

func (p pgQueries) PurgeDepartedDirectoryUsers(ctx context.Context, before time.Time) (int64, error) {
	return p.q.PurgeDepartedDirectoryUsers(ctx, before)
}

func (p pgQueries) ReapStaleClaim(ctx context.Context, arg sqlitedb.ReapStaleClaimParams) (int64, error) {
	return p.q.ReapStaleClaim(ctx, pgdb.ReapStaleClaimParams(arg))
}

func (p pgQueries) ReapStaleClaimRecipient(ctx context.Context, arg sqlitedb.ReapStaleClaimRecipientParams) (int64, error) {
	return p.q.ReapStaleClaimRecipient(ctx, pgdb.ReapStaleClaimRecipientParams(arg))
}

func (p pgQueries) RecordDirectoryInstallFailure(ctx context.Context, arg sqlitedb.RecordDirectoryInstallFailureParams) (int64, error) {
	return p.q.RecordDirectoryInstallFailure(ctx, pgdb.RecordDirectoryInstallFailureParams(arg))
}

func (p pgQueries) ReleaseActiveEventClaim(ctx context.Context, arg sqlitedb.ReleaseActiveEventClaimParams) error {
	return p.q.ReleaseActiveEventClaim(ctx, pgdb.ReleaseActiveEventClaimParams(arg))
}

func (p pgQueries) ReleaseActiveEventRecipientClaim(ctx context.Context, arg sqlitedb.ReleaseActiveEventRecipientClaimParams) error {
	return p.q.ReleaseActiveEventRecipientClaim(ctx, pgdb.ReleaseActiveEventRecipientClaimParams(arg))
}

func (p pgQueries) RotateWebhookEndpointToken(ctx context.Context, arg sqlitedb.RotateWebhookEndpointTokenParams) error {
	return p.q.RotateWebhookEndpointToken(ctx, pgdb.RotateWebhookEndpointTokenParams(arg))
}

func (p pgQueries) SetDirectoryUserInstalled(ctx context.Context, arg sqlitedb.SetDirectoryUserInstalledParams) (int64, error) {
	return p.q.SetDirectoryUserInstalled(ctx, pgdb.SetDirectoryUserInstalledParams(arg))
}

func (p pgQueries) TakeLinkFlow(ctx context.Context, code string) (sqlitedb.LinkFlow, error) {
	row, err := p.q.TakeLinkFlow(ctx, code)
	return sqlitedb.LinkFlow(row), err
}

func (p pgQueries) TakeLoginFlow(ctx context.Context, state string) (sqlitedb.LoginFlow, error) {
	row, err := p.q.TakeLoginFlow(ctx, state)
	return sqlitedb.LoginFlow(row), err
}

func (p pgQueries) TouchAccessToken(ctx context.Context, arg sqlitedb.TouchAccessTokenParams) error {
	return p.q.TouchAccessToken(ctx, pgdb.TouchAccessTokenParams(arg))
}

func (p pgQueries) TouchActiveEvent(ctx context.Context, arg sqlitedb.TouchActiveEventParams) error {
	return p.q.TouchActiveEvent(ctx, pgdb.TouchActiveEventParams(arg))
}

func (p pgQueries) TouchActiveEventRecipient(ctx context.Context, arg sqlitedb.TouchActiveEventRecipientParams) error {
	return p.q.TouchActiveEventRecipient(ctx, pgdb.TouchActiveEventRecipientParams(arg))
}

func (p pgQueries) UpdateBrokerToken(ctx context.Context, arg sqlitedb.UpdateBrokerTokenParams) error {
	return p.q.UpdateBrokerToken(ctx, pgdb.UpdateBrokerTokenParams(arg))
}

func (p pgQueries) UpdateDestination(ctx context.Context, arg sqlitedb.UpdateDestinationParams) error {
	return p.q.UpdateDestination(ctx, pgdb.UpdateDestinationParams(arg))
}

func (p pgQueries) UpdateRecipient(ctx context.Context, arg sqlitedb.UpdateRecipientParams) error {
	return p.q.UpdateRecipient(ctx, pgdb.UpdateRecipientParams(arg))
}

func (p pgQueries) UnlinkRoute(ctx context.Context, id string) error {
	return p.q.UnlinkRoute(ctx, id)
}

func (p pgQueries) UpdateRoute(ctx context.Context, arg sqlitedb.UpdateRouteParams) error {
	return p.q.UpdateRoute(ctx, pgdb.UpdateRouteParams(arg))
}

func (p pgQueries) UpdateTemplate(ctx context.Context, arg sqlitedb.UpdateTemplateParams) error {
	return p.q.UpdateTemplate(ctx, pgdb.UpdateTemplateParams(arg))
}

func (p pgQueries) UpdateWebhookEndpoint(ctx context.Context, arg sqlitedb.UpdateWebhookEndpointParams) error {
	return p.q.UpdateWebhookEndpoint(ctx, pgdb.UpdateWebhookEndpointParams(arg))
}

func (p pgQueries) ClearRecipientBlocked(ctx context.Context, id string) error {
	return p.q.ClearRecipientBlocked(ctx, id)
}

func (p pgQueries) MarkDirectoryUserBlocked(ctx context.Context, arg sqlitedb.MarkDirectoryUserBlockedParams) error {
	return p.q.MarkDirectoryUserBlocked(ctx, pgdb.MarkDirectoryUserBlockedParams(arg))
}

func (p pgQueries) MarkDirectoryUserRemoved(ctx context.Context, arg sqlitedb.MarkDirectoryUserRemovedParams) (int64, error) {
	return p.q.MarkDirectoryUserRemoved(ctx, pgdb.MarkDirectoryUserRemovedParams(arg))
}

func (p pgQueries) MarkDirectoryUsersDeparted(ctx context.Context, arg sqlitedb.MarkDirectoryUsersDepartedParams) (int64, error) {
	return p.q.MarkDirectoryUsersDeparted(ctx, pgdb.MarkDirectoryUsersDepartedParams(arg))
}

func (p pgQueries) MarkRecipientBlocked(ctx context.Context, arg sqlitedb.MarkRecipientBlockedParams) error {
	return p.q.MarkRecipientBlocked(ctx, pgdb.MarkRecipientBlockedParams(arg))
}

func (p pgQueries) DeleteEventSamplesSeenBefore(ctx context.Context, lastSeen time.Time) (int64, error) {
	return p.q.DeleteEventSamplesSeenBefore(ctx, lastSeen)
}

func (p pgQueries) DeleteExcessEventSampleValues(ctx context.Context, keep int64) (int64, error) {
	return p.q.DeleteExcessEventSampleValues(ctx, keep)
}

func (p pgQueries) ListDirectoryUserProblems(ctx context.Context, maxRows int64) ([]sqlitedb.DirectoryUser, error) {
	rows, err := p.q.ListDirectoryUserProblems(ctx, maxRows)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.DirectoryUser, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.DirectoryUser(row))
	}
	return out, nil
}

func (p pgQueries) ListDirectoryUsersDue(ctx context.Context, arg sqlitedb.ListDirectoryUsersDueParams) ([]sqlitedb.DirectoryUser, error) {
	rows, err := p.q.ListDirectoryUsersDue(ctx, pgdb.ListDirectoryUsersDueParams(arg))
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.DirectoryUser, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.DirectoryUser(row))
	}
	return out, nil
}

func (p pgQueries) ListEventSamples(ctx context.Context, maxRows int64) ([]sqlitedb.EventSample, error) {
	rows, err := p.q.ListEventSamples(ctx, maxRows)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.EventSample, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.EventSample(row))
	}
	return out, nil
}

func (p pgQueries) UpdateRecipientChatsForObjectID(ctx context.Context, arg sqlitedb.UpdateRecipientChatsForObjectIDParams) (int64, error) {
	return p.q.UpdateRecipientChatsForObjectID(ctx, pgdb.UpdateRecipientChatsForObjectIDParams(arg))
}

func (p pgQueries) UpsertBotTeam(ctx context.Context, arg sqlitedb.UpsertBotTeamParams) error {
	return p.q.UpsertBotTeam(ctx, pgdb.UpsertBotTeamParams(arg))
}

func (p pgQueries) UpsertDirectoryUser(ctx context.Context, arg sqlitedb.UpsertDirectoryUserParams) error {
	return p.q.UpsertDirectoryUser(ctx, pgdb.UpsertDirectoryUserParams(arg))
}

func (p pgQueries) UpsertEventSample(ctx context.Context, arg sqlitedb.UpsertEventSampleParams) error {
	return p.q.UpsertEventSample(ctx, pgdb.UpsertEventSampleParams(arg))
}

func (p pgQueries) GetSetting(ctx context.Context, key string) (string, error) {
	return p.q.GetSetting(ctx, key)
}

func (p pgQueries) UpsertSetting(ctx context.Context, arg sqlitedb.UpsertSettingParams) error {
	return p.q.UpsertSetting(ctx, pgdb.UpsertSettingParams(arg))
}

func (p pgQueries) DeleteSetting(ctx context.Context, key string) error {
	return p.q.DeleteSetting(ctx, key)
}

func (p pgQueries) HeartbeatDirectoryRun(ctx context.Context, arg sqlitedb.HeartbeatDirectoryRunParams) (int64, error) {
	return p.q.HeartbeatDirectoryRun(ctx, pgdb.HeartbeatDirectoryRunParams(arg))
}

func (p pgQueries) InsertDirectoryRun(ctx context.Context, arg sqlitedb.InsertDirectoryRunParams) error {
	return p.q.InsertDirectoryRun(ctx, pgdb.InsertDirectoryRunParams(arg))
}

func (p pgQueries) InsertSettingIfAbsent(ctx context.Context, arg sqlitedb.InsertSettingIfAbsentParams) (int64, error) {
	return p.q.InsertSettingIfAbsent(ctx, pgdb.InsertSettingIfAbsentParams(arg))
}

func (p pgQueries) ClearSettingValue(ctx context.Context, arg sqlitedb.ClearSettingValueParams) error {
	return p.q.ClearSettingValue(ctx, pgdb.ClearSettingValueParams(arg))
}

// The audit trail (ADR 0070).

func (p pgQueries) InsertAuditEvent(ctx context.Context, arg sqlitedb.InsertAuditEventParams) error {
	return p.q.InsertAuditEvent(ctx, pgdb.InsertAuditEventParams(arg))
}

func (p pgQueries) ListAuditEvents(ctx context.Context, arg sqlitedb.ListAuditEventsParams) ([]sqlitedb.AuditEvent, error) {
	rows, err := p.q.ListAuditEvents(ctx, pgdb.ListAuditEventsParams(arg))
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.AuditEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.AuditEvent(row))
	}
	return out, nil
}

func (p pgQueries) DeleteAuditEventsBefore(ctx context.Context, occurredAt time.Time) (int64, error) {
	return p.q.DeleteAuditEventsBefore(ctx, occurredAt)
}

func (p pgQueries) DeleteAuditEventsBeyond(ctx context.Context, keep int64) (int64, error) {
	return p.q.DeleteAuditEventsBeyond(ctx, keep)
}

// Users (ADR 0072).

func (p pgQueries) UpsertUser(ctx context.Context, arg sqlitedb.UpsertUserParams) error {
	return p.q.UpsertUser(ctx, pgdb.UpsertUserParams(arg))
}

func (p pgQueries) GetUser(ctx context.Context, subject string) (sqlitedb.User, error) {
	row, err := p.q.GetUser(ctx, subject)
	return sqlitedb.User(row), err
}

func (p pgQueries) ListUserIdPGroups(ctx context.Context) ([]string, error) {
	return p.q.ListUserIdPGroups(ctx)
}

func (p pgQueries) ListUsers(ctx context.Context, arg sqlitedb.ListUsersParams) ([]sqlitedb.User, error) {
	rows, err := p.q.ListUsers(ctx, pgdb.ListUsersParams(arg))
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.User, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.User(row))
	}
	return out, nil
}

func (p pgQueries) ListUsersAfter(ctx context.Context, arg sqlitedb.ListUsersAfterParams) ([]sqlitedb.User, error) {
	rows, err := p.q.ListUsersAfter(ctx, pgdb.ListUsersAfterParams(arg))
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.User, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.User(row))
	}
	return out, nil
}

func (p pgQueries) ListReferencedUsers(ctx context.Context) ([]sqlitedb.User, error) {
	rows, err := p.q.ListReferencedUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.User, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.User(row))
	}
	return out, nil
}

func (p pgQueries) SetUserDisabled(ctx context.Context, arg sqlitedb.SetUserDisabledParams) (int64, error) {
	return p.q.SetUserDisabled(ctx, pgdb.SetUserDisabledParams(arg))
}

func (p pgQueries) DeleteBrokerTokensForSubject(ctx context.Context, subject string) error {
	return p.q.DeleteBrokerTokensForSubject(ctx, subject)
}

func (p pgQueries) DeleteSessionsForSubject(ctx context.Context, subject string) error {
	return p.q.DeleteSessionsForSubject(ctx, subject)
}

// The authorization generation (ADR 0073).

func (p pgQueries) GetAuthzGeneration(ctx context.Context) (int64, error) {
	return p.q.GetAuthzGeneration(ctx)
}

func (p pgQueries) BumpAuthzGeneration(ctx context.Context) error {
	return p.q.BumpAuthzGeneration(ctx)
}

// Groups (ADR 0074).

func (p pgQueries) ListGroups(ctx context.Context) ([]sqlitedb.UserGroup, error) {
	rows, err := p.q.ListGroups(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.UserGroup, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.UserGroup(row))
	}
	return out, nil
}

func (p pgQueries) GetGroup(ctx context.Context, id string) (sqlitedb.UserGroup, error) {
	row, err := p.q.GetGroup(ctx, id)
	return sqlitedb.UserGroup(row), err
}

func (p pgQueries) CreateGroup(ctx context.Context, arg sqlitedb.CreateGroupParams) error {
	return p.q.CreateGroup(ctx, pgdb.CreateGroupParams(arg))
}

func (p pgQueries) UpdateGroup(ctx context.Context, arg sqlitedb.UpdateGroupParams) (int64, error) {
	return p.q.UpdateGroup(ctx, pgdb.UpdateGroupParams(arg))
}

func (p pgQueries) DeleteGroup(ctx context.Context, id string) (int64, error) {
	return p.q.DeleteGroup(ctx, id)
}

func (p pgQueries) DeleteGroupMemberships(ctx context.Context, id string) error {
	return p.q.DeleteGroupMemberships(ctx, id)
}

func (p pgQueries) ListGroupMembers(ctx context.Context, groupID string) ([]sqlitedb.UserGroupMember, error) {
	rows, err := p.q.ListGroupMembers(ctx, groupID)
	return convertMembers(rows), err
}

func (p pgQueries) ListAllGroupMembers(ctx context.Context) ([]sqlitedb.UserGroupMember, error) {
	rows, err := p.q.ListAllGroupMembers(ctx)
	return convertMembers(rows), err
}

func convertMembers(rows []pgdb.UserGroupMember) []sqlitedb.UserGroupMember {
	out := make([]sqlitedb.UserGroupMember, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.UserGroupMember(row))
	}
	return out
}

func (p pgQueries) AddGroupMember(ctx context.Context, arg sqlitedb.AddGroupMemberParams) error {
	return p.q.AddGroupMember(ctx, pgdb.AddGroupMemberParams(arg))
}

func (p pgQueries) RemoveGroupMember(ctx context.Context, arg sqlitedb.RemoveGroupMemberParams) (int64, error) {
	return p.q.RemoveGroupMember(ctx, pgdb.RemoveGroupMemberParams(arg))
}

// Permissions (ADR 0075).

func (p pgQueries) ListPermissions(ctx context.Context) ([]sqlitedb.Permission, error) {
	rows, err := p.q.ListPermissions(ctx)
	return convertPermissions(rows), err
}

func (p pgQueries) ListPermissionsForResource(ctx context.Context, arg sqlitedb.ListPermissionsForResourceParams) ([]sqlitedb.Permission, error) {
	rows, err := p.q.ListPermissionsForResource(ctx, pgdb.ListPermissionsForResourceParams(arg))
	return convertPermissions(rows), err
}

func convertPermissions(rows []pgdb.Permission) []sqlitedb.Permission {
	out := make([]sqlitedb.Permission, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.Permission(row))
	}
	return out
}

func (p pgQueries) GetPermission(ctx context.Context, id string) (sqlitedb.Permission, error) {
	row, err := p.q.GetPermission(ctx, id)
	return sqlitedb.Permission(row), err
}

func (p pgQueries) UpsertPermission(ctx context.Context, arg sqlitedb.UpsertPermissionParams) (sqlitedb.Permission, error) {
	row, err := p.q.UpsertPermission(ctx, pgdb.UpsertPermissionParams(arg))
	return sqlitedb.Permission(row), err
}

func (p pgQueries) DeletePermission(ctx context.Context, id string) (int64, error) {
	return p.q.DeletePermission(ctx, id)
}

func (p pgQueries) DeletePermissionsForResource(ctx context.Context, arg sqlitedb.DeletePermissionsForResourceParams) error {
	return p.q.DeletePermissionsForResource(ctx, pgdb.DeletePermissionsForResourceParams(arg))
}

func (p pgQueries) DeletePermissionsForPrincipal(ctx context.Context, arg sqlitedb.DeletePermissionsForPrincipalParams) error {
	return p.q.DeletePermissionsForPrincipal(ctx, pgdb.DeletePermissionsForPrincipalParams(arg))
}

// The audit relay (ADR 0078).

func (p pgQueries) ListAuditEventsAfter(ctx context.Context, arg sqlitedb.ListAuditEventsAfterParams) ([]sqlitedb.AuditEvent, error) {
	rows, err := p.q.ListAuditEventsAfter(ctx, pgdb.ListAuditEventsAfterParams(arg))
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.AuditEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.AuditEvent(row))
	}
	return out, nil
}

func (p pgQueries) ReplaceSettingValue(ctx context.Context, arg sqlitedb.ReplaceSettingValueParams) (int64, error) {
	return p.q.ReplaceSettingValue(ctx, pgdb.ReplaceSettingValueParams(arg))
}

func (p pgQueries) InsertBroadcast(ctx context.Context, arg sqlitedb.InsertBroadcastParams) error {
	return p.q.InsertBroadcast(ctx, pgdb.InsertBroadcastParams(arg))
}

func (p pgQueries) GetBroadcast(ctx context.Context, id string) (sqlitedb.Broadcast, error) {
	row, err := p.q.GetBroadcast(ctx, id)
	return sqlitedb.Broadcast(row), err
}

func (p pgQueries) ListBroadcasts(ctx context.Context, arg sqlitedb.ListBroadcastsParams) ([]sqlitedb.Broadcast, error) {
	rows, err := p.q.ListBroadcasts(ctx, pgdb.ListBroadcastsParams(arg))
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.Broadcast, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.Broadcast(row))
	}
	return out, nil
}

func (p pgQueries) NextBroadcast(ctx context.Context, staleBefore sql.NullTime) (sqlitedb.Broadcast, error) {
	row, err := p.q.NextBroadcast(ctx, staleBefore)
	return sqlitedb.Broadcast(row), err
}

func (p pgQueries) ClaimBroadcast(ctx context.Context, arg sqlitedb.ClaimBroadcastParams) (int64, error) {
	return p.q.ClaimBroadcast(ctx, pgdb.ClaimBroadcastParams(arg))
}

func (p pgQueries) HeartbeatBroadcast(ctx context.Context, arg sqlitedb.HeartbeatBroadcastParams) (int64, error) {
	return p.q.HeartbeatBroadcast(ctx, pgdb.HeartbeatBroadcastParams(arg))
}

func (p pgQueries) FinishBroadcast(ctx context.Context, arg sqlitedb.FinishBroadcastParams) (int64, error) {
	return p.q.FinishBroadcast(ctx, pgdb.FinishBroadcastParams(arg))
}

func (p pgQueries) PruneBroadcasts(ctx context.Context, before sql.NullTime) (int64, error) {
	return p.q.PruneBroadcasts(ctx, before)
}

func (p pgQueries) ListReachableDirectoryUsers(ctx context.Context, arg sqlitedb.ListReachableDirectoryUsersParams) ([]sqlitedb.DirectoryUser, error) {
	rows, err := p.q.ListReachableDirectoryUsers(ctx, pgdb.ListReachableDirectoryUsersParams(arg))
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.DirectoryUser, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.DirectoryUser(row))
	}
	return out, nil
}

func (p pgQueries) CreateMCPToken(ctx context.Context, arg sqlitedb.CreateMCPTokenParams) error {
	return p.q.CreateMCPToken(ctx, pgdb.CreateMCPTokenParams(arg))
}

func (p pgQueries) DeleteMCPToken(ctx context.Context, id string) (int64, error) {
	return p.q.DeleteMCPToken(ctx, id)
}

func (p pgQueries) GetMCPTokenByHash(ctx context.Context, tokenHash string) (sqlitedb.McpToken, error) {
	row, err := p.q.GetMCPTokenByHash(ctx, tokenHash)
	return sqlitedb.McpToken(row), err
}

func (p pgQueries) ListMCPTokens(ctx context.Context) ([]sqlitedb.McpToken, error) {
	rows, err := p.q.ListMCPTokens(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.McpToken, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.McpToken(row))
	}
	return out, nil
}

func (p pgQueries) TouchMCPToken(ctx context.Context, arg sqlitedb.TouchMCPTokenParams) error {
	return p.q.TouchMCPToken(ctx, pgdb.TouchMCPTokenParams(arg))
}

func (p pgQueries) CreateUniversalEndpoint(ctx context.Context, arg sqlitedb.CreateUniversalEndpointParams) error {
	return p.q.CreateUniversalEndpoint(ctx, pgdb.CreateUniversalEndpointParams(arg))
}

func (p pgQueries) DeleteInboundDeliveriesBefore(ctx context.Context, receivedAt time.Time) error {
	return p.q.DeleteInboundDeliveriesBefore(ctx, receivedAt)
}

func (p pgQueries) DeleteUniversalEndpoint(ctx context.Context, id string) (int64, error) {
	return p.q.DeleteUniversalEndpoint(ctx, id)
}

func (p pgQueries) FinishInboundDelivery(ctx context.Context, arg sqlitedb.FinishInboundDeliveryParams) error {
	return p.q.FinishInboundDelivery(ctx, pgdb.FinishInboundDeliveryParams(arg))
}

func (p pgQueries) GetInboundDelivery(ctx context.Context, arg sqlitedb.GetInboundDeliveryParams) (sqlitedb.GetInboundDeliveryRow, error) {
	row, err := p.q.GetInboundDelivery(ctx, pgdb.GetInboundDeliveryParams(arg))
	return sqlitedb.GetInboundDeliveryRow(row), err
}

func (p pgQueries) GetUniversalEndpoint(ctx context.Context, id string) (sqlitedb.UniversalEndpoint, error) {
	row, err := p.q.GetUniversalEndpoint(ctx, id)
	return sqlitedb.UniversalEndpoint(row), err
}

func (p pgQueries) GetUniversalEndpointByName(ctx context.Context, name string) (sqlitedb.UniversalEndpoint, error) {
	row, err := p.q.GetUniversalEndpointByName(ctx, name)
	return sqlitedb.UniversalEndpoint(row), err
}

func (p pgQueries) InsertInboundDelivery(ctx context.Context, arg sqlitedb.InsertInboundDeliveryParams) (int64, error) {
	return p.q.InsertInboundDelivery(ctx, pgdb.InsertInboundDeliveryParams(arg))
}

func (p pgQueries) ListUniversalEndpoints(ctx context.Context) ([]sqlitedb.UniversalEndpoint, error) {
	rows, err := p.q.ListUniversalEndpoints(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitedb.UniversalEndpoint, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlitedb.UniversalEndpoint(row))
	}
	return out, nil
}

func (p pgQueries) ReleaseInboundDelivery(ctx context.Context, arg sqlitedb.ReleaseInboundDeliveryParams) error {
	return p.q.ReleaseInboundDelivery(ctx, pgdb.ReleaseInboundDeliveryParams(arg))
}

func (p pgQueries) TakeOverInboundDelivery(ctx context.Context, arg sqlitedb.TakeOverInboundDeliveryParams) (int64, error) {
	return p.q.TakeOverInboundDelivery(ctx, pgdb.TakeOverInboundDeliveryParams(arg))
}

func (p pgQueries) UpdateUniversalEndpoint(ctx context.Context, arg sqlitedb.UpdateUniversalEndpointParams) (int64, error) {
	return p.q.UpdateUniversalEndpoint(ctx, pgdb.UpdateUniversalEndpointParams(arg))
}
