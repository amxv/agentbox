package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"testing"

	"agentbox/internal/agentbox/assets"
	"agentbox/internal/agentbox/db"
	"agentbox/internal/agentbox/types"
)

type idempotencyFixture struct {
	t      *testing.T
	repo   Repository
	store  *assets.FakeStore
	svc    *Service
	owner  types.AuthContext
	mate   types.AuthContext
	thread types.Thread
}

func newIdempotencyFixture(t *testing.T, repo Repository) *idempotencyFixture {
	t.Helper()
	store := &assets.FakeStore{}
	f := &idempotencyFixture{t: t, repo: repo, store: store, svc: New(repo, store)}
	person := func(user types.User, err error) types.AuthContext {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return types.AuthContext{UserID: user.ID, UserDisplayName: user.DisplayName, SubjectType: types.AuthSubjectAPIKey, ActorName: "agent", IsOwner: user.IsOwner}
	}
	f.owner = person(repo.BootstrapOwner(t.Context(), "idempotency-owner@example.invalid", "Owner", "hash"))
	f.mate = person(repo.CreateUser(t.Context(), "idempotency-mate@example.invalid", "Mate", nil))
	var err error
	if f.thread, err = f.svc.CreateThread(t.Context(), f.owner, "Findings"); err != nil {
		t.Fatal(err)
	}
	return f
}

func openIdempotencyPostgres(t *testing.T) *idempotencyFixture {
	t.Helper()
	repository, cleanup := openSmallPoolServiceTestRepository(t, 20)
	t.Cleanup(cleanup)
	if err := repository.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return newIdempotencyFixture(t, repository)
}

func (f *idempotencyFixture) messages(threadID string) []types.Message {
	f.t.Helper()
	thread, err := f.repo.GetThread(f.t.Context(), f.owner.UserID, threadID)
	if err != nil || thread == nil {
		f.t.Fatalf("thread=%v err=%v", thread, err)
	}
	return thread.Messages
}

// objects lists the stored files. Uploads that wait to be attached don't count.
func (f *idempotencyFixture) objects() []string {
	keys := []string{}
	for key := range f.store.Buckets["assets"] {
		if !strings.Contains(key, "/staging/") {
			keys = append(keys, key)
		}
	}
	return keys
}

func (f *idempotencyFixture) upload(contents string) []types.UploadedAssetReference {
	f.t.Helper()
	digest := sha256.Sum256([]byte(contents))
	mimeType := "text/plain"
	uploads, err := f.svc.CreatePresignedUploads(f.t.Context(), f.owner, f.thread.ID, []types.UploadIntentFile{{FileName: "a.txt", MimeType: &mimeType, SizeBytes: int64(len(contents)), SHA256: hex.EncodeToString(digest[:])}})
	if err != nil {
		f.t.Fatal(err)
	}
	f.store.PutAssetObjectWithSHA(uploads[0].StorageKey, int64(len(contents)), &mimeType, hex.EncodeToString(digest[:]))
	return []types.UploadedAssetReference{{UploadID: uploads[0].UploadID}}
}

// atOnce runs the same call 20 times together.
func atOnce(call func() (string, error)) (ids map[string]int, failures []error) {
	const callers = 20
	ids = map[string]int{}
	start := make(chan struct{})
	var mutex sync.Mutex
	var group sync.WaitGroup
	for range callers {
		group.Go(func() {
			<-start
			id, err := call()
			mutex.Lock()
			defer mutex.Unlock()
			if err != nil {
				failures = append(failures, err)
				return
			}
			ids[id]++
		})
	}
	close(start)
	group.Wait()
	return ids, failures
}

func TestSimultaneousRepeatsWriteOnce(t *testing.T) {
	post := func(f *idempotencyFixture, params PostMessageParams) func() (string, error) {
		params.ThreadID, params.Body = f.thread.ID, "Result"
		return func() (string, error) {
			message, err := f.svc.PostMessage(context.Background(), f.owner, params)
			return message.ID, err
		}
	}
	form := func(f *idempotencyFixture, key string) func() (string, error) {
		return func() (string, error) {
			message, err := f.svc.PostMessageWithAsset(context.Background(), f.owner, PostMessageWithAssetParams{ThreadID: f.thread.ID, Body: "Result", Bytes: []byte("log"), FileName: "log.txt", IdempotencyKey: key})
			if err == nil && len(message.Assets) != 1 {
				err = errors.New("the message came back without its file")
			}
			return message.ID, err
		}
	}
	for name, test := range map[string]struct {
		call     func(f *idempotencyFixture) func() (string, error)
		messages int
		objects  int
	}{
		"no key":       {func(f *idempotencyFixture) func() (string, error) { return post(f, PostMessageParams{}) }, 20, 0},
		"no key, file": {func(f *idempotencyFixture) func() (string, error) { return form(f, "") }, 20, 20},
		"text": {func(f *idempotencyFixture) func() (string, error) {
			return post(f, PostMessageParams{IdempotencyKey: "k"})
		}, 1, 0},
		"uploaded file": {func(f *idempotencyFixture) func() (string, error) { return form(f, "k") }, 1, 1},
		"linked file": {func(f *idempotencyFixture) func() (string, error) {
			return post(f, PostMessageParams{IdempotencyKey: "k", File: &assets.ChatGPTFileInput{DownloadURL: "https://files.example/1", FileID: "file_1"}})
		}, 1, 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := openIdempotencyPostgres(t)
			ids, failures := atOnce(test.call(f))
			if len(failures) != 0 || len(ids) != test.messages {
				t.Fatalf("messages=%v failures=%v", ids, failures)
			}
			messages := f.messages(f.thread.ID)
			if len(messages) != test.messages || len(f.objects()) != test.objects {
				t.Fatalf("stored %d messages and objects %v", len(messages), f.objects())
			}
			for _, message := range messages {
				for _, asset := range message.Assets {
					if _, ok := f.store.Buckets["assets"][asset.StorageKey]; !ok {
						t.Fatalf("the object of %s was deleted", asset.StorageKey)
					}
				}
			}
		})
	}

	t.Run("signed upload", func(t *testing.T) {
		f := openIdempotencyPostgres(t)
		call := post(f, PostMessageParams{IdempotencyKey: "k", UploadedAssets: f.upload("log")})
		ids, failures := atOnce(call)
		for _, err := range failures {
			// The first request is still attaching the file. Retrying is safe.
			if !hasCodedError(err, "UPLOAD_FINALIZING") {
				t.Fatalf("unexpected failure: %v", err)
			}
		}
		again, err := call()
		if err != nil || len(ids) != 1 || ids[again] == 0 {
			t.Fatalf("ids=%v again=%s err=%v", ids, again, err)
		}
		if messages := f.messages(f.thread.ID); len(messages) != 1 || len(messages[0].Assets) != 1 || len(f.objects()) != 1 || f.objects()[0] != messages[0].Assets[0].StorageKey {
			t.Fatalf("messages=%#v objects=%v", messages, f.objects())
		}
	})

	t.Run("thread", func(t *testing.T) {
		f := openIdempotencyPostgres(t)
		empty, failures := atOnce(func() (string, error) {
			thread, err := f.svc.CreateThread(context.Background(), f.owner, "New", "empty")
			return thread.ID, err
		})
		if len(failures) != 0 || len(empty) != 1 {
			t.Fatalf("threads=%v failures=%v", empty, failures)
		}
		started, failures := atOnce(func() (string, error) {
			thread, message, err := f.svc.CreateThreadWithMessage(context.Background(), f.owner, "New", "First", nil, "started")
			return thread.ID + " " + message.ID, err
		})
		if len(failures) != 0 || len(started) != 1 {
			t.Fatalf("threads=%v failures=%v", started, failures)
		}
		if threads, err := f.svc.ListThreads(t.Context(), f.owner, 100); err != nil || len(threads) != 3 {
			t.Fatalf("threads=%d err=%v", len(threads), err)
		}
	})

	t.Run("one key for two threads", func(t *testing.T) {
		f := openIdempotencyPostgres(t)
		second, err := f.svc.CreateThread(t.Context(), f.owner, "Second")
		if err != nil {
			t.Fatal(err)
		}
		var mutex sync.Mutex
		turn := 0
		ids, failures := atOnce(func() (string, error) {
			mutex.Lock()
			turn++
			threadID := []string{f.thread.ID, second.ID}[turn%2]
			mutex.Unlock()
			message, err := f.svc.PostMessage(context.Background(), f.owner, PostMessageParams{ThreadID: threadID, Body: "Result", IdempotencyKey: "k"})
			return message.ID, err
		})
		if len(ids) != 1 || len(failures) != 10 || !hasCodedError(failures[0], "IDEMPOTENCY_KEY_REUSED") || len(f.messages(f.thread.ID))+len(f.messages(second.ID)) != 1 {
			t.Fatalf("ids=%v failures=%v", ids, failures)
		}
	})
}

func TestRepeatedRequestsReturnTheFirstResult(t *testing.T) {
	run := func(t *testing.T, f *idempotencyFixture, rename func(threadID string) (title string)) {
		ctx := t.Context()
		plain, automatic := "text/plain", "auto"
		must := func(message types.Message, err error) types.Message {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
			return message
		}
		refused := func(code string, err error) {
			t.Helper()
			if !hasCodedError(err, code) {
				t.Fatalf("err=%v, want %s", err, code)
			}
		}
		text := PostMessageParams{ThreadID: f.thread.ID, Body: "Result", IdempotencyKey: "post"}
		first := must(f.svc.PostMessage(ctx, f.owner, text))
		must(f.svc.PostMessage(ctx, f.owner, PostMessageParams{ThreadID: f.thread.ID, Body: "Later"}))

		repeat := text
		repeat.BodyContentType, repeat.IdempotencyKey = &automatic, " post "
		if again := must(f.svc.PostMessage(ctx, f.owner, repeat)); again.ID != first.ID || again.Position != 1 || again.Body != "Result" || again.CreatedAt != first.CreatedAt || again.Assets == nil {
			t.Fatalf("repeat=%#v first=%#v", again, first)
		}
		// Another agent of the same person uses the same keys.
		otherAgent := f.owner
		otherAgent.SubjectType, otherAgent.ActorName = types.AuthSubjectUserSession, "Web dashboard"
		if again := must(f.svc.PostMessage(ctx, otherAgent, text)); again.ID != first.ID {
			t.Fatal("a second agent of the same person posted again")
		}

		// The same key with anything else changed.
		second, err := f.svc.CreateThread(ctx, f.owner, "Second")
		if err != nil {
			t.Fatal(err)
		}
		for _, change := range []func(*PostMessageParams){
			func(p *PostMessageParams) { p.Body = "Other" },
			func(p *PostMessageParams) { p.ThreadID = second.ID },
			func(p *PostMessageParams) { p.BodyContentType = &plain },
			func(p *PostMessageParams) {
				p.File = &assets.ChatGPTFileInput{DownloadURL: "https://files.example/1", FileID: "file_1"}
			},
			func(p *PostMessageParams) { p.UploadedAssets = f.upload("log") },
		} {
			changed := text
			change(&changed)
			_, err := f.svc.PostMessage(ctx, f.owner, changed)
			refused("IDEMPOTENCY_KEY_REUSED", err)
		}
		if objects := f.objects(); len(objects) != 0 {
			t.Fatalf("a refused request stored files: %v", objects)
		}

		// A link that was signed again is the same file, and another file is not.
		linked := PostMessageParams{ThreadID: f.thread.ID, IdempotencyKey: "link", File: &assets.ChatGPTFileInput{DownloadURL: "https://files.example/1?sig=a", FileID: "file_1"}}
		withLink := must(f.svc.PostMessage(ctx, f.owner, linked))
		linked.File = &assets.ChatGPTFileInput{DownloadURL: "https://files.example/1?sig=b", FileID: "file_1"}
		if again := must(f.svc.PostMessage(ctx, f.owner, linked)); again.ID != withLink.ID || len(again.Assets) != 1 {
			t.Fatalf("repeated link=%#v", again)
		}
		linked.File = &assets.ChatGPTFileInput{DownloadURL: "https://files.example/2?sig=b", FileID: "file_2"}
		_, err = f.svc.PostMessage(ctx, f.owner, linked)
		refused("IDEMPOTENCY_KEY_REUSED", err)

		// Uploads can be attached only once, but the request can be repeated.
		uploaded := PostMessageParams{ThreadID: f.thread.ID, IdempotencyKey: "upload", UploadedAssets: f.upload("log")}
		withUpload := must(f.svc.PostMessage(ctx, f.owner, uploaded))
		if again := must(f.svc.PostMessage(ctx, f.owner, uploaded)); again.ID != withUpload.ID || len(again.Assets) != 1 {
			t.Fatalf("repeated upload=%#v", again)
		}
		uploaded.IdempotencyKey = ""
		_, err = f.svc.PostMessage(ctx, f.owner, uploaded)
		refused("UPLOAD_UNAVAILABLE", err)

		form := PostMessageWithAssetParams{ThreadID: f.thread.ID, Bytes: []byte("one"), FileName: "a.txt", IdempotencyKey: "form"}
		withForm := must(f.svc.PostMessageWithAsset(ctx, f.owner, form))
		if again := must(f.svc.PostMessageWithAsset(ctx, f.owner, form)); again.ID != withForm.ID {
			t.Fatal("a repeated form posted again")
		}
		form.Bytes = []byte("two")
		_, err = f.svc.PostMessageWithAsset(ctx, f.owner, form)
		refused("IDEMPOTENCY_KEY_REUSED", err)
		if objects := f.objects(); len(objects) != 3 {
			t.Fatalf("objects=%v, want one for each of three posts", objects)
		}

		// Threads. A rename in between doesn't matter, and the keys are not
		// shared with messages.
		thread, message, err := f.svc.CreateThreadWithMessage(ctx, f.owner, "Plan", "First", nil, "post")
		if err != nil {
			t.Fatal(err)
		}
		must(f.svc.PostMessage(ctx, f.owner, PostMessageParams{ThreadID: thread.ID, Body: "Second"}))
		title := rename(thread.ID)
		againThread, againMessage, err := f.svc.CreateThreadWithMessage(ctx, f.owner, "Plan", "First", nil, "post")
		if err != nil || againThread.ID != thread.ID || againThread.Title != title || againMessage.ID != message.ID || againThread.Reader != nil {
			t.Fatalf("repeated thread=%#v message=%#v err=%v", againThread, againMessage, err)
		}
		_, _, err = f.svc.CreateThreadWithMessage(ctx, f.owner, "Other", "First", nil, "post")
		refused("IDEMPOTENCY_KEY_REUSED", err)
		_, _, err = f.svc.CreateThreadWithMessage(ctx, f.owner, "Plan", "", nil, "post")
		refused("IDEMPOTENCY_KEY_REUSED", err)
		_, err = f.svc.CreateThread(ctx, f.owner, "Plan", "post")
		refused("IDEMPOTENCY_KEY_REUSED", err)

		// Another person's key is their own, and a repeat needs access.
		team, err := f.repo.CreateTeam(ctx, "idempotency", "Idempotency", f.owner.UserID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.repo.AddTeamMember(ctx, team.ID, f.mate.UserID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.repo.ManageThreadVisibility(ctx, f.owner.UserID, f.thread.ID, types.ManageThreadVisibilityInput{AddTeams: []string{team.ID}}); err != nil {
			t.Fatal(err)
		}
		if theirs := must(f.svc.PostMessage(ctx, f.mate, text)); theirs.ID == first.ID {
			t.Fatal("a teammate got someone else's message for their own key")
		}
		if _, err := f.repo.ManageThreadVisibility(ctx, f.owner.UserID, f.thread.ID, types.ManageThreadVisibilityInput{RemoveTeams: []string{team.ID}}); err != nil {
			t.Fatal(err)
		}
		_, err = f.svc.PostMessage(ctx, f.mate, text)
		refused("THREAD_NOT_FOUND", err)

		// Without a key, or with a blank one, nothing is a repeat.
		before := len(f.messages(second.ID))
		for _, key := range []string{"", "", " "} {
			must(f.svc.PostMessage(ctx, f.owner, PostMessageParams{ThreadID: second.ID, Body: "Same", IdempotencyKey: key}))
		}
		if after := len(f.messages(second.ID)); after != before+3 {
			t.Fatalf("posted %d messages, want 3", after-before)
		}
		text.IdempotencyKey = strings.Repeat("é", 200)
		must(f.svc.PostMessage(ctx, f.owner, text))
		text.IdempotencyKey += "é"
		_, err = f.svc.PostMessage(ctx, f.owner, text)
		refused("INVALID_ARGUMENT", err)
	}

	t.Run("memory", func(t *testing.T) {
		repo := &db.MemoryRepository{}
		run(t, newIdempotencyFixture(t, repo), func(threadID string) string {
			for index := range repo.Threads {
				if repo.Threads[index].ID == threadID {
					repo.Threads[index].Title = "Renamed"
				}
			}
			return "Renamed"
		})
	})
	t.Run("postgres", func(t *testing.T) {
		run(t, openIdempotencyPostgres(t), func(string) string { return "Plan" })
	})
}

// lostReplyRepository writes the message and then reports an error, as a
// connection that drops during a commit does.
type lostReplyRepository struct{ *db.MemoryRepository }

func (r *lostReplyRepository) PostMessage(ctx context.Context, userID string, threadID string, auth types.AuthContext, body string, bodyContentType *string, files []types.NewAsset, once ...types.IdempotencyKey) (types.Message, error) {
	if _, err := r.MemoryRepository.PostMessage(ctx, userID, threadID, auth, body, bodyContentType, files, once...); err != nil {
		return types.Message{}, err
	}
	return types.Message{}, errors.New("connection reset")
}

func TestPostWithALostReplyKeepsItsFile(t *testing.T) {
	f := newIdempotencyFixture(t, &lostReplyRepository{&db.MemoryRepository{}})
	message, err := f.svc.PostMessageWithAsset(t.Context(), f.owner, PostMessageWithAssetParams{ThreadID: f.thread.ID, Bytes: []byte("log"), FileName: "log.txt", IdempotencyKey: "k"})
	if err != nil || len(message.Assets) != 1 || len(f.objects()) != 1 || f.objects()[0] != message.Assets[0].StorageKey {
		t.Fatalf("message=%#v objects=%v err=%v", message, f.objects(), err)
	}
}
