package model

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/go-redis/redis/v8"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	AuthFlowPurposeSub2APIPairing = "sub2api_pairing"

	sub2APISecretWrapSlot   = "sub2api_oauth_secret"
	sub2APISecretEnvTag     = "v1:env:"
	sub2APISecretDBTag      = "v1:db:"
	sub2APIPairingMaxFail   = 5
	sub2APIOAuthRedisRevKey = "sub2api:oauth:config_rev"

	Sub2APIGrantStatusActive  = "active"
	Sub2APIGrantStatusRevoked = "revoked"
	Sub2APIGrantStatusExpired = "expired"
)

var (
	ErrSub2APIAppNotFound      = errors.New("sub2api oauth app not found")
	ErrSub2APIAppDisabled      = errors.New("sub2api oauth app is disabled")
	ErrSub2APIAppInvalid       = errors.New("invalid sub2api oauth app configuration")
	ErrSub2APIAppDuplicateID   = errors.New("sub2api oauth client_id already exists")
	ErrSub2APIIssuerUnset      = errors.New("sub2api oauth issuer is not configured")
	ErrSub2APILegacyEnvMissing = errors.New("legacy sub2api sso environment configuration is unavailable")
	ErrSub2APISiteMismatch     = errors.New("sub2api target origin mismatch")
	ErrSub2APIRedirectMismatch = errors.New("sub2api redirect uri mismatch")
	ErrSub2APIIssuerMismatch   = errors.New("sub2api issuer mismatch")
	ErrSub2APIPairingInvalid   = errors.New("sub2api pairing code is invalid")
	ErrSub2APIPairingUsed      = errors.New("sub2api pairing code has already been used")
	ErrSub2APIPairingExpired   = errors.New("sub2api pairing code has expired")
	ErrSub2APIGrantInvalid     = errors.New("sub2api grant token is invalid")
	ErrSub2APIGrantRevoked     = errors.New("sub2api grant has been revoked")
	ErrSub2APIGrantExpired     = errors.New("sub2api grant has expired")
	ErrSub2APIAppConfigChanged = errors.New("sub2api app configuration changed")
	ErrSub2APIUserDisabled     = errors.New("sub2api user is disabled or deleted")
	ErrSub2APIUserAuthInvalid  = errors.New("sub2api user authentication was invalidated")
	ErrSub2APIPermissionDenied = errors.New("sub2api app permission denied")
)

// Sub2APIOAuthApp stores a registered Sub2API consumer application.
// Boolean columns deliberately omit GORM default tags per cross-DB policy.
type Sub2APIOAuthApp struct {
	Id                    int    `json:"id" gorm:"primaryKey"`
	Name                  string `json:"name" gorm:"type:varchar(128);not null"`
	ClientID              string `json:"client_id" gorm:"type:varchar(256);not null;uniqueIndex"`
	ClientSecretSalt      string `json:"-" gorm:"type:varchar(64);not null"`
	ClientSecretHash      string `json:"-" gorm:"type:char(64);not null"`
	ClientSecretEncrypted string `json:"-" gorm:"type:text;not null"`
	ClientSecretHint      string `json:"client_secret_hint" gorm:"type:varchar(32);not null"`
	TargetOrigin          string `json:"target_origin" gorm:"type:varchar(512);not null"`
	RedirectURI           string `json:"redirect_uri" gorm:"type:text;not null"`
	Enabled               bool   `json:"enabled" gorm:"not null"`
	AllowProfile          bool   `json:"allow_profile" gorm:"not null"`
	AllowLoginLink        bool   `json:"allow_login_link" gorm:"not null"`
	AllowBalanceRead      bool   `json:"allow_balance_read" gorm:"not null"`
	AllowBalanceMigrate   bool   `json:"allow_balance_migrate" gorm:"not null"`
	ConfigVersion         int64  `json:"config_version" gorm:"type:bigint;not null"`
	SecretVersion         int64  `json:"secret_version" gorm:"type:bigint;not null"`
	ImportedFromEnv       bool   `json:"imported_from_env" gorm:"not null"`
	CreatedBy             int    `json:"created_by" gorm:"not null"`
	CreatedAt             int64  `json:"created_at" gorm:"type:bigint;not null"`
	UpdatedAt             int64  `json:"updated_at" gorm:"type:bigint;not null"`
}

func (Sub2APIOAuthApp) TableName() string {
	return "sub2api_oauth_apps"
}

func (app *Sub2APIOAuthApp) AllowedScopes() []string {
	scopes := make([]string, 0, 4)
	if app.AllowProfile {
		scopes = append(scopes, common.Sub2APIScopeProfile)
	}
	if app.AllowLoginLink {
		scopes = append(scopes, common.Sub2APIScopeLogin)
	}
	if app.AllowBalanceRead {
		scopes = append(scopes, common.Sub2APIScopeBalanceRead)
	}
	if app.AllowBalanceRead && app.AllowBalanceMigrate {
		scopes = append(scopes, common.Sub2APIScopeBalanceMigrate)
	}
	slices.Sort(scopes)
	return scopes
}

func (app *Sub2APIOAuthApp) HasScope(scope string) bool {
	return slices.Contains(app.AllowedScopes(), scope)
}

func (app *Sub2APIOAuthApp) VerifyClientSecret(secret string) bool {
	if app == nil || secret == "" || app.ClientSecretSalt == "" || len(app.ClientSecretHash) != 64 {
		return false
	}
	sum := sha256.Sum256([]byte(app.ClientSecretSalt + ":" + secret))
	actual := hex.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(app.ClientSecretHash), []byte(actual)) == 1
}

// Sub2APIOAuthGrant binds a revocable bearer token to one (app, user, category).
// Keeping identity and balance grants separate ensures ordinary login/link
// flows never absorb or silently revoke active balance authorization.
type Sub2APIOAuthGrant struct {
	Id              int    `json:"id" gorm:"primaryKey"`
	GrantID         string `json:"grant_id" gorm:"type:varchar(64);not null;uniqueIndex"`
	AppID           int    `json:"app_id" gorm:"not null;index:idx_sub2api_grant_app_user_cat,priority:1"`
	UserID          int    `json:"user_id" gorm:"not null;index:idx_sub2api_grant_app_user_cat,priority:2;index"`
	Category        string `json:"grant_category" gorm:"type:varchar(16);not null;index:idx_sub2api_grant_app_user_cat,priority:3"`
	TokenHash       string `json:"-" gorm:"type:char(64);not null;uniqueIndex"`
	TokenHint       string `json:"token_hint" gorm:"type:varchar(32);not null"`
	Scopes          string `json:"-" gorm:"type:varchar(256);not null"`
	LastIntent      string `json:"last_intent" gorm:"type:varchar(32);not null"`
	Issuer          string `json:"issuer" gorm:"type:varchar(512);not null"`
	TargetOrigin    string `json:"target_origin" gorm:"type:varchar(512);not null"`
	RedirectURI     string `json:"redirect_uri" gorm:"type:text;not null"`
	ConfigVersion   int64  `json:"-" gorm:"type:bigint;not null"`
	SecretVersion   int64  `json:"-" gorm:"type:bigint;not null"`
	UserAuthVersion int64  `json:"-" gorm:"type:bigint;not null"`
	ExpiresAt       int64  `json:"expires_at" gorm:"type:bigint;not null;index"`
	LastUsedAt      int64  `json:"last_used_at" gorm:"type:bigint;not null"`
	RevokedAt       int64  `json:"revoked_at" gorm:"type:bigint;not null"`
	RevokedReason   string `json:"revoked_reason" gorm:"type:varchar(64);not null"`
	RevokedBy       int    `json:"revoked_by" gorm:"not null"`
	CreatedAt       int64  `json:"created_at" gorm:"type:bigint;not null"`
	UpdatedAt       int64  `json:"updated_at" gorm:"type:bigint;not null"`
}

func (Sub2APIOAuthGrant) TableName() string {
	return "sub2api_oauth_grants"
}

func (grant *Sub2APIOAuthGrant) GetScopes() []string {
	if grant == nil || strings.TrimSpace(grant.Scopes) == "" {
		return nil
	}
	var scopes []string
	if err := common.UnmarshalJsonStr(grant.Scopes, &scopes); err != nil {
		return nil
	}
	slices.Sort(scopes)
	return scopes
}

func (grant *Sub2APIOAuthGrant) SetScopes(scopes []string) error {
	copied := slices.Clone(scopes)
	slices.Sort(copied)
	data, err := common.Marshal(copied)
	if err != nil {
		return err
	}
	grant.Scopes = string(data)
	return nil
}

// Sub2APIOAuthResolvedClient unifies DB-backed apps and the virtual legacy env
// client so authorization and exchange handlers follow one strict path.
type Sub2APIOAuthResolvedClient struct {
	IsLegacyEnv    bool
	Issuer         string
	App            *Sub2APIOAuthApp
	LegacyConfig   *common.Sub2APISSOConfig
	ClientID       string
	AppName        string
	TargetOrigin   string
	RedirectURI    string
	RedirectOrigin string
	Enabled        bool
	ConfigVersion  int64
	SecretVersion  int64
}

func (c *Sub2APIOAuthResolvedClient) AppID() int {
	if c == nil || c.IsLegacyEnv || c.App == nil {
		return 0
	}
	return c.App.Id
}

func (c *Sub2APIOAuthResolvedClient) AllowedScopes() []string {
	if c == nil || !c.Enabled {
		return nil
	}
	if c.IsLegacyEnv {
		return []string{common.Sub2APIScopeLogin, common.Sub2APIScopeProfile}
	}
	return c.App.AllowedScopes()
}

func (c *Sub2APIOAuthResolvedClient) HasScope(scope string) bool {
	return slices.Contains(c.AllowedScopes(), scope)
}

func (c *Sub2APIOAuthResolvedClient) Authenticate(id, secret string) bool {
	if c == nil {
		return false
	}
	if c.IsLegacyEnv {
		return c.LegacyConfig != nil && c.LegacyConfig.AuthenticateClient(id, secret)
	}
	expectedID := sha256.Sum256([]byte(c.ClientID))
	actualID := sha256.Sum256([]byte(id))
	if subtle.ConstantTimeCompare(expectedID[:], actualID[:]) != 1 {
		return false
	}
	return c.App.VerifyClientSecret(secret)
}

// Sub2APIOAuthRuntime is the cached runtime snapshot loaded from options and
// sub2api_oauth_apps.
type Sub2APIOAuthRuntime struct {
	Issuer       string
	Configured   bool
	UsingLegacy  bool
	Apps         []*Sub2APIOAuthApp
	LegacyConfig *common.Sub2APISSOConfig
}

type Sub2APIOAuthSettingsView struct {
	Issuer            string `json:"issuer"`
	Configured        bool   `json:"configured"`
	UsingLegacyEnv    bool   `json:"using_legacy_env"`
	LegacyEnvDetected bool   `json:"legacy_env_detected"`
	LegacyEnvIssuer   string `json:"legacy_env_issuer,omitempty"`
	LegacyEnvClientID string `json:"legacy_env_client_id,omitempty"`
	LegacyEnvRedirect string `json:"legacy_env_redirect_uri,omitempty"`
	SiteName          string `json:"site_name"`
	LogoRaw           string `json:"logo_raw"`
	LogoURL           string `json:"logo_url"`
	ServerAddress     string `json:"server_address"`
	QuotaPerUnit      string `json:"quota_per_unit_decimal"`
}

type Sub2APIOAuthAppInput struct {
	Name                string
	TargetOrigin        string
	RedirectURI         string
	Enabled             bool
	AllowProfile        bool
	AllowLoginLink      bool
	AllowBalanceRead    bool
	AllowBalanceMigrate bool
	Mode                string // "generate" | "import" | "import_legacy_env"
	ClientID            string
	ClientSecret        string
	CreatedBy           int
}

type Sub2APIPairingPayload struct {
	AppID          int    `json:"app_id"`
	ClientID       string `json:"client_id"`
	Issuer         string `json:"issuer"`
	TargetOrigin   string `json:"target_origin"`
	RedirectURI    string `json:"redirect_uri"`
	ConfigVersion  int64  `json:"config_version"`
	SecretVersion  int64  `json:"secret_version"`
	FailedAttempts int    `json:"failed_attempts"`
}

type Sub2APIPairingResult struct {
	App          *Sub2APIOAuthApp
	Issuer       string
	ClientSecret string
}

type Sub2APIGrantValidation struct {
	Grant           *Sub2APIOAuthGrant
	User            *User
	EffectiveScopes []string
}

type Sub2APIGrantView struct {
	GrantID       string   `json:"grant_id"`
	AppID         int      `json:"app_id"`
	AppName       string   `json:"app_name"`
	TargetOrigin  string   `json:"target_origin"`
	UserID        int      `json:"user_id"`
	Username      string   `json:"username"`
	DisplayName   string   `json:"display_name"`
	Category      string   `json:"grant_category"`
	TokenHint     string   `json:"token_hint"`
	Scopes        []string `json:"scopes"`
	LastIntent    string   `json:"last_intent"`
	Status        string   `json:"status"`
	ExpiresAt     int64    `json:"expires_at"`
	LastUsedAt    int64    `json:"last_used_at"`
	RevokedAt     int64    `json:"revoked_at"`
	RevokedReason string   `json:"revoked_reason,omitempty"`
	CreatedAt     int64    `json:"created_at"`
}

var (
	sub2APICacheMu             sync.RWMutex
	sub2APICachedIssuer        string
	sub2APICachedConfigured    bool
	sub2APICachedApps          []*Sub2APIOAuthApp
	sub2APICacheDB             *gorm.DB
	sub2APICachedRedisRev      string
	sub2APICachedRedisRevValid bool

	sqliteSub2APIPairingMu sync.Mutex
)

func sub2APIRandomToken(prefix string, numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

func sub2APIRandomHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func hashSub2APISecretWithSalt(salt, secret string) string {
	sum := sha256.Sum256([]byte(salt + ":" + secret))
	return hex.EncodeToString(sum[:])
}

func hashSub2APIGrantToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

func explicitCryptoEnvSecret() string {
	if val := strings.TrimSpace(os.Getenv("CRYPTO_SECRET")); val != "" {
		return val
	}
	return strings.TrimSpace(os.Getenv("SESSION_SECRET"))
}

func hasExplicitCryptoEnv() bool {
	return explicitCryptoEnvSecret() != ""
}

func loadOrCreateSub2APIDBWrapKey(tx *gorm.DB) ([]byte, error) {
	var stored LoginEncryptionKey
	err := tx.Where("slot = ?", sub2APISecretWrapSlot).First(&stored).Error
	if err == nil {
		decoded, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(stored.PrivateKeyPEM))
		if decErr != nil || len(decoded) != 32 {
			return nil, errors.New("stored sub2api secret wrap key is invalid")
		}
		return decoded, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	keyBytes := make([]byte, 32)
	if _, err := rand.Read(keyBytes); err != nil {
		return nil, err
	}
	candidate := LoginEncryptionKey{
		Slot:          sub2APISecretWrapSlot,
		PrivateKeyPEM: base64.StdEncoding.EncodeToString(keyBytes),
	}
	if err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "slot"}},
		DoNothing: true,
	}).Create(&candidate).Error; err != nil {
		return nil, err
	}
	if err := tx.Where("slot = ?", sub2APISecretWrapSlot).First(&stored).Error; err != nil {
		return nil, err
	}
	decoded, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(stored.PrivateKeyPEM))
	if decErr != nil || len(decoded) != 32 {
		return nil, errors.New("stored sub2api secret wrap key is invalid")
	}
	return decoded, nil
}

func encryptSub2APIClientSecret(tx *gorm.DB, clientID string, secretVersion int64, plaintext string) (string, error) {
	var key [32]byte
	tag := sub2APISecretEnvTag
	if envSecret := explicitCryptoEnvSecret(); envSecret != "" {
		key = sha256.Sum256([]byte("sub2api-oauth-secret-v1:" + envSecret))
	} else {
		rawKey, err := loadOrCreateSub2APIDBWrapKey(tx)
		if err != nil {
			return "", err
		}
		copy(key[:], rawKey)
		tag = sub2APISecretDBTag
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	aad := fmt.Sprintf("%s:%d", clientID, secretVersion)
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), []byte(aad))
	return tag + base64.RawURLEncoding.EncodeToString(sealed), nil
}

func decryptSub2APIClientSecret(clientID string, secretVersion int64, ciphertext string) (string, error) {
	var key [32]byte
	var encoded string
	switch {
	case strings.HasPrefix(ciphertext, sub2APISecretEnvTag):
		encoded = strings.TrimPrefix(ciphertext, sub2APISecretEnvTag)
		envSecret := explicitCryptoEnvSecret()
		if envSecret == "" {
			envSecret = common.CryptoSecret
		}
		key = sha256.Sum256([]byte("sub2api-oauth-secret-v1:" + envSecret))
	case strings.HasPrefix(ciphertext, sub2APISecretDBTag):
		encoded = strings.TrimPrefix(ciphertext, sub2APISecretDBTag)
		rawKey, err := loadOrCreateSub2APIDBWrapKey(DB)
		if err != nil {
			return "", err
		}
		copy(key[:], rawKey)
	default:
		return "", errors.New("unsupported sub2api secret envelope")
	}
	sealed, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(sealed) < gcm.NonceSize() {
		return "", errors.New("sub2api secret ciphertext truncated")
	}
	nonce, body := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	aad := fmt.Sprintf("%s:%d", clientID, secretVersion)
	plain, err := gcm.Open(nil, nonce, body, []byte(aad))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func cloneSub2APIApp(app *Sub2APIOAuthApp) *Sub2APIOAuthApp {
	if app == nil {
		return nil
	}
	copied := *app
	return &copied
}

func bumpSub2APIOAuthRedisRev() {
	if !common.RedisEnabled || common.RDB == nil {
		return
	}
	if err := common.RedisSet(sub2APIOAuthRedisRevKey, common.GetUUID(), 0); err != nil {
		common.SysError(common.LogText("failed to bump Sub2API OAuth Redis revision: %s", err.Error()))
	}
}

// ReloadSub2APIOAuthCache loads persisted issuer/configured flags and apps into
// process memory. Called on startup, on every local mutation, and on SyncTopic.
func ReloadSub2APIOAuthCache() error {
	if DB == nil {
		return nil
	}
	redisRev := ""
	redisRevValid := true
	if common.RedisEnabled && common.RDB != nil {
		val, err := common.RedisGet(sub2APIOAuthRedisRevKey)
		switch {
		case err == nil:
			redisRev = val
		case errors.Is(err, redis.Nil):
			redisRev = ""
		default:
			redisRevValid = false
		}
	}
	if !DB.Migrator().HasTable(&Sub2APIOAuthApp{}) {
		sub2APICacheMu.Lock()
		sub2APICachedIssuer = ""
		sub2APICachedConfigured = false
		sub2APICachedApps = nil
		sub2APICacheDB = DB
		sub2APICachedRedisRev = redisRev
		sub2APICachedRedisRevValid = redisRevValid
		sub2APICacheMu.Unlock()
		return nil
	}
	issuer := ""
	configured := false
	if DB.Migrator().HasTable(&Option{}) {
		var opts []Option
		if err := DB.Where(map[string]any{"key": []string{common.OptionSub2APIOAuthIssuer, common.OptionSub2APIOAuthConfigured}}).Find(&opts).Error; err != nil {
			return err
		}
		for _, opt := range opts {
			switch opt.Key {
			case common.OptionSub2APIOAuthIssuer:
				issuer = common.NormalizeSub2APIOrigin(opt.Value)
			case common.OptionSub2APIOAuthConfigured:
				configured = strings.EqualFold(strings.TrimSpace(opt.Value), "true")
			}
		}
	}
	var apps []*Sub2APIOAuthApp
	if err := DB.Order("id asc").Find(&apps).Error; err != nil {
		return err
	}
	sub2APICacheMu.Lock()
	sub2APICachedIssuer = issuer
	sub2APICachedConfigured = configured
	sub2APICachedApps = apps
	sub2APICacheDB = DB
	sub2APICachedRedisRev = redisRev
	sub2APICachedRedisRevValid = redisRevValid
	sub2APICacheMu.Unlock()
	return nil
}

func ensureSub2APIOAuthCacheLoaded() error {
	if DB == nil {
		return nil
	}
	sub2APICacheMu.RLock()
	ready := sub2APICacheDB == DB
	cachedRev := sub2APICachedRedisRev
	cachedRevValid := sub2APICachedRedisRevValid
	sub2APICacheMu.RUnlock()
	if !ready {
		return ReloadSub2APIOAuthCache()
	}
	if common.RedisEnabled && common.RDB != nil {
		currentRev, err := common.RedisGet(sub2APIOAuthRedisRevKey)
		if errors.Is(err, redis.Nil) {
			currentRev = ""
			err = nil
		}
		if err != nil || !cachedRevValid || currentRev != cachedRev {
			return ReloadSub2APIOAuthCache()
		}
	}
	return nil
}

// GetSub2APIOAuthRuntime resolves DB config first. Once configured is true or
// any DB app row exists, the saved state is authoritative and never falls back
// to legacy env vars even when all DB apps are disabled or deleted.
func GetSub2APIOAuthRuntime() (*Sub2APIOAuthRuntime, error) {
	if DB != nil {
		if err := ensureSub2APIOAuthCacheLoaded(); err != nil {
			return nil, err
		}
	}
	sub2APICacheMu.RLock()
	cacheMatchesDB := DB != nil && sub2APICacheDB == DB
	issuer := sub2APICachedIssuer
	configured := sub2APICachedConfigured
	apps := make([]*Sub2APIOAuthApp, len(sub2APICachedApps))
	for i := range sub2APICachedApps {
		apps[i] = cloneSub2APIApp(sub2APICachedApps[i])
	}
	sub2APICacheMu.RUnlock()

	if cacheMatchesDB && (configured || len(apps) > 0) {
		return &Sub2APIOAuthRuntime{
			Issuer:      issuer,
			Configured:  true,
			UsingLegacy: false,
			Apps:        apps,
		}, nil
	}
	legacy := common.LoadSub2APISSOConfig()
	if legacy != nil {
		return &Sub2APIOAuthRuntime{
			Issuer:       legacy.Issuer,
			Configured:   false,
			UsingLegacy:  true,
			LegacyConfig: legacy,
		}, nil
	}
	if !cacheMatchesDB {
		return &Sub2APIOAuthRuntime{}, nil
	}
	return &Sub2APIOAuthRuntime{
		Issuer:      issuer,
		Configured:  configured,
		UsingLegacy: false,
		Apps:        apps,
	}, nil
}

func ResolveSub2APIClientByID(clientID string) (*Sub2APIOAuthResolvedClient, *Sub2APIOAuthRuntime, error) {
	runtime, err := GetSub2APIOAuthRuntime()
	if err != nil {
		return nil, nil, err
	}
	if runtime.UsingLegacy && runtime.LegacyConfig != nil {
		if runtime.LegacyConfig.ClientID != clientID {
			return nil, runtime, nil
		}
		return &Sub2APIOAuthResolvedClient{
			IsLegacyEnv:    true,
			Issuer:         runtime.LegacyConfig.Issuer,
			LegacyConfig:   runtime.LegacyConfig,
			ClientID:       runtime.LegacyConfig.ClientID,
			AppName:        "Sub2API SSO",
			TargetOrigin:   runtime.LegacyConfig.RedirectOrigin,
			RedirectURI:    runtime.LegacyConfig.RedirectURI,
			RedirectOrigin: runtime.LegacyConfig.RedirectOrigin,
			Enabled:        true,
		}, runtime, nil
	}
	for _, app := range runtime.Apps {
		if app.ClientID == clientID {
			redirectOrigin, _ := common.ValidateSub2APIRedirectURI(app.RedirectURI)
			return &Sub2APIOAuthResolvedClient{
				IsLegacyEnv:    false,
				Issuer:         runtime.Issuer,
				App:            app,
				ClientID:       app.ClientID,
				AppName:        app.Name,
				TargetOrigin:   app.TargetOrigin,
				RedirectURI:    app.RedirectURI,
				RedirectOrigin: redirectOrigin,
				Enabled:        app.Enabled,
				ConfigVersion:  app.ConfigVersion,
				SecretVersion:  app.SecretVersion,
			}, runtime, nil
		}
	}
	return nil, runtime, nil
}

func AuthenticateSub2APIClient(clientID, clientSecret string) (*Sub2APIOAuthResolvedClient, *Sub2APIOAuthRuntime, error) {
	resolved, runtime, err := ResolveSub2APIClientByID(clientID)
	if err != nil {
		return nil, runtime, err
	}
	if resolved == nil || !resolved.Authenticate(clientID, clientSecret) {
		return nil, runtime, nil
	}
	return resolved, runtime, nil
}

func upsertOptionTx(tx *gorm.DB, key, value string) error {
	option := Option{Key: key}
	if err := tx.FirstOrCreate(&option, Option{Key: key}).Error; err != nil {
		return err
	}
	option.Value = value
	return tx.Save(&option).Error
}

func revokeAppGrantsTx(tx *gorm.DB, appID int, reason string, actorID int) error {
	now := common.GetTimestamp()
	return tx.Model(&Sub2APIOAuthGrant{}).
		Where("app_id = ? AND revoked_at = 0", appID).
		Updates(map[string]any{
			"revoked_at":     now,
			"revoked_reason": reason,
			"revoked_by":     actorID,
			"updated_at":     now,
		}).Error
}

// SaveSub2APIOAuthSettings persists the public issuer and explicitly marks
// Sub2API OAuth as DB-configured so legacy env fallback stays disabled.
func SaveSub2APIOAuthSettings(rawIssuer string) (string, error) {
	issuer := strings.TrimSpace(rawIssuer)
	if issuer != "" {
		issuer = common.NormalizeSub2APIOrigin(issuer)
		if issuer == "" {
			return "", ErrSub2APIAppInvalid
		}
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		prevIssuer := ""
		var prevOpt Option
		if qErr := tx.Where(map[string]any{"key": common.OptionSub2APIOAuthIssuer}).First(&prevOpt).Error; qErr == nil {
			prevIssuer = common.NormalizeSub2APIOrigin(prevOpt.Value)
		} else if !errors.Is(qErr, gorm.ErrRecordNotFound) {
			return qErr
		}
		if err := upsertOptionTx(tx, common.OptionSub2APIOAuthIssuer, issuer); err != nil {
			return err
		}
		if err := upsertOptionTx(tx, common.OptionSub2APIOAuthConfigured, "true"); err != nil {
			return err
		}
		if prevIssuer != issuer {
			now := common.GetTimestamp()
			if err := tx.Model(&Sub2APIOAuthApp{}).Where("id > ?", 0).Updates(map[string]any{
				"config_version": gorm.Expr("config_version + ?", 1),
				"updated_at":     now,
			}).Error; err != nil {
				return err
			}
			if err := tx.Model(&Sub2APIOAuthGrant{}).
				Where("revoked_at = 0").
				Updates(map[string]any{
					"revoked_at":     now,
					"revoked_reason": "issuer_changed",
					"updated_at":     now,
				}).Error; err != nil {
				return err
			}
		}
		return bumpSyncTopic(tx, SyncTopicSub2APIOAuth)
	})
	if err != nil {
		return "", err
	}
	bumpSub2APIOAuthRedisRev()
	if err := ReloadSub2APIOAuthCache(); err != nil {
		return "", err
	}
	return issuer, nil
}

func validateSub2APIAppFields(name, targetOriginRaw, redirectURI string, allowBalanceRead, allowBalanceMigrate bool) (string, string, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" || len([]rune(trimmedName)) > 128 {
		return "", "", ErrSub2APIAppInvalid
	}
	targetOrigin := common.NormalizeSub2APIOrigin(strings.TrimSpace(targetOriginRaw))
	if targetOrigin == "" {
		return "", "", ErrSub2APIAppInvalid
	}
	redirectTrimmed := strings.TrimSpace(redirectURI)
	redirectOrigin, err := common.ValidateSub2APIRedirectURI(redirectTrimmed)
	if err != nil || redirectOrigin != targetOrigin {
		return "", "", ErrSub2APIAppInvalid
	}
	if allowBalanceMigrate && !allowBalanceRead {
		return "", "", ErrSub2APIAppInvalid
	}
	return trimmedName, targetOrigin, nil
}

func ListSub2APIOAuthApps() ([]*Sub2APIOAuthApp, error) {
	var apps []*Sub2APIOAuthApp
	if err := DB.Order("id asc").Find(&apps).Error; err != nil {
		return nil, err
	}
	return apps, nil
}

func GetSub2APIOAuthAppByID(id int) (*Sub2APIOAuthApp, error) {
	if id <= 0 {
		return nil, ErrSub2APIAppNotFound
	}
	var app Sub2APIOAuthApp
	if err := DB.First(&app, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSub2APIAppNotFound
		}
		return nil, err
	}
	return &app, nil
}

// CreateSub2APIOAuthApp creates a DB-backed app in generate, import, or
// import_legacy_env mode. plainSecret is returned ONLY when mode == "generate".
func CreateSub2APIOAuthApp(input Sub2APIOAuthAppInput) (*Sub2APIOAuthApp, string, error) {
	mode := strings.TrimSpace(input.Mode)
	if mode == "" {
		mode = "generate"
	}

	var (
		clientID        string
		clientSecret    string
		issuerToPersist string
		importedFromEnv bool
		returnSecret    string
	)
	switch mode {
	case "generate":
		var err error
		clientID, err = sub2APIRandomToken(common.Sub2APIClientIDPrefix, 12)
		if err != nil {
			return nil, "", err
		}
		clientSecret, err = sub2APIRandomToken(common.Sub2APIClientSecretPrefix, 32)
		if err != nil {
			return nil, "", err
		}
		returnSecret = clientSecret
	case "import":
		clientID = strings.TrimSpace(input.ClientID)
		clientSecret = strings.TrimSpace(input.ClientSecret)
		if clientID == "" || len(clientID) > 256 || clientSecret == "" || len(clientSecret) > 512 {
			return nil, "", ErrSub2APIAppInvalid
		}
	case "import_legacy_env":
		legacy := common.LoadSub2APISSOConfig()
		rawSecret := common.LoadSub2APISSOEnvSecret()
		if legacy == nil || strings.TrimSpace(rawSecret) == "" {
			return nil, "", ErrSub2APILegacyEnvMissing
		}
		clientID = legacy.ClientID
		clientSecret = rawSecret
		issuerToPersist = legacy.Issuer
		importedFromEnv = true
		if strings.TrimSpace(input.Name) == "" {
			input.Name = "Sub2API Legacy SSO"
		}
		if strings.TrimSpace(input.TargetOrigin) == "" {
			input.TargetOrigin = legacy.RedirectOrigin
		}
		if strings.TrimSpace(input.RedirectURI) == "" {
			input.RedirectURI = legacy.RedirectURI
		}
		input.AllowProfile = true
		input.AllowLoginLink = true
	default:
		return nil, "", ErrSub2APIAppInvalid
	}

	name, targetOrigin, err := validateSub2APIAppFields(input.Name, input.TargetOrigin, input.RedirectURI, input.AllowBalanceRead, input.AllowBalanceMigrate)
	if err != nil {
		return nil, "", err
	}
	salt, err := sub2APIRandomHex(16)
	if err != nil {
		return nil, "", err
	}
	now := common.GetTimestamp()
	app := &Sub2APIOAuthApp{
		Name:                name,
		ClientID:            clientID,
		ClientSecretSalt:    salt,
		ClientSecretHash:    hashSub2APISecretWithSalt(salt, clientSecret),
		ClientSecretHint:    common.MaskSub2APISecret(clientSecret),
		TargetOrigin:        targetOrigin,
		RedirectURI:         strings.TrimSpace(input.RedirectURI),
		Enabled:             input.Enabled,
		AllowProfile:        input.AllowProfile,
		AllowLoginLink:      input.AllowLoginLink,
		AllowBalanceRead:    input.AllowBalanceRead,
		AllowBalanceMigrate: input.AllowBalanceMigrate,
		ConfigVersion:       1,
		SecretVersion:       1,
		ImportedFromEnv:     importedFromEnv,
		CreatedBy:           input.CreatedBy,
		CreatedAt:           now,
		UpdatedAt:           now,
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		var existing int64
		if err := tx.Model(&Sub2APIOAuthApp{}).Where("client_id = ?", clientID).Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return ErrSub2APIAppDuplicateID
		}
		encrypted, err := encryptSub2APIClientSecret(tx, clientID, app.SecretVersion, clientSecret)
		if err != nil {
			return err
		}
		app.ClientSecretEncrypted = encrypted
		if err := tx.Create(app).Error; err != nil {
			return err
		}
		if err := upsertOptionTx(tx, common.OptionSub2APIOAuthConfigured, "true"); err != nil {
			return err
		}
		if issuerToPersist != "" {
			var opt Option
			qErr := tx.Where(map[string]any{"key": common.OptionSub2APIOAuthIssuer}).First(&opt).Error
			if errors.Is(qErr, gorm.ErrRecordNotFound) || (qErr == nil && strings.TrimSpace(opt.Value) == "") {
				if err := upsertOptionTx(tx, common.OptionSub2APIOAuthIssuer, issuerToPersist); err != nil {
					return err
				}
			}
		}
		return bumpSyncTopic(tx, SyncTopicSub2APIOAuth)
	})
	if err != nil {
		return nil, "", err
	}
	bumpSub2APIOAuthRedisRev()
	if err := ReloadSub2APIOAuthCache(); err != nil {
		return nil, "", err
	}
	return app, returnSecret, nil
}

func UpdateSub2APIOAuthApp(id int, input Sub2APIOAuthAppInput) (*Sub2APIOAuthApp, bool, error) {
	name, targetOrigin, err := validateSub2APIAppFields(input.Name, input.TargetOrigin, input.RedirectURI, input.AllowBalanceRead, input.AllowBalanceMigrate)
	if err != nil {
		return nil, false, err
	}
	redirectURI := strings.TrimSpace(input.RedirectURI)
	var updated Sub2APIOAuthApp
	configChanged := false
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).First(&updated, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSub2APIAppNotFound
			}
			return err
		}
		configChanged = updated.TargetOrigin != targetOrigin || updated.RedirectURI != redirectURI
		updated.Name = name
		updated.TargetOrigin = targetOrigin
		updated.RedirectURI = redirectURI
		updated.Enabled = input.Enabled
		updated.AllowProfile = input.AllowProfile
		updated.AllowLoginLink = input.AllowLoginLink
		updated.AllowBalanceRead = input.AllowBalanceRead
		updated.AllowBalanceMigrate = input.AllowBalanceMigrate
		updated.UpdatedAt = common.GetTimestamp()
		if configChanged {
			updated.ConfigVersion++
		}
		if err := tx.Save(&updated).Error; err != nil {
			return err
		}
		if err := upsertOptionTx(tx, common.OptionSub2APIOAuthConfigured, "true"); err != nil {
			return err
		}
		if configChanged {
			if err := revokeAppGrantsTx(tx, updated.Id, "app_config_changed", input.CreatedBy); err != nil {
				return err
			}
		}
		return bumpSyncTopic(tx, SyncTopicSub2APIOAuth)
	})
	if err != nil {
		return nil, false, err
	}
	bumpSub2APIOAuthRedisRev()
	if err := ReloadSub2APIOAuthCache(); err != nil {
		return nil, false, err
	}
	return &updated, configChanged, nil
}

func SetSub2APIOAuthAppEnabled(id int, enabled bool) (*Sub2APIOAuthApp, error) {
	var app Sub2APIOAuthApp
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).First(&app, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSub2APIAppNotFound
			}
			return err
		}
		app.Enabled = enabled
		app.UpdatedAt = common.GetTimestamp()
		if err := tx.Save(&app).Error; err != nil {
			return err
		}
		if err := upsertOptionTx(tx, common.OptionSub2APIOAuthConfigured, "true"); err != nil {
			return err
		}
		return bumpSyncTopic(tx, SyncTopicSub2APIOAuth)
	})
	if err != nil {
		return nil, err
	}
	bumpSub2APIOAuthRedisRev()
	if err := ReloadSub2APIOAuthCache(); err != nil {
		return nil, err
	}
	return &app, nil
}

func ResetSub2APIOAuthAppSecret(id int, importedSecret string, actorID int) (*Sub2APIOAuthApp, string, error) {
	newSecret := strings.TrimSpace(importedSecret)
	var err error
	if newSecret == "" {
		newSecret, err = sub2APIRandomToken(common.Sub2APIClientSecretPrefix, 32)
		if err != nil {
			return nil, "", err
		}
	} else if len(newSecret) > 512 {
		return nil, "", ErrSub2APIAppInvalid
	}
	salt, err := sub2APIRandomHex(16)
	if err != nil {
		return nil, "", err
	}
	var app Sub2APIOAuthApp
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).First(&app, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSub2APIAppNotFound
			}
			return err
		}
		app.SecretVersion++
		app.ClientSecretSalt = salt
		app.ClientSecretHash = hashSub2APISecretWithSalt(salt, newSecret)
		app.ClientSecretHint = common.MaskSub2APISecret(newSecret)
		encrypted, err := encryptSub2APIClientSecret(tx, app.ClientID, app.SecretVersion, newSecret)
		if err != nil {
			return err
		}
		app.ClientSecretEncrypted = encrypted
		app.UpdatedAt = common.GetTimestamp()
		if err := tx.Save(&app).Error; err != nil {
			return err
		}
		if err := revokeAppGrantsTx(tx, app.Id, "secret_reset", actorID); err != nil {
			return err
		}
		return bumpSyncTopic(tx, SyncTopicSub2APIOAuth)
	})
	if err != nil {
		return nil, "", err
	}
	bumpSub2APIOAuthRedisRev()
	if err := ReloadSub2APIOAuthCache(); err != nil {
		return nil, "", err
	}
	return &app, newSecret, nil
}

func DeleteSub2APIOAuthApp(id, actorID int) (*Sub2APIOAuthApp, error) {
	var app Sub2APIOAuthApp
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).First(&app, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSub2APIAppNotFound
			}
			return err
		}
		if err := revokeAppGrantsTx(tx, app.Id, "app_deleted", actorID); err != nil {
			return err
		}
		if err := tx.Delete(&Sub2APIOAuthApp{}, id).Error; err != nil {
			return err
		}
		if err := upsertOptionTx(tx, common.OptionSub2APIOAuthConfigured, "true"); err != nil {
			return err
		}
		return bumpSyncTopic(tx, SyncTopicSub2APIOAuth)
	})
	if err != nil {
		return nil, err
	}
	bumpSub2APIOAuthRedisRev()
	if err := ReloadSub2APIOAuthCache(); err != nil {
		return nil, err
	}
	return &app, nil
}

func CreateSub2APIPairingCode(appID int) (string, int64, *Sub2APIOAuthApp, string, error) {
	runtime, err := GetSub2APIOAuthRuntime()
	if err != nil {
		return "", 0, nil, "", err
	}
	if runtime.Issuer == "" {
		return "", 0, nil, "", ErrSub2APIIssuerUnset
	}
	app, err := GetSub2APIOAuthAppByID(appID)
	if err != nil {
		return "", 0, nil, "", err
	}
	if !app.Enabled {
		return "", 0, nil, "", ErrSub2APIAppDisabled
	}
	payloadBytes, err := common.Marshal(Sub2APIPairingPayload{
		AppID:         app.Id,
		ClientID:      app.ClientID,
		Issuer:        runtime.Issuer,
		TargetOrigin:  app.TargetOrigin,
		RedirectURI:   app.RedirectURI,
		ConfigVersion: app.ConfigVersion,
		SecretVersion: app.SecretVersion,
	})
	if err != nil {
		return "", 0, nil, "", err
	}
	expiresAt := time.Now().Add(common.Sub2APIPairingTTL)
	code, _, err := CreateAuthFlow(AuthFlowCreate{
		Purpose:     AuthFlowPurposeSub2APIPairing,
		Payload:     string(payloadBytes),
		ExpiresAt:   expiresAt,
		TokenPrefix: common.Sub2APIPairingCodePrefix,
	})
	if err != nil {
		return "", 0, nil, "", err
	}
	return code, expiresAt.Unix(), app, runtime.Issuer, nil
}

// ExchangeSub2APIPairingCode atomically verifies site ownership and consumes
// a 5-minute pairing code exactly once. After 5 mismatched attempts it voids
// the code to defend against guessing/probing.
func ExchangeSub2APIPairingCode(code, targetOriginRaw, redirectURI, expectedIssuerRaw string) (*Sub2APIPairingResult, error) {
	if !strings.HasPrefix(code, common.Sub2APIPairingCodePrefix) || len(code) != len(common.Sub2APIPairingCodePrefix)+43 {
		return nil, ErrSub2APIPairingInvalid
	}
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		sqliteSub2APIPairingMu.Lock()
		defer sqliteSub2APIPairingMu.Unlock()
	}

	targetOrigin := common.NormalizeSub2APIOrigin(strings.TrimSpace(targetOriginRaw))
	redirectTrimmed := strings.TrimSpace(redirectURI)
	expectedIssuer := ""
	if strings.TrimSpace(expectedIssuerRaw) != "" {
		expectedIssuer = common.NormalizeSub2APIOrigin(strings.TrimSpace(expectedIssuerRaw))
		if expectedIssuer == "" {
			return nil, ErrSub2APIIssuerMismatch
		}
	}

	var result *Sub2APIPairingResult
	var mismatchErr error
	var consumeErr error

	txErr := DB.Transaction(func(tx *gorm.DB) error {
		var flow AuthFlow
		query := lockForUpdate(tx).Where("token_hash = ? AND purpose = ?", authFlowTokenHash(code), AuthFlowPurposeSub2APIPairing)
		if err := query.First(&flow).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSub2APIPairingInvalid
			}
			return err
		}
		if flow.ConsumedAt != nil {
			return ErrSub2APIPairingUsed
		}
		now := time.Now()
		if !flow.ExpiresAt.After(now) {
			return ErrSub2APIPairingExpired
		}
		var payload Sub2APIPairingPayload
		if err := common.UnmarshalJsonStr(flow.Payload, &payload); err != nil {
			return ErrSub2APIPairingInvalid
		}
		if payload.FailedAttempts >= sub2APIPairingMaxFail {
			return ErrSub2APIPairingExpired
		}

		// Record mismatch and optionally void the code in this committed tx.
		failAttempt := func(err error) error {
			payload.FailedAttempts++
			updatedBytes, marshalErr := common.Marshal(payload)
			if marshalErr != nil {
				return marshalErr
			}
			updates := map[string]any{"payload": string(updatedBytes)}
			if payload.FailedAttempts >= sub2APIPairingMaxFail {
				updates["expires_at"] = now.Add(-time.Second)
			}
			if updErr := tx.Model(&AuthFlow{}).Where("id = ?", flow.Id).Updates(updates).Error; updErr != nil {
				return updErr
			}
			mismatchErr = err
			return nil
		}

		var app Sub2APIOAuthApp
		if err := lockForUpdate(tx).First(&app, payload.AppID).Error; err != nil {
			return ErrSub2APIPairingExpired
		}
		if !app.Enabled {
			return ErrSub2APIAppDisabled
		}
		if app.ClientID != payload.ClientID || app.ConfigVersion != payload.ConfigVersion || app.SecretVersion != payload.SecretVersion {
			return ErrSub2APIPairingExpired
		}
		var issuerOpt Option
		currentIssuer := ""
		if err := tx.Where(map[string]any{"key": common.OptionSub2APIOAuthIssuer}).First(&issuerOpt).Error; err == nil {
			currentIssuer = common.NormalizeSub2APIOrigin(issuerOpt.Value)
		}
		if currentIssuer == "" || currentIssuer != payload.Issuer {
			return ErrSub2APIPairingExpired
		}
		if expectedIssuer != "" && expectedIssuer != currentIssuer {
			return failAttempt(ErrSub2APIIssuerMismatch)
		}
		if targetOrigin == "" || targetOrigin != payload.TargetOrigin || targetOrigin != app.TargetOrigin {
			return failAttempt(ErrSub2APISiteMismatch)
		}
		if redirectTrimmed == "" || redirectTrimmed != payload.RedirectURI || redirectTrimmed != app.RedirectURI {
			return failAttempt(ErrSub2APIRedirectMismatch)
		}

		claim := tx.Model(&AuthFlow{}).
			Where("id = ? AND consumed_at IS NULL AND expires_at > ?", flow.Id, now).
			Update("consumed_at", now)
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected != 1 {
			consumeErr = ErrSub2APIPairingUsed
			return nil
		}
		secret, decErr := decryptSub2APIClientSecret(app.ClientID, app.SecretVersion, app.ClientSecretEncrypted)
		if decErr != nil {
			return decErr
		}
		result = &Sub2APIPairingResult{
			App:          cloneSub2APIApp(&app),
			Issuer:       currentIssuer,
			ClientSecret: secret,
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}
	if mismatchErr != nil {
		return nil, mismatchErr
	}
	if consumeErr != nil {
		return nil, consumeErr
	}
	return result, nil
}

// IssueSub2APIOAuthGrantWithTx rotates ONLY the grant matching (appID, userID,
// category) so identity grants never clobber balance grants and vice versa.
func IssueSub2APIOAuthGrantWithTx(tx *gorm.DB, app *Sub2APIOAuthApp, issuer string, user *User, category, intent string, requestedScopes []string) (*Sub2APIOAuthGrant, string, error) {
	if app == nil || user == nil {
		return nil, "", ErrSub2APIGrantInvalid
	}
	if category != common.Sub2APIGrantCategoryIdentity && category != common.Sub2APIGrantCategoryBalance {
		return nil, "", common.ErrSub2APIInvalidScope
	}
	allowed := app.AllowedScopes()
	effective := make([]string, 0, len(requestedScopes))
	for _, s := range requestedScopes {
		if slices.Contains(allowed, s) {
			effective = append(effective, s)
		}
	}
	slices.Sort(effective)
	if len(effective) == 0 {
		return nil, "", ErrSub2APIPermissionDenied
	}

	now := common.GetTimestamp()
	if err := tx.Model(&Sub2APIOAuthGrant{}).
		Where("app_id = ? AND user_id = ? AND category = ? AND revoked_at = 0", app.Id, user.Id, category).
		Updates(map[string]any{
			"revoked_at":     now,
			"revoked_reason": "rotated",
			"updated_at":     now,
		}).Error; err != nil {
		return nil, "", err
	}

	rawToken, err := sub2APIRandomToken(common.Sub2APIGrantTokenPrefix, 32)
	if err != nil {
		return nil, "", err
	}
	grantID, err := sub2APIRandomToken(common.Sub2APIGrantIDPrefix, 12)
	if err != nil {
		return nil, "", err
	}
	grant := &Sub2APIOAuthGrant{
		GrantID:         grantID,
		AppID:           app.Id,
		UserID:          user.Id,
		Category:        category,
		TokenHash:       hashSub2APIGrantToken(rawToken),
		TokenHint:       common.MaskSub2APISecret(rawToken),
		LastIntent:      intent,
		Issuer:          issuer,
		TargetOrigin:    app.TargetOrigin,
		RedirectURI:     app.RedirectURI,
		ConfigVersion:   app.ConfigVersion,
		SecretVersion:   app.SecretVersion,
		UserAuthVersion: user.AuthVersion,
		ExpiresAt:       now + int64(common.Sub2APIGrantTTL.Seconds()),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := grant.SetScopes(effective); err != nil {
		return nil, "", err
	}
	if err := tx.Create(grant).Error; err != nil {
		return nil, "", err
	}
	return grant, rawToken, nil
}

// GetActiveSub2APIGrantScopes returns the currently active effective scopes for
// one (appID, userID, category) slice so the consent screen can show new vs existing.
func GetActiveSub2APIGrantScopes(app *Sub2APIOAuthApp, issuer string, userID int, category string) []string {
	if app == nil || userID <= 0 || category == "" {
		return nil
	}
	now := common.GetTimestamp()
	var grant Sub2APIOAuthGrant
	err := DB.Where("app_id = ? AND user_id = ? AND category = ? AND revoked_at = 0 AND expires_at > ?", app.Id, userID, category, now).
		Order("id desc").First(&grant).Error
	if err != nil {
		return nil
	}
	if grant.Issuer != issuer || grant.TargetOrigin != app.TargetOrigin || grant.RedirectURI != app.RedirectURI ||
		grant.ConfigVersion != app.ConfigVersion || grant.SecretVersion != app.SecretVersion {
		return nil
	}
	var user User
	if err := DB.Select("id", "status", "auth_version").First(&user, userID).Error; err != nil {
		return nil
	}
	if user.Status != common.UserStatusEnabled || user.AuthVersion != grant.UserAuthVersion {
		return nil
	}
	allowed := app.AllowedScopes()
	effective := make([]string, 0)
	for _, s := range grant.GetScopes() {
		if slices.Contains(allowed, s) {
			effective = append(effective, s)
		}
	}
	slices.Sort(effective)
	return effective
}

func ValidateSub2APIOAuthGrant(app *Sub2APIOAuthApp, issuer, rawToken string) (*Sub2APIGrantValidation, error) {
	if app == nil {
		return nil, ErrSub2APIAppNotFound
	}
	if !app.Enabled {
		return nil, ErrSub2APIAppDisabled
	}
	if !strings.HasPrefix(rawToken, common.Sub2APIGrantTokenPrefix) {
		return nil, ErrSub2APIGrantInvalid
	}
	var grant Sub2APIOAuthGrant
	if err := DB.Where("app_id = ? AND token_hash = ?", app.Id, hashSub2APIGrantToken(rawToken)).First(&grant).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSub2APIGrantInvalid
		}
		return nil, err
	}
	if grant.RevokedAt > 0 {
		if grant.RevokedReason == "app_config_changed" || grant.RevokedReason == "secret_reset" || grant.RevokedReason == "issuer_changed" {
			return nil, ErrSub2APIAppConfigChanged
		}
		return nil, ErrSub2APIGrantRevoked
	}
	now := common.GetTimestamp()
	if grant.ExpiresAt <= now {
		return nil, ErrSub2APIGrantExpired
	}
	if grant.Issuer != issuer || grant.TargetOrigin != app.TargetOrigin || grant.RedirectURI != app.RedirectURI ||
		grant.ConfigVersion != app.ConfigVersion || grant.SecretVersion != app.SecretVersion {
		return nil, ErrSub2APIAppConfigChanged
	}
	var user User
	if err := DB.Select("id", "username", "display_name", "role", "status", "auth_version", "quota").First(&user, grant.UserID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSub2APIUserDisabled
		}
		return nil, err
	}
	if user.Status != common.UserStatusEnabled {
		return nil, ErrSub2APIUserDisabled
	}
	if user.AuthVersion != grant.UserAuthVersion {
		return nil, ErrSub2APIUserAuthInvalid
	}
	allowed := app.AllowedScopes()
	effective := make([]string, 0)
	for _, s := range grant.GetScopes() {
		if slices.Contains(allowed, s) {
			effective = append(effective, s)
		}
	}
	slices.Sort(effective)
	if now-grant.LastUsedAt >= 60 {
		_ = DB.Model(&Sub2APIOAuthGrant{}).Where("id = ?", grant.Id).Update("last_used_at", now).Error
		grant.LastUsedAt = now
	}
	return &Sub2APIGrantValidation{
		Grant:           &grant,
		User:            &user,
		EffectiveScopes: effective,
	}, nil
}

func RevokeSub2APIOAuthGrantByToken(appID int, rawToken, reason string) (string, error) {
	if appID <= 0 || !strings.HasPrefix(rawToken, common.Sub2APIGrantTokenPrefix) {
		return "", nil
	}
	var grant Sub2APIOAuthGrant
	err := DB.Where("app_id = ? AND token_hash = ?", appID, hashSub2APIGrantToken(rawToken)).First(&grant).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if grant.RevokedAt == 0 {
		now := common.GetTimestamp()
		if err := DB.Model(&Sub2APIOAuthGrant{}).Where("id = ? AND revoked_at = 0", grant.Id).Updates(map[string]any{
			"revoked_at":     now,
			"revoked_reason": reason,
			"updated_at":     now,
		}).Error; err != nil {
			return "", err
		}
	}
	return grant.GrantID, nil
}

func RevokeSub2APIOAuthGrantByID(grantID string, userIDFilter, actorID int, reason string) (*Sub2APIOAuthGrant, error) {
	var grant Sub2APIOAuthGrant
	query := DB.Where("grant_id = ?", grantID)
	if userIDFilter > 0 {
		query = query.Where("user_id = ?", userIDFilter)
	}
	if err := query.First(&grant).Error; err != nil {
		return nil, err
	}
	if grant.RevokedAt == 0 {
		now := common.GetTimestamp()
		if err := DB.Model(&Sub2APIOAuthGrant{}).Where("id = ? AND revoked_at = 0", grant.Id).Updates(map[string]any{
			"revoked_at":     now,
			"revoked_reason": reason,
			"revoked_by":     actorID,
			"updated_at":     now,
		}).Error; err != nil {
			return nil, err
		}
		grant.RevokedAt = now
		grant.RevokedReason = reason
		grant.RevokedBy = actorID
	}
	return &grant, nil
}

func RevokeAllSub2APIOAuthAppGrants(appID, actorID int, reason string) (int64, error) {
	if _, err := GetSub2APIOAuthAppByID(appID); err != nil {
		return 0, err
	}
	now := common.GetTimestamp()
	result := DB.Model(&Sub2APIOAuthGrant{}).
		Where("app_id = ? AND revoked_at = 0", appID).
		Updates(map[string]any{
			"revoked_at":     now,
			"revoked_reason": reason,
			"revoked_by":     actorID,
			"updated_at":     now,
		})
	return result.RowsAffected, result.Error
}

func grantStatus(grant *Sub2APIOAuthGrant, now int64) string {
	if grant.RevokedAt > 0 {
		return Sub2APIGrantStatusRevoked
	}
	if grant.ExpiresAt <= now {
		return Sub2APIGrantStatusExpired
	}
	return Sub2APIGrantStatusActive
}

func buildSub2APIGrantViews(grants []Sub2APIOAuthGrant) ([]Sub2APIGrantView, error) {
	if len(grants) == 0 {
		return []Sub2APIGrantView{}, nil
	}
	appIDs := make([]int, 0, len(grants))
	userIDs := make([]int, 0, len(grants))
	for _, g := range grants {
		if !slices.Contains(appIDs, g.AppID) {
			appIDs = append(appIDs, g.AppID)
		}
		if !slices.Contains(userIDs, g.UserID) {
			userIDs = append(userIDs, g.UserID)
		}
	}
	var apps []Sub2APIOAuthApp
	_ = DB.Select("id", "name", "target_origin").Where("id IN ?", appIDs).Find(&apps).Error
	appMap := make(map[int]Sub2APIOAuthApp, len(apps))
	for _, a := range apps {
		appMap[a.Id] = a
	}
	var users []User
	_ = DB.Select("id", "username", "display_name").Where("id IN ?", userIDs).Find(&users).Error
	userMap := make(map[int]User, len(users))
	for _, u := range users {
		userMap[u.Id] = u
	}
	now := common.GetTimestamp()
	views := make([]Sub2APIGrantView, 0, len(grants))
	for i := range grants {
		g := &grants[i]
		app := appMap[g.AppID]
		user := userMap[g.UserID]
		views = append(views, Sub2APIGrantView{
			GrantID:       g.GrantID,
			AppID:         g.AppID,
			AppName:       app.Name,
			TargetOrigin:  g.TargetOrigin,
			UserID:        g.UserID,
			Username:      user.Username,
			DisplayName:   user.DisplayName,
			Category:      g.Category,
			TokenHint:     g.TokenHint,
			Scopes:        g.GetScopes(),
			LastIntent:    g.LastIntent,
			Status:        grantStatus(g, now),
			ExpiresAt:     g.ExpiresAt,
			LastUsedAt:    g.LastUsedAt,
			RevokedAt:     g.RevokedAt,
			RevokedReason: g.RevokedReason,
			CreatedAt:     g.CreatedAt,
		})
	}
	return views, nil
}

func ListSub2APIOAuthAppGrants(appID int, status string, page, pageSize int) ([]Sub2APIGrantView, int64, error) {
	if _, err := GetSub2APIOAuthAppByID(appID); err != nil {
		return nil, 0, err
	}
	query := DB.Model(&Sub2APIOAuthGrant{}).Where("app_id = ?", appID)
	now := common.GetTimestamp()
	switch strings.TrimSpace(status) {
	case Sub2APIGrantStatusActive:
		query = query.Where("revoked_at = 0 AND expires_at > ?", now)
	case Sub2APIGrantStatusRevoked:
		query = query.Where("revoked_at > 0")
	case Sub2APIGrantStatusExpired:
		query = query.Where("revoked_at = 0 AND expires_at <= ?", now)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var grants []Sub2APIOAuthGrant
	if err := query.Order("id desc").Offset((page - 1) * pageSize).Limit(pageSize).Find(&grants).Error; err != nil {
		return nil, 0, err
	}
	views, err := buildSub2APIGrantViews(grants)
	return views, total, err
}

func ListUserSub2APIOAuthGrants(userID int) ([]Sub2APIGrantView, error) {
	var grants []Sub2APIOAuthGrant
	if err := DB.Where("user_id = ? AND revoked_at = 0", userID).Order("id desc").Find(&grants).Error; err != nil {
		return nil, err
	}
	return buildSub2APIGrantViews(grants)
}

func FormatSub2APISubject(userID int) string {
	return strconv.Itoa(userID)
}
