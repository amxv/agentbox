package oauth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
	"time"
)

// An access token is AccessTokenPrefix followed by the unpadded base64url form
// of its expiry (Unix seconds, big endian), a random nonce, and an HMAC-SHA256
// over the issuer, the resource, and the two. It names no user or grant.
//
// The database is the authority on every access token: it alone knows the user
// and whether the grant still stands. The signature proves only that this
// deployment issued the token for this resource and that it has not expired,
// which is enough to answer the MCP handshake without waking the database.
const (
	accessExpirySize = 8
	accessNonceSize  = 32
	accessBodySize   = accessExpirySize + accessNonceSize
	accessTokenSize  = accessBodySize + sha256.Size
)

// maxAccessTokenLength bounds what is hashed and looked up as an access token.
var maxAccessTokenLength = len(AccessTokenPrefix) + base64.RawURLEncoding.EncodedLen(accessTokenSize)

// AccessTokenCheck is what an access token's signature shows by itself.
type AccessTokenCheck int

const (
	// AccessTokenUnproven means the signature shows nothing, so only the
	// database can accept the token. Besides forgeries this covers tokens
	// signed before the signing key last changed, which stay valid until they
	// expire.
	AccessTokenUnproven AccessTokenCheck = iota
	// AccessTokenSigned means this deployment issued the token for its MCP
	// resource and it has not expired. The grant may have been revoked since.
	AccessTokenSigned
	// AccessTokenExpired means this deployment issued the token and it expired.
	AccessTokenExpired
)

// CheckAccessToken checks an access token's signature and expiry without the
// database. A signed token may only be shown what is public to every assistant.
func (s *Server) CheckAccessToken(token string) AccessTokenCheck {
	encoded, ok := strings.CutPrefix(token, AccessTokenPrefix)
	if !ok || !s.Enabled() || len(s.config.SigningKey) == 0 {
		return AccessTokenUnproven
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) != accessTokenSize || len(token) != maxAccessTokenLength {
		return AccessTokenUnproven
	}
	body, signature := raw[:accessBodySize], raw[accessBodySize:]
	if !hmac.Equal(signature, accessSignature(s.config.SigningKey, s.config.Issuer, s.Resource(), body)) {
		return AccessTokenUnproven
	}
	if uint64(s.now().Unix()) >= binary.BigEndian.Uint64(body) {
		return AccessTokenExpired
	}
	return AccessTokenSigned
}

func (s *Server) newAccessToken(expiresAt time.Time) (string, error) {
	raw := make([]byte, accessBodySize, accessTokenSize)
	binary.BigEndian.PutUint64(raw, uint64(expiresAt.Unix()))
	if _, err := rand.Read(raw[accessExpirySize:]); err != nil {
		return "", errors.New("secure randomness unavailable")
	}
	raw = append(raw, accessSignature(s.config.SigningKey, s.config.Issuer, s.Resource(), raw)...)
	return AccessTokenPrefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

func accessSignature(key []byte, issuer, resource string, body []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(issuer + "\n" + resource + "\n"))
	mac.Write(body)
	return mac.Sum(nil)
}

// HashAccessToken returns the stored form of an access token, or false for a
// value that cannot be one.
func HashAccessToken(token string) (string, bool) {
	if !strings.HasPrefix(token, AccessTokenPrefix) || len(token) > maxAccessTokenLength {
		return "", false
	}
	return hashSecret(token), true
}
