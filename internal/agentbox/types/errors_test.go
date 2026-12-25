package types

import "testing"

func TestFileTooLargeMessageUsesAReadableUnit(t *testing.T) {
	for limit, want := range map[int64]string{
		26214400: "File is too large. The limit is 25 MB.",
		1572864:  "File is too large. The limit is 1.5 MB.",
		1024:     "File is too large. The limit is 1 KB.",
		8:        "File is too large. The limit is 8 bytes.",
	} {
		if got := FileTooLargeMessage(limit); got != want {
			t.Errorf("limit %d: got %q, want %q", limit, got, want)
		}
	}
}
