// Package pushtest stands in for a push service and the devices behind it. Only
// tests use it.
package pushtest

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"agentbox/internal/agentbox/push"
	"agentbox/internal/agentbox/types"
)

// Origin is the address of the dashboard that messages link to.
const Origin = "https://agentbox.example"

// Received is one message, as the device sees it after decrypting it.
type Received struct {
	Device       string
	Header       http.Header
	Size         int
	WebPush      int `json:"web_push"`
	Notification struct {
		Title    string `json:"title"`
		Body     string `json:"body"`
		Navigate string `json:"navigate"`
		Tag      string `json:"tag"`
		Silent   bool   `json:"silent"`
		AppBadge string `json:"app_badge"`
	} `json:"notification"`
	AppBadge string `json:"app_badge"`
}

// Receiver stands in for every push service.
type Receiver struct {
	Sender   *push.Sender
	server   *httptest.Server
	mutex    sync.Mutex
	devices  map[string]device
	received []Received
}

type device struct {
	private *ecdh.PrivateKey
	auth    []byte
	answer  http.HandlerFunc
}

func New(t testing.TB) *Receiver {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	r := &Receiver{devices: map[string]device{}}
	r.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) { r.receive(t, w, request) }))
	t.Cleanup(r.server.Close)
	r.Sender = push.NewSender(encode(key.Bytes()), encode(key.PublicKey().Bytes()), Origin)
	r.Sender.Client.Transport = r
	return r
}

// RoundTrip takes the requests to all push services.
func (r *Receiver) RoundTrip(request *http.Request) (*http.Response, error) {
	request = request.Clone(request.Context())
	request.URL.Scheme, request.URL.Host = "http", strings.TrimPrefix(r.server.URL, "http://")
	return http.DefaultTransport.RoundTrip(request)
}

// Device makes a subscription at Google. The push service answers with answer,
// or takes the message when that is nil.
func (r *Receiver) Device(t testing.TB, label string, answer http.HandlerFunc) types.PushSubscription {
	return r.deviceAt(t, "https://fcm.googleapis.com/", label, answer)
}

// IPhone makes a subscription at Apple.
func (r *Receiver) IPhone(t testing.TB, label string) types.PushSubscription {
	return r.deviceAt(t, "https://web.push.apple.com/", label, nil)
}

func (r *Receiver) deviceAt(t testing.TB, service string, label string, answer http.HandlerFunc) types.PushSubscription {
	t.Helper()
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.devices[label] = device{private: private, auth: auth, answer: answer}
	return types.PushSubscription{
		ID:       "psh_" + label,
		Endpoint: service + label,
		P256dh:   encode(private.PublicKey().Bytes()),
		Auth:     encode(auth),
		Label:    label,
	}
}

// Take returns what has arrived since the last call.
func (r *Receiver) Take() []Received {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	received := r.received
	r.received = nil
	return received
}

func (r *Receiver) receive(t testing.TB, w http.ResponseWriter, request *http.Request) {
	name := strings.TrimPrefix(request.URL.Path, "/")
	r.mutex.Lock()
	target := r.devices[name]
	r.mutex.Unlock()
	body, err := io.ReadAll(request.Body)
	if err != nil {
		t.Errorf("read push: %v", err)
	}
	if target.answer != nil {
		target.answer(w, request)
		return
	}
	message := Received{Device: name, Header: request.Header, Size: len(body)}
	if plain, err := decrypt(target, body); err != nil {
		t.Errorf("decrypt push: %v", err)
	} else if err := json.Unmarshal(plain, &message); err != nil {
		t.Errorf("push is not JSON: %v: %s", err, plain)
	}
	r.mutex.Lock()
	r.received = append(r.received, message)
	r.mutex.Unlock()
	w.WriteHeader(http.StatusCreated)
}

// decrypt undoes the encryption of RFC 8291, for a message of one record.
func decrypt(target device, body []byte) ([]byte, error) {
	if len(body) < 21 || len(body) < 21+int(body[20]) {
		return nil, fmt.Errorf("the body has only %d bytes", len(body))
	}
	salt, senderKey, sealed := body[:16], body[21:21+int(body[20])], body[21+int(body[20]):]
	if size := binary.BigEndian.Uint32(body[16:20]); int(size) < len(sealed) {
		return nil, fmt.Errorf("%d bytes don't fit into a record of %d", len(sealed), size)
	}
	public, err := ecdh.P256().NewPublicKey(senderKey)
	if err != nil {
		return nil, err
	}
	shared, err := target.private.ECDH(public)
	if err != nil {
		return nil, err
	}
	info := "WebPush: info\x00" + string(target.private.PublicKey().Bytes()) + string(senderKey)
	secret, err := hkdf.Key(sha256.New, shared, target.auth, info, 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	padded, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		return nil, err
	}
	return []byte(strings.TrimSuffix(strings.TrimRight(string(padded), "\x00"), "\x02")), nil
}

func encode(raw []byte) string { return base64.RawURLEncoding.EncodeToString(raw) }
