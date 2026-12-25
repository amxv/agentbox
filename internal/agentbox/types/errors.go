package types

import (
	"errors"
	"fmt"
)

// CodedError is a failure whose message was written for the caller. REST and
// MCP show it as it is. Any other error reaches the caller as a generic server
// failure and is logged, so return a CodedError for everything the caller
// caused and can fix.
type CodedError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Err     error  `json:"-"`
}

func (e CodedError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

func (e CodedError) Unwrap() error {
	return e.Err
}

// InvalidArgument is a CodedError for input the caller has to change. The
// message must name the problem and must not include the text of an internal
// error.
func InvalidArgument(message string) error {
	return CodedError{Code: "INVALID_ARGUMENT", Message: message}
}

// FileTooLargeMessage names the largest file that is accepted, in a unit that a
// person can compare with what their device shows.
func FileTooLargeMessage(limit int64) string {
	size := fmt.Sprintf("%d bytes", limit)
	switch {
	case limit >= 1<<20:
		size = fmt.Sprintf("%.4g MB", float64(limit)/(1<<20))
	case limit >= 1<<10:
		size = fmt.Sprintf("%.4g KB", float64(limit)/(1<<10))
	}
	return "File is too large. The limit is " + size + "."
}

// CallerError returns the part of err that is safe and useful to show the
// caller. It reports false for a server failure, which must be logged and
// answered with a generic message.
func CallerError(err error) (CodedError, bool) {
	var coded CodedError
	if errors.As(err, &coded) {
		return coded, true
	}
	if errors.Is(err, ErrThreadNotFound) {
		return CodedError{Code: "THREAD_NOT_FOUND", Message: ErrThreadNotFound.Error(), Err: err}, true
	}
	// Any text field, ID, or search term can carry a value that PostgreSQL
	// cannot store or index, and only PostgreSQL knows its limits.
	var database interface{ SQLState() string }
	if errors.As(err, &database) {
		switch database.SQLState() {
		case "22021", "22P05": // character_not_in_repertoire, untranslatable_character
			return CodedError{Code: "INVALID_ARGUMENT", Message: "The request contains a character that can't be stored, such as NUL. Remove it and try again.", Err: err}, true
		case "54000": // program_limit_exceeded
			return CodedError{Code: "INVALID_ARGUMENT", Message: "A value in the request is too long to store.", Err: err}, true
		}
	}
	return CodedError{}, false
}
