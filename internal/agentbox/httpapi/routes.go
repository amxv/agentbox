package httpapi

import (
	"net/http"

	"agentbox/internal/agentbox/oauth"
)

// route is a pattern for http.ServeMux and the handler behind it. When a
// pattern names a method, the mux answers other methods with 405.
type route struct {
	pattern string
	handler http.HandlerFunc
}

// routes is everything the API serves. A route that works with an API key, or
// without any sign-in, must also be described in
// apps/dashboard/public/openapi.json, which the /api-docs page shows.
// openapi_test.go fails when the two differ.
func (s *Server) routes() []route {
	return []route{
		{"GET /api/health", s.health},
		{"GET /api/me", s.authMe},
		{"GET /api/auth/me", s.authMe},
		{"GET /api/me/teams", s.myTeams},
		{"POST /api/me/read-all", s.readAll},

		{"GET /api/threads", s.listThreads},
		{"POST /api/threads", s.createThread},
		{"GET /api/threads/{thread_id}", s.getThread},
		{"PATCH /api/threads/{thread_id}", s.renameThread},
		{"DELETE /api/threads/{thread_id}", s.deleteThread},
		{"POST /api/threads/{thread_id}/restore", s.restoreThread},
		{"GET /api/threads/{thread_id}/messages", s.threadMessages},
		{"POST /api/threads/{thread_id}/messages", s.postMessage},
		{"POST /api/threads/{thread_id}/uploads", s.createUploadIntents},
		{"GET /api/threads/{thread_id}/activity", s.threadActivity},
		{"GET /api/threads/{thread_id}/view", s.threadView},
		{"PATCH /api/threads/{thread_id}/reader-state", s.threadReaderState},
		{"GET /api/threads/{thread_id}/visibility", s.threadVisibility},
		{"PATCH /api/threads/{thread_id}/visibility", s.changeThreadVisibility},
		{"GET /api/threads/{thread_id}/display-preference", s.threadDisplayPreference},
		{"PATCH /api/threads/{thread_id}/display-preference", s.saveThreadDisplayPreference},

		{"GET /api/messages/{message_id}", s.getMessage},

		{"GET /api/assets/{asset_id}/download-url", s.assetDownloadURL},
		{"GET /api/assets/{asset_id}/download", s.assetDownloadURL},
		{"GET /api/assets/{asset_id}/preview-url", s.assetPreviewURL},
		{"GET /api/assets/{asset_id}/preview", s.assetPreviewURL},

		{"GET /api/public/threads/{token}", s.publicThread},
		{"GET /api/public/threads/{token}/markdown", s.publicThreadMarkdown},
		{"GET /api/public/threads/{token}/assets/{asset_id}/download", s.publicAssetDownload},
		{"GET /api/public/threads/{token}/assets/{asset_id}/preview", s.publicAssetPreview},

		{"GET /api/keys", s.listKeys},
		{"POST /api/keys", s.createKey},
		{"PATCH /api/keys/{credential_id}", s.rotateKey},
		{"DELETE /api/keys/{credential_id}", s.revokeKey},
		{"GET /api/keys/{credential_id}/setup", s.keySetup},
		{"PUT /api/keys/{credential_id}/name", s.renameKey},
		{"POST /api/raycast-installations", s.createRaycastInstallation},

		{"GET /api/push/config", s.pushConfig},
		{"POST /api/push/subscriptions", s.savePushSubscription},
		{"DELETE /api/push/subscriptions", s.deletePushSubscription},
		{"GET /api/push/settings", s.notificationSettings},
		{"PATCH /api/push/settings", s.saveNotificationSettings},
		{"POST /api/push/test", s.sendTestNotification},
		{"GET /api/push/pending", s.pendingPosts},

		// The MCP handler answers every method itself, because some assistants
		// start with HEAD.
		{"/api/mcp", s.mcpHandler().ServeHTTP},

		{"/api/auth/login", s.authLogin},
		{"/api/auth/logout", s.authLogout},
		{"/api/auth/owner/setup", s.authOwnerSetup},
		{"/api/auth/invitations/inspect", s.authInvitationInspect},
		{"/api/auth/invitations/register", s.authInvitationRegister},
		{"/api/auth/password-reset/inspect", s.authPasswordResetInspect},
		{"/api/auth/password-reset/complete", s.authPasswordResetComplete},
		{"/api/auth/cli/authorize", s.authCLIAuthorize},
		{"/api/auth/cli/exchange", s.authCLIExchange},
		{"/api/onboarding", s.onboarding},
		{"/api/onboarding/skip", s.onboardingSkip},
		{"/api/onboarding/connectors/", s.onboardingConnector},
		{"/api/oauth/grants", s.oauthGrants},
		{"/api/oauth/grants/", s.oauthGrant},
		{"PUT /api/oauth/grants/{grant_id}/name", s.renameOAuthGrant},
		{oauth.BasePath, s.oauth.ServeHTTP},

		{"/api/admin/owner/setup-token", s.adminOwnerSetupToken},
		{"/api/admin/uploads/cleanup", s.adminUploadCleanup},
		{"/api/owner/invitations", s.ownerInvitations},
		{"/api/owner/invitations/", s.ownerInvitation},
		{"/api/owner/users", s.ownerUsers},
		{"/api/owner/users/", s.ownerUserAction},
		{"/api/owner/credentials", s.ownerCredentials},
		{"/api/owner/credentials/", s.ownerCredential},
		{"/api/owner/content/threads", s.ownerContentThreads},
		{"/api/owner/content/threads/", s.ownerContentThread},
		{"/api/owner/content/search", s.ownerContentSearch},
		{"/api/owner/content/assets/", s.ownerContentAsset},
		{"/api/owner/teams", s.ownerTeams},
		{"/api/owner/teams/", s.ownerTeam},
	}
}
