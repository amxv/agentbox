package types

import "errors"

// ErrIdempotencyKeyUsed means that the person already made a thread or message
// with this key, so nothing was written.
var ErrIdempotencyKeyUsed = errors.New("idempotency key is already used")

// IdempotencyKey names one write, so that repeating it has no further effect.
// The fingerprint is a hash of what was sent. The zero value means no key.
type IdempotencyKey struct {
	Key         string
	Fingerprint string
}

// IdempotentWrite is the thread or message that an earlier request with a key
// created.
type IdempotentWrite struct {
	ID          string
	Fingerprint string
}
