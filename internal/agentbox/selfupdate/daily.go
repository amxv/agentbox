package selfupdate

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	// CheckCommand is the hidden command that looks for a release in the background.
	CheckCommand = "__check-for-release"
	// DisableVariable turns the daily check and its notice off.
	DisableVariable = "AGENTBOX_NO_UPDATE_CHECK"

	day          = 24 * time.Hour
	checkTimeout = 5 * time.Second
	stateFile    = "update-check.json"
)

// Daily remembers the last check in a small file of its own, beside the saved
// profiles. A command never waits for the network: it starts a separate process
// for the check, and a later command tells the user what that one found.
//
// Every error is silent, and when the file can't be written nothing is checked
// or told, because each command would do it again.
type Daily struct {
	Folder string
	now    func() time.Time
}

type dailyState struct {
	CheckedAt time.Time `json:"checked_at"`
	ToldAt    time.Time `json:"told_at"`
	Latest    string    `json:"latest,omitempty"`
}

// DailyDisabled reports whether the user turned the check off, or this is a CI
// job, where nobody would act on it.
func DailyDisabled() bool {
	return isSet(DisableVariable) || isSet("CI")
}

func isSet(variable string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(variable))) {
	case "", "0", "false":
		return false
	}
	return true
}

// Tell returns the newer version the user should hear about now, at most once a
// day, or "".
func (d Daily) Tell(current string) string {
	state := d.read()
	if !Newer(state.Latest, current) || !d.dayPassed(state.ToldAt) {
		return ""
	}
	state.ToldAt = d.time()
	if d.write(state) != nil {
		return ""
	}
	return state.Latest
}

// StartCheck starts today's check if it hasn't run yet. The attempt counts even
// if it fails, so an offline computer tries once a day too.
func (d Daily) StartCheck() {
	state := d.read()
	if !d.dayPassed(state.CheckedAt) {
		return
	}
	state.CheckedAt = d.time()
	if d.write(state) != nil {
		return
	}
	executable, err := os.Executable()
	if err != nil {
		return
	}
	// No input or output, so nothing waits for it and nothing of it is seen.
	command := exec.Command(executable, CheckCommand)
	command.Dir = d.Folder
	command.SysProcAttr = detached()
	if command.Start() == nil {
		_ = command.Process.Release()
	}
}

// Check looks for the latest release and remembers it.
func (d Daily) Check(releases Releases) {
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	latest, err := releases.Latest(ctx)
	if err != nil {
		return
	}
	state := d.read()
	state.Latest = latest
	_ = d.write(state)
}

func (d Daily) dayPassed(since time.Time) bool {
	elapsed := d.time().Sub(since)
	return elapsed >= day || elapsed < 0 // The clock was set back.
}

func (d Daily) time() time.Time {
	if d.now != nil {
		return d.now()
	}
	return time.Now().UTC()
}

func (d Daily) read() dailyState {
	var state dailyState
	content, err := os.ReadFile(filepath.Join(d.Folder, stateFile))
	if err != nil || json.Unmarshal(content, &state) != nil {
		return dailyState{}
	}
	return state
}

// write replaces the file in one step, because commands run side by side.
func (d Daily) write(state dailyState) error {
	content, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(d.Folder, 0o755); err != nil {
		return err
	}
	next, err := os.CreateTemp(d.Folder, stateFile+".*")
	if err != nil {
		return err
	}
	defer os.Remove(next.Name())
	_, err = next.Write(append(content, '\n'))
	if closeErr := next.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(next.Name(), filepath.Join(d.Folder, stateFile))
}
