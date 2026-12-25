package db

import (
	"context"
	"time"

	"agentbox/internal/agentbox/types"
)

type memoryReaderState struct {
	lastReadPosition int64
	archivedThrough  *int64
	muted            bool
	lastNotifiedAt   time.Time
	shareNotified    bool
}

func (m *MemoryRepository) UpdateReaderState(_ context.Context, userID string, threadID string, change types.ReaderStateChange) (types.ReaderState, error) {
	if !m.canReadThread(userID, threadID) {
		return types.ReaderState{}, types.ErrThreadNotFound
	}
	key := userID + "\x00" + threadID
	state := m.readerStates[key]
	latest := m.latestMessagePosition(threadID)
	shown := latest
	if change.ReadThrough != nil {
		shown = min(latest, *change.ReadThrough)
		state.lastReadPosition = max(state.lastReadPosition, shown)
	}
	if change.Archived != nil {
		state.archivedThrough = nil
		if *change.Archived {
			state.archivedThrough = &shown
		}
	}
	if change.Muted != nil {
		state.muted = *change.Muted
	}
	m.saveReaderState(key, state)
	return *m.readerState(userID, threadID), nil
}

func (m *MemoryRepository) saveReaderState(key string, state memoryReaderState) {
	if m.readerStates == nil {
		m.readerStates = map[string]memoryReaderState{}
	}
	m.readerStates[key] = state
}

func (m *MemoryRepository) MarkAllThreadsRead(ctx context.Context, userID string) error {
	for _, thread := range m.Threads {
		if m.normalThreadAccess(thread, userID) == nil {
			continue
		}
		latest := m.latestMessagePosition(thread.ID)
		if _, err := m.UpdateReaderState(ctx, userID, thread.ID, types.ReaderStateChange{ReadThrough: &latest}); err != nil {
			return err
		}
	}
	return nil
}

func (m *MemoryRepository) latestMessagePosition(threadID string) int64 {
	latest := int64(0)
	for _, message := range m.Messages {
		if message.ThreadID == threadID {
			latest = max(latest, message.Position)
		}
	}
	return latest
}

// readerState mirrors the SQL threadReaderSelect.
func (m *MemoryRepository) readerState(userID string, threadID string) *types.ReaderState {
	state := m.readerStates[userID+"\x00"+threadID]
	unreadSince := m.unreadSince(userID)
	lastRead := state.lastReadPosition
	for _, message := range m.Messages {
		// Times here have only millisecond precision, so a message from the
		// same millisecond counts as new.
		if message.ThreadID == threadID && message.CreatedAt < unreadSince {
			lastRead = max(lastRead, message.Position)
		}
	}
	unread := 0
	for _, message := range m.Messages {
		if message.ThreadID == threadID && message.Position > lastRead && !postedByHandBy(message, userID) {
			unread++
		}
	}
	return &types.ReaderState{
		UnreadCount:      unread,
		LastReadPosition: lastRead,
		Archived:         state.archivedThrough != nil && *state.archivedThrough >= m.latestMessagePosition(threadID),
		Muted:            state.muted,
	}
}

func postedByHandBy(message types.Message, userID string) bool {
	return message.PostedVia.ByHand() && message.CreatedByUserID != nil && *message.CreatedByUserID == userID
}

func (m *MemoryRepository) unreadSince(userID string) string {
	if since, ok := m.UnreadSince[userID]; ok {
		return since
	}
	for _, user := range m.Users {
		if user.ID == userID {
			return user.CreatedAt
		}
	}
	return ""
}
