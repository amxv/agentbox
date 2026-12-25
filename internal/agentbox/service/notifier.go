package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"agentbox/internal/agentbox/messageformat"
	"agentbox/internal/agentbox/push"
	"agentbox/internal/agentbox/types"
	"agentbox/internal/agentbox/validate"
	"github.com/google/uuid"
)

const (
	// notifyLimit is the most that notifications add to a post. Sending gets a
	// little less, so that there is time left to write down how it went.
	notifyLimit = 3 * time.Second
	sendLimit   = 2500 * time.Millisecond

	maxNotificationBody = 180
	maxNotificationName = 60
)

// Notifier decides who hears about an event and sends to them. It does nothing
// when it is nil.
type Notifier struct {
	repo   Repository
	sender *push.Sender
}

// posted tells everyone concerned about a message that was just saved, before
// the caller gets an answer, because nothing runs after the answer on Vercel.
// The message is saved whatever happens here, so a failure is only logged. The
// caller may be gone by now, which doesn't matter to the others.
func (n *Notifier) posted(ctx context.Context, threadTitle string, message types.Message) {
	if n == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), notifyLimit)
	defer cancel()
	authorID := valueOf(message.CreatedByUserID)
	exceptUserID := ""
	if message.PostedVia.ByHand() {
		exceptUserID = authorID
	}
	targets, err := n.repo.ClaimPostNotifications(ctx, message.ThreadID, exceptUserID)
	if err != nil {
		log.Printf("notify about message %s: find who to tell: %v", message.ID, err)
		return
	}
	// Within a minute of the last buzz, the notification on screen is replaced
	// without a sound, unless the person chose to hear about every post. Apple devices would add another one, so they get nothing.
	buzz := map[string]bool{}
	subscriptions := []types.PushSubscription{}
	for _, target := range targets {
		if target.Buzz || push.Replaces(target.Endpoint) {
			buzz[target.UserID] = target.Buzz
			subscriptions = append(subscriptions, target.PushSubscription)
		}
	}
	path := "/threads/" + url.PathEscape(message.ThreadID) + "?message=" + url.QueryEscape(message.ID)
	n.sendAboutThread(ctx, subscriptions, message.ThreadID, func(subscription types.PushSubscription) push.Message {
		return push.Message{Title: threadTitle, Body: notificationBody(message, subscription.UserID == authorID), Path: path, Silent: !buzz[subscription.UserID]}
	})
}

// shared tells the people who can open a thread for the first time because
// sharedBy has shared it with their team. The same limits apply as for posts.
func (n *Notifier) shared(ctx context.Context, sharedBy string, thread types.ManagedThreadVisibility) {
	if n == nil || len(thread.NewReaderIDs) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), notifyLimit)
	defer cancel()
	subscriptions, err := n.repo.ListPushSubscriptions(ctx, thread.NewReaderIDs)
	if err != nil {
		log.Printf("notify about sharing thread %s: find who to tell: %v", thread.ThreadID, err)
		return
	}
	body := messageformat.Shorten(cmp.Or(sharedBy, "A teammate"), maxNotificationName) + " shared this thread with you."
	n.sendAboutThread(ctx, subscriptions, thread.ThreadID, func(types.PushSubscription) push.Message {
		return push.Message{Title: thread.Title, Body: body, Path: "/threads/" + url.PathEscape(thread.ThreadID)}
	})
}

// sendAboutThread sends with the person's icon count. All notifications about
// a thread share one tag, so the newest replaces the others.
func (n *Notifier) sendAboutThread(ctx context.Context, subscriptions []types.PushSubscription, threadID string, compose func(types.PushSubscription) push.Message) {
	if len(subscriptions) == 0 {
		return
	}
	userIDs := []string{}
	for _, subscription := range subscriptions {
		userIDs = append(userIDs, subscription.UserID)
	}
	pending, err := n.repo.PendingPosts(ctx, userIDs)
	if err != nil {
		log.Printf("notify about thread %s: count unread threads: %v", threadID, err)
	}
	n.send(ctx, subscriptions, func(subscription types.PushSubscription) push.Message {
		message := compose(subscription)
		message.Tag = threadID
		if err == nil {
			count := pending[subscription.UserID].Count
			message.IconCount = &count
		}
		return message
	})
}

// send delivers to all devices at once and returns one outcome for each.
func (n *Notifier) send(ctx context.Context, subscriptions []types.PushSubscription, compose func(types.PushSubscription) push.Message) []types.PushOutcome {
	outcomes := make([]types.PushOutcome, len(subscriptions))
	if len(subscriptions) == 0 {
		return outcomes
	}
	sendCtx, cancel := context.WithTimeout(ctx, sendLimit)
	defer cancel()
	var sending sync.WaitGroup
	for index, subscription := range subscriptions {
		sending.Go(func() {
			outcomes[index].SubscriptionID = subscription.ID
			if err := n.sender.Send(sendCtx, subscription, compose(subscription)); err != nil {
				outcomes[index].Error = err.Error()
				outcomes[index].Gone = errors.Is(err, push.ErrGone)
				log.Printf("notify device %s: %v", subscription.ID, err)
			}
		})
	}
	sending.Wait()
	if err := n.repo.RecordPushOutcomes(ctx, outcomes); err != nil {
		log.Printf("record sent notifications: %v", err)
	}
	return outcomes
}

// notificationBody says who posted and how the post begins. People know their
// own agents by name alone.
func notificationBody(message types.Message, own bool) string {
	person, agent := valueOf(message.CreatedByUserDisplayName), valueOf(message.CreatedByActorName)
	name := cmp.Or(agent, person)
	if message.PostedVia.ByHand() {
		name = cmp.Or(person, agent)
	} else if !own && person != "" && agent != "" {
		name = person + " · " + agent
	}
	preview := messageformat.Preview(message.Body, maxNotificationBody)
	if preview == "" {
		preview = "Added a file."
		if len(message.Assets) > 1 {
			preview = fmt.Sprintf("Added %d files.", len(message.Assets))
		}
	}
	return messageformat.Shorten(name, maxNotificationName) + ": " + preview
}

// PushPublicKey is what a browser needs to subscribe to notifications.
func (s *Service) PushPublicKey(auth types.AuthContext) (string, error) {
	if err := s.requireNotifications(auth); err != nil {
		return "", err
	}
	return s.notifier.sender.PublicKey(), nil
}

// SavePushSubscription sends the person's notifications to a device from now
// on. A device that someone else used before changes hands.
func (s *Service) SavePushSubscription(ctx context.Context, auth types.AuthContext, subscription types.PushSubscription) error {
	if err := s.requireNotifications(auth); err != nil {
		return err
	}
	if err := s.notifier.sender.Check(subscription); err != nil {
		return err
	}
	subscription.Label = cmp.Or(strings.TrimSpace(subscription.Label), "Unnamed device")
	if err := validate.DeviceLabel(subscription.Label); err != nil {
		return err
	}
	subscription.ID = "psh_" + uuid.NewString()
	subscription.UserID = auth.UserID
	return s.repo.SavePushSubscription(ctx, subscription)
}

// DeletePushSubscription ends the person's notifications on one device. It is
// fine if there were none.
func (s *Service) DeletePushSubscription(ctx context.Context, auth types.AuthContext, endpoint string) error {
	if err := requireBrowserSession(auth); err != nil {
		return err
	}
	return s.repo.DeletePushSubscription(ctx, auth.UserID, endpoint)
}

// NotificationSettings is what a person chose for all of their devices.
type NotificationSettings struct {
	// EveryPost asks for a notification about each post. Otherwise there is at
	// most one per thread and minute.
	EveryPost bool `json:"every_post"`
}

func (s *Service) NotificationSettings(ctx context.Context, auth types.AuthContext) (NotificationSettings, error) {
	if err := requireBrowserSession(auth); err != nil {
		return NotificationSettings{}, err
	}
	everyPost, err := s.repo.NotifiesEveryPost(ctx, auth.UserID)
	return NotificationSettings{EveryPost: everyPost}, err
}

func (s *Service) SaveNotificationSettings(ctx context.Context, auth types.AuthContext, everyPost *bool) (NotificationSettings, error) {
	if err := requireBrowserSession(auth); err != nil {
		return NotificationSettings{}, err
	}
	if everyPost == nil {
		return NotificationSettings{}, types.InvalidArgument("every_post must be true or false.")
	}
	err := s.repo.SetNotifiesEveryPost(ctx, auth.UserID, *everyPost)
	return NotificationSettings{EveryPost: *everyPost}, err
}

// PendingPosts returns what waits for the person. It is the one source for the
// number on the app's icon.
func (s *Service) PendingPosts(ctx context.Context, auth types.AuthContext) (types.PendingPosts, error) {
	if err := requireBrowserSession(auth); err != nil {
		return types.PendingPosts{}, err
	}
	pending, err := s.repo.PendingPosts(ctx, []string{auth.UserID})
	return pending[auth.UserID], err
}

// TestNotificationResult is what happened to a test for one device.
type TestNotificationResult struct {
	Label      string `json:"label"`
	ThisDevice bool   `json:"this_device"`
	Error      string `json:"error,omitempty"`
	// Removed means the device has to turn notifications on again.
	Removed bool `json:"removed,omitempty"`
}

// SendTestNotification sends to every device of the person and says how it went
// for each. The endpoint, if any, tells which one is asking.
func (s *Service) SendTestNotification(ctx context.Context, auth types.AuthContext, endpoint string) ([]TestNotificationResult, error) {
	if err := s.requireNotifications(auth); err != nil {
		return nil, err
	}
	subscriptions, err := s.repo.ListPushSubscriptions(ctx, []string{auth.UserID})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, notifyLimit)
	defer cancel()
	outcomes := s.notifier.send(ctx, subscriptions, func(types.PushSubscription) push.Message {
		return push.Message{Title: "Notifications are on", Body: "This is a test. New posts from your agents and teammates arrive like this.", Path: "/threads"}
	})
	results := make([]TestNotificationResult, len(outcomes))
	for index, outcome := range outcomes {
		results[index] = TestNotificationResult{
			Label:      subscriptions[index].Label,
			ThisDevice: endpoint != "" && subscriptions[index].Endpoint == endpoint,
			Error:      sentence(outcome.Error),
			Removed:    outcome.Gone,
		}
	}
	return results, nil
}

func (s *Service) requireNotifications(auth types.AuthContext) error {
	if err := requireBrowserSession(auth); err != nil {
		return err
	}
	if s.notifier == nil {
		return CodedError{Code: "NOTIFICATIONS_UNAVAILABLE", Message: "This Agentbox can't send notifications until AGENTBOX_APP_PUBLIC_URL is set."}
	}
	return nil
}

// sentence turns the text of an error into one to show a person.
func sentence(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return ""
	}
	return strings.ToUpper(string(first)) + strings.TrimRight(text[size:], ".") + "."
}
