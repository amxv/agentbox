package db

import (
	"context"
	"sync"
	"testing"
	"time"

	"agentbox/internal/agentbox/types"
)

type readerStateRepository interface {
	BootstrapOwner(ctx context.Context, email string, displayName string, passwordHash string) (types.User, error)
	CreateUser(ctx context.Context, email string, displayName string, passwordHash *string) (types.User, error)
	CreateTeam(ctx context.Context, slug string, name string, initialMemberUserID ...string) (types.Team, error)
	AddTeamMember(ctx context.Context, teamID string, userID string) (types.TeamMembership, error)
	ManageThreadVisibility(ctx context.Context, userID string, threadID string, input types.ManageThreadVisibilityInput) (types.ManagedThreadVisibility, error)
	CreateThread(ctx context.Context, userID string, title string, auth types.AuthContext, once ...types.IdempotencyKey) (types.Thread, error)
	CreateThreadWithMessage(ctx context.Context, userID string, title string, auth types.AuthContext, body string, bodyContentType *string, once ...types.IdempotencyKey) (types.Thread, types.Message, error)
	PostMessage(ctx context.Context, userID string, threadID string, auth types.AuthContext, body string, bodyContentType *string, assets []types.NewAsset, once ...types.IdempotencyKey) (types.Message, error)
	GetThread(ctx context.Context, userID string, threadID string) (*types.ThreadWithMessages, error)
	GetThreadMessagesAfter(ctx context.Context, userID string, threadID string, after int64, limit int) (*types.ThreadMessagesPage, error)
	GetMessage(ctx context.Context, userID string, messageID string) (*types.Message, error)
	ListThreadsPage(ctx context.Context, userID string, params types.ThreadListParams) (types.ThreadPage, error)
	SearchThreadsPage(ctx context.Context, userID string, params types.SearchThreadParams) (types.SearchThreadPage, error)
	UpdateReaderState(ctx context.Context, userID string, threadID string, change types.ReaderStateChange) (types.ReaderState, error)
	MarkAllThreadsRead(ctx context.Context, userID string) error
}

// readerFixture is two people who share a team, and one person who doesn't.
type readerFixture struct {
	t        *testing.T
	ctx      context.Context
	repo     readerStateRepository
	team     types.Team
	owner    types.User
	mate     types.User
	stranger types.User
}

func eachReaderStateRepository(t *testing.T, test func(f *readerFixture)) {
	t.Helper()
	run := func(t *testing.T, ctx context.Context, repo readerStateRepository) {
		f := &readerFixture{t: t, ctx: ctx, repo: repo}
		var err error
		if f.owner, err = repo.BootstrapOwner(ctx, "owner@example.com", "Owner", "hash"); err != nil {
			t.Fatal(err)
		}
		if f.mate, err = repo.CreateUser(ctx, "mate@example.com", "Mate", nil); err != nil {
			t.Fatal(err)
		}
		if f.stranger, err = repo.CreateUser(ctx, "stranger@example.com", "Stranger", nil); err != nil {
			t.Fatal(err)
		}
		if f.team, err = repo.CreateTeam(ctx, "readers", "Readers"); err != nil {
			t.Fatal(err)
		}
		for _, user := range []types.User{f.owner, f.mate} {
			if _, err := repo.AddTeamMember(ctx, f.team.ID, user.ID); err != nil {
				t.Fatal(err)
			}
		}
		test(f)
	}
	t.Run("memory", func(t *testing.T) { run(t, t.Context(), &MemoryRepository{}) })
	t.Run("postgres", func(t *testing.T) {
		repository, ctx := openPostgresTestRepository(t)
		if err := repository.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		run(t, ctx, repository)
	})
}

func dashboardAuth(user types.User) types.AuthContext {
	return types.AuthContext{UserID: user.ID, SubjectType: types.AuthSubjectUserSession, ActorName: "Web dashboard"}
}

func agentAuth(user types.User) types.AuthContext {
	return types.AuthContext{UserID: user.ID, SubjectType: types.AuthSubjectAPIKey, ActorName: "agent"}
}

// thread creates an empty thread that the owner shares with the team.
func (f *readerFixture) thread(title string) string {
	f.t.Helper()
	thread, err := f.repo.CreateThread(f.ctx, f.owner.ID, title, dashboardAuth(f.owner))
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.repo.ManageThreadVisibility(f.ctx, f.owner.ID, thread.ID, types.ManageThreadVisibilityInput{AddTeams: []string{f.team.ID}}); err != nil {
		f.t.Fatal(err)
	}
	return thread.ID
}

func (f *readerFixture) post(threadID string, auth types.AuthContext) types.Message {
	f.t.Helper()
	message, err := f.repo.PostMessage(f.ctx, auth.UserID, threadID, auth, "a post about zebras", nil, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return message
}

func (f *readerFixture) update(user types.User, threadID string, change types.ReaderStateChange) types.ReaderState {
	f.t.Helper()
	state, err := f.repo.UpdateReaderState(f.ctx, user.ID, threadID, change)
	if err != nil {
		f.t.Fatal(err)
	}
	return state
}

// want checks a person's state everywhere it is returned.
func (f *readerFixture) want(user types.User, threadID string, want types.ReaderState) {
	f.t.Helper()
	thread, err := f.repo.GetThread(f.ctx, user.ID, threadID)
	if err != nil || thread == nil || thread.Reader == nil {
		f.t.Fatalf("thread=%v err=%v", thread, err)
	}
	if *thread.Reader != want {
		f.t.Fatalf("thread reader=%+v, want %+v", *thread.Reader, want)
	}
	filter := types.ThreadFilterAll
	if want.Archived {
		filter = types.ThreadFilterArchived
	}
	listed := f.list(user, filter)[threadID]
	if listed == nil || *listed != want {
		f.t.Fatalf("list reader=%+v, want %+v", listed, want)
	}
	page, err := f.repo.SearchThreadsPage(f.ctx, user.ID, types.SearchThreadParams{Query: thread.Title, Limit: 100})
	if err != nil {
		f.t.Fatal(err)
	}
	for _, result := range page.Threads {
		if result.ID == threadID {
			if result.Reader == nil || *result.Reader != want {
				f.t.Fatalf("search reader=%+v, want %+v", result.Reader, want)
			}
			return
		}
	}
	f.t.Fatalf("search did not find thread %s", threadID)
}

func (f *readerFixture) list(user types.User, filter string) map[string]*types.ReaderState {
	f.t.Helper()
	params := types.ThreadListParams{Limit: 100, Filter: filter}
	if filter == types.ThreadFilterTeam {
		params.TeamRef = f.team.Slug
	}
	page, err := f.repo.ListThreadsPage(f.ctx, user.ID, params)
	if err != nil {
		f.t.Fatal(err)
	}
	states := map[string]*types.ReaderState{}
	for _, thread := range page.Threads {
		states[thread.ID] = thread.Reader
	}
	return states
}

func pointer[T any](value T) *T { return &value }

func TestUnreadCountsAgentAndTeammatePostsButNotYourOwn(t *testing.T) {
	eachReaderStateRepository(t, func(f *readerFixture) {
		threadID := f.thread("Unread")
		f.want(f.owner, threadID, types.ReaderState{})

		raycast := agentAuth(f.owner)
		raycast.KeyPurpose = "raycast"
		f.post(threadID, dashboardAuth(f.owner))
		f.post(threadID, raycast)
		f.want(f.owner, threadID, types.ReaderState{})
		f.want(f.mate, threadID, types.ReaderState{UnreadCount: 2})

		// An agent posts with the person's own key and user ID.
		f.post(threadID, agentAuth(f.owner))
		f.want(f.owner, threadID, types.ReaderState{UnreadCount: 1})
		assistant := agentAuth(f.owner)
		assistant.SubjectType = types.AuthSubjectOAuth
		f.post(threadID, assistant)
		f.want(f.owner, threadID, types.ReaderState{UnreadCount: 2})
		f.post(threadID, dashboardAuth(f.mate))
		f.want(f.owner, threadID, types.ReaderState{UnreadCount: 3})
		f.want(f.mate, threadID, types.ReaderState{UnreadCount: 4})

		// Reading is personal, never goes backwards, and stops at the last message.
		if state := f.update(f.owner, threadID, types.ReaderStateChange{ReadThrough: pointer(int64(4))}); state != (types.ReaderState{UnreadCount: 1, LastReadPosition: 4}) {
			t.Fatalf("after reading through 4: %+v", state)
		}
		f.update(f.owner, threadID, types.ReaderStateChange{ReadThrough: pointer(int64(2))})
		f.want(f.owner, threadID, types.ReaderState{UnreadCount: 1, LastReadPosition: 4})
		f.update(f.owner, threadID, types.ReaderStateChange{ReadThrough: pointer(int64(900))})
		f.want(f.owner, threadID, types.ReaderState{LastReadPosition: 5})
		f.post(threadID, agentAuth(f.owner))
		f.want(f.owner, threadID, types.ReaderState{UnreadCount: 1, LastReadPosition: 5})
		f.want(f.mate, threadID, types.ReaderState{UnreadCount: 5})
	})
}

func TestArchivedThreadReturnsWithTheNextPost(t *testing.T) {
	eachReaderStateRepository(t, func(f *readerFixture) {
		archive := types.ReaderStateChange{Archived: pointer(true)}
		empty, busy := f.thread("Empty zebra thread"), f.thread("Busy zebra thread")
		f.post(busy, agentAuth(f.owner))

		for _, threadID := range []string{empty, busy} {
			if state := f.update(f.owner, threadID, archive); !state.Archived {
				t.Fatalf("not archived: %+v", state)
			}
			for _, filter := range []string{types.ThreadFilterAll, types.ThreadFilterPrivate, types.ThreadFilterShared, types.ThreadFilterTeam, types.ThreadFilterPublic} {
				if _, listed := f.list(f.owner, filter)[threadID]; listed {
					t.Fatalf("archived thread is in filter %s", filter)
				}
			}
			if _, listed := f.list(f.mate, types.ThreadFilterAll)[threadID]; !listed {
				t.Fatal("archiving hid the thread from a teammate")
			}
		}
		// want also checks that search and a direct read still find it.
		f.want(f.owner, busy, types.ReaderState{UnreadCount: 1, Archived: true})
		if archived := f.list(f.owner, types.ThreadFilterArchived); len(archived) != 2 {
			t.Fatalf("archived threads=%v", archived)
		}
		found, err := f.repo.SearchThreadsPage(f.ctx, f.owner.ID, types.SearchThreadParams{Query: "zebra", Limit: 10, Filter: types.ThreadFilterArchived})
		if err != nil || len(found.Threads) != 2 {
			t.Fatalf("archived search=%+v err=%v", found.Threads, err)
		}
		if found, err = f.repo.SearchThreadsPage(f.ctx, f.mate.ID, types.SearchThreadParams{Query: "zebra", Limit: 10, Filter: types.ThreadFilterArchived}); err != nil || len(found.Threads) != 0 {
			t.Fatalf("a teammate's archived search=%+v err=%v", found.Threads, err)
		}

		// Any new post brings the thread back, even the person's own.
		f.post(empty, dashboardAuth(f.owner))
		f.post(busy, agentAuth(f.mate))
		f.want(f.owner, empty, types.ReaderState{})
		f.want(f.owner, busy, types.ReaderState{UnreadCount: 2})
		if archived := f.list(f.owner, types.ThreadFilterArchived); len(archived) != 0 {
			t.Fatalf("still archived after a post: %v", archived)
		}

		f.update(f.owner, busy, archive)
		f.update(f.owner, busy, types.ReaderStateChange{Muted: pointer(true)})
		f.want(f.owner, busy, types.ReaderState{UnreadCount: 2, Archived: true, Muted: true})
		f.update(f.owner, busy, types.ReaderStateChange{Archived: pointer(false)})
		f.want(f.owner, busy, types.ReaderState{UnreadCount: 2, Muted: true})

		// The screen showed one post when a second one had already arrived.
		state := f.update(f.owner, busy, types.ReaderStateChange{Archived: pointer(true), ReadThrough: pointer(int64(1))})
		if state != (types.ReaderState{UnreadCount: 1, LastReadPosition: 1, Muted: true}) {
			t.Fatalf("archiving hid an unseen post: %+v", state)
		}
	})
}

func TestReaderStateNeedsAccessToTheThread(t *testing.T) {
	eachReaderStateRepository(t, func(f *readerFixture) {
		threadID := f.thread("Private to the team")
		f.post(threadID, agentAuth(f.owner))
		for _, id := range []string{threadID, "thr_missing"} {
			if _, err := f.repo.UpdateReaderState(f.ctx, f.stranger.ID, id, types.ReaderStateChange{Archived: pointer(true)}); err != types.ErrThreadNotFound {
				t.Fatalf("stranger updated %s: %v", id, err)
			}
		}
	})
}

func TestMarkAllThreadsReadIsPersonalAndKeepsLaterPostsUnread(t *testing.T) {
	eachReaderStateRepository(t, func(f *readerFixture) {
		opened, unopened, empty := f.thread("Opened"), f.thread("Unopened"), f.thread("Empty")
		for range 3 {
			f.post(opened, agentAuth(f.mate))
			f.post(unopened, agentAuth(f.mate))
		}
		f.update(f.owner, opened, types.ReaderStateChange{ReadThrough: pointer(int64(1)), Muted: pointer(true)})
		if err := f.repo.MarkAllThreadsRead(f.ctx, f.owner.ID); err != nil {
			t.Fatal(err)
		}
		f.want(f.owner, opened, types.ReaderState{LastReadPosition: 3, Muted: true})
		f.want(f.owner, unopened, types.ReaderState{LastReadPosition: 3})
		f.want(f.owner, empty, types.ReaderState{})
		f.want(f.mate, opened, types.ReaderState{UnreadCount: 3})
		f.post(unopened, agentAuth(f.mate))
		f.want(f.owner, unopened, types.ReaderState{UnreadCount: 1, LastReadPosition: 3})
	})
}

func TestMessagesRecordHowTheyWerePosted(t *testing.T) {
	eachReaderStateRepository(t, func(f *readerFixture) {
		raycast := agentAuth(f.owner)
		raycast.KeyPurpose = "raycast"
		assistant := agentAuth(f.owner)
		assistant.SubjectType = types.AuthSubjectOAuth
		connector := agentAuth(f.owner)
		connector.KeyPurpose = "claude"
		for want, auth := range map[types.PostedVia]types.AuthContext{
			types.PostedViaDashboard: dashboardAuth(f.owner),
			types.PostedViaRaycast:   raycast,
			types.PostedViaAssistant: assistant,
			types.PostedViaAPIKey:    connector,
		} {
			thread, first, err := f.repo.CreateThreadWithMessage(f.ctx, f.owner.ID, "Origin", auth, "first", nil)
			if err != nil {
				t.Fatal(err)
			}
			second := f.post(thread.ID, auth)
			for _, message := range []types.Message{first, second} {
				stored, err := f.repo.GetMessage(f.ctx, f.owner.ID, message.ID)
				if err != nil {
					t.Fatal(err)
				}
				if message.PostedVia != want || stored.PostedVia != want {
					t.Fatalf("posted via %q, stored %q, want %q", message.PostedVia, stored.PostedVia, want)
				}
			}
		}
	})
}

func TestMemoryThreadsFromBeforeUnreadTrackingAreRead(t *testing.T) {
	repo := &MemoryRepository{UnreadSince: map[string]string{"usr": isoMillis(time.Now().Add(time.Hour))}}
	user := types.User{ID: "usr"}
	thread, _, err := repo.CreateThreadWithMessage(t.Context(), user.ID, "Old", agentAuth(user), "old", nil)
	if err != nil {
		t.Fatal(err)
	}
	read, err := repo.GetThread(t.Context(), user.ID, thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	if *read.Reader != (types.ReaderState{LastReadPosition: 1}) {
		t.Fatalf("reader=%+v", *read.Reader)
	}
}

func TestReaderStateMigrationLeavesExistingThreadsRead(t *testing.T) {
	repository, ctx := openPostgresTestRepository(t)
	if err := migrateTestThrough(t, repository, ctx, "0026"); err != nil {
		t.Fatal(err)
	}
	owner, err := repository.BootstrapOwner(ctx, "before@example.com", "Before", "hash")
	if err != nil {
		t.Fatal(err)
	}
	// The statements of the API version that runs until the release.
	insertAsOldAPI := func(id string, position int) {
		t.Helper()
		if _, err := repository.pool.Exec(ctx, `
insert into messages (id, thread_id, position, author, body, created_by_user_id)
values ($1, 'thr_before', $2, 'agent', 'body', $3)`, id, position, owner.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repository.pool.Exec(ctx, `insert into threads (id, owner_user_id, title, created_by) values ('thr_before', $1, 'Before', 'agent')`, owner.ID); err != nil {
		t.Fatal(err)
	}
	insertAsOldAPI("msg_1", 1)
	insertAsOldAPI("msg_2", 2)
	if err := repository.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	reader := func() types.ReaderState {
		t.Helper()
		page, err := repository.ListThreadsPage(ctx, owner.ID, types.ThreadListParams{})
		if err != nil || len(page.Threads) != 1 {
			t.Fatalf("threads=%v err=%v", page.Threads, err)
		}
		return *page.Threads[0].Reader
	}
	if state := reader(); state != (types.ReaderState{LastReadPosition: 2}) {
		t.Fatalf("existing thread after the migration: %+v", state)
	}
	insertAsOldAPI("msg_3", 3)
	if state := reader(); state != (types.ReaderState{UnreadCount: 1, LastReadPosition: 2}) {
		t.Fatalf("after a post from the old API: %+v", state)
	}
	message, err := repository.GetMessage(ctx, owner.ID, "msg_1")
	if err != nil || message.PostedVia != "" {
		t.Fatalf("old message origin=%q err=%v", message.PostedVia, err)
	}
}

// Two open tabs report at the same moment. The furthest position wins.
func TestConcurrentReadPositionsKeepTheFurthest(t *testing.T) {
	repository, ctx := openPostgresTestRepository(t)
	if err := repository.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	owner, err := repository.BootstrapOwner(ctx, "tabs@example.com", "Tabs", "hash")
	if err != nil {
		t.Fatal(err)
	}
	thread, err := repository.CreateThread(ctx, owner.ID, "Tabs", dashboardAuth(owner))
	if err != nil {
		t.Fatal(err)
	}
	const posts = 12
	for range posts {
		if _, err := repository.PostMessage(ctx, owner.ID, thread.ID, agentAuth(owner), "post", nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	var group sync.WaitGroup
	for position := int64(1); position <= posts; position++ {
		group.Go(func() {
			if _, err := repository.UpdateReaderState(ctx, owner.ID, thread.ID, types.ReaderStateChange{ReadThrough: &position}); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	state, err := repository.UpdateReaderState(ctx, owner.ID, thread.ID, types.ReaderStateChange{ReadThrough: pointer(int64(0))})
	if err != nil || state != (types.ReaderState{LastReadPosition: posts}) {
		t.Fatalf("state=%+v err=%v", state, err)
	}
}
