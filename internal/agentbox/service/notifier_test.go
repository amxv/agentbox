package service

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"agentbox/internal/agentbox/assets"
	"agentbox/internal/agentbox/db"
	"agentbox/internal/agentbox/push/pushtest"
	"agentbox/internal/agentbox/types"
)

type notifierFixture struct {
	*testing.T
	svc      *Service
	repo     *db.MemoryRepository
	receiver *pushtest.Receiver
	owner    types.User
	mate     types.User
	thread   types.Thread
	clock    time.Time
}

// newNotifierFixture is a thread that its owner shares with a teammate. Both
// have a phone with notifications on.
func newNotifierFixture(t *testing.T) *notifierFixture {
	repo := &db.MemoryRepository{}
	f := &notifierFixture{T: t, svc: New(repo, &assets.FakeStore{}), repo: repo, receiver: pushtest.New(t)}
	f.svc.SendNotificationsWith(f.receiver.Sender)
	f.clock = time.Now()
	repo.Now = func() time.Time { return f.clock }
	var err error
	if f.owner, err = repo.BootstrapOwner(t.Context(), "owner@example.com", "Ada", "hash"); err != nil {
		t.Fatal(err)
	}
	if f.mate, err = repo.CreateUser(t.Context(), "mate@example.com", "Mate", nil); err != nil {
		t.Fatal(err)
	}
	team, err := repo.CreateTeam(t.Context(), "lab", "Lab", f.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = repo.AddTeamMember(t.Context(), team.ID, f.mate.ID); err != nil {
		t.Fatal(err)
	}
	if f.thread, err = f.svc.CreateThread(t.Context(), browser(f.owner), "Worker hosting"); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.ManageThreadVisibility(t.Context(), f.owner.ID, f.thread.ID, types.ManageThreadVisibilityInput{AddTeams: []string{"lab"}}); err != nil {
		t.Fatal(err)
	}
	f.subscribe(f.owner, "owner-phone", nil)
	f.subscribe(f.mate, "mate-phone", nil)
	f.aMinuteLater()
	return f
}

func browser(user types.User) types.AuthContext {
	return types.AuthContext{UserID: user.ID, UserDisplayName: user.DisplayName, SubjectType: types.AuthSubjectUserSession, SessionID: "session", ActorName: types.DashboardActorName}
}

func agent(user types.User) types.AuthContext {
	return types.AuthContext{UserID: user.ID, UserDisplayName: user.DisplayName, SubjectType: types.AuthSubjectAPIKey, ActorName: "homebox", Scopes: defaultAPIKeyScopes()}
}

func (f *notifierFixture) aMinuteLater() { f.clock = f.clock.Add(time.Minute) }

func (f *notifierFixture) subscribe(user types.User, label string, answer http.HandlerFunc) {
	f.Helper()
	f.save(user, f.receiver.Device(f, label, answer))
}

func (f *notifierFixture) save(user types.User, device types.PushSubscription) {
	f.Helper()
	if err := f.svc.SavePushSubscription(f.Context(), browser(user), device); err != nil {
		f.Fatal(err)
	}
}

func (f *notifierFixture) post(auth types.AuthContext, body string, key string) types.Message {
	f.Helper()
	message, err := f.svc.PostMessage(f.Context(), auth, PostMessageParams{ThreadID: f.thread.ID, Body: body, IdempotencyKey: key})
	if err != nil {
		f.Fatal(err)
	}
	return message
}

func (f *notifierFixture) wantDevices(what string, want ...string) []pushtest.Received {
	f.Helper()
	received := f.receiver.Take()
	got := map[string]bool{}
	for _, message := range received {
		got[message.Device] = true
	}
	if len(received) != len(want) {
		f.Errorf("%s: %d notifications, want %v", what, len(received), want)
	}
	for _, device := range want {
		if !got[device] {
			f.Errorf("%s: nothing for %s", what, device)
		}
	}
	return received
}

func TestAnAgentsPostArrivesAsANotification(t *testing.T) {
	f := newNotifierFixture(t)
	message := f.post(agent(f.owner), "## Findings\n\nFly **wakes fast**.", "")
	received := f.wantDevices("my agent's post", "owner-phone")
	if t.Failed() {
		return
	}
	got := received[0]
	if got.WebPush != 8030 || got.Notification.Title != "Worker hosting" || got.Notification.Body != "homebox: Findings Fly wakes fast." ||
		got.Notification.Navigate != pushtest.Origin+"/threads/"+f.thread.ID+"?message="+message.ID {
		t.Errorf("message=%+v", got)
	}
	if got.Header.Get("Urgency") != "high" || !strings.HasPrefix(got.Header.Get("Authorization"), "vapid t=") {
		t.Errorf("header=%v", got.Header)
	}
}

func TestWhoHearsAboutAPost(t *testing.T) {
	f := newNotifierFixture(t)
	f.post(browser(f.owner), "typed by me", "")
	raycast := agent(f.owner)
	raycast.KeyPurpose = "raycast"
	f.post(raycast, "typed in Raycast", "")
	f.wantDevices("my own posts by hand")

	f.post(browser(f.mate), "typed by a teammate", "")
	if got := f.wantDevices("a teammate's post", "owner-phone"); len(got) == 1 && got[0].Notification.Body != "Mate: typed by a teammate" {
		t.Errorf("body=%q", got[0].Notification.Body)
	}
	f.post(agent(f.mate), "from their agent", "")
	for _, got := range f.wantDevices("a teammate's agent, once they posted", "owner-phone", "mate-phone") {
		want := map[string]string{"owner-phone": "Mate · homebox: from their agent", "mate-phone": "homebox: from their agent"}[got.Device]
		if got.Notification.Body != want {
			t.Errorf("%s: body=%q, want %q", got.Device, got.Notification.Body, want)
		}
	}
}

func TestEveryWayToPostNotifiesOnce(t *testing.T) {
	f := newNotifierFixture(t)
	for range 2 {
		f.post(agent(f.owner), "same", "key-1")
	}
	f.wantDevices("a repeated post", "owner-phone")
	f.aMinuteLater()

	for range 2 {
		if _, _, err := f.svc.CreateThreadWithMessage(t.Context(), agent(f.owner), "New", "first", nil, "key-2"); err != nil {
			t.Fatal(err)
		}
	}
	f.wantDevices("a repeated new thread", "owner-phone")

	if _, err := f.svc.CreateThread(t.Context(), agent(f.owner), "Empty"); err != nil {
		t.Fatal(err)
	}
	f.wantDevices("a thread without a post")

	if _, err := f.svc.PostMessageWithAsset(t.Context(), agent(f.owner), PostMessageWithAssetParams{ThreadID: f.thread.ID, Bytes: []byte("a,b"), FileName: "data.csv"}); err != nil {
		t.Fatal(err)
	}
	if got := f.wantDevices("a post with only a file", "owner-phone"); len(got) == 1 && got[0].Notification.Body != "homebox: Added a file." {
		t.Errorf("body=%q", got[0].Notification.Body)
	}
}

func TestAPostSurvivesABrokenPushService(t *testing.T) {
	f := newNotifierFixture(t)
	f.subscribe(f.owner, "silent", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	f.subscribe(f.owner, "gone", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGone) })
	f.subscribe(f.owner, "refusing", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })

	started := time.Now()
	message := f.post(agent(f.owner), "still here", "")
	if took := time.Since(started); took > 3*time.Second {
		t.Errorf("the post took %s", took)
	}
	f.wantDevices("a post with broken devices", "owner-phone")
	if stored, err := f.svc.GetMessage(t.Context(), agent(f.owner), message.ID); err != nil || stored == nil {
		t.Errorf("stored=%v err=%v", stored, err)
	}
	labels := []string{}
	for _, subscription := range f.repo.PushSubscriptions {
		labels = append(labels, subscription.Label)
	}
	if got := strings.Join(labels, " "); got != "owner-phone mate-phone silent refusing" {
		t.Errorf("devices left: %s", got)
	}
}

func TestACallerWhoLeavesDoesNotStopNotifications(t *testing.T) {
	f := newNotifierFixture(t)
	message := f.post(browser(f.owner), "hello", "")
	message.PostedVia = types.PostedViaAPIKey
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f.svc.notifier.posted(ctx, f.thread.Title, message)
	f.wantDevices("a caller who left", "owner-phone")
}

func TestTestNotificationReportsEachDevice(t *testing.T) {
	f := newNotifierFixture(t)
	f.subscribe(f.owner, "gone", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGone) })
	f.subscribe(f.owner, "refusing", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("BadJwtToken"))
	})
	results, err := f.svc.SendTestNotification(t.Context(), browser(f.owner), f.repo.PushSubscriptions[0].Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	want := []TestNotificationResult{
		{Label: "owner-phone", ThisDevice: true},
		{Label: "gone", Error: "This device no longer accepts notifications.", Removed: true},
		{Label: "refusing", Error: "The push service answered with HTTP 403. BadJwtToken."},
	}
	if len(results) != len(want) {
		t.Fatalf("results=%+v", results)
	}
	for index := range want {
		if results[index] != want[index] {
			t.Errorf("result %d = %+v, want %+v", index, results[index], want[index])
		}
	}
	f.wantDevices("a test", "owner-phone")
}

func TestASecondPostWithinAMinuteMakesNoSound(t *testing.T) {
	f := newNotifierFixture(t)
	f.save(f.owner, f.receiver.IPhone(t, "owner-iphone"))
	silent := func(received []pushtest.Received) map[string]bool {
		silent := map[string]bool{}
		for _, message := range received {
			silent[message.Device] = message.Notification.Silent
			if message.Notification.Tag != f.thread.ID {
				t.Errorf("tag=%q", message.Notification.Tag)
			}
		}
		return silent
	}
	f.post(agent(f.owner), "one", "")
	if got := silent(f.wantDevices("the first post", "owner-phone", "owner-iphone")); got["owner-phone"] || got["owner-iphone"] {
		t.Errorf("the first post is silent: %v", got)
	}
	f.post(agent(f.owner), "two", "")
	received := f.wantDevices("a second post", "owner-phone")
	if !silent(received)["owner-phone"] || received[0].Notification.Body != "homebox: two" {
		t.Errorf("the second post: %+v", received)
	}
	f.aMinuteLater()
	f.post(agent(f.owner), "three", "")
	if got := silent(f.wantDevices("a minute later", "owner-phone", "owner-iphone")); got["owner-phone"] || got["owner-iphone"] {
		t.Errorf("a minute later is silent: %v", got)
	}
}

func TestAPushCarriesTheIconCount(t *testing.T) {
	f := newNotifierFixture(t)
	other, err := f.svc.CreateThread(t.Context(), browser(f.owner), "Other")
	if err != nil {
		t.Fatal(err)
	}
	want := func(what string, count string) {
		t.Helper()
		if got := f.wantDevices(what, "owner-phone"); len(got) == 1 && (got[0].AppBadge != count || got[0].Notification.AppBadge != count) {
			t.Errorf("%s: count %q and %q, want %q", what, got[0].AppBadge, got[0].Notification.AppBadge, count)
		}
	}
	first := f.post(agent(f.owner), "one", "")
	want("one thread", "1")
	f.post(agent(f.owner), "two", "")
	want("two posts in it", "1")
	if _, err := f.svc.PostMessage(t.Context(), agent(f.owner), PostMessageParams{ThreadID: other.ID, Body: "three"}); err != nil {
		t.Fatal(err)
	}
	want("two threads", "2")
	pending, err := f.svc.PendingPosts(t.Context(), browser(f.owner))
	if err != nil || pending.Count != 2 || pending.Newest == nil || pending.Newest.ThreadID != other.ID {
		t.Errorf("pending=%+v err=%v", pending, err)
	}
	if _, err := f.svc.PendingPosts(t.Context(), agent(f.owner)); err == nil {
		t.Error("an API key can ask for the icon count")
	}
	muted := true
	if _, err := f.svc.UpdateReaderState(t.Context(), browser(f.owner), other.ID, types.ReaderStateChange{Muted: &muted}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PostMessage(t.Context(), agent(f.owner), PostMessageParams{ThreadID: other.ID, Body: "four"}); err != nil {
		t.Fatal(err)
	}
	f.wantDevices("a muted thread")
	through := first.Position + 1
	if _, err := f.svc.UpdateReaderState(t.Context(), browser(f.owner), f.thread.ID, types.ReaderStateChange{ReadThrough: &through}); err != nil {
		t.Fatal(err)
	}
	if pending, err := f.svc.PendingPosts(t.Context(), browser(f.owner)); err != nil || pending.Count != 0 || pending.Newest != nil {
		t.Errorf("after reading: pending=%+v err=%v", pending, err)
	}
	if _, err := f.svc.SendTestNotification(t.Context(), browser(f.owner), ""); err != nil {
		t.Fatal(err)
	}
	want("a test leaves the count alone", "")
}

func TestSharingAThreadNotifiesNewMembersOnce(t *testing.T) {
	f := newNotifierFixture(t)
	thread, err := f.svc.CreateThread(t.Context(), browser(f.owner), "Hosting costs")
	if err != nil {
		t.Fatal(err)
	}
	manage := func(auth types.AuthContext, input types.ManageThreadVisibilityInput) {
		t.Helper()
		if _, err := f.svc.ManageThreadVisibility(t.Context(), auth, thread.ID, pushtest.Origin, input); err != nil {
			t.Fatal(err)
		}
	}
	add, remove := types.ManageThreadVisibilityInput{AddTeams: []string{"lab"}}, types.ManageThreadVisibilityInput{RemoveTeams: []string{"lab"}}
	manage(agent(f.owner), add)
	if got := f.wantDevices("a new share", "mate-phone"); len(got) == 1 {
		got := got[0].Notification
		if got.Title != "Hosting costs" || got.Body != "Ada shared this thread with you." || got.Navigate != pushtest.Origin+"/threads/"+thread.ID || got.AppBadge != "0" {
			t.Errorf("notification=%+v", got)
		}
	}
	f.aMinuteLater()
	manage(browser(f.owner), add)
	manage(browser(f.owner), remove)
	manage(browser(f.owner), add)
	f.wantDevices("sharing it again")
	if _, err := f.svc.PostMessage(t.Context(), agent(f.owner), PostMessageParams{ThreadID: thread.ID, Body: "more"}); err != nil {
		t.Fatal(err)
	}
	f.wantDevices("a later post", "owner-phone")

	f.subscribe(f.mate, "silent", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	if thread, err = f.svc.CreateThread(t.Context(), browser(f.owner), "Slow"); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	manage(browser(f.owner), add)
	if took := time.Since(started); took > 3*time.Second {
		t.Errorf("sharing took %s", took)
	}
	f.wantDevices("a share with a broken device", "mate-phone")
}

func TestManyPostsAtOnceBuzzOnceUnlessEveryPostIsWanted(t *testing.T) {
	repo, cleanup := openSmallPoolServiceTestRepository(t, 10)
	t.Cleanup(cleanup)
	if err := repo.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	receiver := pushtest.New(t)
	svc := New(repo, &assets.FakeStore{})
	svc.SendNotificationsWith(receiver.Sender)
	owner, err := repo.BootstrapOwner(t.Context(), "owner@example.com", "Ada", "hash")
	if err != nil {
		t.Fatal(err)
	}
	for _, device := range []types.PushSubscription{receiver.IPhone(t, "iphone"), receiver.Device(t, "laptop", nil)} {
		if err := svc.SavePushSubscription(t.Context(), browser(owner), device); err != nil {
			t.Fatal(err)
		}
	}
	thread, err := svc.CreateThread(t.Context(), browser(owner), "Busy")
	if err != nil {
		t.Fatal(err)
	}
	burst := func() (pushes map[string]int, buzzes map[string]int) {
		t.Helper()
		ids, failures := atOnce(func() (string, error) {
			message, err := svc.PostMessage(t.Context(), agent(owner), PostMessageParams{ThreadID: thread.ID, Body: "at once"})
			return message.ID, err
		})
		if len(ids) != 20 || len(failures) != 0 {
			t.Fatalf("%d posts, failures %v", len(ids), failures)
		}
		pushes, buzzes = map[string]int{}, map[string]int{}
		for _, message := range receiver.Take() {
			pushes[message.Device]++
			if !message.Notification.Silent {
				buzzes[message.Device]++
			}
		}
		return pushes, buzzes
	}
	if pushes, buzzes := burst(); pushes["iphone"] != 1 || buzzes["iphone"] != 1 || pushes["laptop"] != 20 || buzzes["laptop"] != 1 {
		t.Errorf("pushes=%v buzzes=%v", pushes, buzzes)
	}
	everyPost := true
	if _, err := svc.SaveNotificationSettings(t.Context(), browser(owner), &everyPost); err != nil {
		t.Fatal(err)
	}
	if pushes, buzzes := burst(); pushes["iphone"] != 20 || buzzes["iphone"] != 20 || pushes["laptop"] != 20 || buzzes["laptop"] != 20 {
		t.Errorf("with every post: pushes=%v buzzes=%v", pushes, buzzes)
	}
}
