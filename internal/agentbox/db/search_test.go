package db

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"agentbox/internal/agentbox/types"
	migrationfiles "agentbox/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (f *trashFixture) setUpdatedAt(threadID string, updatedAt time.Time) {
	f.t.Helper()
	switch repo := f.repo.(type) {
	case *Repository:
		_, err := repo.pool.Exec(f.ctx, `update threads set updated_at = $2 where id = $1`, threadID, updatedAt)
		f.must(err)
	case *MemoryRepository:
		for index := range repo.Threads {
			if repo.Threads[index].ID == threadID {
				repo.Threads[index].UpdatedAt = isoMillis(updatedAt)
			}
		}
	}
}

func TestSearchAndFilters(t *testing.T) {
	eachTrashRepository(t, func(f *trashFixture) {
		start := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
		minute := func(n int) string { return start.Add(time.Duration(n) * time.Minute).Format(time.RFC3339) }
		names := map[string]string{}
		for index, thread := range []struct {
			name      string
			user      types.User
			createdBy string
			title     string
			body      string
			shared    bool
		}{
			{"percent title", f.owner, "alpha", "Now 100% done", "", false},
			{"percent body", f.owner, "beta", "Progress", "It is 100% ready", true},
			{"no percent", f.owner, "alpha", "Now 1000 done", "100 percent", false},
			{"underscore title", f.owner, "alpha", "Rename a_b now", "", false},
			{"underscore body", f.owner, "beta", "Columns", "drop a_b first", false},
			{"no underscore", f.owner, "alpha", "Rename axb now", "a b and a-b", false},
			{"backslash title", f.owner, "alpha", `Look in C:\temp`, "", false},
			{"backslash body", f.owner, "beta", "Paths", `rm C:\temp\old`, false},
			{"no backslash", f.owner, "alpha", "Look in C:temp", "C:/temp", false},
			{"mixed case title", f.owner, "alpha", "OAuth Decision", "", false},
			{"mixed case body", f.owner, "Beta", "Notes", "the oauth DECISION", false},
			{"someone else's", f.stranger, "alpha", "Hidden walrus", "a private 100% a_b walrus", false},
		} {
			auth := agentAuth(thread.user)
			auth.ActorName = thread.createdBy
			created, err := f.repo.CreateThread(f.ctx, thread.user.ID, thread.title, auth)
			f.must(err)
			if thread.body != "" {
				_, err = f.repo.PostMessage(f.ctx, thread.user.ID, created.ID, auth, thread.body, nil, nil)
				f.must(err)
			}
			if thread.shared {
				_, err = f.repo.ManageThreadVisibility(f.ctx, thread.user.ID, created.ID, types.ManageThreadVisibilityInput{AddTeams: []string{f.team.ID}})
				f.must(err)
			}
			f.setUpdatedAt(created.ID, start.Add(time.Duration(index)*time.Minute))
			names[created.ID] = thread.name
		}
		for id, name := range names {
			if name == "mixed case body" {
				archived := true
				_, err := f.repo.UpdateReaderState(f.ctx, f.owner.ID, id, types.ReaderStateChange{Archived: &archived})
				f.must(err)
			}
		}

		for _, test := range []struct {
			name         string
			user         types.User
			query        string
			createdBy    string
			updatedAfter string
			filter       string
			want         []string
		}{
			{name: "percent", query: "100%", want: []string{"percent body", "percent title"}},
			{name: "percent alone", query: "%", want: []string{"percent body", "percent title"}},
			{name: "percent between words", query: "now%done", want: nil},
			{name: "underscore", query: "a_b", want: []string{"underscore body", "underscore title"}},
			{name: "backslash", query: `C:\temp`, want: []string{"backslash body", "backslash title"}},
			{name: "backslash at the end", query: `C:\`, want: []string{"backslash body", "backslash title"}},
			{name: "backslash before a wildcard", query: `\%`, want: nil},
			{name: "mixed case", query: "oAuth dEcision", want: []string{"mixed case body", "mixed case title"}},
			{name: "a phrase only in someone else's thread", query: "walrus", want: nil},
			{name: "the same phrase for its owner", user: f.stranger, query: "walrus", want: []string{"someone else's"}},
			{name: "a teammate sees only the shared match", user: f.mate, query: "100%", want: []string{"percent body"}},

			{name: "creator", createdBy: "beta", want: []string{"backslash body", "underscore body", "percent body"}},
			{name: "creator with a wildcard", createdBy: "b%", want: nil},
			{name: "updated after", updatedAfter: minute(7), want: []string{"mixed case title", "no backslash"}},
			{name: "updated after, in another time zone", updatedAfter: "2026-12-25T11:07:00+02:00", want: []string{"mixed case title", "no backslash"}},
			{name: "updated after, between two seconds", updatedAfter: "2026-12-25T09:08:59.999Z", want: []string{"mixed case title"}},
			{name: "creator and updated after", createdBy: "alpha", updatedAfter: minute(5), want: []string{"mixed case title", "no backslash", "backslash title"}},
			{name: "creator and shared", user: f.mate, createdBy: "beta", filter: types.ThreadFilterShared, want: []string{"percent body"}},
			{name: "creator of only hidden threads", user: f.mate, createdBy: "alpha", want: nil},
			{name: "creator of an archived thread", createdBy: "Beta", want: nil},
			{name: "creator and archived", createdBy: "Beta", filter: types.ThreadFilterArchived, want: []string{"mixed case body"}},

			{name: "query and creator", query: "100%", createdBy: "alpha", want: []string{"percent title"}},
			{name: "query and updated after", query: "a_b", updatedAfter: minute(3), want: []string{"underscore body"}},
			{name: "everything", query: "temp", createdBy: "alpha", updatedAfter: minute(5), filter: types.ThreadFilterPrivate, want: []string{"no backslash", "backslash title"}},
		} {
			f.t.Run(test.name, func(t *testing.T) {
				if test.user.ID == "" {
					test.user = f.owner
				}
				var got []string
				var cursor *types.ThreadPageCursor
				for page := 0; ; page++ {
					var ids []string
					var info types.ThreadPageInfo
					if test.query != "" {
						found, err := f.svc.SearchThreadsPage(f.ctx, f.auth(test.user), types.SearchThreadParams{Query: test.query, CreatedBy: &test.createdBy, UpdatedAfter: &test.updatedAfter, Filter: test.filter, Limit: 1, Cursor: cursor})
						if err != nil {
							t.Fatal(err)
						}
						for _, thread := range found.Threads {
							ids = append(ids, thread.ID)
						}
						info = found.Page
					} else {
						listed, err := f.svc.ListThreadsPage(f.ctx, f.auth(test.user), types.ThreadListParams{CreatedBy: &test.createdBy, UpdatedAfter: &test.updatedAfter, Filter: test.filter, Limit: 1, Cursor: cursor})
						if err != nil {
							t.Fatal(err)
						}
						for _, thread := range listed.Threads {
							ids = append(ids, thread.ID)
						}
						info = listed.Page
					}
					for _, id := range ids {
						got = append(got, names[id])
					}
					if !info.HasMore || page > len(names) {
						break
					}
					var err error
					if cursor, err = types.DecodeThreadPageCursor(*info.NextCursor); err != nil {
						t.Fatal(err)
					}
				}
				if !slices.Equal(got, test.want) {
					t.Fatalf("threads=%q, want %q", got, test.want)
				}
			})
		}

		for query, want := range map[string][]string{
			"100%":    {"someone else's", "percent body", "percent title"},
			"a_b":     {"someone else's", "underscore body", "underscore title"},
			`C:\temp`: {"backslash body", "backslash title"},
		} {
			page, err := f.repo.SearchOwnerContentThreadsPage(f.ctx, f.owner.ID, types.OwnerContentSearchParams{Query: query})
			f.must(err)
			var got []string
			for _, thread := range page.Threads {
				got = append(got, names[thread.ID])
			}
			if !slices.Equal(got, want) {
				f.t.Fatalf("owner content search %q=%q, want %q", query, got, want)
			}
		}

		badTime := "yesterday"
		_, err := f.svc.ListThreadsPage(f.ctx, f.auth(f.owner), types.ThreadListParams{UpdatedAfter: &badTime})
		f.refused(err, "INVALID_ARGUMENT")
	})
}

type sentQuery struct {
	sql  string
	args []any
}

// queryLog remembers what a repository sent, so that a test can explain it.
type queryLog struct{ queries []sentQuery }

func (l *queryLog) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	l.queries = append(l.queries, sentQuery{data.SQL, data.Args})
	return ctx
}

func (l *queryLog) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// The messages are there before the index is, as in a release.
func TestSearchUsesItsIndex(t *testing.T) {
	repository, ctx := openPostgresTestRepository(t)
	migrations, err := migrationfiles.Load()
	if err != nil {
		t.Fatal(err)
	}
	indexed := slices.IndexFunc(migrations, func(m migrationfiles.Migration) bool { return m.Name == "0030_thread_search_indexes.sql" })
	if err := repository.applyMigrations(ctx, migrations[:indexed]); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`insert into users (id, email, display_name) values ('usr_owner', 'owner@example.com', 'Owner')`,
		`insert into threads (id, owner_user_id, title, created_by)
		 select 'thr_' || n, 'usr_owner', 'Thread ' || n, 'agent' from generate_series(1, 500) n`,
		`insert into messages (id, thread_id, position, author, body)
		 select 'msg_' || t || '_' || p, 'thr_' || t, p, 'agent', (select string_agg(md5((t * p * w)::text), ' ') from generate_series(1, 20) w)
		 from generate_series(1, 500) t, generate_series(1, 10) p`,
		`update messages set body = 'the zebra crossing decision that we made on thursday about the new phone app' where id = 'msg_321_7'`,
		`analyze`,
	} {
		if _, err := repository.pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	// Nothing may be analyzed after this, because a release doesn't do it either.
	if err := repository.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	// Far too high a number here makes Postgres avoid an index for longer
	// phrases, but only with more messages than a test can add quickly.
	var messageRows, titleRows int
	if err := repository.pool.QueryRow(ctx, `
select (select reltuples::int from pg_class where oid = 'messages_body_trgm_idx'::regclass),
       (select reltuples::int from pg_class where oid = 'threads_title_trgm_idx'::regclass)
`).Scan(&messageRows, &titleRows); err != nil {
		t.Fatal(err)
	}
	if messageRows != 5000 || titleRows != 500 {
		t.Errorf("after migrating, Postgres expects %d messages and %d titles in the search indexes, want 5000 and 500", messageRows, titleRows)
	}
	log := &queryLog{}
	poolConfig := repository.pool.Config()
	poolConfig.ConnConfig.Tracer = log
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	traced := &Repository{pool: pool}

	for _, query := range []string{"zebra crossing", "the zebra crossing decision that we made on thursday about the new phone app"} {
		for name, search := range map[string]func() (string, error){
			"threads": func() (string, error) {
				page, err := traced.SearchThreadsPage(ctx, "usr_owner", types.SearchThreadParams{Query: query})
				if err != nil || len(page.Threads) != 1 {
					return "", err
				}
				return page.Threads[0].ID, nil
			},
			"owner content": func() (string, error) {
				page, err := traced.SearchOwnerContentThreadsPage(ctx, "usr_owner", types.OwnerContentSearchParams{Query: query})
				if err != nil || len(page.Threads) != 1 {
					return "", err
				}
				return page.Threads[0].ID, nil
			},
		} {
			t.Run(name+" "+query, func(t *testing.T) {
				log.queries = nil
				if found, err := search(); err != nil || found != "thr_321" {
					t.Fatalf("found=%q err=%v", found, err)
				}
				// The first statement opens the transaction, and its settings count.
				begin, sent := log.queries[0], log.queries[1]
				tx, err := repository.pool.BeginTx(ctx, pgx.TxOptions{BeginQuery: begin.sql})
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback(ctx)
				rows, err := tx.Query(ctx, "explain "+sent.sql, sent.args...)
				if err != nil {
					t.Fatal(err)
				}
				plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
				if err != nil {
					t.Fatal(err)
				}
				if text := strings.Join(plan, "\n"); !strings.Contains(text, "messages_body_trgm_idx") || strings.Contains(text, "Seq Scan on messages") {
					t.Fatalf("search reads every message:\n%s", text)
				}
			})
		}
	}
}
