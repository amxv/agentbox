package db

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"agentbox/internal/agentbox/assets"
	"agentbox/internal/agentbox/service"
	"agentbox/internal/agentbox/types"
)

// trashFixture runs the real service on either repository, because a missed
// access check anywhere below the service keeps a deleted thread readable.
type trashFixture struct {
	*readerFixture
	repo  service.Repository
	store *assets.FakeStore
	svc   *service.Service
}

func eachTrashRepository(t *testing.T, test func(f *trashFixture)) {
	t.Helper()
	eachReaderStateRepository(t, func(f *readerFixture) {
		repo := f.repo.(service.Repository)
		store := &assets.FakeStore{}
		test(&trashFixture{readerFixture: f, repo: repo, store: store, svc: service.New(repo, store)})
	})
}

func (f *trashFixture) auth(user types.User) types.AuthContext {
	return types.AuthContext{UserID: user.ID, SubjectType: types.AuthSubjectUserSession, SessionID: "session", ActorName: "Web dashboard", IsOwner: user.IsOwner}
}

func (f *trashFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *trashFixture) refused(err error, code string) {
	f.t.Helper()
	if coded, ok := types.CallerError(err); !ok || coded.Code != code {
		f.t.Fatalf("error=%v, want %s", err, code)
	}
}

// startUpload uploads a file without attaching it to a message.
func (f *trashFixture) startUpload(threadID string, name string, mimeType string, contents string) string {
	f.t.Helper()
	digest := sha256.Sum256([]byte(contents))
	uploads, err := f.svc.CreatePresignedUploads(f.ctx, dashboardAuth(f.owner), threadID, []types.UploadIntentFile{{FileName: name, MimeType: &mimeType, SizeBytes: int64(len(contents)), SHA256: hex.EncodeToString(digest[:])}})
	f.must(err)
	f.store.PutAssetBytes(uploads[0].StorageKey, []byte(contents), &mimeType)
	return uploads[0].UploadID
}

func (f *trashFixture) attach(threadID string, name string, mimeType string) types.Asset {
	f.t.Helper()
	message, err := f.svc.PostMessage(f.ctx, dashboardAuth(f.owner), service.PostMessageParams{
		ThreadID: threadID, Body: "a file about zebras", UploadedAssets: []types.UploadedAssetReference{{UploadID: f.startUpload(threadID, name, mimeType, "contents of "+name)}},
	})
	f.must(err)
	return message.Assets[0]
}

func (f *trashFixture) publish(threadID string) string {
	f.t.Helper()
	public := true
	state, err := f.svc.ManageThreadVisibility(f.ctx, f.auth(f.owner), threadID, "https://agentbox.example", types.ManageThreadVisibilityInput{Public: &public})
	f.must(err)
	return state.PublicLink.Token
}

// deletedDaysAgo moves a deletion into the past, along with everything that
// waits for a time.
func (f *trashFixture) deletedDaysAgo(threadID string, days int) {
	f.t.Helper()
	switch repo := f.repo.(type) {
	case *Repository:
		_, err := repo.pool.Exec(f.ctx, `update threads set deleted_at = now() - make_interval(days => $2) where id = $1`, threadID, days)
		f.must(err)
		_, err = repo.pool.Exec(f.ctx, `update upload_cleanup_objects set not_before = now() - interval '1 day'`)
		f.must(err)
	case *MemoryRepository:
		for index := range repo.Threads {
			if repo.Threads[index].ID == threadID {
				deletedAt := isoMillis(time.Now().AddDate(0, 0, -days))
				repo.Threads[index].DeletedAt = &deletedAt
			}
		}
		for index := range repo.UploadCleanup {
			repo.UploadCleanup[index].NotBefore = time.Now().AddDate(0, 0, -1)
		}
	}
}

// reactivatePublicLink undoes only the revocation, to show that a public link
// is also refused because its thread is deleted.
func (f *trashFixture) reactivatePublicLink(threadID string) {
	f.t.Helper()
	switch repo := f.repo.(type) {
	case *Repository:
		_, err := repo.pool.Exec(f.ctx, `update thread_public_links set revoked_at = null where thread_id = $1`, threadID)
		f.must(err)
	case *MemoryRepository:
		for index := range repo.ThreadPublicLinks {
			repo.ThreadPublicLinks[index].RevokedAt = nil
		}
	}
}

type accessPath struct {
	name string
	open func() error
	code string
}

func TestDeletedThreadIsClosedOnEveryPath(t *testing.T) {
	eachTrashRepository(t, func(f *trashFixture) {
		owner := f.auth(f.owner)
		created, err := f.svc.CreateThread(f.ctx, owner, "Zebra notes", "create-key")
		f.must(err)
		threadID := created.ID
		_, err = f.svc.ManageThreadVisibility(f.ctx, owner, threadID, "", types.ManageThreadVisibilityInput{AddTeams: []string{f.team.ID}})
		f.must(err)
		token := f.publish(threadID)
		picture := f.attach(threadID, "zebra.png", "image/png")
		text := f.attach(threadID, "zebra.txt", "text/plain")
		uploadID := f.startUpload(threadID, "later.txt", "text/plain", "later")
		keyed := service.PostMessageParams{ThreadID: threadID, Body: "once", IdempotencyKey: "post-key"}
		_, err = f.svc.PostMessage(f.ctx, owner, keyed)
		f.must(err)
		ownerContext, err := f.svc.ResolveOwnerWebContext(owner)
		f.must(err)

		contains := func(ids []string, err error) error {
			if err == nil && !slices.Contains(ids, threadID) {
				return types.ErrThreadNotFound
			}
			return err
		}
		list := func(user types.User, params types.ThreadListParams) func() error {
			return func() error {
				page, err := f.svc.ListThreadsPage(f.ctx, f.auth(user), params)
				ids := []string{}
				for _, thread := range page.Threads {
					ids = append(ids, thread.ID)
				}
				return contains(ids, err)
			}
		}
		search := func(user types.User, params types.SearchThreadParams) func() error {
			return func() error {
				page, err := f.svc.SearchThreadsPage(f.ctx, f.auth(user), params)
				ids := []string{}
				for _, thread := range page.Threads {
					ids = append(ids, thread.ID)
				}
				return contains(ids, err)
			}
		}
		ownerContent := func(page types.OwnerContentThreadPage, err error) error {
			ids := []string{}
			for _, thread := range page.Threads {
				ids = append(ids, thread.ID)
			}
			return contains(ids, err)
		}

		private := []accessPath{
			{"shared filter", list(f.mate, types.ThreadListParams{Filter: types.ThreadFilterShared}), "THREAD_NOT_FOUND"},
			{"creating it again with its key", func() error {
				_, err := f.svc.CreateThread(f.ctx, owner, "Zebra notes", "create-key")
				return err
			}, "THREAD_NOT_FOUND"},
			{"posting again with a key", func() error { _, err := f.svc.PostMessage(f.ctx, owner, keyed); return err }, "THREAD_NOT_FOUND"},
			{"unfinished upload", func() error {
				uploads, err := f.repo.GetPendingUploads(f.ctx, f.owner.ID, threadID, []string{uploadID}, dashboardAuth(f.owner))
				if err == nil && len(uploads) == 0 {
					return types.ErrThreadNotFound
				}
				return err
			}, "THREAD_NOT_FOUND"},
			{"deployment owner's list", func() error {
				return ownerContent(f.svc.ListOwnerContentThreadsPage(f.ctx, ownerContext, types.OwnerContentListParams{}))
			}, "THREAD_NOT_FOUND"},
			{"deployment owner's search", func() error {
				return ownerContent(f.svc.SearchOwnerContentThreadsPage(f.ctx, ownerContext, types.OwnerContentSearchParams{Query: "zebra"}))
			}, "THREAD_NOT_FOUND"},
			{"deployment owner's thread", func() error { _, err := f.svc.GetOwnerContentThread(f.ctx, ownerContext, threadID); return err }, "THREAD_NOT_FOUND"},
			{"deployment owner's download", func() error {
				_, err := f.svc.SignedOwnerContentAssetDownloadURL(f.ctx, ownerContext, picture.ID, 300)
				return err
			}, "ATTACHMENT_NOT_FOUND"},
			{"deployment owner's preview", func() error {
				_, err := f.svc.SignedOwnerContentAssetPreviewURL(f.ctx, ownerContext, picture.ID, 300)
				return err
			}, "ATTACHMENT_NOT_FOUND"},
		}
		for _, user := range []types.User{f.owner, f.mate} {
			auth := f.auth(user)
			muted := true
			for _, path := range []accessPath{
				{"list", list(user, types.ThreadListParams{}), "THREAD_NOT_FOUND"},
				{"team filter", list(user, types.ThreadListParams{Filter: types.ThreadFilterTeam, TeamRef: f.team.ID}), "THREAD_NOT_FOUND"},
				{"search by title", search(user, types.SearchThreadParams{Query: "zebra notes"}), "THREAD_NOT_FOUND"},
				{"search by message", search(user, types.SearchThreadParams{Query: "file about zebras"}), "THREAD_NOT_FOUND"},
				{"get and view", func() error { _, err := f.svc.GetThread(f.ctx, auth, threadID); return err }, "THREAD_NOT_FOUND"},
				{"new messages", func() error { _, err := f.svc.GetThreadMessagesAfter(f.ctx, auth, threadID, 0, 0); return err }, "THREAD_NOT_FOUND"},
				{"activity", func() error { _, err := f.svc.GetThreadActivity(f.ctx, auth, threadID); return err }, "THREAD_NOT_FOUND"},
				{"message", func() error { _, err := f.svc.GetMessage(f.ctx, auth, picture.MessageID); return err }, "MESSAGE_NOT_FOUND"},
				{"access", func() error {
					access, err := f.repo.ResolveThreadAccess(f.ctx, user.ID, threadID)
					if err == nil && access == nil {
						return types.ErrThreadNotFound
					}
					return err
				}, "THREAD_NOT_FOUND"},
				{"visibility", func() error { _, err := f.svc.GetThreadVisibility(f.ctx, auth, threadID); return err }, "THREAD_NOT_FOUND"},
				{"visibility with teams", func() error {
					_, err := f.svc.ManageThreadVisibility(f.ctx, auth, threadID, "", types.ManageThreadVisibilityInput{})
					return err
				}, "THREAD_NOT_FOUND"},
				{"sharing", func() error {
					_, err := f.svc.ManageThreadVisibility(f.ctx, auth, threadID, "", types.ManageThreadVisibilityInput{AddTeams: []string{f.team.ID}})
					return err
				}, "THREAD_NOT_FOUND"},
				{"display preference", func() error { _, err := f.repo.GetThreadDisplayPreference(f.ctx, user.ID, threadID); return err }, "THREAD_NOT_FOUND"},
				{"saving a display preference", func() error {
					return f.repo.SaveThreadDisplayPreference(f.ctx, user.ID, threadID, types.ThreadDisplayPreference{MessagePreferences: map[string]bool{}})
				}, "THREAD_NOT_FOUND"},
				{"reader state", func() error {
					_, err := f.svc.UpdateReaderState(f.ctx, auth, threadID, types.ReaderStateChange{Muted: &muted})
					return err
				}, "THREAD_NOT_FOUND"},
				{"posting", func() error {
					_, err := f.svc.PostMessage(f.ctx, auth, service.PostMessageParams{ThreadID: threadID, Body: "more"})
					return err
				}, "THREAD_NOT_FOUND"},
				{"posting a form", func() error {
					_, err := f.svc.PostMessageWithAsset(f.ctx, auth, service.PostMessageWithAssetParams{ThreadID: threadID, Body: "more"})
					return err
				}, "THREAD_NOT_FOUND"},
				{"a post that passed the first check before the deletion", func() error {
					_, err := f.repo.PostMessage(f.ctx, user.ID, threadID, auth, "more", nil, nil)
					return err
				}, "THREAD_NOT_FOUND"},
				{"starting an upload", func() error {
					_, err := f.svc.CreatePresignedUploads(f.ctx, auth, threadID, []types.UploadIntentFile{{FileName: "a", SizeBytes: 1, SHA256: strings.Repeat("a", 64)}})
					return err
				}, "THREAD_NOT_FOUND"},
				{"attachment", func() error {
					asset, err := f.svc.GetAsset(f.ctx, auth, picture.ID)
					if err == nil && asset == nil {
						return types.ErrThreadNotFound
					}
					return err
				}, "THREAD_NOT_FOUND"},
				{"attachment download", func() error { _, err := f.svc.SignedAssetDownloadURL(f.ctx, auth, picture.ID, 300); return err }, "ATTACHMENT_NOT_FOUND"},
				{"attachment preview", func() error { _, err := f.svc.SignedAssetPreviewURL(f.ctx, auth, picture.ID, 300); return err }, "ATTACHMENT_NOT_FOUND"},
				{"assistant's attachment read", func() error { _, err := f.svc.ReadAttachment(f.ctx, auth, text.ID, 0, 0); return err }, "ATTACHMENT_NOT_FOUND"},
				{"assistant's attachment download", func() error { _, err := f.svc.PrepareAttachmentDownload(f.ctx, auth, text.ID, 300); return err }, "ATTACHMENT_NOT_FOUND"},
			} {
				path.name = user.DisplayName + ": " + path.name
				private = append(private, path)
			}
		}
		byLink := []accessPath{
			{"public filter", list(f.owner, types.ThreadListParams{Filter: types.ThreadFilterPublic}), "THREAD_NOT_FOUND"},
			{"public page", func() error { _, err := f.svc.GetPublicThread(f.ctx, token); return err }, "PUBLIC_LINK_NOT_FOUND"},
			{"public file", func() error { _, err := f.svc.PublicAssetDownloadURL(f.ctx, token, picture.ID); return err }, "PUBLIC_ASSET_NOT_FOUND"},
			{"public preview", func() error { _, err := f.svc.PublicAssetPreviewURL(f.ctx, token, picture.ID); return err }, "PUBLIC_ASSET_NOT_FOUND"},
		}

		check := func(when string, open bool, paths []accessPath) {
			f.t.Helper()
			for _, path := range paths {
				err := path.open()
				if open {
					if err != nil {
						f.t.Errorf("%s: %s: %v", when, path.name, err)
					}
				} else if coded, ok := types.CallerError(err); !ok || coded.Code != path.code {
					f.t.Errorf("%s: %s: error=%v, want %s", when, path.name, err, path.code)
				}
			}
		}
		check("before", true, private)
		check("before", true, byLink)

		before, err := f.svc.GetThread(f.ctx, owner, threadID)
		f.must(err)
		f.must(f.svc.DeleteThread(f.ctx, owner, threadID))
		check("deleted", false, private)
		check("deleted", false, byLink)
		f.reactivatePublicLink(threadID)
		check("deleted with an active link", false, byLink)
		_, err = f.svc.RenameThread(f.ctx, owner, threadID, "Still here")
		f.refused(err, "THREAD_NOT_FOUND")
		f.refused(f.svc.DeleteThread(f.ctx, owner, threadID), "THREAD_NOT_FOUND")

		_, err = f.svc.RestoreThread(f.ctx, owner, threadID)
		f.must(err)
		after, err := f.svc.GetThread(f.ctx, owner, threadID)
		f.must(err)
		if len(after.Messages) != len(before.Messages) || after.UpdatedAt != before.UpdatedAt || after.DeletedAt != nil {
			f.t.Fatalf("restored thread=%+v with %d messages, want %+v with %d", after.Thread, len(after.Messages), before.Thread, len(before.Messages))
		}
		check("restored", true, private)
	})
}

func TestRestoringBringsBackSharesButNotThePublicLink(t *testing.T) {
	eachTrashRepository(t, func(f *trashFixture) {
		threadID := f.thread("Shared")
		f.post(threadID, dashboardAuth(f.owner))
		token := f.publish(threadID)

		f.refused(f.svc.DeleteThread(f.ctx, f.auth(f.mate), threadID), "PERMISSION_DENIED")
		f.refused(f.svc.DeleteThread(f.ctx, f.auth(f.stranger), threadID), "THREAD_NOT_FOUND")
		f.must(f.svc.DeleteThread(f.ctx, f.auth(f.owner), threadID))
		for _, user := range []types.User{f.mate, f.stranger} {
			_, err := f.svc.RestoreThread(f.ctx, f.auth(user), threadID)
			f.refused(err, "THREAD_NOT_FOUND")
		}

		restored, err := f.svc.RestoreThread(f.ctx, f.auth(f.owner), threadID)
		f.must(err)
		if restored.VisibilitySummary.Public || len(restored.VisibilitySummary.SharedTeams) != 1 || restored.Reader == nil {
			f.t.Fatalf("restored=%+v", restored)
		}
		thread, err := f.svc.GetThread(f.ctx, f.auth(f.mate), threadID)
		f.must(err)
		if len(thread.Messages) != 1 {
			f.t.Fatalf("teammate sees %d messages", len(thread.Messages))
		}
		_, err = f.svc.GetPublicThread(f.ctx, token)
		f.refused(err, "PUBLIC_LINK_NOT_FOUND")
		if again := f.publish(threadID); again == token {
			f.t.Fatal("publishing again reused the old link")
		}

		// Repeating a restore is harmless, but still only for the owner.
		_, err = f.svc.RestoreThread(f.ctx, f.auth(f.owner), threadID)
		f.must(err)
		_, err = f.svc.RestoreThread(f.ctx, f.auth(f.mate), threadID)
		f.refused(err, "PERMISSION_DENIED")
		_, err = f.svc.RestoreThread(f.ctx, f.auth(f.stranger), threadID)
		f.refused(err, "THREAD_NOT_FOUND")

		// After 30 days it is gone, whether or not it has been purged.
		f.must(f.repo.TrashThread(f.ctx, f.owner.ID, threadID))
		f.deletedDaysAgo(threadID, 29)
		if listed := f.list(f.owner, types.ThreadFilterTrash); listed[threadID] == nil {
			f.t.Fatal("a thread deleted 29 days ago is not in the trash")
		}
		f.deletedDaysAgo(threadID, 31)
		if listed := f.list(f.owner, types.ThreadFilterTrash); len(listed) != 0 {
			f.t.Fatalf("trash=%v", listed)
		}
		_, err = f.svc.RestoreThread(f.ctx, f.auth(f.owner), threadID)
		f.refused(err, "THREAD_NOT_FOUND")
	})
}

func TestRenamingKeepsAThreadInItsPlace(t *testing.T) {
	eachTrashRepository(t, func(f *trashFixture) {
		created, err := f.svc.CreateThread(f.ctx, f.auth(f.owner), "First", "rename-key")
		f.must(err)
		_, err = f.repo.ManageThreadVisibility(f.ctx, f.owner.ID, created.ID, types.ManageThreadVisibilityInput{AddTeams: []string{f.team.ID}})
		f.must(err)
		archived := true
		f.update(f.mate, created.ID, types.ReaderStateChange{Archived: &archived})

		renamed, err := f.svc.RenameThread(f.ctx, f.auth(f.owner), created.ID, "Second")
		f.must(err)
		if renamed.Title != "Second" || renamed.UpdatedAt != created.UpdatedAt || len(renamed.VisibilitySummary.SharedTeams) != 1 || renamed.Reader == nil {
			f.t.Fatalf("renamed=%+v, created=%+v", renamed, created)
		}
		if listed := f.list(f.mate, types.ThreadFilterArchived); listed[created.ID] == nil {
			f.t.Fatal("renaming brought the thread back to a teammate's list")
		}
		_, err = f.svc.RenameThread(f.ctx, f.auth(f.mate), created.ID, "Third")
		f.refused(err, "PERMISSION_DENIED")
		_, err = f.svc.RenameThread(f.ctx, f.auth(f.stranger), created.ID, "Third")
		f.refused(err, "THREAD_NOT_FOUND")
		for _, title := range []string{"", "a\x00b", strings.Repeat("é", 201)} {
			_, err = f.svc.RenameThread(f.ctx, f.auth(f.owner), created.ID, title)
			f.refused(err, "INVALID_ARGUMENT")
		}
		repeated, err := f.svc.CreateThread(f.ctx, f.auth(f.owner), "First", "rename-key")
		f.must(err)
		if repeated.ID != created.ID || repeated.Title != "Second" {
			f.t.Fatalf("repeated request returned %+v", repeated)
		}
	})
}

func TestTrashListsOnlyOwnThreadsNewestDeletionFirst(t *testing.T) {
	eachTrashRepository(t, func(f *trashFixture) {
		ids := []string{f.thread("one"), f.thread("two"), f.thread("three")}
		theirs, err := f.svc.CreateThread(f.ctx, f.auth(f.mate), "theirs")
		f.must(err)
		f.must(f.svc.DeleteThread(f.ctx, f.auth(f.mate), theirs.ID))
		archived := true
		f.update(f.owner, ids[0], types.ReaderStateChange{Archived: &archived})
		// Deletion order differs from creation order.
		for days, id := range []string{ids[1], ids[0], ids[2]} {
			f.must(f.svc.DeleteThread(f.ctx, f.auth(f.owner), id))
			f.deletedDaysAgo(id, days+1)
		}

		listed := []string{}
		params := types.ThreadListParams{Filter: types.ThreadFilterTrash, Limit: 1}
		for {
			page, err := f.svc.ListThreadsPage(f.ctx, f.auth(f.owner), params)
			f.must(err)
			for _, thread := range page.Threads {
				if thread.DeletedAt == nil {
					f.t.Fatalf("no deleted_at on %+v", thread)
				}
				listed = append(listed, thread.ID)
			}
			if !page.Page.HasMore {
				break
			}
			params.Cursor, err = types.DecodeThreadPageCursor(*page.Page.NextCursor)
			f.must(err)
		}
		if want := []string{ids[1], ids[0], ids[2]}; !slices.Equal(listed, want) {
			f.t.Fatalf("trash=%v, want %v", listed, want)
		}
		_, err = f.svc.SearchThreadsPage(f.ctx, f.auth(f.owner), types.SearchThreadParams{Query: "one", Filter: types.ThreadFilterTrash})
		f.refused(err, "INVALID_ARGUMENT")
		found, err := f.repo.SearchThreadsPage(f.ctx, f.owner.ID, types.SearchThreadParams{Query: "one", Filter: types.ThreadFilterTrash})
		if err != nil || len(found.Threads) != 0 {
			f.t.Fatalf("search in the trash=%v err=%v", found.Threads, err)
		}
	})
}

func TestExpiredTrashIsRemovedWithItsFiles(t *testing.T) {
	eachTrashRepository(t, func(f *trashFixture) {
		owner := f.auth(f.owner)
		kept := f.thread("Kept")
		keptFile := f.attach(kept, "kept.txt", "text/plain")
		recent := f.thread("Deleted yesterday")
		recentFile := f.attach(recent, "recent.txt", "text/plain")

		created, err := f.svc.CreateThread(f.ctx, owner, "Expired", "expired-key")
		f.must(err)
		expired := created.ID
		f.publish(expired)
		_, err = f.repo.ManageThreadVisibility(f.ctx, f.owner.ID, expired, types.ManageThreadVisibilityInput{AddTeams: []string{f.team.ID}})
		f.must(err)
		f.attach(expired, "attached.txt", "text/plain") // its key is already marked as cleaned
		_, err = f.svc.PostMessageWithAsset(f.ctx, owner, service.PostMessageWithAssetParams{ThreadID: expired, Body: "form", Bytes: []byte("form"), FileName: "form.txt", IdempotencyKey: "message-key"})
		f.must(err)
		f.startUpload(expired, "unfinished.txt", "text/plain", "unfinished")
		// An upload whose request died after its file was copied.
		stuck := f.startUpload(expired, "stuck.txt", "text/plain", "stuck")
		stuckKey := "agentbox/final/sha256/" + strings.Repeat("a", 64) + "/stuck.txt"
		_, err = f.repo.ClaimPendingUploadsForFinalization(f.ctx, f.owner.ID, expired, dashboardAuth(f.owner), "fin_stuck", []types.UploadFinalizationTarget{{UploadID: stuck, FinalStorageKey: stuckKey}})
		f.must(err)
		f.store.PutAssetBytes(stuckKey, []byte("stuck"), nil)

		for id, days := range map[string]int{recent: 1, expired: 31} {
			f.must(f.repo.TrashThread(f.ctx, f.owner.ID, id))
			f.deletedDaysAgo(id, days)
		}
		if count := len(f.store.Buckets["assets"]); count != 7 {
			f.t.Fatalf("%d files before the purge: %v", count, f.store.Buckets["assets"])
		}

		// Creating any thread is enough to purge. Its keys are free afterwards.
		_, err = f.svc.CreateThread(f.ctx, owner, "Any thread")
		f.must(err)
		again, err := f.svc.CreateThread(f.ctx, owner, "Something else", "expired-key")
		f.must(err)
		if again.ID == expired {
			f.t.Fatal("the key still names the removed thread")
		}
		left := []string{}
		for key := range f.store.Buckets["assets"] {
			left = append(left, key)
		}
		slices.Sort(left)
		want := []string{keptFile.StorageKey, recentFile.StorageKey}
		slices.Sort(want)
		if !slices.Equal(left, want) {
			f.t.Fatalf("files left=%v, want %v", left, want)
		}
		_, err = f.svc.RestoreThread(f.ctx, owner, recent)
		f.must(err)
		_, err = f.svc.RestoreThread(f.ctx, owner, expired)
		f.refused(err, "THREAD_NOT_FOUND")

		switch repo := f.repo.(type) {
		case *Repository:
			for table, query := range map[string]string{
				"threads":              `select count(*) from threads where id = $1`,
				"messages":             `select count(*) from messages where thread_id = $1`,
				"assets":               `select count(*) from assets where not exists (select 1 from messages m join threads t on t.id = m.thread_id where m.id = message_id and t.id <> $1)`,
				"pending_uploads":      `select count(*) from pending_uploads where thread_id = $1`,
				"thread_team_shares":   `select count(*) from thread_team_shares where thread_id = $1`,
				"thread_public_links":  `select count(*) from thread_public_links where thread_id = $1`,
				"files left to delete": `select count(*) from upload_cleanup_objects where cleaned_at is null and $1 <> ''`,
			} {
				var count int
				f.must(repo.pool.QueryRow(f.ctx, query, expired).Scan(&count))
				if count != 0 {
					f.t.Errorf("%s: %d rows left", table, count)
				}
			}
		case *MemoryRepository:
			if len(repo.Messages) != 2 || len(repo.Assets) != 2 || len(repo.Pending) != 2 || len(repo.ThreadPublicLinks) != 0 {
				f.t.Errorf("left: %d messages, %d assets, %d uploads, %d links", len(repo.Messages), len(repo.Assets), len(repo.Pending), len(repo.ThreadPublicLinks))
			}
		}
	})
}

func TestPurgedFilesStayQueuedUntilStorageDeletesThem(t *testing.T) {
	eachTrashRepository(t, func(f *trashFixture) {
		threadID := f.thread("Expired")
		file := f.attach(threadID, "a.txt", "text/plain")
		f.must(f.repo.TrashThread(f.ctx, f.owner.ID, threadID))
		f.deletedDaysAgo(threadID, 31)
		f.store.DeleteFailures = map[string]error{file.StorageKey: errors.New("storage outage")}
		f.thread("The outage does not stop new threads")
		_, err := f.svc.CleanupPendingUploads(f.ctx, 10)
		f.must(err)
		if _, stored := f.store.Buckets["assets"][file.StorageKey]; !stored {
			f.t.Fatal("the file is gone, so this test shows nothing")
		}
		f.store.DeleteFailures = nil
		_, err = f.svc.CleanupPendingUploads(f.ctx, 10)
		f.must(err)
		if len(f.store.Buckets["assets"]) != 0 {
			f.t.Fatalf("files left=%v", f.store.Buckets["assets"])
		}
	})
}
