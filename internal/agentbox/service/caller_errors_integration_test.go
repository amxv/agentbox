package service

import (
	"crypto/rand"
	"encoding/hex"
	"testing"

	"agentbox/internal/agentbox/assets"
	authpkg "agentbox/internal/agentbox/auth"
	"agentbox/internal/agentbox/types"
)

// These inputs pass every check in Go and are refused by PostgreSQL or by a
// repository, so they show that the caller still hears what was wrong.
func TestInputOnlyPostgresRefusesIsACallerError(t *testing.T) {
	repository, cleanup := openSmallPoolServiceTestRepository(t, 2)
	defer cleanup()
	ctx := t.Context()
	if err := repository.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	passwordHash, err := authpkg.HashPassword("caller-errors-password")
	if err != nil {
		t.Fatal(err)
	}
	owner, err := repository.BootstrapOwner(ctx, "caller-errors@example.invalid", "Owner", passwordHash)
	if err != nil {
		t.Fatal(err)
	}
	member, err := repository.CreateUser(ctx, "caller-errors-member@example.invalid", "Member", &passwordHash)
	if err != nil {
		t.Fatal(err)
	}
	auth := types.AuthContext{
		UserID: owner.ID, UserDisplayName: owner.DisplayName, SubjectType: types.AuthSubjectUserSession,
		SessionID: "sess_caller_errors", ActorID: "sess_caller_errors", ActorName: "Web dashboard", IsOwner: true,
	}
	svc := New(repository, &assets.FakeStore{})
	team, err := svc.CreateTeam(ctx, auth, "caller-errors", "Caller errors")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetUserDisabled(ctx, auth, member.ID, true); err != nil {
		t.Fatal(err)
	}
	// Random text, because PostgreSQL compresses repeated text enough to index it.
	random := make([]byte, 8192)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}

	for name, test := range map[string]struct {
		run  func() error
		code string
	}{
		"NUL in a search": {func() error {
			_, err := svc.SearchThreads(ctx, auth, types.SearchThreadParams{Query: "a\x00b"})
			return err
		}, "INVALID_ARGUMENT"},
		"broken UTF-8 in a search": {func() error {
			_, err := svc.SearchThreads(ctx, auth, types.SearchThreadParams{Query: "a\xffb"})
			return err
		}, "INVALID_ARGUMENT"},
		"NUL in a thread ID": {func() error {
			_, err := svc.GetThread(ctx, auth, "thr_\x00")
			return err
		}, "INVALID_ARGUMENT"},
		"NUL in an email": {func() error {
			_, _, err := svc.Login(ctx, "", "a\x00b", "password")
			return err
		}, "INVALID_ARGUMENT"},
		"key name too long to index": {func() error {
			_, err := svc.CreateAPIKey(ctx, auth, hex.EncodeToString(random))
			return err
		}, "INVALID_ARGUMENT"},
		"removing a disabled user from a team": {func() error {
			return svc.RemoveTeamMember(ctx, auth, team.ID, member.ID)
		}, "USER_DISABLED"},
	} {
		t.Run(name, func(t *testing.T) {
			err := test.run()
			coded, ok := types.CallerError(err)
			if !ok || coded.Code != test.code {
				t.Fatalf("caller error = %v %#v, from %v", ok, coded, err)
			}
		})
	}
}
