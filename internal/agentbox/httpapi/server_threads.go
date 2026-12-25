package httpapi

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"agentbox/internal/agentbox/auth"
	"agentbox/internal/agentbox/config"
	"agentbox/internal/agentbox/mcpserver"
	"agentbox/internal/agentbox/oauth"
	"agentbox/internal/agentbox/service"
	"agentbox/internal/agentbox/types"
	"agentbox/internal/agentbox/validate"
)

// idempotencyKeyHeader names a request that creates a thread or message, so
// that sending it again returns the first result.
const idempotencyKeyHeader = "Idempotency-Key"

func (s *Server) threads(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		authContext, ok := s.requireAuth(w, r)
		if !ok {
			return
		}
		limit := numberQuery(r, "limit", 50)
		filter := strings.TrimSpace(r.URL.Query().Get("filter"))
		teamRef := strings.TrimSpace(r.URL.Query().Get("team"))
		cursor, err := types.DecodeThreadPageCursor(r.URL.Query().Get("cursor"))
		if err != nil {
			writeCodedError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "cursor is invalid.")
			return
		}
		createdBy := optionalQuery(r, "created_by")
		updatedAfter := optionalQuery(r, "updated_after")
		if query := strings.TrimSpace(r.URL.Query().Get("query")); query != "" {
			page, err := s.service.SearchThreadsPage(r.Context(), *authContext, types.SearchThreadParams{
				Query:        query,
				Limit:        limit,
				CreatedBy:    createdBy,
				UpdatedAfter: updatedAfter,
				Filter:       filter,
				TeamRef:      teamRef,
				Cursor:       cursor,
			})
			if err != nil {
				writeServiceError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, page)
			return
		}
		page, err := s.service.ListThreadsPage(r.Context(), *authContext, types.ThreadListParams{
			Limit:        limit,
			CreatedBy:    createdBy,
			UpdatedAfter: updatedAfter,
			Filter:       filter,
			TeamRef:      teamRef,
			Cursor:       cursor,
		})
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, page)
	case http.MethodPost:
		authContext, ok := s.requireAuth(w, r)
		if !ok {
			return
		}
		var input struct {
			Title           string  `json:"title"`
			InitialMessage  *string `json:"initial_message"`
			BodyContentType *string `json:"body_content_type"`
		}
		if err := parseJSON(w, r, &input); err != nil {
			writeServiceError(w, r, err)
			return
		}
		if input.InitialMessage != nil {
			thread, message, err := s.service.CreateThreadWithMessage(r.Context(), *authContext, input.Title, *input.InitialMessage, input.BodyContentType, r.Header.Get(idempotencyKeyHeader))
			if err != nil {
				writeServiceError(w, r, err)
				return
			}
			writeJSON(w, http.StatusCreated, map[string]any{"thread": thread, "message": message})
			return
		}
		thread, err := s.service.CreateThread(r.Context(), *authContext, input.Title, r.Header.Get(idempotencyKeyHeader))
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"thread": thread})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) threadSubroutes(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/threads/")
	threadID, tail, ok := splitFirst(rest)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if tail == "" {
		s.thread(w, r, threadID)
		return
	}
	if tail == "restore" {
		s.restoreThread(w, r, threadID)
		return
	}
	if tail == "view" {
		s.threadView(w, r, threadID)
		return
	}
	if tail == "display-preference" {
		s.threadDisplayPreference(w, r, threadID)
		return
	}
	if tail == "reader-state" {
		s.threadReaderState(w, r, threadID)
		return
	}
	if tail == "activity" {
		s.threadActivity(w, r, threadID)
		return
	}
	if tail == "messages" {
		if r.Method == http.MethodGet {
			s.threadMessages(w, r, threadID)
			return
		}
		s.postMessage(w, r, threadID)
		return
	}
	if tail == "uploads" {
		s.createUploadIntents(w, r, threadID)
		return
	}
	if tail == "visibility" {
		s.threadVisibility(w, r, threadID)
		return
	}
	http.NotFound(w, r)
}

func (s *Server) threadVisibility(w http.ResponseWriter, r *http.Request, threadID string) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		visibility, err := s.service.ManageThreadVisibility(r.Context(), *authContext, threadID, s.requestBaseURL(r), types.ManageThreadVisibilityInput{})
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"visibility": visibility})
	case http.MethodPatch:
		var input types.ManageThreadVisibilityInput
		if err := parseJSON(w, r, &input); err != nil {
			writeServiceError(w, r, err)
			return
		}
		visibility, err := s.service.ManageThreadVisibility(r.Context(), *authContext, threadID, s.requestBaseURL(r), input)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"visibility": visibility})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) publicThreadSubroutes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/public/threads/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) == 1 && parts[0] != "" {
		if !method(w, r, http.MethodGet) {
			return
		}
		thread, err := s.service.GetPublicThread(r.Context(), parts[0])
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"thread": thread})
		return
	}
	if len(parts) == 2 && parts[0] != "" && parts[1] == "markdown" {
		if !method(w, r, http.MethodGet) {
			return
		}
		s.publicThreadMarkdown(w, r, parts[0])
		return
	}
	if len(parts) == 4 && parts[0] != "" && parts[1] == "assets" && parts[2] != "" {
		if !method(w, r, http.MethodGet) {
			return
		}
		switch parts[3] {
		case "download":
			downloadURL, err := s.service.PublicAssetDownloadURL(r.Context(), parts[0], parts[2])
			writeAssetResolution(w, r, map[string]any{"asset_id": parts[2]}, "download_url", downloadURL, err)
			return
		case "preview":
			previewURL, err := s.service.PublicAssetPreviewURL(r.Context(), parts[0], parts[2])
			writeAssetResolution(w, r, map[string]any{"asset_id": parts[2]}, "preview_url", previewURL, err)
			return
		}
	}
	http.NotFound(w, r)
}

func (s *Server) thread(w http.ResponseWriter, r *http.Request, threadID string) {
	if r.Method != http.MethodGet && r.Method != http.MethodPatch && r.Method != http.MethodDelete {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		thread, err := s.service.GetThread(r.Context(), *authContext, threadID)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"thread": thread})
	case http.MethodPatch:
		var input struct {
			Title string `json:"title"`
		}
		if err := parseJSONStrict(w, r, &input); err != nil {
			writeServiceError(w, r, err)
			return
		}
		thread, err := s.service.RenameThread(r.Context(), *authContext, threadID, input.Title)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"thread": thread})
	case http.MethodDelete:
		if err := s.service.DeleteThread(r.Context(), *authContext, threadID); err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}

func (s *Server) restoreThread(w http.ResponseWriter, r *http.Request, threadID string) {
	if !method(w, r, http.MethodPost) {
		return
	}
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	thread, err := s.service.RestoreThread(r.Context(), *authContext, threadID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"thread": thread})
}

func (s *Server) threadMessages(w http.ResponseWriter, r *http.Request, threadID string) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	after := int64(0)
	if raw := optionalQuery(r, "after"); raw != nil {
		parsed, err := strconv.ParseInt(*raw, 10, 64)
		if err != nil {
			// Starting over from 0 would send the messages the caller already has.
			parsed = -1
		}
		after = parsed
	}
	page, err := s.service.GetThreadMessagesAfter(r.Context(), *authContext, threadID, after, numberQuery(r, "limit", 0))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"messages":   page.Thread.Messages,
		"has_more":   page.HasMore,
		"next_after": page.NextAfter,
	})
}

func (s *Server) messageSubroutes(w http.ResponseWriter, r *http.Request) {
	messageID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/messages/"), "/")
	if messageID == "" || strings.Contains(messageID, "/") {
		http.NotFound(w, r)
		return
	}
	if !method(w, r, http.MethodGet) {
		return
	}
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	message, err := s.service.GetMessage(r.Context(), *authContext, messageID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": message})
}

func (s *Server) createUploadIntents(w http.ResponseWriter, r *http.Request, threadID string) {
	if !method(w, r, http.MethodPost) {
		return
	}
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var input struct {
		Files []types.UploadIntentFile `json:"files"`
	}
	if err := parseJSON(w, r, &input); err != nil {
		writeServiceError(w, r, err)
		return
	}
	uploads, err := s.service.CreatePresignedUploads(r.Context(), *authContext, threadID, input.Files)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"uploads": safeUploadIntentResponses(uploads)})
}

func (s *Server) postMessage(w http.ResponseWriter, r *http.Request, threadID string) {
	if !method(w, r, http.MethodPost) {
		return
	}
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	contentType := r.Header.Get("content-type")
	if strings.Contains(contentType, "multipart/form-data") {
		s.postMessageMultipart(w, r, authContext, threadID)
		return
	}

	var input struct {
		Body            *string                        `json:"body"`
		BodyContentType *string                        `json:"body_content_type"`
		UploadedAssets  []types.UploadedAssetReference `json:"uploaded_assets"`
		UploadIDs       []string                       `json:"upload_ids"`
	}
	if err := parseJSONStrict(w, r, &input); err != nil {
		writeServiceError(w, r, err)
		return
	}
	body := ""
	if input.Body != nil {
		body = *input.Body
	}
	for _, uploadID := range input.UploadIDs {
		input.UploadedAssets = append(input.UploadedAssets, types.UploadedAssetReference{UploadID: uploadID})
	}
	message, err := s.service.PostMessage(r.Context(), *authContext, service.PostMessageParams{
		ThreadID:        threadID,
		Body:            body,
		BodyContentType: input.BodyContentType,
		UploadedAssets:  input.UploadedAssets,
		IdempotencyKey:  r.Header.Get(idempotencyKeyHeader),
	})
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"message": message})
}

func (s *Server) postMessageMultipart(w http.ResponseWriter, r *http.Request, authContext *types.AuthContext, threadID string) {
	limit := s.cfg.MultipartLimitBytes
	if limit <= 0 {
		limit = config.DefaultMaxFileSizeBytes
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit+1_048_576)
	if err := r.ParseMultipartForm(limit); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeServiceError(w, r, fileTooLarge(limit))
			return
		}
		writeServiceError(w, r, types.InvalidArgument("Expected a valid multipart/form-data body."))
		return
	}
	body := r.FormValue("body")
	var bodyContentType *string
	if value := r.FormValue("body_content_type"); value != "" {
		bodyContentType = &value
	}
	var bytes []byte
	var fileName string
	var mimeType *string
	file, header, err := r.FormFile("asset")
	if err == nil {
		defer file.Close()
		bytes, err = io.ReadAll(io.LimitReader(file, limit+1))
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		if int64(len(bytes)) > limit {
			writeServiceError(w, r, fileTooLarge(limit))
			return
		}
		fileName = header.Filename
		if header.Header.Get("content-type") != "" {
			contentType := header.Header.Get("content-type")
			mediaType, _, err := mime.ParseMediaType(contentType)
			if err == nil && mediaType != "" {
				mimeType = &contentType
			}
		}
	} else if !errors.Is(err, http.ErrMissingFile) {
		writeServiceError(w, r, err)
		return
	}
	message, err := s.service.PostMessageWithAsset(r.Context(), *authContext, service.PostMessageWithAssetParams{
		ThreadID:        threadID,
		Body:            body,
		BodyContentType: bodyContentType,
		Bytes:           bytes,
		FileName:        fileName,
		MimeType:        mimeType,
		IdempotencyKey:  r.Header.Get(idempotencyKeyHeader),
	})
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"message": message})
}

func fileTooLarge(limit int64) error {
	return types.CodedError{Code: "PAYLOAD_TOO_LARGE", Message: "File is too large. Max size is " + strconv.FormatInt(limit, 10) + " bytes."}
}

func (s *Server) assetSubroutes(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/assets/")
	assetID, tail, ok := splitFirst(rest)
	if !ok || (tail != "download-url" && tail != "download" && tail != "preview-url" && tail != "preview") {
		http.NotFound(w, r)
		return
	}
	if !method(w, r, http.MethodGet) {
		return
	}
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	asset, err := s.service.GetAsset(r.Context(), *authContext, assetID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if asset == nil {
		writeCodedError(w, http.StatusNotFound, "ATTACHMENT_NOT_FOUND", "Asset not found.")
		return
	}
	expires := numberQuery(r, "expires_in", 300)
	safeExpires := validate.ClampSignedURLExpiry(expires)
	urlField := "download_url"
	signedURL := ""
	if tail == "preview-url" || tail == "preview" {
		urlField = "preview_url"
		signedURL, err = s.service.SignedAssetPreviewURL(r.Context(), *authContext, asset.ID, safeExpires)
	} else {
		signedURL, err = s.service.SignedAssetDownloadURL(r.Context(), *authContext, asset.ID, safeExpires)
	}
	payload := map[string]any{
		"asset_id":   asset.ID,
		"file_name":  asset.FileName,
		"mime_type":  asset.MimeType,
		"size_bytes": asset.SizeBytes,
		"expires_in": safeExpires,
	}
	writeAssetResolution(w, r, payload, urlField, signedURL, err)
}

func (s *Server) threadView(w http.ResponseWriter, r *http.Request, threadID string) {
	if !method(w, r, http.MethodGet) {
		return
	}
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if (authContext.SubjectType == types.AuthSubjectAPIKey || authContext.SubjectType == types.AuthSubjectOAuth) && len(authContext.Scopes) > 0 && !hasScope(*authContext, "assets:read") {
		writeCodedError(w, http.StatusForbidden, "PERMISSION_DENIED", "assets:read scope is required.")
		return
	}
	thread, err := s.service.GetThread(r.Context(), *authContext, threadID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	viewer := withViewerAssetPaths(thread)
	writeJSON(w, http.StatusOK, map[string]any{"thread": viewer})
}

func (s *Server) mcpHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// HEAD goes through authentication so an unauthenticated probe gets the
		// OAuth challenge: Gemini starts discovery with HEAD and does not register
		// a client after a bare 405.
		if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodDelete && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !auth.ValidateOrigin(r, s.cfg) {
			writeError(w, http.StatusForbidden, "Forbidden origin")
			return
		}
		secret := bearerSecret(r)
		if secret == "" {
			logMCPRefusal(r, secret)
			s.mcpUnauthorized(w, false)
			return
		}
		var authContext *types.AuthContext
		var err error
		if strings.HasPrefix(secret, oauth.AccessTokenPrefix) {
			// Assistants reconnect often, some on a timer, and each query keeps
			// a serverless database awake. The signature alone is enough for the
			// handshake, which shows nothing private; the database decides
			// everything else, so a revoked grant loses all data at once.
			switch s.oauth.CheckAccessToken(secret) {
			case oauth.AccessTokenExpired:
				logMCPRefusal(r, secret)
				s.mcpUnauthorized(w, true)
				return
			case oauth.AccessTokenSigned:
				if mcpserver.IsHandshake(r) {
					serveMCP(w, r, s.mcpHandshake)
					return
				}
			}
			authContext, err = s.service.AuthenticateOAuthAccessToken(r.Context(), secret, s.oauth.Resource())
		} else {
			authContext, err = s.service.AuthenticateAPIKey(r.Context(), secret)
		}
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		if authContext == nil {
			logMCPRefusal(r, secret)
			s.mcpUnauthorized(w, true)
			return
		}
		if len(authContext.Scopes) > 0 && !hasScope(*authContext, "mcp:use") {
			writeCodedError(w, http.StatusForbidden, "PERMISSION_DENIED", "mcp:use scope is required.")
			return
		}
		serveMCP(w, r, mcpserver.NewHTTPHandler(*authContext, s.service, s.requestBaseURL(r)))
	})
}

// serveMCP hands an authenticated request to an MCP handler. HEAD is accepted
// only so that authentication can answer it.
func serveMCP(w http.ResponseWriter, r *http.Request, handler http.Handler) {
	if r.Method == http.MethodHead {
		w.Header().Set("Allow", "GET, POST, DELETE")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	handler.ServeHTTP(w, r)
}
