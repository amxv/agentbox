package db

import (
	"fmt"
	"slices"
	"testing"

	"agentbox/internal/agentbox/types"
)

func TestThreadMessagesAfterAPosition(t *testing.T) {
	eachReaderStateRepository(t, func(f *readerFixture) {
		auth := agentAuth(f.owner)
		thread, first, err := f.repo.CreateThreadWithMessage(f.ctx, f.owner.ID, "Fourteen posts", auth, "post 1", nil)
		if err != nil {
			t.Fatal(err)
		}
		if first.Position != 1 {
			t.Fatalf("first position = %d", first.Position)
		}
		for i := int64(2); i <= 14; i++ {
			var files []types.NewAsset
			if i == 12 || i == 13 {
				for _, name := range []string{"a", "b"} {
					files = append(files, types.NewAsset{StorageKey: fmt.Sprintf("%s/%d-%s", thread.ID, i, name), FileName: fmt.Sprintf("%d-%s.txt", i, name), SizeBytes: 1})
				}
			}
			message, err := f.repo.PostMessage(f.ctx, f.owner.ID, thread.ID, auth, fmt.Sprintf("post %d", i), nil, files)
			if err != nil {
				t.Fatal(err)
			}
			if message.Position != i {
				t.Fatalf("post %d returned position %d", i, message.Position)
			}
			single, err := f.repo.GetMessage(f.ctx, f.owner.ID, message.ID)
			if err != nil || single == nil || single.Position != i {
				t.Fatalf("message %d read alone = %#v err=%v", i, single, err)
			}
		}

		read := func(after int64, limit int) *types.ThreadMessagesPage {
			t.Helper()
			page, err := f.repo.GetThreadMessagesAfter(f.ctx, f.owner.ID, thread.ID, after, limit)
			if err != nil || page == nil {
				t.Fatalf("after %d: page=%v err=%v", after, page, err)
			}
			for _, message := range page.Thread.Messages {
				if message.Body != fmt.Sprintf("post %d", message.Position) {
					t.Fatalf("after %d: position %d holds %q", after, message.Position, message.Body)
				}
			}
			return page
		}
		positions := func(messages []types.Message) []int64 {
			found := []int64{}
			for _, message := range messages {
				found = append(found, message.Position)
			}
			return found
		}
		check := func(after int64, limit int, want []int64, more bool, next int64) *types.ThreadMessagesPage {
			t.Helper()
			page := read(after, limit)
			if got := positions(page.Thread.Messages); !slices.Equal(got, want) || page.HasMore != more || page.NextAfter != next {
				t.Fatalf("after %d limit %d = %v more=%v next=%d, want %v %v %d", after, limit, got, page.HasMore, page.NextAfter, want, more, next)
			}
			return page
		}

		page := check(12, 50, []int64{13, 14}, false, 14)
		if page.Thread.ID != thread.ID || page.Thread.Title != "Fourteen posts" || page.Thread.Visibility.OwnerUserID != f.owner.ID || page.Thread.Reader == nil {
			t.Fatalf("page does not describe its thread: %#v", page.Thread)
		}
		if files := page.Thread.Messages[0].Assets; len(files) != 2 || files[0].FileName != "13-a.txt" || files[1].FileName != "13-b.txt" {
			t.Fatalf("attachments of post 13 = %#v", files)
		}
		if files := page.Thread.Messages[1].Assets; files == nil || len(files) != 0 {
			t.Fatalf("attachments of post 14 = %#v", files)
		}
		check(12, 2, []int64{13, 14}, false, 14)
		check(12, 1, []int64{13}, true, 13)
		if empty := check(14, 50, []int64{}, false, 14); empty.Thread.Messages == nil {
			t.Fatal("an empty page must be an empty list")
		}
		check(99, 50, []int64{}, false, 99)

		seen, after := []int64{}, int64(0)
		for more := true; more; {
			page := read(after, 1)
			seen = append(seen, positions(page.Thread.Messages)...)
			after, more = page.NextAfter, page.HasMore
		}
		whole, err := f.repo.GetThread(f.ctx, f.owner.ID, thread.ID)
		if err != nil {
			t.Fatal(err)
		}
		if all := positions(whole.Messages); len(all) != 14 || !slices.Equal(seen, all) {
			t.Fatalf("paged %v, whole thread %v", seen, all)
		}

		if page, err := f.repo.GetThreadMessagesAfter(f.ctx, f.stranger.ID, thread.ID, 0, 50); err != nil || page != nil {
			t.Fatalf("a stranger read page=%#v err=%v", page, err)
		}
	})
}
