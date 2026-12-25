package db

import (
	"context"
	"slices"
	"time"

	"agentbox/internal/agentbox/types"
)

func (m *MemoryRepository) SavePushSubscription(_ context.Context, subscription types.PushSubscription) error {
	for index, existing := range m.PushSubscriptions {
		if existing.Endpoint == subscription.Endpoint {
			subscription.ID = existing.ID
			m.PushSubscriptions[index] = subscription
			return nil
		}
	}
	m.PushSubscriptions = append(m.PushSubscriptions, subscription)
	return nil
}

func (m *MemoryRepository) DeletePushSubscription(_ context.Context, userID string, endpoint string) error {
	m.PushSubscriptions = slices.DeleteFunc(m.PushSubscriptions, func(s types.PushSubscription) bool {
		return s.UserID == userID && s.Endpoint == endpoint
	})
	return nil
}

func (m *MemoryRepository) ListPushSubscriptions(_ context.Context, userIDs []string) ([]types.PushSubscription, error) {
	return slices.DeleteFunc(slices.Clone(m.PushSubscriptions), func(s types.PushSubscription) bool {
		return !slices.Contains(userIDs, s.UserID) || !m.isEnabled(s.UserID)
	}), nil
}

func (m *MemoryRepository) isEnabled(userID string) bool {
	return slices.ContainsFunc(m.Users, func(user types.User) bool { return user.ID == userID && user.DisabledAt == nil })
}

func (m *MemoryRepository) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// threadNotifies mirrors the SQL threadNotifiesPredicate.
func (m *MemoryRepository) threadNotifies(threadID string, userID string) bool {
	access := m.normalThreadAccessByID(threadID, userID)
	return access != nil && (access.OwnerUserID == userID || slices.ContainsFunc(m.Messages, func(message types.Message) bool {
		return message.ThreadID == threadID && message.CreatedByUserID != nil && *message.CreatedByUserID == userID
	}))
}

func (m *MemoryRepository) ClaimPostNotifications(_ context.Context, threadID string, exceptUserID string) ([]types.PushTarget, error) {
	now := m.now()
	buzz := map[string]bool{}
	targets := []types.PushTarget{}
	for _, subscription := range m.PushSubscriptions {
		userID, key := subscription.UserID, subscription.UserID+"\x00"+threadID
		state := m.readerStates[key]
		if userID == exceptUserID || state.muted || !m.isEnabled(userID) || !m.threadNotifies(threadID, userID) {
			continue
		}
		if _, decided := buzz[userID]; !decided {
			buzz[userID] = m.notifyEveryPost[userID] || now.Sub(state.lastNotifiedAt) >= time.Minute
			if buzz[userID] {
				state.lastNotifiedAt = now
				m.saveReaderState(key, state)
			}
		}
		targets = append(targets, types.PushTarget{PushSubscription: subscription, Buzz: buzz[userID]})
	}
	return targets, nil
}

func (m *MemoryRepository) NotifiesEveryPost(_ context.Context, userID string) (bool, error) {
	return m.notifyEveryPost[userID], nil
}

func (m *MemoryRepository) SetNotifiesEveryPost(_ context.Context, userID string, everyPost bool) error {
	if m.notifyEveryPost == nil {
		m.notifyEveryPost = map[string]bool{}
	}
	m.notifyEveryPost[userID] = everyPost
	return nil
}

func (m *MemoryRepository) PendingPosts(_ context.Context, userIDs []string) (map[string]types.PendingPosts, error) {
	pending := map[string]types.PendingPosts{}
	for _, userID := range userIDs {
		posts, newest := types.PendingPosts{}, types.Message{}
		for _, thread := range m.Threads {
			if !m.threadNotifies(thread.ID, userID) {
				continue
			}
			reader := m.readerState(userID, thread.ID)
			if reader.UnreadCount == 0 || reader.Archived || reader.Muted {
				continue
			}
			posts.Count++
			for _, message := range m.Messages {
				if message.ThreadID == thread.ID && message.Position > reader.LastReadPosition && message.CreatedAt >= newest.CreatedAt && !postedByHandBy(message, userID) {
					newest = message
					posts.Newest = &types.PendingPost{ThreadID: thread.ID, ThreadTitle: thread.Title, MessageID: message.ID}
				}
			}
		}
		if posts.Count > 0 {
			pending[userID] = posts
		}
	}
	return pending, nil
}

func (m *MemoryRepository) threadReaderIDs(threadID string) []string {
	ids := []string{}
	for _, user := range m.Users {
		if m.normalThreadAccessByID(threadID, user.ID) != nil {
			ids = append(ids, user.ID)
		}
	}
	return ids
}

// claimShareNotifications mirrors the SQL function of the same name.
func (m *MemoryRepository) claimShareNotifications(threadID string, sharedBy string, before []string, after []string) []string {
	told := []string{}
	for _, userID := range slices.Compact(slices.Sorted(slices.Values(slices.Concat(before, after)))) {
		key := userID + "\x00" + threadID
		state := m.readerStates[key]
		if state.shareNotified {
			continue
		}
		state.shareNotified = true
		if userID != sharedBy && !slices.Contains(before, userID) {
			state.lastNotifiedAt = m.now()
			told = append(told, userID)
		}
		m.saveReaderState(key, state)
	}
	return told
}

func (m *MemoryRepository) RecordPushOutcomes(_ context.Context, outcomes []types.PushOutcome) error {
	m.PushSubscriptions = slices.DeleteFunc(m.PushSubscriptions, func(s types.PushSubscription) bool {
		return slices.ContainsFunc(outcomes, func(outcome types.PushOutcome) bool { return outcome.Gone && outcome.SubscriptionID == s.ID })
	})
	return nil
}
