package push_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"agentbox/internal/agentbox/push"
	"agentbox/internal/agentbox/push/pushtest"
)

func TestOnlyKnownPushServicesAreCalled(t *testing.T) {
	receiver := pushtest.New(t)
	device := receiver.Device(t, "phone", nil)
	for _, endpoint := range []string{
		"https://web.push.apple.com/QGuQ",
		"https://fcm.googleapis.com/fcm/send/abc:def",
		"https://jmt17.google.com/fcm/send/abc:def",
		"https://updates.push.services.mozilla.com/wpush/v2/abc",
		"https://wns2-par02p.notify.windows.com/w/?token=abc",
	} {
		device.Endpoint = endpoint
		if err := receiver.Sender.Check(device); err != nil {
			t.Errorf("%s: %v", endpoint, err)
		}
	}
	for _, endpoint := range []string{
		"", "nonsense",
		"http://web.push.apple.com/x",
		"https://web.push.apple.com:8443/x",
		"https://user@web.push.apple.com/x",
		"https://push.apple.com.example.com/x",
		"https://evilpush.apple.com.example/x",
		"https://notfcm.googleapis.com/x",
		"https://127.0.0.1/x", "https://10.0.0.1/x", "https://[::1]/x", "https://169.254.169.254/latest/meta-data",
		"https://localhost/x",
		"https://web.push.apple.com/" + strings.Repeat("x", 2048),
	} {
		device.Endpoint = endpoint
		if receiver.Sender.Check(device) == nil {
			t.Errorf("%q can be saved", endpoint)
		}
		if endpoint != "" && len(endpoint) < 2048 && receiver.Sender.Send(t.Context(), device, push.Message{}) == nil {
			t.Errorf("%q is called", endpoint)
		}
	}
	if got := receiver.Take(); len(got) != 0 {
		t.Errorf("an address that is not on the list was called: %+v", got)
	}
}

func TestBrokenKeysAreRefused(t *testing.T) {
	receiver := pushtest.New(t)
	good := receiver.Device(t, "phone", nil)
	if err := receiver.Sender.Check(good); err != nil {
		t.Fatal(err)
	}
	noPoint, shortAuth := good, good
	noPoint.P256dh = strings.Repeat("A", len(good.P256dh))
	shortAuth.Auth = "AAAA"
	if receiver.Sender.Check(noPoint) == nil || receiver.Sender.Check(shortAuth) == nil {
		t.Error("a broken key can be saved")
	}
}

// The longest title and preview, in characters that take the most room.
func TestLongestMessageStaysUnderTheLimit(t *testing.T) {
	receiver := pushtest.New(t)
	worst := strings.Repeat("\x01", 250)
	link := "/threads/thr_" + strings.Repeat("0", 36) + "?message=msg_" + strings.Repeat("0", 36)
	count := 1_000_000
	message := push.Message{Title: worst[:200], Body: worst, Path: link, Tag: "thr_" + strings.Repeat("0", 36), Silent: true, IconCount: &count}
	if err := receiver.Sender.Send(t.Context(), receiver.Device(t, "phone", nil), message); err != nil {
		t.Fatal(err)
	}
	got := receiver.Take()
	if len(got) != 1 || got[0].Size >= 4096 || got[0].Notification.Body != worst {
		t.Errorf("got %+v", got)
	}
}

func TestSendSaysWhatWentWrong(t *testing.T) {
	receiver := pushtest.New(t)
	message := push.Message{Title: "Hello"}
	status := func(code int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(body))
		}
	}
	for _, code := range []int{http.StatusNotFound, http.StatusGone} {
		if err := receiver.Sender.Send(t.Context(), receiver.Device(t, "gone", status(code, "")), message); !errors.Is(err, push.ErrGone) {
			t.Errorf("%d gives %v", code, err)
		}
	}
	err := receiver.Sender.Send(t.Context(), receiver.Device(t, "refused", status(http.StatusForbidden, `{"reason":"BadJwtToken"}`)), message)
	if err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "BadJwtToken") {
		t.Errorf("a refusal gives %v", err)
	}
	redirected := receiver.Device(t, "redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/phone", http.StatusTemporaryRedirect)
	})
	receiver.Device(t, "phone", nil)
	if err := receiver.Sender.Send(t.Context(), redirected, message); err == nil || len(receiver.Take()) != 0 {
		t.Errorf("a redirect was followed, error %v", err)
	}
	unreachable := receiver.Device(t, "secret-address", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	if err := receiver.Sender.Send(t.Context(), unreachable, message); err == nil || strings.Contains(err.Error(), "secret-address") {
		t.Errorf("a broken connection gives %v", err)
	}
}
