// Package push sends notifications to browsers and phones through the push
// services of their makers.
package push

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"agentbox/internal/agentbox/types"
	webpush "github.com/SherClockHolmes/webpush-go"
)

const (
	// keepForSeconds is how long a push service keeps a message for a device
	// that is off or has no connection.
	keepForSeconds = 24 * 60 * 60
	// recordBytes is the size of every encrypted message, which is padded to
	// it. Push services accept up to 4,096 bytes.
	recordBytes = 3584
	// maxEndpointBytes leaves room to spare. Real ones have 150 to 500.
	maxEndpointBytes = 2048
)

// ErrGone means the push service doesn't know the subscription any more.
var ErrGone = errors.New("this device no longer accepts notifications")

// Message is one notification.
type Message struct {
	Title string
	Body  string
	// Path is what a tap opens, on the dashboard's origin.
	Path string
	// Tag groups notifications. A new one replaces an older one with the same
	// tag, except on iPhones, which show both.
	Tag string
	// Silent replaces it without a sound.
	Silent bool
	// IconCount is the new number on the app's icon. Nil leaves it as it is.
	IconCount *int
}

// declarative is the format of Declarative Web Push. Safari shows it by
// itself, and public/sw.js shows the same in other browsers.
// https://webkit.org/blog/16535/meet-declarative-web-push/
type declarative struct {
	WebPush      int `json:"web_push"`
	Notification struct {
		Title    string `json:"title"`
		Body     string `json:"body"`
		Navigate string `json:"navigate"`
		Tag      string `json:"tag,omitempty"`
		Silent   bool   `json:"silent,omitempty"`
		AppBadge string `json:"app_badge,omitempty"`
	} `json:"notification"`
	// AppBadge is here and above, because the first versions of Safari with
	// this format look for it there and later ones here. All take a string.
	AppBadge string `json:"app_badge,omitempty"`
}

type Sender struct {
	privateKey string
	publicKey  string
	origin     string
	// Client makes the requests. Tests replace its transport with one that
	// answers itself, so the list of push services applies to them too.
	Client *http.Client
}

// NewSender takes the server's key pair and the dashboard's origin, which push
// services also get as the contact of the sender.
func NewSender(privateKey string, publicKey string, origin string) *Sender {
	return &Sender{
		privateKey: privateKey,
		publicKey:  publicKey,
		origin:     origin,
		// A redirect could lead anywhere, so none is followed.
		Client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

// PublicKey is what a browser needs to subscribe.
func (s *Sender) PublicKey() string { return s.publicKey }

// Check refuses a subscription that can't be sent to. A browser supplies the
// address, so without a list anyone who is signed in could make the server call
// any address.
func (s *Sender) Check(subscription types.PushSubscription) error {
	if len(subscription.Endpoint) > maxEndpointBytes || !isPushService(subscription.Endpoint) {
		return types.InvalidArgument("endpoint must be an address of the push service of Apple, Google, Mozilla, or Microsoft.")
	}
	key, err := decodeKey(subscription.P256dh)
	if err == nil {
		_, err = ecdh.P256().NewPublicKey(key)
	}
	if err != nil {
		return types.InvalidArgument("keys.p256dh is not a valid public key.")
	}
	if secret, err := decodeKey(subscription.Auth); err != nil || len(secret) != 16 {
		return types.InvalidArgument("keys.auth must be 16 bytes in base64url.")
	}
	return nil
}

func isPushService(endpoint string) bool {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.User != nil {
		return false
	}
	if parsed.Scheme != "https" || (parsed.Port() != "" && parsed.Port() != "443") {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	switch host {
	// Chrome uses the first, and Chromium and early versions of Chrome the second.
	case "fcm.googleapis.com", "jmt17.google.com":
		return true
	}
	for _, domain := range []string{".push.apple.com", ".push.services.mozilla.com", ".notify.windows.com"} {
		if strings.HasSuffix(host, domain) {
			return true
		}
	}
	return false
}

// Replaces says whether a device swaps a notification for a newer one with the
// same tag. iPhones show both, and Safari allows no push that shows nothing.
// https://bugs.webkit.org/show_bug.cgi?id=319860
func Replaces(endpoint string) bool {
	parsed, err := url.Parse(endpoint)
	return err == nil && !strings.HasSuffix(strings.ToLower(parsed.Hostname()), ".push.apple.com")
}

// Send returns nil once the push service has accepted the message. That says
// nothing about whether the device showed it.
func (s *Sender) Send(ctx context.Context, subscription types.PushSubscription, message Message) error {
	if !isPushService(subscription.Endpoint) {
		return errors.New("the address is not one of a known push service")
	}
	content := declarative{WebPush: 8030}
	content.Notification.Title = message.Title
	content.Notification.Body = message.Body
	content.Notification.Navigate = s.origin + message.Path
	content.Notification.Tag = message.Tag
	content.Notification.Silent = message.Silent
	if message.IconCount != nil {
		content.AppBadge = strconv.Itoa(*message.IconCount)
		content.Notification.AppBadge = content.AppBadge
	}
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(content); err != nil {
		return err
	}
	response, err := webpush.SendNotificationWithContext(ctx, encoded.Bytes(), &webpush.Subscription{
		Endpoint: subscription.Endpoint,
		Keys:     webpush.Keys{P256dh: subscription.P256dh, Auth: subscription.Auth},
	}, &webpush.Options{
		HTTPClient:      s.Client,
		RecordSize:      recordBytes,
		Subscriber:      s.origin,
		TTL:             keepForSeconds,
		Urgency:         webpush.UrgencyHigh,
		VAPIDPublicKey:  s.publicKey,
		VAPIDPrivateKey: s.privateKey,
	})
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("the push service did not answer in time")
	}
	// The text of a url.Error holds the whole endpoint.
	if failed := (*url.Error)(nil); errors.As(err, &failed) {
		return fmt.Errorf("the push service could not be reached: %w", failed.Err)
	}
	if err != nil {
		return err
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode >= 200 && response.StatusCode < 300:
		return nil
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone:
		return ErrGone
	}
	reason, _ := io.ReadAll(io.LimitReader(response.Body, 200))
	text := strings.ToValidUTF8(strings.Join(strings.Fields(strings.ReplaceAll(string(reason), "\x00", "")), " "), "")
	return errors.New(strings.TrimSpace(fmt.Sprintf("the push service answered with HTTP %d. %s", response.StatusCode, text)))
}

func decodeKey(key string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(key, "="))
}
