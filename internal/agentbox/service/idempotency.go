package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"agentbox/internal/agentbox/types"
	"agentbox/internal/agentbox/validate"
)

// sentContent is everything a caller chose in a request that creates a thread
// or message. Its hash tells a repeated request from a different one, so it
// holds what was sent and nothing that can change afterwards, such as a title
// that is renamed later.
type sentContent struct {
	ThreadID        string
	Title           string
	Body            *string
	BodyContentType string
	// Files identifies each file by upload ID, by where it was linked from, or
	// by name, size and checksum.
	Files [][]string
}

func newIdempotencyKey(raw string, bodyContentType *string, content sentContent) (types.IdempotencyKey, error) {
	key := strings.TrimSpace(raw)
	if key == "" {
		return types.IdempotencyKey{}, nil
	}
	if err := validate.IdempotencyKey(key); err != nil {
		return types.IdempotencyKey{}, err
	}
	content.BodyContentType = "auto"
	if bodyContentType != nil && strings.TrimSpace(*bodyContentType) != "" {
		content.BodyContentType = strings.TrimSpace(*bodyContentType)
	}
	encoded, err := json.Marshal(content)
	if err != nil {
		return types.IdempotencyKey{}, err
	}
	digest := sha256.Sum256(encoded)
	return types.IdempotencyKey{Key: key, Fingerprint: hex.EncodeToString(digest[:])}, nil
}

func (params PostMessageParams) idempotencyKey() (types.IdempotencyKey, error) {
	files := [][]string{}
	if params.File != nil {
		// The query of a temporary link holds a signature that is new each time.
		link := params.File.DownloadURL
		if parsed, err := url.Parse(link); err == nil {
			parsed.RawQuery, parsed.Fragment = "", ""
			link = parsed.String()
		}
		files = append(files, []string{"link", params.File.FileID, link})
	}
	for _, upload := range params.UploadedAssets {
		files = append(files, []string{"upload", strings.TrimSpace(upload.UploadID)})
	}
	return newIdempotencyKey(params.IdempotencyKey, params.BodyContentType, sentContent{ThreadID: params.ThreadID, Body: &params.Body, Files: files})
}

func (params PostMessageWithAssetParams) idempotencyKey() (types.IdempotencyKey, error) {
	files := [][]string{}
	if params.hasAsset() {
		digest := sha256.Sum256(params.Bytes)
		files = append(files, []string{"file", params.FileName, strconv.Itoa(len(params.Bytes)), hex.EncodeToString(digest[:])})
	}
	return newIdempotencyKey(params.IdempotencyKey, params.BodyContentType, sentContent{ThreadID: params.ThreadID, Body: &params.Body, Files: files})
}

func optionalKey(idempotencyKey []string) string {
	if len(idempotencyKey) == 0 {
		return ""
	}
	return idempotencyKey[0]
}

// repeatedMessage returns the message that an earlier request with the same key
// posted, or nil when there was none.
func (s *Service) repeatedMessage(ctx context.Context, auth types.AuthContext, once types.IdempotencyKey) (*types.Message, error) {
	if once.Key == "" {
		return nil, nil
	}
	earlier, err := s.repo.FindIdempotentMessage(ctx, auth.UserID, once.Key)
	if err != nil || earlier == nil {
		return nil, err
	}
	if earlier.Fingerprint != once.Fingerprint {
		return nil, idempotencyKeyReused()
	}
	message, err := s.repo.GetMessage(ctx, auth.UserID, earlier.ID)
	if err == nil && message == nil {
		err = threadNotFound()
	}
	return message, err
}

// repeatedThread returns the thread that an earlier request with the same key
// created, with its first message if it has any, or nil when there was none.
func (s *Service) repeatedThread(ctx context.Context, auth types.AuthContext, once types.IdempotencyKey) (*types.ThreadWithMessages, error) {
	if once.Key == "" {
		return nil, nil
	}
	earlier, err := s.repo.FindIdempotentThread(ctx, auth.UserID, once.Key)
	if err != nil || earlier == nil {
		return nil, err
	}
	if earlier.Fingerprint != once.Fingerprint {
		return nil, idempotencyKeyReused()
	}
	page, err := s.repo.GetThreadMessagesAfter(ctx, auth.UserID, earlier.ID, 0, 1)
	if err != nil {
		return nil, err
	}
	if page == nil {
		return nil, threadNotFound()
	}
	// A new thread is returned without reader state, so its repeat is too.
	page.Thread.Reader = nil
	return &page.Thread, nil
}

// createThreadOnce creates a thread, unless an earlier request with the same
// key did. In that case it returns that thread.
func (s *Service) createThreadOnce(ctx context.Context, auth types.AuthContext, once types.IdempotencyKey, create func() (types.ThreadWithMessages, error)) (types.ThreadWithMessages, error) {
	if earlier, err := s.repeatedThread(ctx, auth, once); err != nil || earlier != nil {
		return valueOf(earlier), err
	}
	created, err := create()
	if errors.Is(err, types.ErrIdempotencyKeyUsed) {
		// Another request with the same key finished first.
		if earlier, findErr := s.repeatedThread(ctx, auth, once); findErr != nil || earlier != nil {
			return valueOf(earlier), findErr
		}
	}
	if err == nil {
		s.cleanUpInPassing(ctx)
		for _, message := range created.Messages {
			s.notifier.posted(ctx, created.Title, message)
		}
	}
	return created, err
}

// failedPost ends a post after an error. If a request with the same key has
// posted the message by now, that message is the result. Otherwise the cause is.
// It deletes the objects this request uploaded, unless the message uses them,
// which happens when a commit went through but reported an error.
func (s *Service) failedPost(ctx context.Context, auth types.AuthContext, once types.IdempotencyKey, uploaded []types.NewAsset, cause error) (types.Message, error) {
	earlier, err := s.repeatedMessage(ctx, auth, once)
	if _, answered := types.CallerError(err); err != nil && !answered {
		// It is unknown whether the message exists, so keep its files.
		return types.Message{}, fmt.Errorf("%w; looking for the earlier message also failed: %v", cause, err)
	}
	unused := slices.DeleteFunc(slices.Clone(uploaded), func(asset types.NewAsset) bool {
		return earlier != nil && slices.ContainsFunc(earlier.Assets, func(kept types.Asset) bool { return kept.StorageKey == asset.StorageKey })
	})
	cleanupErr := s.deleteUploadedAssets(ctx, unused)
	if err != nil || earlier != nil {
		if cleanupErr != nil {
			log.Printf("repeated post: delete files that were uploaded again: %v", cleanupErr)
		}
		return valueOf(earlier), err
	}
	if cleanupErr != nil {
		cause = fmt.Errorf("%w; uploaded-object cleanup also failed: %v", cause, cleanupErr)
	}
	return types.Message{}, cause
}

func valueOf[T any](value *T) T {
	if value == nil {
		var none T
		return none
	}
	return *value
}

func idempotencyKeyReused() error {
	return CodedError{Code: "IDEMPOTENCY_KEY_REUSED", Message: "This idempotency key was already used for a request with different content. Use a new key, such as a UUID, for a new request."}
}

func threadNotFound() error {
	return CodedError{Code: "THREAD_NOT_FOUND", Message: ErrThreadNotFound.Error(), Err: ErrThreadNotFound}
}
