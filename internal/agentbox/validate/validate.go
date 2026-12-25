package validate

import (
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"agentbox/internal/agentbox/types"
)

const (
	maxThreadTitleCharacters    = 200
	maxIdempotencyKeyCharacters = 200
	maxDeviceLabelCharacters    = 60
)

func CreateThreadTitle(title string) error {
	if title == "" {
		return types.InvalidArgument("title is required.")
	}
	if err := storableText("title", title); err != nil {
		return err
	}
	if utf8.RuneCountInString(title) > maxThreadTitleCharacters {
		return types.InvalidArgument("The title is too long. Use at most " + strconv.Itoa(maxThreadTitleCharacters) + " characters.")
	}
	return nil
}

func MessageBody(body string) error {
	return storableText("body", body)
}

func IdempotencyKey(key string) error {
	if err := storableText("idempotency key", key); err != nil {
		return err
	}
	if utf8.RuneCountInString(key) > maxIdempotencyKeyCharacters {
		return types.InvalidArgument("idempotency key must be at most " + strconv.Itoa(maxIdempotencyKeyCharacters) + " characters. Use a UUID.")
	}
	return nil
}

func DeviceLabel(label string) error {
	if err := storableText("label", label); err != nil {
		return err
	}
	if utf8.RuneCountInString(label) > maxDeviceLabelCharacters {
		return types.InvalidArgument("label must be at most " + strconv.Itoa(maxDeviceLabelCharacters) + " characters.")
	}
	return nil
}

// storableText rejects text that PostgreSQL cannot store.
func storableText(field string, value string) error {
	if strings.ContainsRune(value, 0) {
		return types.InvalidArgument(field + " contains a NUL character, which can't be stored. Remove it and try again.")
	}
	if !utf8.ValidString(value) {
		return types.InvalidArgument(field + " must be valid UTF-8 text.")
	}
	return nil
}

func ThreadID(threadID string) error {
	if threadID == "" {
		return types.InvalidArgument("thread_id is required.")
	}
	return nil
}

func PostMessage(threadID string) error {
	return ThreadID(threadID)
}

func FileReference(downloadURL string, fileID string) error {
	parsed, err := url.Parse(downloadURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		return types.InvalidArgument("download_url must be an absolute HTTP or HTTPS URL without embedded credentials.")
	}
	if fileID == "" {
		return types.InvalidArgument("file_id is required.")
	}
	return nil
}

func ClampSignedURLExpiry(seconds int) int {
	if seconds == 0 {
		return 300
	}
	if seconds < 60 {
		return 60
	}
	if seconds > 3600 {
		return 3600
	}
	return seconds
}
