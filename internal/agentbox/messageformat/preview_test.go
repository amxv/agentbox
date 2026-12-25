package messageformat

import (
	"strings"
	"testing"
)

func TestPreview(t *testing.T) {
	for body, want := range map[string]string{
		"## Findings\n\nFly **wakes fast**, see [the page](https://example.com/a) and `make check`.": "Findings Fly wakes fast, see the page and make check.",
		"Done.\n### Next\n```ts\nconst a = 1;\n```":                                                  "Done. Next const a = 1;",
		"2 * 3 ** 4 is C# code, issue #12, snake_case_name":                                          "2 * 3 ** 4 is C# code, issue #12, snake_case_name",
		" \n ": "",
	} {
		if got := Preview(body, 200); got != want {
			t.Errorf("Preview(%q) = %q, want %q", body, got, want)
		}
	}
	if got := Preview(strings.Repeat("é", 1<<20), 10); got != strings.Repeat("é", 9)+"…" {
		t.Errorf("a long body gives %q", got)
	}
}

func TestShortenKeepsCharactersWhole(t *testing.T) {
	family := "👩\u200d👩\u200d👧"
	for text, want := range map[string]string{
		"short":             "short",
		"one two three":     "one two…",
		"abcdef" + family:   "abcdef…",
		"abcdefe\u0301 and": "abcdef…",
		"abcdef👍🏽 yes":      "abcdef…",
	} {
		if got := Shorten(text, 8); got != want {
			t.Errorf("Shorten(%q) = %q, want %q", text, got, want)
		}
	}
}
