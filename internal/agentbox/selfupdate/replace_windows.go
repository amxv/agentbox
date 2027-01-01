package selfupdate

import (
	"fmt"
	"os"
	"strings"
)

const replacedSuffix = ".old"

// replace moves the old file away first, because Windows renames a program that
// is running but doesn't overwrite it. RemoveLeftovers deletes the old file later.
func replace(next string, target string) error {
	old := next + replacedSuffix
	if err := os.Rename(target, old); err != nil {
		return err
	}
	if err := os.Rename(next, target); err != nil {
		if undo := os.Rename(old, target); undo != nil {
			return fmt.Errorf("%w. The previous version is at %s", err, old)
		}
		return err
	}
	return nil
}

func isReplaced(name string) bool { return strings.HasSuffix(name, replacedSuffix) }
