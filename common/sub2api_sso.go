package common

import (
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Sub2APISSOConfig is deliberately outside the dashboard option registry.
// Only the server-side exchange handler needs to verify the client secret.
type Sub2APISSOConfig struct {
	Issuer         string
	ClientID       string
	RedirectURI    string
	RedirectOrigin string
	secretHash     [sha256.Size]byte
}

func LoadSub2APISSOConfig() *Sub2APISSOConfig {
	if !GetEnvOrDefaultBool("SUB2API_SSO_ENABLED", false) {
		return nil
	}
	id, secret := os.Getenv("SUB2API_SSO_CLIENT_ID"), os.Getenv("SUB2API_SSO_CLIENT_SECRET")
	issuer, redirect := os.Getenv("SUB2API_SSO_ISSUER"), os.Getenv("SUB2API_SSO_REDIRECT_URI")
	if strings.TrimSpace(id) == "" || strings.TrimSpace(secret) == "" || len(redirect) > 4096 || len(id) > 256 {
		return nil
	}
	origin, err := NormalizeOrigin(issuer)
	if err != nil || strings.ContainsAny(issuer, "?#") || sub2APIOrigin(issuer) != origin {
		return nil
	}
	redirectOrigin := sub2APIOrigin(redirect)
	if redirectOrigin == "" {
		return nil
	}
	_, rawQuery, _ := strings.Cut(redirect, "?")
	query, err := url.ParseQuery(rawQuery)
	if err != nil || query.Has("code") || query.Has("state") || query.Has("error") {
		return nil
	}
	return &Sub2APISSOConfig{
		Issuer: origin, ClientID: id, RedirectURI: redirect, RedirectOrigin: redirectOrigin,
		secretHash: sha256.Sum256([]byte(secret)),
	}
}

func sub2APIOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" || strings.ContainsAny(raw, "#\\ \t\r\n") ||
		strings.ContainsAny(u.Host, "*%") || strings.HasSuffix(u.Host, ":") {
		return ""
	}
	if port := u.Port(); port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil || number == 0 {
			return ""
		}
	}
	loopback := strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return ""
	}
	origin, err := NormalizeOrigin(u.Scheme + "://" + u.Host)
	if err != nil {
		return ""
	}
	return origin
}

func (config *Sub2APISSOConfig) AuthenticateClient(id, secret string) bool {
	expectedID := sha256.Sum256([]byte(config.ClientID))
	actualID := sha256.Sum256([]byte(id))
	actualSecret := sha256.Sum256([]byte(secret))
	idOK := subtle.ConstantTimeCompare(expectedID[:], actualID[:])
	secretOK := subtle.ConstantTimeCompare(config.secretHash[:], actualSecret[:])
	return idOK&secretOK == 1
}
