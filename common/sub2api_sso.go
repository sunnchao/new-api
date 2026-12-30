package common

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	Sub2APIScopeProfile        = "profile"
	Sub2APIScopeLogin          = "login"
	Sub2APIScopeBalanceRead    = "balance:read"
	Sub2APIScopeBalanceMigrate = "balance:migrate"

	Sub2APIIntentLogin          = "login"
	Sub2APIIntentLink           = "link"
	Sub2APIIntentBalanceRead    = "balance_read"
	Sub2APIIntentBalanceMigrate = "balance_migrate"

	Sub2APIGrantCategoryIdentity = "identity"
	Sub2APIGrantCategoryBalance  = "balance"

	Sub2APIClientIDPrefix     = "chirou_app_"
	Sub2APIClientSecretPrefix = "chsec_"
	Sub2APIPairingCodePrefix  = "chpair_"
	Sub2APIGrantTokenPrefix   = "chgt_"
	Sub2APIGrantIDPrefix      = "grt_"
	Sub2APIMigrationIDPrefix  = "mig_"

	Sub2APIConsentTTL         = 10 * time.Minute
	Sub2APICodeTTL            = time.Minute
	Sub2APIPairingTTL         = 5 * time.Minute
	Sub2APIGrantTTL           = 30 * 24 * time.Hour
	Sub2APIConfirmationWindow = 300 * time.Second

	OptionSub2APIOAuthIssuer     = "sub2api_oauth.issuer"
	OptionSub2APIOAuthConfigured = "sub2api_oauth.configured"

	Sub2APIDefaultLogoPath = "/logo.png"
)

var (
	ErrSub2APIInvalidScope       = errors.New("invalid Sub2API OAuth scope or intent")
	ErrSub2APIInvalidRedirectURI = errors.New("invalid Sub2API OAuth redirect URI")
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
	if strings.TrimSpace(id) == "" || strings.TrimSpace(secret) == "" || len(id) > 256 {
		return nil
	}
	origin := NormalizeSub2APIOrigin(issuer)
	if origin == "" {
		return nil
	}
	redirectOrigin, err := ValidateSub2APIRedirectURI(redirect)
	if err != nil || redirectOrigin == "" {
		return nil
	}
	return &Sub2APISSOConfig{
		Issuer: origin, ClientID: id, RedirectURI: redirect, RedirectOrigin: redirectOrigin,
		secretHash: sha256.Sum256([]byte(secret)),
	}
}

// LoadSub2APISSOEnvSecret returns the raw legacy client secret for server-side
// import into the database store. Callers must never return or log it.
func LoadSub2APISSOEnvSecret() string {
	return os.Getenv("SUB2API_SSO_CLIENT_SECRET")
}

// NormalizeSub2APIOrigin validates and normalizes an HTTPS origin (or loopback
// HTTP origin for local development). Paths, queries, fragments, userinfo, and
// wildcards are rejected.
func NormalizeSub2APIOrigin(raw string) string {
	if strings.ContainsAny(raw, "?#") {
		return ""
	}
	origin, err := NormalizeOrigin(raw)
	if err != nil || sub2APIOrigin(raw) != origin {
		return ""
	}
	return origin
}

// ValidateSub2APIRedirectURI validates an exact redirect URI without imposing
// any callback path prefix. It returns the normalized origin of the URI.
func ValidateSub2APIRedirectURI(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" || len(raw) > 4096 || strings.ContainsAny(raw, "#\\ \t\r\n") {
		return "", ErrSub2APIInvalidRedirectURI
	}
	redirectOrigin := sub2APIOrigin(raw)
	if redirectOrigin == "" {
		return "", ErrSub2APIInvalidRedirectURI
	}
	_, rawQuery, _ := strings.Cut(raw, "?")
	query, err := url.ParseQuery(rawQuery)
	if err != nil || query.Has("code") || query.Has("state") || query.Has("error") {
		return "", ErrSub2APIInvalidRedirectURI
	}
	return redirectOrigin, nil
}

// ResolveSub2APILogo validates the configured site logo and resolves relative
// paths against issuer (falling back to serverAddress). Unsafe schemes fall
// back to /logo.png.
func ResolveSub2APILogo(rawLogo, issuer, serverAddress string) (logoRaw string, logoURL string) {
	trimmed := strings.TrimSpace(rawLogo)
	logoRaw = trimmed
	candidate := trimmed
	if candidate == "" {
		candidate = Sub2APIDefaultLogoPath
	}

	switch {
	case strings.HasPrefix(candidate, "/") && !strings.HasPrefix(candidate, "//") && !strings.ContainsAny(candidate, "\\ \t\r\n"):
		// Valid site-relative path.
	case strings.HasPrefix(candidate, "https://") || strings.HasPrefix(candidate, "http://"):
		parsed, err := url.Parse(candidate)
		if err != nil || parsed.User != nil || parsed.Hostname() == "" || strings.ContainsAny(candidate, "\\ \t\r\n") {
			candidate = Sub2APIDefaultLogoPath
		} else {
			loopback := strings.EqualFold(parsed.Hostname(), "localhost") || net.ParseIP(parsed.Hostname()).IsLoopback()
			if parsed.Scheme != "https" && !(parsed.Scheme == "http" && loopback) {
				candidate = Sub2APIDefaultLogoPath
			} else {
				return logoRaw, candidate
			}
		}
	default:
		candidate = Sub2APIDefaultLogoPath
	}

	baseOrigin := NormalizeSub2APIOrigin(issuer)
	if baseOrigin == "" {
		baseOrigin = NormalizeSub2APIOrigin(serverAddress)
	}
	if baseOrigin != "" {
		return logoRaw, baseOrigin + candidate
	}
	return logoRaw, candidate
}

// ParseAndValidateSub2APIScopes parses optional OAuth scope and intent values
// while keeping identity (profile/login) and balance (balance:read/migrate)
// grants strictly isolated.
func ParseAndValidateSub2APIScopes(scopeParam, intentParam string) (scopes []string, intent string, category string, legacyMode bool, err error) {
	scopeTrimmed := strings.TrimSpace(scopeParam)
	intentTrimmed := strings.TrimSpace(intentParam)
	if scopeTrimmed == "" && intentTrimmed == "" {
		return []string{Sub2APIScopeLogin, Sub2APIScopeProfile}, Sub2APIIntentLogin, Sub2APIGrantCategoryIdentity, true, nil
	}

	if scopeTrimmed != "" {
		seen := make(map[string]struct{})
		for field := range strings.FieldsSeq(scopeTrimmed) {
			switch field {
			case Sub2APIScopeProfile, Sub2APIScopeLogin, Sub2APIScopeBalanceRead, Sub2APIScopeBalanceMigrate:
				if _, ok := seen[field]; !ok {
					seen[field] = struct{}{}
					scopes = append(scopes, field)
				}
			default:
				return nil, "", "", false, ErrSub2APIInvalidScope
			}
		}
	} else {
		switch intentTrimmed {
		case Sub2APIIntentLogin, Sub2APIIntentLink:
			scopes = []string{Sub2APIScopeLogin, Sub2APIScopeProfile}
		case Sub2APIIntentBalanceRead:
			scopes = []string{Sub2APIScopeBalanceRead, Sub2APIScopeProfile}
		case Sub2APIIntentBalanceMigrate:
			scopes = []string{Sub2APIScopeBalanceMigrate, Sub2APIScopeBalanceRead, Sub2APIScopeProfile}
		default:
			return nil, "", "", false, ErrSub2APIInvalidScope
		}
	}
	slices.Sort(scopes)

	hasProfile := slices.Contains(scopes, Sub2APIScopeProfile)
	hasLogin := slices.Contains(scopes, Sub2APIScopeLogin)
	hasBalanceRead := slices.Contains(scopes, Sub2APIScopeBalanceRead)
	hasBalanceMigrate := slices.Contains(scopes, Sub2APIScopeBalanceMigrate)

	if !hasProfile {
		return nil, "", "", false, ErrSub2APIInvalidScope
	}
	if hasBalanceMigrate && !hasBalanceRead {
		return nil, "", "", false, ErrSub2APIInvalidScope
	}
	if hasLogin && (hasBalanceRead || hasBalanceMigrate) {
		return nil, "", "", false, ErrSub2APIInvalidScope
	}

	if intentTrimmed == "" {
		switch {
		case hasBalanceMigrate:
			intent = Sub2APIIntentBalanceMigrate
		case hasBalanceRead:
			intent = Sub2APIIntentBalanceRead
		default:
			intent = Sub2APIIntentLogin
		}
	} else {
		intent = intentTrimmed
	}

	switch intent {
	case Sub2APIIntentLogin:
		if hasBalanceRead || hasBalanceMigrate {
			return nil, "", "", false, ErrSub2APIInvalidScope
		}
		category = Sub2APIGrantCategoryIdentity
	case Sub2APIIntentLink:
		if !hasLogin || hasBalanceRead || hasBalanceMigrate {
			return nil, "", "", false, ErrSub2APIInvalidScope
		}
		category = Sub2APIGrantCategoryIdentity
	case Sub2APIIntentBalanceRead:
		if !hasBalanceRead || hasBalanceMigrate || hasLogin {
			return nil, "", "", false, ErrSub2APIInvalidScope
		}
		category = Sub2APIGrantCategoryBalance
	case Sub2APIIntentBalanceMigrate:
		if !hasBalanceRead || !hasBalanceMigrate || hasLogin {
			return nil, "", "", false, ErrSub2APIInvalidScope
		}
		category = Sub2APIGrantCategoryBalance
	default:
		return nil, "", "", false, ErrSub2APIInvalidScope
	}
	return scopes, intent, category, false, nil
}

// MaskSub2APISecret returns a redacted display hint for secrets and tokens.
func MaskSub2APISecret(secret string) string {
	trimmed := strings.TrimSpace(secret)
	if trimmed == "" {
		return ""
	}
	prefix := ""
	rest := trimmed
	for _, candidate := range []string{Sub2APIClientSecretPrefix, Sub2APIGrantTokenPrefix, Sub2APIPairingCodePrefix} {
		if after, ok := strings.CutPrefix(trimmed, candidate); ok {
			prefix = candidate
			rest = after
			break
		}
	}
	if len(rest) <= 4 {
		return prefix + "****"
	}
	return prefix + "****" + rest[len(rest)-4:]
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
