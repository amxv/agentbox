package service

import (
	"context"
	"log"
	"time"

	"agentbox/internal/agentbox/types"
	"agentbox/internal/agentbox/validate"
)

// trashPurgeBatch is how many expired threads one cleanup removes, so that the
// request it runs in stays short.
const trashPurgeBatch = 5

// RenameThread changes the title of a thread the caller owns.
func (s *Service) RenameThread(ctx context.Context, auth types.AuthContext, threadID string, title string) (types.Thread, error) {
	if err := requireScope(auth, "threads:write"); err != nil {
		return types.Thread{}, err
	}
	if err := validate.ThreadID(threadID); err != nil {
		return types.Thread{}, err
	}
	if err := validate.CreateThreadTitle(title); err != nil {
		return types.Thread{}, err
	}
	return s.repo.RenameThread(ctx, auth.UserID, threadID, title)
}

// DeleteThread moves a thread the caller owns to their trash. It is closed to
// everyone at once and removed for good after types.TrashRetentionDays.
func (s *Service) DeleteThread(ctx context.Context, auth types.AuthContext, threadID string) error {
	if err := requireScope(auth, "threads:write"); err != nil {
		return err
	}
	if err := s.repo.TrashThread(ctx, auth.UserID, threadID); err != nil {
		return err
	}
	s.cleanUpInPassing(ctx)
	return nil
}

// RestoreThread brings back a thread the caller deleted, with its messages and
// team shares but without its public link.
func (s *Service) RestoreThread(ctx context.Context, auth types.AuthContext, threadID string) (types.Thread, error) {
	if err := requireScope(auth, "threads:write"); err != nil {
		return types.Thread{}, err
	}
	return s.repo.RestoreThread(ctx, auth.UserID, threadID)
}

// cleanUpInPassing does a little cleanup during another request, because there
// is no scheduler. The request has already done its work, so a failure is only
// logged and slow file storage can't hold it up for long.
func (s *Service) cleanUpInPassing(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, err := s.cleanupPendingUploads(ctx, 10); err != nil {
		log.Printf("clean up expired threads and unused files: %v", err)
	}
}
