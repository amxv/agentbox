package db

import (
	"context"
	"slices"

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

func (m *MemoryRepository) ListPushSubscriptions(_ context.Context, userID string) ([]types.PushSubscription, error) {
	return m.pushSubscriptionsOf(func(id string) bool { return id == userID }), nil
}

func (m *MemoryRepository) ListPushSubscriptionsForPost(_ context.Context, threadID string, exceptUserID string) ([]types.PushSubscription, error) {
	return m.pushSubscriptionsOf(func(userID string) bool {
		access := m.normalThreadAccessByID(threadID, userID)
		enabled := slices.ContainsFunc(m.Users, func(user types.User) bool { return user.ID == userID && user.DisabledAt == nil })
		concerned := access != nil && access.OwnerUserID == userID || slices.ContainsFunc(m.Messages, func(message types.Message) bool {
			return message.ThreadID == threadID && message.CreatedByUserID != nil && *message.CreatedByUserID == userID
		})
		return userID != exceptUserID && access != nil && enabled && concerned && !m.readerStates[userID+"\x00"+threadID].muted
	}), nil
}

func (m *MemoryRepository) pushSubscriptionsOf(include func(userID string) bool) []types.PushSubscription {
	return slices.DeleteFunc(slices.Clone(m.PushSubscriptions), func(s types.PushSubscription) bool { return !include(s.UserID) })
}

func (m *MemoryRepository) RecordPushOutcomes(_ context.Context, outcomes []types.PushOutcome) error {
	m.PushSubscriptions = slices.DeleteFunc(m.PushSubscriptions, func(s types.PushSubscription) bool {
		return slices.ContainsFunc(outcomes, func(outcome types.PushOutcome) bool { return outcome.Gone && outcome.SubscriptionID == s.ID })
	})
	return nil
}
