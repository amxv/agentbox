package assets

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"agentbox/internal/agentbox/types"
)

const (
	defaultRemoteFileOverallTimeout        = 30 * time.Second
	defaultRemoteFileConnectTimeout        = 5 * time.Second
	defaultRemoteFileTLSHandshakeTimeout   = 5 * time.Second
	defaultRemoteFileResponseHeaderTimeout = 10 * time.Second
	defaultRemoteFileMaxRedirects          = 5
)

type RemoteFileFetcher interface {
	Fetch(ctx context.Context, downloadURL string, maxBytes int64) ([]byte, error)
}

type ipResolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

type dialContextFunc func(ctx context.Context, network string, address string) (net.Conn, error)

type SecureRemoteFileFetcher struct {
	resolver              ipResolver
	dialContext           dialContextFunc
	overallTimeout        time.Duration
	connectTimeout        time.Duration
	tlsHandshakeTimeout   time.Duration
	responseHeaderTimeout time.Duration
	maxRedirects          int
}

func NewSecureRemoteFileFetcher() *SecureRemoteFileFetcher {
	dialer := &net.Dialer{Timeout: defaultRemoteFileConnectTimeout, KeepAlive: -1}
	return &SecureRemoteFileFetcher{
		resolver:              net.DefaultResolver,
		dialContext:           dialer.DialContext,
		overallTimeout:        defaultRemoteFileOverallTimeout,
		connectTimeout:        defaultRemoteFileConnectTimeout,
		tlsHandshakeTimeout:   defaultRemoteFileTLSHandshakeTimeout,
		responseHeaderTimeout: defaultRemoteFileResponseHeaderTimeout,
		maxRedirects:          defaultRemoteFileMaxRedirects,
	}
}

func (f *SecureRemoteFileFetcher) Fetch(ctx context.Context, downloadURL string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, errors.New("ChatGPT file download rejected: maximum file size must be positive")
	}
	parsed, err := url.Parse(strings.TrimSpace(downloadURL))
	if err != nil {
		return nil, downloadError(ctx, rejectDownload("it is not a valid URL", err))
	}

	timeout := f.overallTimeout
	if timeout <= 0 {
		timeout = defaultRemoteFileOverallTimeout
	}
	requestContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	state := &secureRemoteFetchState{
		fetcher:  f.withDefaults(),
		expected: map[string][]netip.Addr{},
	}
	if err := state.validateAndPin(requestContext, parsed); err != nil {
		return nil, downloadError(requestContext, err)
	}

	transport := &http.Transport{
		Proxy:                  nil,
		DialContext:            state.dialContext,
		ForceAttemptHTTP2:      true,
		DisableKeepAlives:      true,
		TLSHandshakeTimeout:    state.fetcher.tlsHandshakeTimeout,
		ResponseHeaderTimeout:  state.fetcher.responseHeaderTimeout,
		ExpectContinueTimeout:  time.Second,
		MaxResponseHeaderBytes: 1 << 20,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= state.fetcher.maxRedirects {
				return rejectDownload("too many redirects", nil)
			}
			request.Header = make(http.Header)
			request.Host = ""
			if err := state.validateAndPin(request.Context(), request.URL); err != nil {
				return rejectDownload("unsafe redirect destination: "+err.Error(), err)
			}
			return nil
		},
	}

	request, err := http.NewRequestWithContext(requestContext, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, downloadError(ctx, rejectDownload("it is not a valid URL", err))
	}
	request.Header = make(http.Header)

	response, err := client.Do(request)
	if err != nil {
		return nil, downloadError(requestContext, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, types.InvalidArgument(fmt.Sprintf("download_url returned HTTP status %d.", response.StatusCode))
	}
	if response.ContentLength > maxBytes {
		return nil, errFileTooLarge(maxBytes)
	}

	contents, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		return nil, downloadError(requestContext, err)
	}
	if int64(len(contents)) > maxBytes {
		return nil, errFileTooLarge(maxBytes)
	}
	return contents, nil
}

// downloadRejection is a reason why Agentbox refuses to fetch a download_url.
// The cause stays out of the text, because it can name internal addresses.
type downloadRejection struct {
	reason string
	cause  error
}

func (e downloadRejection) Error() string { return e.reason }
func (e downloadRejection) Unwrap() error { return e.cause }

func rejectDownload(reason string, cause error) error {
	return downloadRejection{reason: reason, cause: cause}
}

// downloadError explains to the caller why a download_url was not fetched. A
// link that is slow, broken, or refused is theirs to replace.
func downloadError(ctx context.Context, err error) error {
	message := "download_url could not be downloaded."
	var rejection downloadRejection
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		message = "Downloading download_url timed out."
	} else if errors.As(err, &rejection) {
		message = "download_url was rejected: " + rejection.reason + "."
	}
	return types.CodedError{Code: "INVALID_ARGUMENT", Message: message, Err: err}
}

func (f *SecureRemoteFileFetcher) withDefaults() *SecureRemoteFileFetcher {
	result := *f
	if result.resolver == nil {
		result.resolver = net.DefaultResolver
	}
	if result.dialContext == nil {
		dialer := &net.Dialer{Timeout: defaultRemoteFileConnectTimeout, KeepAlive: -1}
		result.dialContext = dialer.DialContext
	}
	if result.connectTimeout <= 0 {
		result.connectTimeout = defaultRemoteFileConnectTimeout
	}
	if result.tlsHandshakeTimeout <= 0 {
		result.tlsHandshakeTimeout = defaultRemoteFileTLSHandshakeTimeout
	}
	if result.responseHeaderTimeout <= 0 {
		result.responseHeaderTimeout = defaultRemoteFileResponseHeaderTimeout
	}
	if result.maxRedirects <= 0 {
		result.maxRedirects = defaultRemoteFileMaxRedirects
	}
	return &result
}

type secureRemoteFetchState struct {
	fetcher  *SecureRemoteFileFetcher
	mutex    sync.Mutex
	expected map[string][]netip.Addr
}

func (s *secureRemoteFetchState) validateAndPin(ctx context.Context, target *url.URL) error {
	authority, host, err := canonicalRemoteAuthority(target)
	if err != nil {
		return err
	}
	addresses, err := resolvePublicAddresses(ctx, s.fetcher.resolver, host)
	if err != nil {
		return err
	}
	s.mutex.Lock()
	s.expected[authority] = addresses
	s.mutex.Unlock()
	return nil
}

func (s *secureRemoteFetchState) dialContext(ctx context.Context, network string, address string) (net.Conn, error) {
	connectContext, cancel := context.WithTimeout(ctx, s.fetcher.connectTimeout)
	defer cancel()
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, rejectDownload("its host or port is invalid", err)
	}
	authority := net.JoinHostPort(strings.ToLower(host), port)
	s.mutex.Lock()
	expected := append([]netip.Addr(nil), s.expected[authority]...)
	s.mutex.Unlock()
	if len(expected) == 0 {
		return nil, rejectDownload("its destination was not validated", nil)
	}
	current, err := resolvePublicAddresses(connectContext, s.fetcher.resolver, host)
	if err != nil {
		return nil, err
	}
	if !sameAddressSet(expected, current) {
		return nil, rejectDownload("its destination addresses changed between validation and connection", nil)
	}
	pinned := net.JoinHostPort(current[0].String(), port)
	return s.fetcher.dialContext(connectContext, network, pinned)
}

func canonicalRemoteAuthority(target *url.URL) (string, string, error) {
	if target == nil || target.Opaque != "" {
		return "", "", rejectDownload("it must be an absolute HTTP or HTTPS URL", nil)
	}
	scheme := strings.ToLower(target.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", "", rejectDownload("it must use HTTP or HTTPS", nil)
	}
	if target.User != nil {
		return "", "", rejectDownload("it must not contain embedded credentials", nil)
	}
	host := strings.ToLower(target.Hostname())
	if host == "" {
		return "", "", rejectDownload("it has no host", nil)
	}
	if strings.Contains(host, "%") {
		return "", "", rejectDownload("IPv6 zone identifiers are not allowed", nil)
	}
	port := target.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return "", "", rejectDownload("its port is invalid", nil)
	}
	return net.JoinHostPort(host, port), host, nil
}

func resolvePublicAddresses(ctx context.Context, resolver ipResolver, host string) ([]netip.Addr, error) {
	if parsed, err := netip.ParseAddr(host); err == nil {
		parsed = parsed.Unmap()
		if !isPublicRemoteAddress(parsed) {
			return nil, rejectDownload("its destination address is not public", nil)
		}
		return []netip.Addr{parsed}, nil
	}
	if err := validateRemoteHostname(host); err != nil {
		return nil, err
	}
	resolved, err := resolver.LookupIPAddr(ctx, host+".")
	if err != nil {
		return nil, rejectDownload("its host could not be resolved", err)
	}
	if len(resolved) == 0 {
		return nil, rejectDownload("its host resolved to no addresses", nil)
	}
	unique := map[netip.Addr]struct{}{}
	for _, candidate := range resolved {
		if candidate.Zone != "" {
			return nil, rejectDownload("its host resolved to an address with an IPv6 zone", nil)
		}
		address, ok := netip.AddrFromSlice(candidate.IP)
		if !ok {
			return nil, rejectDownload("its host resolved to an invalid address", nil)
		}
		address = address.Unmap()
		if !isPublicRemoteAddress(address) {
			return nil, rejectDownload("its destination address is not public", nil)
		}
		unique[address] = struct{}{}
	}
	addresses := make([]netip.Addr, 0, len(unique))
	for address := range unique {
		addresses = append(addresses, address)
	}
	sort.Slice(addresses, func(i, j int) bool { return addresses[i].Less(addresses[j]) })
	return addresses, nil
}

func validateRemoteHostname(host string) error {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return rejectDownload("local hostnames are not allowed", nil)
	}
	switch host {
	case "metadata.google.internal", "metadata.goog", "instance-data.ec2.internal":
		return rejectDownload("cloud metadata hostnames are not allowed", nil)
	}
	if len(host) > 253 || strings.HasSuffix(host, ".") || !strings.Contains(host, ".") {
		return rejectDownload("its hostname is ambiguous", nil)
	}
	if looksLikeNonCanonicalIP(host) {
		return rejectDownload("non-canonical numeric hostnames are not allowed", nil)
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return rejectDownload("its hostname is invalid", nil)
		}
		for _, character := range label {
			if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '-' {
				return rejectDownload("its hostname contains unsupported characters", nil)
			}
		}
	}
	return nil
}

func looksLikeNonCanonicalIP(host string) bool {
	allNumeric := true
	for _, character := range host {
		if (character < '0' || character > '9') && character != '.' {
			allNumeric = false
			break
		}
	}
	if allNumeric {
		return true
	}
	for _, label := range strings.Split(host, ".") {
		if strings.HasPrefix(label, "0x") {
			return true
		}
	}
	return false
}

var blockedRemotePrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:2::/48"),
	netip.MustParsePrefix("2001:10::/28"),
	netip.MustParsePrefix("2001:20::/28"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
}

func isPublicRemoteAddress(address netip.Addr) bool {
	if !address.IsValid() {
		return false
	}
	address = address.Unmap()
	if address.IsUnspecified() || address.IsLoopback() || address.IsPrivate() || address.IsLinkLocalUnicast() || address.IsLinkLocalMulticast() || address.IsMulticast() {
		return false
	}
	for _, prefix := range blockedRemotePrefixes {
		if prefix.Contains(address) {
			return false
		}
	}
	return true
}

func sameAddressSet(left []netip.Addr, right []netip.Addr) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
