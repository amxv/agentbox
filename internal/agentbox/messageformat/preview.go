package messageformat

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// previewSourceBytes is how much of a body a preview looks at.
const previewSourceBytes = 4000

// previewMarks are the Markdown marks that are pure noise in one line of plain
// text. The dashboard drops the same ones in lib/preview-line.ts.
var previewMarks = []struct {
	pattern *regexp.Regexp
	keep    string
}{
	{regexp.MustCompile(`!?\[([^\]]*)\]\([^)\s]*(?: "[^"]*")?\)`), "$1"},
	{regexp.MustCompile(`(^|\s)#{1,6}\s+`), "$1"},
	{regexp.MustCompile(`\*\*(\S|\S.*?\S)\*\*`), "$1"},
	{regexp.MustCompile(`__(\S|\S.*?\S)__`), "$1"},
	{regexp.MustCompile("`{3,}\\w*\\s*"), ""},
	{regexp.MustCompile("`([^`]+)`"), "$1"},
}

// Preview turns the start of a body into one line of plain words with at most
// limit characters.
func Preview(body string, limit int) string {
	if len(body) > previewSourceBytes {
		body = strings.ToValidUTF8(body[:previewSourceBytes], "")
	}
	line := oneLine(body)
	for _, mark := range previewMarks {
		line = mark.pattern.ReplaceAllString(line, mark.keep)
	}
	return Shorten(oneLine(line), limit)
}

// Shorten cuts text to at most limit characters. It never splits one that is
// made of several code points, such as an accented letter or a family emoji.
func Shorten(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	runes := []rune(text)
	end := limit - 1
	for end > 0 && (joinsPrevious(runes[end]) || runes[end-1] == zeroWidthJoiner) {
		end--
	}
	return strings.TrimSpace(string(runes[:end])) + "…"
}

const zeroWidthJoiner = '\u200d'

func joinsPrevious(r rune) bool {
	const lightestSkin, darkestSkin = '\U0001F3FB', '\U0001F3FF'
	return r == zeroWidthJoiner || unicode.Is(unicode.M, r) || (r >= lightestSkin && r <= darkestSkin)
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
