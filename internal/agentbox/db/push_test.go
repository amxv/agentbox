package db

import (
	"context"
	"slices"
	"strings"
	"testing"

	"agentbox/internal/agentbox/types"
)

type pushRepository interface {
	SavePushSubscription(ctx context.Context, subscription types.PushSubscription) error
	DeletePushSubscription(ctx context.Context, userID string, endpoint string) error
	ListPushSubscriptions(ctx context.Context, userID string) ([]types.PushSubscription, error)
	ListPushSubscriptionsForPost(ctx context.Context, threadID string, exceptUserID string) ([]types.PushSubscription, error)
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
		for _, user := range []types.User{f.owner, f.mate, f.stranger} {
			check(repo.SavePushSubscription(f.ctx, types.PushSubscription{ID: "psh_" + user.DisplayName, UserID: user.ID, Endpoint: "https://push/" + user.DisplayName, P256dh: "key", Auth: "auth", Label: user.DisplayName}))
		}
		thread := f.thread("Zebras")
		want := func(what string, except string, want ...string) {
			f.t.Helper()
			subscriptions, err := repo.ListPushSubscriptionsForPost(f.ctx, thread, except)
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
			subscriptions, err := repo.ListPushSubscriptions(f.ctx, user.ID)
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
