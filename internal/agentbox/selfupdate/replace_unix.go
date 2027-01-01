//go:build !windows

package selfupdate

import "os"

// replace is one step: every start of the command gets the old or the new file.
func replace(next string, target string) error {
	return os.Rename(next, target)
}

func isReplaced(string) bool { return false }
