// Package selfupdate keeps an installed agentbox command current from the
// project's GitHub Releases. Upgrade replaces the running binary, and Daily
// looks for a newer release about once a day and only tells the user.
package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
)

const (
	tagPrefix    = "agentbox-cli-v"
	checksumFile = "SHA256SUMS"
	maxChecksums = 1 << 20
	maxBinary    = 200 << 20
)

// Releases reads one repository's releases page. It uses the page and not the
// GitHub API, whose limit for signed-out callers is shared by everyone behind
// the same address.
type Releases struct {
	URL    string
	Client *http.Client
}

// Latest returns the version of the newest published release.
func (r Releases) Latest(ctx context.Context) (string, error) {
	// GitHub answers with a redirect to the release's tag, which is all we need.
	response, err := r.send(ctx, http.MethodHead, r.URL+"/latest", func(target *url.URL) bool { return tagVersion(target) != "" })
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if location, err := response.Location(); err == nil {
		if version := tagVersion(location); version != "" {
			return version, nil
		}
	}
	return "", fmt.Errorf("found no agentbox release at %s", r.URL)
}

// checksum returns the SHA-256 that a release publishes for one of its files.
func (r Releases) checksum(ctx context.Context, version string, name string) (string, error) {
	var list strings.Builder
	if err := r.download(ctx, version, checksumFile, maxChecksums, &list); err != nil {
		return "", err
	}
	found := ""
	for _, line := range strings.Split(list.String(), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != name {
			continue
		}
		if found != "" || !isSHA256(fields[0]) {
			return "", fmt.Errorf("release %s has no usable checksum for %s", version, name)
		}
		found = strings.ToLower(fields[0])
	}
	if found == "" {
		return "", fmt.Errorf("release %s has no checksum for %s", version, name)
	}
	return found, nil
}

func (r Releases) download(ctx context.Context, version string, name string, limit int64, to io.Writer) error {
	response, err := r.send(ctx, http.MethodGet, r.URL+"/download/"+tagPrefix+version+"/"+name, nil)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("could not download %s of release %s: HTTP %d", name, version, response.StatusCode)
	}
	written, err := io.Copy(to, io.LimitReader(response.Body, limit+1))
	if err != nil {
		return fmt.Errorf("could not download %s of release %s: %w", name, version, err)
	}
	if written > limit {
		return fmt.Errorf("%s of release %s is larger than expected", name, version)
	}
	return nil
}

// send follows redirects until stop accepts one, and never from HTTPS to HTTP.
func (r Releases) send(ctx context.Context, method string, address string, stop func(*url.URL) bool) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return nil, err
	}
	// The same for everyone: no version, system or account.
	request.Header.Set("User-Agent", "agentbox")
	client := http.Client{}
	if r.Client != nil {
		client = *r.Client
	}
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if stop != nil && stop(next.URL) {
			return http.ErrUseLastResponse
		}
		if via[0].URL.Scheme == "https" && next.URL.Scheme != "https" {
			return errors.New("refused a redirect to an address without HTTPS")
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return nil
	}
	return client.Do(request)
}

// tagVersion reads the version from a release's page address, or returns "".
func tagVersion(address *url.URL) string {
	folder, tag := path.Split(address.Path)
	version, ok := strings.CutPrefix(tag, tagPrefix)
	if !ok || !strings.HasSuffix(folder, "/releases/tag/") {
		return ""
	}
	if _, ok := parseVersion(version); !ok {
		return ""
	}
	return version
}

// Newer reports whether version a comes after version b. It is false when
// either is not a plain X.Y.Z version.
func Newer(a string, b string) bool {
	left, leftOK := parseVersion(a)
	right, rightOK := parseVersion(b)
	if !leftOK || !rightOK {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return left[i] > right[i]
		}
	}
	return false
}

func parseVersion(version string) ([3]uint64, bool) {
	var parsed [3]uint64
	parts := strings.Split(version, ".")
	if len(parts) != len(parsed) {
		return parsed, false
	}
	for i, part := range parts {
		number, err := strconv.ParseUint(part, 10, 32)
		if err != nil || strconv.FormatUint(number, 10) != part {
			return parsed, false
		}
		parsed[i] = number
	}
	return parsed, true
}

func isSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	return strings.Trim(strings.ToLower(value), "0123456789abcdef") == ""
}
