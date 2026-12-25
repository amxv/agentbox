package db

import (
	"context"

	"agentbox/internal/agentbox/types"
)

func (m *MemoryRepository) FindIdempotentMessage(_ context.Context, userID string, key string) (*types.IdempotentWrite, error) {
	return m.idempotentWrite("messages", userID, key), nil
}

func (m *MemoryRepository) FindIdempotentThread(_ context.Context, userID string, key string) (*types.IdempotentWrite, error) {
	return m.idempotentWrite("threads", userID, key), nil
}

func (m *MemoryRepository) idempotentWrite(table string, userID string, key string) *types.IdempotentWrite {
	if found, ok := m.idempotentWrites[table+"\x00"+userID+"\x00"+key]; ok {
		return &found
	}
	return nil
}

func (m *MemoryRepository) saveIdempotentWrite(table string, userID string, once types.IdempotencyKey, id string) {
	if once.Key == "" {
		return
	}
	if m.idempotentWrites == nil {
		m.idempotentWrites = map[string]types.IdempotentWrite{}
	}
	m.idempotentWrites[table+"\x00"+userID+"\x00"+once.Key] = types.IdempotentWrite{ID: id, Fingerprint: once.Fingerprint}
}
