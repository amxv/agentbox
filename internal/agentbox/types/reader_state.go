package types

// ReaderState is one person's private state for one thread. Everything posted
// before the person's account started tracking reads counts as read.
type ReaderState struct {
	UnreadCount      int   `json:"unread_count"`
	LastReadPosition int64 `json:"last_read_position"`
	Archived         bool  `json:"archived"`
	Muted            bool  `json:"muted"`
}

// ReaderStateChange holds the parts of a ReaderState to change. Nil leaves a
// part as it is.
type ReaderStateChange struct {
	// ReadThrough is the last position that was shown to the person. It never
	// moves the read position backwards.
	ReadThrough *int64 `json:"read_through"`
	// Archived hides the thread until a later message arrives. Together with
	// ReadThrough it covers only what was shown, so a message that arrived
	// unseen brings the thread straight back.
	Archived *bool `json:"archived"`
	Muted    *bool `json:"muted"`
}

// PostedVia is how a message was posted, or a thread started. Rules about a
// person's own posts use it, because an agent posts under the same user ID as
// the person it acts for.
type PostedVia string

const (
	PostedViaDashboard PostedVia = "dashboard"
	PostedViaRaycast   PostedVia = "raycast"
	PostedViaAPIKey    PostedVia = "api_key"
	PostedViaAssistant PostedVia = "assistant"
)

// ByHand reports whether the author typed the message themselves.
func (v PostedVia) ByHand() bool {
	return v == PostedViaDashboard || v == PostedViaRaycast
}

// PostedVia returns the origin of messages posted with this authentication.
// postedViaSelect in the db package tells the same for older rows.
func (a AuthContext) PostedVia() PostedVia {
	switch a.SubjectType {
	case AuthSubjectUserSession:
		return PostedViaDashboard
	case AuthSubjectOAuth:
		return PostedViaAssistant
	}
	if a.KeyPurpose == "raycast" {
		return PostedViaRaycast
	}
	return PostedViaAPIKey
}
