package service

import (
	"context"

	"agentbox/internal/agentbox/types"
)

// UpdateReaderState changes the acting person's own state for a thread. It
// needs access to the thread and nothing more. Only a dashboard session can say
// what the person has read, because an agent reading a thread is not the person
// reading it.
func (s *Service) UpdateReaderState(ctx context.Context, auth types.AuthContext, threadID string, change types.ReaderStateChange) (types.ReaderState, error) {
	if err := requireScope(auth, "threads:read"); err != nil {
		return types.ReaderState{}, err
	}
	if change.ReadThrough == nil && change.Archived == nil && change.Muted == nil {
		return types.ReaderState{}, types.InvalidArgument("Send at least one of read_through, archived, or muted.")
	}
	if change.ReadThrough != nil {
		if err := requireDashboardReader(auth); err != nil {
			return types.ReaderState{}, err
		}
		if *change.ReadThrough < 0 {
			return types.ReaderState{}, types.InvalidArgument("read_through must be a message position, 0 or higher.")
		}
	}
	return s.repo.UpdateReaderState(ctx, auth.UserID, threadID, change)
}

// MarkAllThreadsRead marks every thread the person can open as read.
func (s *Service) MarkAllThreadsRead(ctx context.Context, auth types.AuthContext) error {
	if err := requireAuthContext(auth); err != nil {
		return err
	}
	if err := requireDashboardReader(auth); err != nil {
		return err
	}
	return s.repo.MarkAllThreadsRead(ctx, auth.UserID)
}

func requireDashboardReader(auth types.AuthContext) error {
	if auth.SubjectType != types.AuthSubjectUserSession {
		return CodedError{Code: "BROWSER_SESSION_REQUIRED", Message: "Only a signed-in dashboard session can mark threads as read."}
	}
	return nil
}
