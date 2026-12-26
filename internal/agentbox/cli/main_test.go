package cli

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestMain keeps the tests away from real accounts. A saved profile wins over
// AGENTBOX_BASE_URL, so without this a test that only sets the address of its
// test server would talk to the account saved on this computer.
func TestMain(m *testing.M) {
	os.Exit(runIsolated(m))
}

func runIsolated(m *testing.M) int {
	dir, err := os.MkdirTemp("", "agentbox-cli-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); strings.HasPrefix(name, "AGENTBOX_") {
			_ = os.Unsetenv(name)
		}
	}
	if err := os.Setenv("AGENTBOX_CONFIG_DIR", dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return m.Run()
}
