package types

// PushSubscription is one browser or phone that agreed to notifications.
type PushSubscription struct {
	ID     string
	UserID string
	// Endpoint is the address its push service gave it. Whoever knows it and
	// the server's key can send to the device, so it stays out of logs.
	Endpoint string
	// P256dh and Auth are the device's keys, which encrypt what is sent to it.
	P256dh string
	Auth   string
	// Label is what the person sees, such as "iPhone".
	Label string
}

// PushOutcome is what happened to a message for one subscription.
type PushOutcome struct {
	SubscriptionID string
	// Error is empty when the push service accepted the message.
	Error string
	// Gone means the push service doesn't know the device any more, so the
	// subscription is of no more use.
	Gone bool
}
