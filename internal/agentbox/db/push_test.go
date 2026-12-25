package db

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"agentbox/internal/agentbox/types"
)

type pushRepository interface {
	SavePushSubscription(ctx context.Context, subscription types.PushSubscription) error
	DeletePushSubscription(ctx context.Context, userID string, endpoint string) error
	ListPushSubscriptions(ctx context.Context, userIDs []string) ([]types.PushSubscription, error)
	ClaimPostNotifications(ctx context.Context, threadID string, exceptUserID string) ([]types.PushTarget, error)
	SetNotifiesEveryPost(ctx context.Context, userID string, everyPost bool) error
	PendingPosts(ctx context.Context, userIDs []string) (map[string]types.PendingPosts, error)
	RecordPushOutcomes(ctx context.Context, outcomes []types.PushOutcome) error
	RemoveTeamMember(ctx context.Context, teamID string, userID string) (bool, error)
	SetUserDisabled(ctx context.Context, userID string, disabled bool) (types.User, error)
	TrashThread(ctx context.Context, userID string, threadID string) error
	RestoreThread(ctx context.Context, userID string, threadID string) (types.Thread, error)
}

func TestWhoHearsAboutAPost(t *testing.T) {
	eachReaderStateRepository(t, func(f *readerFixture) {
		repo := f.repo.(pushRepository)
		check := func(err error) {
			f.t.Helper()
			if err != nil {
				f.t.Fatal(err)
			}
		}
		f.subscribe(f.owner, f.mate, f.stranger)
		thread := f.thread("Zebras")
		want := func(what string, except string, want ...string) {
			f.t.Helper()
			subscriptions, err := repo.ClaimPostNotifications(f.ctx, thread, except)
			check(err)
			got := []string{}
			for _, subscription := range subscriptions {
				got = append(got, subscription.Label)
			}
			if !slices.Equal(got, want) {
				f.t.Errorf("%s: %v, want %v", what, got, want)
			}
		}
		muted, unmuted := true, false

		want("a member who never posted hears nothing", "", "Owner")
		f.post(thread, agentAuth(f.mate))
		want("a member whose agent posted", "", "Owner", "Mate")
		want("the author is left out", f.mate.ID, "Owner")
		f.update(f.mate, thread, types.ReaderStateChange{Muted: &muted})
		want("muted", "", "Owner")
		f.update(f.mate, thread, types.ReaderStateChange{Muted: &unmuted, Archived: &muted})
		want("unmuted and archived", "", "Owner", "Mate")

		check(repo.TrashThread(f.ctx, f.owner.ID, thread))
		want("a deleted thread", "")
		_, err := repo.RestoreThread(f.ctx, f.owner.ID, thread)
		check(err)
		want("a restored thread", "", "Owner", "Mate")

		_, err = repo.RemoveTeamMember(f.ctx, f.team.ID, f.mate.ID)
		check(err)
		want("access ended", "", "Owner")

		// The thread is their own, so only being disabled can silence them.
		own, err := f.repo.CreateThread(f.ctx, f.mate.ID, "Own", dashboardAuth(f.mate))
		check(err)
		thread = own.ID
		want("their own thread", "", "Mate")
		_, err = repo.SetUserDisabled(f.ctx, f.mate.ID, true)
		check(err)
		want("disabled", "")
	})
}

// A minute passes for everyone's last notification.
func (f *readerFixture) aMinuteLater() {
	f.t.Helper()
	if memory, ok := f.repo.(*MemoryRepository); ok {
		later := memory.now().Add(time.Minute)
		memory.Now = func() time.Time { return later }
		return
	}
	if _, err := f.repo.(*Repository).pool.Exec(f.ctx, `update thread_reader_states set last_notified_at = last_notified_at - interval '1 minute'`); err != nil {
		f.t.Fatal(err)
	}
}

func (f *readerFixture) subscribe(users ...types.User) {
	f.t.Helper()
	for _, user := range users {
		subscription := types.PushSubscription{ID: "psh_" + user.DisplayName, UserID: user.ID, Endpoint: "https://push/" + user.DisplayName, P256dh: "key", Auth: "auth", Label: user.DisplayName}
		if err := f.repo.(pushRepository).SavePushSubscription(f.ctx, subscription); err != nil {
			f.t.Fatal(err)
		}
	}
}

func TestOneBuzzPerThreadAndPersonEachMinute(t *testing.T) {
	eachReaderStateRepository(t, func(f *readerFixture) {
		f.subscribe(f.owner, f.mate)
		first, second := f.thread("First"), f.thread("Second")
		f.post(first, agentAuth(f.mate))
		// Sharing the threads counted for the teammate.
		f.aMinuteLater()
		claim := func(what string, thread string, want ...string) {
			f.t.Helper()
			targets, err := f.repo.(pushRepository).ClaimPostNotifications(f.ctx, thread, "")
			if err != nil {
				f.t.Fatal(err)
			}
			got := []string{}
			for _, target := range targets {
				if target.Buzz {
					got = append(got, target.Label)
				}
			}
			if !slices.Equal(got, want) {
				f.t.Errorf("%s: buzz for %v, want %v", what, got, want)
			}
		}
		claim("first post", first, "Owner", "Mate")
		claim("right after", first)
		claim("another thread", second, "Owner")
		f.aMinuteLater()
		claim("a minute later", first, "Owner", "Mate")
		claim("right after that", first)
		if err := f.repo.(pushRepository).SetNotifiesEveryPost(f.ctx, f.mate.ID, true); err != nil {
			f.t.Fatal(err)
		}
		claim("right after, for someone who wants every post", first, "Mate")
		claim("and again", first, "Mate")
		if err := f.repo.(pushRepository).SetNotifiesEveryPost(f.ctx, f.mate.ID, false); err != nil {
			f.t.Fatal(err)
		}
		claim("back to once a minute", first)
		// The claim must not touch what the person has read, archived or muted.
		f.want(f.mate, second, types.ReaderState{})
		f.want(f.owner, first, types.ReaderState{UnreadCount: 1})
	})
}

func TestPendingPostsAreTheUnreadThreadsThatNotify(t *testing.T) {
	eachReaderStateRepository(t, func(f *readerFixture) {
		want := func(what string, user types.User, count int, newest *types.Message, title string) {
			f.t.Helper()
			all, err := f.repo.(pushRepository).PendingPosts(f.ctx, []string{f.owner.ID, f.mate.ID, f.stranger.ID})
			if err != nil {
				f.t.Fatal(err)
			}
			got := all[user.ID]
			if got.Count != count || (got.Newest == nil) != (newest == nil) {
				f.t.Fatalf("%s: %+v, want %d", what, got, count)
			}
			if newest != nil && *got.Newest != (types.PendingPost{ThreadID: newest.ThreadID, ThreadTitle: title, MessageID: newest.ID}) {
				f.t.Errorf("%s: newest=%+v, want %s in %s", what, *got.Newest, newest.ID, title)
			}
		}
		// Times have only millisecond precision.
		tick := func() { time.Sleep(3 * time.Millisecond) }
		yes := true
		tick()
		want("nothing", f.owner, 0, nil, "")
		first, second := f.thread("First"), f.thread("Second")
		f.post(first, dashboardAuth(f.owner))
		want("my own post by hand", f.owner, 0, nil, "")
		tick()
		a := f.post(first, agentAuth(f.owner))
		tick()
		b := f.post(second, dashboardAuth(f.mate))
		want("two threads", f.owner, 2, &b, "Second")
		want("only one of them is the teammate's", f.mate, 0, nil, "")
		want("no access", f.stranger, 0, nil, "")
		tick()
		c := f.post(first, agentAuth(f.owner))
		tick()
		f.post(first, dashboardAuth(f.owner))
		want("two posts in one thread count once, and my own on top is not the newest", f.owner, 2, &c, "First")

		f.update(f.owner, first, types.ReaderStateChange{ReadThrough: &a.Position})
		want("half read", f.owner, 2, &c, "First")
		f.update(f.owner, first, types.ReaderStateChange{Muted: &yes})
		want("muted", f.owner, 1, &b, "Second")
		f.update(f.owner, second, types.ReaderStateChange{Archived: &yes})
		want("archived", f.owner, 0, nil, "")
		d := f.post(second, dashboardAuth(f.mate))
		want("a new post brings it back", f.owner, 1, &d, "Second")
		if err := f.repo.MarkAllThreadsRead(f.ctx, f.owner.ID); err != nil {
			f.t.Fatal(err)
		}
		want("everything read", f.owner, 0, nil, "")
	})
}

func TestSharingTellsNewReadersOnce(t *testing.T) {
	eachReaderStateRepository(t, func(f *readerFixture) {
		check := func(err error) {
			f.t.Helper()
			if err != nil {
				f.t.Fatal(err)
			}
		}
		second, err := f.repo.CreateTeam(f.ctx, "second", "Second", f.owner.ID)
		check(err)
		_, err = f.repo.AddTeamMember(f.ctx, second.ID, f.mate.ID)
		check(err)
		_, err = f.repo.AddTeamMember(f.ctx, second.ID, f.stranger.ID)
		check(err)
		thread, err := f.repo.CreateThread(f.ctx, f.owner.ID, "Zebras", dashboardAuth(f.owner))
		check(err)
		manage := func(what string, input types.ManageThreadVisibilityInput, want ...string) {
			f.t.Helper()
			state, err := f.repo.ManageThreadVisibility(f.ctx, f.owner.ID, thread.ID, input)
			check(err)
			slices.Sort(want)
			got := slices.Sorted(slices.Values(state.NewReaderIDs))
			if !slices.Equal(got, want) || state.Title != "Zebras" {
				f.t.Errorf("%s: title=%q told=%v, want %v", what, state.Title, got, want)
			}
		}
		add := func(team types.Team) types.ManageThreadVisibilityInput {
			return types.ManageThreadVisibilityInput{AddTeams: []string{team.ID}}
		}
		remove := func(team types.Team) types.ManageThreadVisibilityInput {
			return types.ManageThreadVisibilityInput{RemoveTeams: []string{team.ID}}
		}
		manage("shared", add(f.team), f.mate.ID)
		manage("shared again", add(f.team))
		manage("shared with one who has it and one who hasn't", add(second), f.stranger.ID)
		manage("no longer shared", types.ManageThreadVisibilityInput{RemoveTeams: []string{f.team.ID, second.ID}})
		manage("shared once more", add(f.team))
		manage("and with the other team", add(second))

		// The share itself counts as a buzz.
		f.subscribe(f.mate)
		thread, err = f.repo.CreateThread(f.ctx, f.owner.ID, "Zebras", dashboardAuth(f.owner))
		check(err)
		manage("another thread", add(f.team), f.mate.ID)
		f.post(thread.ID, agentAuth(f.mate))
		targets, err := f.repo.(pushRepository).ClaimPostNotifications(f.ctx, thread.ID, "")
		check(err)
		if len(targets) != 1 || targets[0].Buzz {
			f.t.Errorf("within a minute of the share: %+v", targets)
		}

		// Someone who had access before anyone kept track isn't told either.
		if repo, ok := f.repo.(*Repository); ok {
			_, err := repo.pool.Exec(f.ctx, `update thread_reader_states set share_notified_at = null`)
			check(err)
			manage("no longer shared", remove(f.team))
			manage("shared after that", add(f.team))
		}
	})
}

func TestPushSubscriptionsBelongToOnePerson(t *testing.T) {
	eachReaderStateRepository(t, func(f *readerFixture) {
		repo := f.repo.(pushRepository)
		save := func(id string, user types.User, endpoint string) {
			f.t.Helper()
			if err := repo.SavePushSubscription(f.ctx, types.PushSubscription{ID: id, UserID: user.ID, Endpoint: endpoint, P256dh: "key", Auth: "auth", Label: "Phone"}); err != nil {
				f.t.Fatal(err)
			}
		}
		want := func(user types.User, want ...string) {
			f.t.Helper()
			subscriptions, err := repo.ListPushSubscriptions(f.ctx, []string{user.ID})
			if err != nil {
				f.t.Fatal(err)
			}
			got := []string{}
			for _, subscription := range subscriptions {
				got = append(got, subscription.ID)
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				f.t.Errorf("%s has %s, want %s", user.DisplayName, strings.Join(got, " "), strings.Join(want, " "))
			}
		}
		save("psh_1", f.owner, "https://push/1")
		save("psh_2", f.owner, "https://push/2")
		save("psh_other", f.owner, "https://push/1")
		want(f.owner, "psh_1", "psh_2")

		if err := repo.DeletePushSubscription(f.ctx, f.mate.ID, "https://push/1"); err != nil {
			f.t.Fatal(err)
		}
		want(f.owner, "psh_1", "psh_2")
		save("psh_other", f.mate, "https://push/1")
		want(f.owner, "psh_2")
		want(f.mate, "psh_1")

		save("psh_3", f.owner, "https://push/3")
		if err := repo.RecordPushOutcomes(f.ctx, []types.PushOutcome{{SubscriptionID: "psh_2", Error: "refused"}, {SubscriptionID: "psh_3", Gone: true, Error: "gone"}}); err != nil {
			f.t.Fatal(err)
		}
		want(f.owner, "psh_2")
		if err := repo.DeletePushSubscription(f.ctx, f.owner.ID, "https://push/2"); err != nil {
			f.t.Fatal(err)
		}
		want(f.owner)
	})
}

func TestPushOutcomesAreRecorded(t *testing.T) {
	repo, ctx := openPostgresTestRepository(t)
	if err := repo.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	owner, err := repo.BootstrapOwner(ctx, "owner@example.com", "Owner", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SavePushSubscription(ctx, types.PushSubscription{ID: "psh_1", UserID: owner.ID, Endpoint: "https://push/1", Label: "Phone"}); err != nil {
		t.Fatal(err)
	}
	record := func(text string) (succeeded bool, lastError *string) {
		t.Helper()
		if err := repo.RecordPushOutcomes(ctx, []types.PushOutcome{{SubscriptionID: "psh_1", Error: text}}); err != nil {
			t.Fatal(err)
		}
		if err := repo.pool.QueryRow(ctx, `select last_success_at is not null, last_error from push_subscriptions`).Scan(&succeeded, &lastError); err != nil {
			t.Fatal(err)
		}
		return succeeded, lastError
	}
	if succeeded, lastError := record("refused"); succeeded || lastError == nil || *lastError != "refused" {
		t.Errorf("after a failure: succeeded=%t error=%v", succeeded, lastError)
	}
	if succeeded, lastError := record(""); !succeeded || lastError != nil {
		t.Errorf("after a success: succeeded=%t error=%v", succeeded, lastError)
	}
}

// A share holds the thread while it writes the state of each reader. Whatever
// else writes there must not wait for the thread with a row already locked.
func TestSharingPostingAndReadingDontBlockEachOther(t *testing.T) {
	repo, ctx := openPostgresTestRepository(t)
	if err := repo.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	owner, err := repo.BootstrapOwner(ctx, "owner@example.com", "Owner", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SavePushSubscription(ctx, types.PushSubscription{ID: "psh_1", UserID: owner.ID, Endpoint: "https://push/1", Label: "Phone"}); err != nil {
		t.Fatal(err)
	}
	team, err := repo.CreateTeam(ctx, "lab", "Lab", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	for range 40 {
		thread, err := repo.CreateThread(ctx, owner.ID, "Zebras", agentAuth(owner))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.PostMessage(ctx, owner.ID, thread.ID, agentAuth(owner), "one", nil, nil); err != nil {
			t.Fatal(err)
		}
		position := int64(1)
		work := []func() error{
			func() error {
				_, err := repo.ManageThreadVisibility(ctx, owner.ID, thread.ID, types.ManageThreadVisibilityInput{AddTeams: []string{team.ID}})
				return err
			},
			func() error {
				_, err := repo.ClaimPostNotifications(ctx, thread.ID, "")
				return err
			},
			func() error {
				_, err := repo.UpdateReaderState(ctx, owner.ID, thread.ID, types.ReaderStateChange{ReadThrough: &position})
				return err
			},
			func() error { return repo.MarkAllThreadsRead(ctx, owner.ID) },
		}
		var group sync.WaitGroup
		for _, each := range work {
			group.Go(func() {
				if err := each(); err != nil {
					t.Error(err)
				}
			})
		}
		group.Wait()
	}
}
