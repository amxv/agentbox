package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"agentbox/internal/agentbox/types"
)

const (
	renameUsage  = `Usage: agentbox rename <thread-id> <title> [--json]`
	archiveUsage = `Usage: agentbox archive <thread-id> [--undo] [--json]`
	deleteUsage  = `Usage: agentbox delete <thread-id> [--json]`
	restoreUsage = `Usage: agentbox restore <thread-id> [--json]`
)

func (r *Runner) runRename(args []string, profileName string) error {
	fs := newFlagSet("rename")
	jsonOut := fs.Bool("json", false, "print raw JSON")
	positionals, err := parseThreadAction(fs, args, 2, renameUsage)
	if err != nil {
		return err
	}
	var data struct {
		Thread types.Thread `json:"thread"`
	}
	if err := r.requestThreadAction(http.MethodPatch, positionals[0], "", map[string]any{"title": positionals[1]}, profileName, &data); err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(r.Stdout, data)
	}
	fmt.Fprintf(r.Stdout, "%s\t%s\n", data.Thread.ID, data.Thread.Title)
	return nil
}

func (r *Runner) runArchive(args []string, profileName string) error {
	fs := newFlagSet("archive")
	undo := fs.Bool("undo", false, "bring the thread back to your list")
	jsonOut := fs.Bool("json", false, "print raw JSON")
	positionals, err := parseThreadAction(fs, args, 1, archiveUsage)
	if err != nil {
		return err
	}
	var data struct {
		Reader types.ReaderState `json:"reader"`
	}
	if err := r.requestThreadAction(http.MethodPatch, positionals[0], "/reader-state", map[string]any{"archived": !*undo}, profileName, &data); err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(r.Stdout, data)
	}
	if *undo {
		fmt.Fprintf(r.Stdout, "%s is back in your list.\n", positionals[0])
		return nil
	}
	fmt.Fprintf(r.Stdout, "Archived %s. It comes back when someone posts in it, or with: agentbox archive %s --undo\n", positionals[0], positionals[0])
	return nil
}

func (r *Runner) runDelete(args []string, profileName string) error {
	fs := newFlagSet("delete")
	jsonOut := fs.Bool("json", false, "print raw JSON")
	positionals, err := parseThreadAction(fs, args, 1, deleteUsage)
	if err != nil {
		return err
	}
	var data struct {
		OK bool `json:"ok"`
	}
	if err := r.requestThreadAction(http.MethodDelete, positionals[0], "", nil, profileName, &data); err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(r.Stdout, data)
	}
	fmt.Fprintf(r.Stdout, "Deleted %s. You can restore it for %d days with: agentbox restore %s\n", positionals[0], types.TrashRetentionDays, positionals[0])
	return nil
}

func (r *Runner) runRestore(args []string, profileName string) error {
	fs := newFlagSet("restore")
	jsonOut := fs.Bool("json", false, "print raw JSON")
	positionals, err := parseThreadAction(fs, args, 1, restoreUsage)
	if err != nil {
		return err
	}
	var data struct {
		Thread types.Thread `json:"thread"`
	}
	if err := r.requestThreadAction(http.MethodPost, positionals[0], "/restore", nil, profileName, &data); err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(r.Stdout, data)
	}
	fmt.Fprintf(r.Stdout, "Restored %s\t%s\n", data.Thread.ID, data.Thread.Title)
	return nil
}

// parseThreadAction returns the arguments of a command whose first one is a
// thread ID.
func parseThreadAction(fs *flag.FlagSet, args []string, count int, usage string) ([]string, error) {
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	// Without an ID the path would name the list of threads.
	if fs.NArg() != count || strings.TrimSpace(fs.Arg(0)) == "" {
		return nil, errors.New(usage)
	}
	return append([]string{strings.TrimSpace(fs.Arg(0))}, fs.Args()[1:]...), nil
}

func (r *Runner) requestThreadAction(method string, threadID string, action string, payload any, profileName string, target any) error {
	path := "/api/threads/" + url.PathEscape(threadID) + action
	if payload == nil {
		return r.request(path, method, nil, nil, profileName, target)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return r.request(path, method, bytes.NewReader(body), map[string]string{"content-type": "application/json"}, profileName, target)
}
