package db

import (
	"context"
	"time"

	"agentbox/internal/agentbox/types"
	"github.com/google/uuid"
)

// inTrash reports whether a thread is deleted and can still be restored.
func inTrash(thread types.Thread) bool {
	return thread.DeletedAt != nil && *thread.DeletedAt > trashExpiresBefore()
}

func trashExpiresBefore() string {
	return isoMillis(time.Now().AddDate(0, 0, -types.TrashRetentionDays))
}

// ownThread finds a thread that the user can open, and refuses if they don't
// own it.
func (m *MemoryRepository) ownThread(userID string, threadID string) (*types.Thread, error) {
	for index := range m.Threads {
		if m.Threads[index].ID != threadID {
			continue
		}
		access := m.normalThreadAccess(m.Threads[index], userID)
		if access == nil {
			break
		}
		if !access.IsOwner {
			return nil, types.ErrThreadOwnerRequired
		}
		return &m.Threads[index], nil
	}
	return nil, types.ErrThreadNotFound
}

func (m *MemoryRepository) threadForReader(thread types.Thread, userID string) types.Thread {
	thread.VisibilitySummary = m.threadVisibilitySummary(thread, userID)
	thread.Reader = m.readerState(userID, thread.ID)
	return thread
}

func (m *MemoryRepository) RenameThread(_ context.Context, userID string, threadID string, title string) (types.Thread, error) {
	thread, err := m.ownThread(userID, threadID)
	if err != nil {
		return types.Thread{}, err
	}
	thread.Title = title
	return m.threadForReader(*thread, userID), nil
}

func (m *MemoryRepository) TrashThread(_ context.Context, userID string, threadID string) error {
	thread, err := m.ownThread(userID, threadID)
	if err != nil {
		return err
	}
	now := isoMillis(time.Now())
	thread.DeletedAt = &now
	for index := range m.ThreadPublicLinks {
		link := &m.ThreadPublicLinks[index]
		if link.ThreadID == threadID && link.RevokedAt == nil {
			link.RevokedAt = &now
			link.UpdatedAt = now
		}
	}
	return nil
}

func (m *MemoryRepository) RestoreThread(_ context.Context, userID string, threadID string) (types.Thread, error) {
	for index := range m.Threads {
		thread := &m.Threads[index]
		if thread.ID == threadID && thread.OwnerUserID == userID && inTrash(*thread) {
			thread.DeletedAt = nil
		}
	}
	thread, err := m.ownThread(userID, threadID)
	if err != nil {
		return types.Thread{}, err
	}
	return m.threadForReader(*thread, userID), nil
}

func (m *MemoryRepository) PurgeExpiredTrash(_ context.Context, limit int) (int, error) {
	expired := map[string]bool{}
	for _, thread := range m.Threads {
		if thread.DeletedAt != nil && !inTrash(thread) && len(expired) < limit {
			expired[thread.ID] = true
		}
	}
	if len(expired) == 0 {
		return 0, nil
	}
	messageIDs := map[string]bool{}
	for _, message := range m.Messages {
		messageIDs[message.ID] = expired[message.ThreadID]
	}
	uploadIDs := map[string]bool{}
	for _, upload := range m.Pending {
		uploadIDs[upload.ID] = expired[upload.ThreadID]
	}
	fileKeys := map[string]bool{}
	for _, asset := range m.Assets {
		if messageIDs[asset.MessageID] {
			fileKeys[asset.StorageKey] = true
		}
	}

	cleanup := []memoryUploadCleanup{}
	for _, item := range m.UploadCleanup {
		if fileKeys[item.Candidate.StorageKey] {
			continue
		}
		if uploadIDs[item.Candidate.UploadID] {
			if item.CleanedAt != nil {
				continue
			}
			item.Candidate.UploadID = ""
		}
		cleanup = append(cleanup, item)
	}
	for key := range fileKeys {
		cleanup = append(cleanup, memoryUploadCleanup{
			Candidate: types.UploadCleanupCandidate{ID: "ucl_" + uuid.NewString(), StorageKey: key, ObjectKind: "deleted_thread"},
			NotBefore: time.Now().UTC(),
		})
	}
	m.UploadCleanup = cleanup

	m.Threads = without(m.Threads, func(thread types.Thread) bool { return expired[thread.ID] })
	m.Messages = without(m.Messages, func(message types.Message) bool { return messageIDs[message.ID] })
	m.Assets = without(m.Assets, func(asset types.Asset) bool { return messageIDs[asset.MessageID] })
	m.Pending = without(m.Pending, func(upload types.PendingUpload) bool { return uploadIDs[upload.ID] })
	m.ThreadTeamShares = without(m.ThreadTeamShares, func(share types.ThreadTeamShare) bool { return expired[share.ThreadID] })
	m.ThreadPublicLinks = without(m.ThreadPublicLinks, func(link types.ThreadPublicLink) bool { return expired[link.ThreadID] })
	for key, write := range m.idempotentWrites {
		if expired[write.ID] || messageIDs[write.ID] {
			delete(m.idempotentWrites, key)
		}
	}
	return len(expired), nil
}

func without[T any](items []T, remove func(T) bool) []T {
	kept := make([]T, 0, len(items))
	for _, item := range items {
		if !remove(item) {
			kept = append(kept, item)
		}
	}
	return kept
}
