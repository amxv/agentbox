package oauth

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func signingServer(issuer, key string) *Server {
	return New(Config{Issuer: issuer, SigningKey: []byte(key)}, nil, nil)
}

func TestAccessTokenSignatureProvesIssuerResourceAndExpiry(t *testing.T) {
	const issuer = "https://agentbox.example"
	server := signingServer(issuer, "key")
	clock := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	server.now = func() time.Time { return clock }
	token, err := server.newAccessToken(clock.Add(AccessTTL))
	if err != nil {
		t.Fatal(err)
	}
	if AccessTTL != 8*time.Hour {
		t.Fatalf("AccessTTL = %s", AccessTTL)
	}
	if got := server.CheckAccessToken(token); got != AccessTokenSigned {
		t.Fatalf("fresh token check = %v", got)
	}
	if other, _ := server.newAccessToken(clock.Add(AccessTTL)); other == token {
		t.Fatal("two tokens issued in the same second are identical")
	}

	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, AccessTokenPrefix))
	if err != nil {
		t.Fatal(err)
	}
	encode := func(value []byte) string { return AccessTokenPrefix + base64.RawURLEncoding.EncodeToString(value) }
	// Every byte matters: the expiry, the nonce, and the signature.
	for index := range raw {
		altered := append([]byte(nil), raw...)
		altered[index] ^= 1
		if got := server.CheckAccessToken(encode(altered)); got != AccessTokenUnproven {
			t.Fatalf("token altered at byte %d check = %v", index, got)
		}
	}

	body := raw[:accessBodySize]
	signedAs := func(key, issuer, resource string) string {
		return encode(append(append([]byte(nil), body...), accessSignature([]byte(key), issuer, resource, body)...))
	}
	if signedAs("key", issuer, server.Resource()) != token {
		t.Fatal("test signer does not match the server")
	}
	for name, candidate := range map[string]string{
		"empty":            "",
		"prefix only":      AccessTokenPrefix,
		"truncated":        token[:len(token)-1],
		"extended":         token + "A",
		"padded":           token + "=",
		"line break":       token[:20] + "\n" + token[20:],
		"no signature":     encode(body),
		"zero signature":   encode(append(append([]byte(nil), body...), make([]byte, 32)...)),
		"refresh prefix":   RefreshTokenPrefix + strings.TrimPrefix(token, AccessTokenPrefix),
		"opaque token":     AccessTokenPrefix + strings.Repeat("A", 43),
		"wrong key":        signedAs("other", issuer, server.Resource()),
		"empty key":        signedAs("", issuer, server.Resource()),
		"wrong issuer":     signedAs("key", "https://evil.example", server.Resource()),
		"wrong audience":   signedAs("key", issuer, issuer+"/api/other"),
		"moved boundaries": signedAs("key", issuer+"\n"+server.Resource(), ""),
	} {
		if got := server.CheckAccessToken(candidate); got != AccessTokenUnproven {
			t.Fatalf("%s token check = %v", name, got)
		}
	}
	if got := signingServer("https://other.example", "key").CheckAccessToken(token); got != AccessTokenUnproven {
		t.Fatalf("token at another deployment check = %v", got)
	}

	clock = clock.Add(AccessTTL - time.Second)
	if got := server.CheckAccessToken(token); got != AccessTokenSigned {
		t.Fatalf("token in its last second check = %v", got)
	}
	clock = clock.Add(time.Second)
	if got := server.CheckAccessToken(token); got != AccessTokenExpired {
		t.Fatalf("token at expiry check = %v", got)
	}
}

func TestAccessTokensProveNothingWithoutASigningKeyOrIssuer(t *testing.T) {
	for name, server := range map[string]*Server{
		"no key":    signingServer("https://agentbox.example", ""),
		"no issuer": signingServer("", "key"),
	} {
		token, err := server.newAccessToken(time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if got := server.CheckAccessToken(token); got != AccessTokenUnproven {
			t.Fatalf("%s: check = %v", name, got)
		}
	}
}
