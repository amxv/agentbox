package oauth

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"unicode"
)

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func boundedText(value string, max int) bool {
	return value != "" && len(value) <= max && strings.TrimSpace(value) == value && !strings.ContainsFunc(value, unicode.IsControl)
}

func validRedirect(raw string) bool {
	if len(raw) > 2048 || !boundedText(raw, 2048) || strings.ContainsAny(raw, "\\\r\n\t ") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" || u.Hostname() == "" || u.Fragment != "" || u.RawFragment != "" || u.Opaque != "" || u.RawPath != "" || u.ForceQuery {
		return false
	}
	if u.Port() != "" && u.Port() != "443" {
		return false
	}
	if strings.HasSuffix(u.Host, ":") || !strings.Contains(u.Hostname(), ".") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) != nil || len(host) > 253 {
		return false
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".invalid", ".test", ".onion"} {
		if strings.HasSuffix(host, suffix) {
			return false
		}
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-' {
				return false
			}
		}
	}
	for _, segment := range strings.Split(u.Path, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	// OAuth response parameter names must not already be embedded in a callback.
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return false
	}
	for _, name := range []string{"code", "error", "error_description", "state", "iss"} {
		if _, ok := q[name]; ok {
			return false
		}
	}
	return true
}

func strictJSON(data []byte, out any) error {
	// Reject duplicate members at all depths before decoding; security metadata
	// must have one unambiguous interpretation across JSON implementations.
	dec := json.NewDecoder(strings.NewReader(string(data)))
	if err := uniqueJSONValue(dec, 0); err != nil {
		return err
	}
	if _, err := dec.Token(); err == nil {
		return errors.New("trailing JSON")
	} else if !errors.Is(err, io.EOF) {
		return err
	}
	return json.Unmarshal(data, out)
}

func uniqueJSONValue(dec *json.Decoder, depth int) error {
	if depth > 32 {
		return errors.New("JSON nesting limit exceeded")
	}
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	delim, composite := tok.(json.Delim)
	if !composite {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return err
			}
			name, ok := key.(string)
			// Go's struct decoder is case insensitive; aliases must not bypass
			// the duplicate-member check (for example client_id and CLIENT_ID).
			folded := foldedJSONName(name)
			if !ok || seen[folded] {
				return errors.New("duplicate JSON member")
			}
			seen[folded] = true
			if err := uniqueJSONValue(dec, depth+1); err != nil {
				return err
			}
		}
	case '[':
		for dec.More() {
			if err := uniqueJSONValue(dec, depth+1); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("invalid JSON delimiter")
	}
	_, err = dec.Token()
	return err
}

// encoding/json matches struct fields using Unicode simple case folding, not
// just ASCII or lowercasing. In particular long s and Kelvin sign alias s and k.
// Use one stable representative of each fold cycle to detect every such alias.
func foldedJSONName(name string) string {
	var out strings.Builder
	for _, r := range name {
		minimum := r
		for folded := unicode.SimpleFold(r); folded != r; folded = unicode.SimpleFold(folded) {
			if folded < minimum {
				minimum = folded
			}
		}
		out.WriteRune(minimum)
	}
	return out.String()
}
