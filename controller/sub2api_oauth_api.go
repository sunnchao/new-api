package controller

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

func writeSub2APIError(c *gin.Context, status int, code, description string, reauth bool, requiredScopes []string) {
	body := gin.H{
		"error":                code,
		"error_description":    description,
		"reauthorize_required": reauth,
	}
	if len(requiredScopes) > 0 {
		body["required_scopes"] = requiredScopes
	}
	c.JSON(status, body)
}

func sub2APIEndpoints(issuer string) gin.H {
	if issuer == "" {
		return gin.H{}
	}
	return gin.H{
		"authorize":               issuer + "/sso/sub2api/authorize",
		"exchange":                issuer + "/api/sso/sub2api/exchange",
		"pairing_exchange":        issuer + "/api/sso/sub2api/pairing/exchange",
		"connection_test":         issuer + "/api/sso/sub2api/connection/test",
		"grant_introspect":        issuer + "/api/sso/sub2api/grants/introspect",
		"grant_revoke":            issuer + "/api/sso/sub2api/grants/revoke",
		"balance":                 issuer + "/api/sso/sub2api/balance",
		"balance_migrate":         issuer + "/api/sso/sub2api/balance/migrate",
		"balance_migration_query": issuer + "/api/sso/sub2api/balance/migrations/{idempotency_key}",
		"balance_migration_by_id": issuer + "/api/sso/sub2api/balance/migrations/by-id/{migration_id}",
	}
}

func sub2APISitePayload(issuer string) gin.H {
	logoRaw, logoURL := common.ResolveSub2APILogo(common.Logo, issuer, system_setting.ServerAddress)
	return gin.H{
		"name":                   common.SystemName,
		"logo_raw":               logoRaw,
		"logo_url":               logoURL,
		"quota_per_unit":         common.QuotaPerUnit,
		"quota_per_unit_decimal": decimal.NewFromFloat(common.QuotaPerUnit).String(),
	}
}

func sub2APIAppPermissionsPayload(app *model.Sub2APIOAuthApp) gin.H {
	return gin.H{
		"profile":         app.AllowProfile,
		"login":           app.AllowLoginLink,
		"balance_read":    app.AllowBalanceRead,
		"balance_migrate": app.AllowBalanceRead && app.AllowBalanceMigrate,
	}
}

func extractBearerToken(c *gin.Context) string {
	auth := strings.TrimSpace(c.GetHeader("Authorization"))
	if auth == "" {
		return ""
	}
	scheme, token, ok := strings.Cut(auth, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

func authenticateSub2APIServerClient(c *gin.Context) (*model.Sub2APIOAuthApp, string, bool) {
	// Balance, pairing, and grant endpoints authenticate DB-backed apps via
	// Basic auth or X-Chirou-Client-Id / X-Chirou-Client-Secret headers.
	basicID, basicSecret, hasBasic := c.Request.BasicAuth()
	headerID := strings.TrimSpace(c.GetHeader("X-Chirou-Client-Id"))
	headerSecret := c.GetHeader("X-Chirou-Client-Secret")
	hasHeader := headerID != "" || headerSecret != ""

	var clientID, clientSecret string
	switch {
	case hasBasic && hasHeader:
		writeSub2APIError(c, http.StatusUnauthorized, "invalid_client", "Conflicting client credentials provided.", false, nil)
		return nil, "", false
	case hasBasic:
		clientID, clientSecret = basicID, basicSecret
	case hasHeader:
		clientID, clientSecret = headerID, headerSecret
	default:
		writeSub2APIError(c, http.StatusUnauthorized, "invalid_client", "Client credentials are required.", false, nil)
		return nil, "", false
	}
	if clientID == "" || clientSecret == "" {
		writeSub2APIError(c, http.StatusUnauthorized, "invalid_client", "Client credentials are invalid.", false, nil)
		return nil, "", false
	}

	resolved, runtime, err := model.AuthenticateSub2APIClient(clientID, clientSecret)
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Sub2API client auth storage failure: %s", err.Error()))
		writeSub2APIError(c, http.StatusInternalServerError, "server_error", "Internal server error.", false, nil)
		return nil, "", false
	}
	if resolved == nil || resolved.IsLegacyEnv || resolved.App == nil {
		writeSub2APIError(c, http.StatusUnauthorized, "invalid_client", "Client credentials are invalid.", false, nil)
		return nil, "", false
	}
	if !resolved.Enabled {
		writeSub2APIError(c, http.StatusForbidden, "app_disabled", "The OAuth application is disabled.", false, nil)
		return nil, "", false
	}
	if runtime.Issuer == "" {
		writeSub2APIError(c, http.StatusNotFound, "unauthorized_client", "Public issuer is not configured.", false, nil)
		return nil, "", false
	}
	return resolved.App, runtime.Issuer, true
}

func writeSub2APIGrantError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrSub2APIGrantInvalid):
		writeSub2APIError(c, http.StatusUnauthorized, "invalid_token", "The authorization token is invalid.", true, nil)
	case errors.Is(err, model.ErrSub2APIGrantRevoked):
		writeSub2APIError(c, http.StatusUnauthorized, "grant_revoked", "The authorization grant has been revoked.", true, nil)
	case errors.Is(err, model.ErrSub2APIGrantExpired):
		writeSub2APIError(c, http.StatusUnauthorized, "grant_expired", "The authorization grant has expired.", true, nil)
	case errors.Is(err, model.ErrSub2APIAppConfigChanged):
		writeSub2APIError(c, http.StatusForbidden, "app_config_changed", "The application configuration or secret changed; reauthorization is required.", true, nil)
	case errors.Is(err, model.ErrSub2APIAppDisabled):
		writeSub2APIError(c, http.StatusForbidden, "app_disabled", "The OAuth application is disabled.", false, nil)
	case errors.Is(err, model.ErrSub2APIUserDisabled):
		writeSub2APIError(c, http.StatusForbidden, "user_disabled", "The authorized user account is disabled or deleted.", false, nil)
	case errors.Is(err, model.ErrSub2APIUserAuthInvalid):
		writeSub2APIError(c, http.StatusUnauthorized, "user_auth_invalidated", "The user security credentials changed; reauthorization is required.", true, nil)
	default:
		logger.LogError(c.Request.Context(), common.LogText("Sub2API grant validation failure: %s", err.Error()))
		writeSub2APIError(c, http.StatusInternalServerError, "server_error", "Internal server error.", false, nil)
	}
}

func sub2APIGrantReason(err error) string {
	switch {
	case errors.Is(err, model.ErrSub2APIGrantRevoked):
		return "grant_revoked"
	case errors.Is(err, model.ErrSub2APIGrantExpired):
		return "grant_expired"
	case errors.Is(err, model.ErrSub2APIAppDisabled):
		return "app_disabled"
	case errors.Is(err, model.ErrSub2APIAppConfigChanged):
		return "app_config_changed"
	case errors.Is(err, model.ErrSub2APIUserDisabled):
		return "user_disabled"
	case errors.Is(err, model.ErrSub2APIUserAuthInvalid):
		return "user_auth_invalidated"
	default:
		return "invalid_token"
	}
}

func requireSub2APIGrantScopes(c *gin.Context, app *model.Sub2APIOAuthApp, validation *model.Sub2APIGrantValidation, required ...string) bool {
	missingApp := make([]string, 0)
	for _, scope := range required {
		if !app.HasScope(scope) {
			missingApp = append(missingApp, scope)
		}
	}
	if len(missingApp) > 0 {
		writeSub2APIError(c, http.StatusForbidden, "permission_denied", "The OAuth application does not enable the required permissions.", false, missingApp)
		return false
	}
	missingGrant := make([]string, 0)
	for _, scope := range required {
		if !slices.Contains(validation.EffectiveScopes, scope) {
			missingGrant = append(missingGrant, scope)
		}
	}
	if len(missingGrant) > 0 {
		writeSub2APIError(c, http.StatusForbidden, "insufficient_scope", "The user grant does not include the required scopes.", true, missingGrant)
		return false
	}
	return true
}

func formatSub2APIMigrationResponse(m *model.Sub2APIBalanceMigration, idempotentReplay bool) gin.H {
	afterUSD := "0.000000"
	quotaPerUnit := common.QuotaPerUnit
	if unit, err := decimal.NewFromString(m.QuotaPerUnit); err == nil && unit.GreaterThan(decimal.Zero) {
		afterUSD = decimal.NewFromInt(m.BalanceAfterQuota).Div(unit).Truncate(6).StringFixed(6)
		quotaPerUnit = unit.InexactFloat64()
	}
	return gin.H{
		"migration_id":            m.MigrationID,
		"idempotency_key":         m.IdempotencyKey,
		"status":                  m.Status,
		"idempotent_replay":       idempotentReplay,
		"iss":                     m.Issuer,
		"sub":                     strconv.Itoa(m.UserID),
		"preferred_username":      m.Username,
		"app_id":                  m.AppID,
		"target_origin":           m.TargetOrigin,
		"target_account_id":       m.TargetAccountID,
		"target_account_username": m.TargetAccountUsername,
		"amount_quota":            m.AmountQuota,
		"amount_usd":              m.AmountUSD,
		"quota_per_unit":          quotaPerUnit,
		"quota_per_unit_decimal":  m.QuotaPerUnit,
		"balance_before_quota":    m.BalanceBeforeQuota,
		"balance_after_quota":     m.BalanceAfterQuota,
		"balance_after_usd":       afterUSD,
		"created_at":              m.CreatedAt,
		"completed_at":            m.CompletedAt,
	}
}

func GetSub2APIMetadata(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	runtime, err := model.GetSub2APIOAuthRuntime()
	if err != nil {
		writeSub2APIError(c, http.StatusInternalServerError, "server_error", "Internal server error.", false, nil)
		return
	}
	hasEnabledApp := runtime.UsingLegacy && runtime.LegacyConfig != nil
	if !hasEnabledApp {
		for _, app := range runtime.Apps {
			if app.Enabled {
				hasEnabledApp = true
				break
			}
		}
	}
	configured := runtime.Issuer != "" && hasEnabledApp
	logoRaw, logoURL := common.ResolveSub2APILogo(common.Logo, runtime.Issuer, system_setting.ServerAddress)
	c.JSON(http.StatusOK, gin.H{
		"configured":             configured,
		"protocol_version":       "2",
		"issuer":                 runtime.Issuer,
		"site_name":              common.SystemName,
		"logo_raw":               logoRaw,
		"logo_url":               logoURL,
		"quota_per_unit":         common.QuotaPerUnit,
		"quota_per_unit_decimal": decimal.NewFromFloat(common.QuotaPerUnit).String(),
		"supported_scopes": []string{
			common.Sub2APIScopeProfile,
			common.Sub2APIScopeLogin,
			common.Sub2APIScopeBalanceRead,
			common.Sub2APIScopeBalanceMigrate,
		},
		"supported_intents": []string{
			common.Sub2APIIntentLogin,
			common.Sub2APIIntentLink,
			common.Sub2APIIntentBalanceRead,
			common.Sub2APIIntentBalanceMigrate,
		},
		"endpoints": sub2APIEndpoints(runtime.Issuer),
	})
}

func ExchangeSub2APIPairing(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	if c.Request.URL.RawQuery != "" {
		writeSub2APIError(c, http.StatusBadRequest, "invalid_request", "Query parameters are not allowed.", false, nil)
		return
	}
	if !strings.HasPrefix(strings.ToLower(c.ContentType()), "application/json") {
		writeSub2APIError(c, http.StatusUnsupportedMediaType, "invalid_request", "Content-Type must be application/json.", false, nil)
		return
	}
	var req struct {
		PairingCode    string `json:"pairing_code"`
		TargetOrigin   string `json:"target_origin"`
		RedirectURI    string `json:"redirect_uri"`
		ExpectedIssuer string `json:"expected_issuer"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeSub2APIError(c, http.StatusBadRequest, "invalid_request", "Invalid pairing request payload.", false, nil)
		return
	}
	if strings.TrimSpace(req.PairingCode) == "" || strings.TrimSpace(req.TargetOrigin) == "" || strings.TrimSpace(req.RedirectURI) == "" {
		writeSub2APIError(c, http.StatusBadRequest, "invalid_request", "pairing_code, target_origin and redirect_uri are required.", false, nil)
		return
	}
	res, err := model.ExchangeSub2APIPairingCode(req.PairingCode, req.TargetOrigin, req.RedirectURI, req.ExpectedIssuer)
	if err != nil {
		switch {
		case errors.Is(err, model.ErrSub2APIPairingInvalid):
			writeSub2APIError(c, http.StatusBadRequest, "invalid_pairing_code", "The pairing code is invalid.", false, nil)
		case errors.Is(err, model.ErrSub2APIPairingUsed):
			writeSub2APIError(c, http.StatusConflict, "pairing_code_used", "The pairing code has already been used.", false, nil)
		case errors.Is(err, model.ErrSub2APIPairingExpired):
			writeSub2APIError(c, http.StatusGone, "pairing_code_expired", "The pairing code has expired or is no longer valid.", false, nil)
		case errors.Is(err, model.ErrSub2APIAppDisabled):
			writeSub2APIError(c, http.StatusForbidden, "app_disabled", "The OAuth application is disabled.", false, nil)
		case errors.Is(err, model.ErrSub2APISiteMismatch):
			writeSub2APIError(c, http.StatusForbidden, "site_mismatch", "target_origin does not match the registered application.", false, nil)
		case errors.Is(err, model.ErrSub2APIRedirectMismatch):
			writeSub2APIError(c, http.StatusForbidden, "redirect_uri_mismatch", "redirect_uri does not match the registered application.", false, nil)
		case errors.Is(err, model.ErrSub2APIIssuerMismatch):
			writeSub2APIError(c, http.StatusForbidden, "issuer_mismatch", "expected_issuer does not match this site.", false, nil)
		default:
			logger.LogError(c.Request.Context(), common.LogText("Sub2API pairing exchange failure: %s", err.Error()))
			writeSub2APIError(c, http.StatusInternalServerError, "server_error", "Internal server error.", false, nil)
		}
		return
	}

	logger.LogInfo(c.Request.Context(), common.LogText("Sub2API pairing exchange succeeded app_id=%d", res.App.Id))
	auditParams := map[string]any{
		"app_id":        res.App.Id,
		"app_name":      res.App.Name,
		"target_origin": res.App.TargetOrigin,
	}
	model.RecordAuditLog(c, model.AuditLog{
		UserId:     res.App.CreatedBy,
		ActorRole:  common.RoleRootUser,
		Category:   model.AuditCategoryOperation,
		Action:     "sub2api.pairing_exchange",
		AuthMethod: "oauth_pairing",
		Status:     http.StatusOK,
		Success:    true,
		Content:    auditContentEN("sub2api.pairing_exchange", auditParams),
		Other:      model.AuditOther{Op: &model.AuditOperation{Action: "sub2api.pairing_exchange", Params: auditParams}},
	})
	c.JSON(http.StatusOK, gin.H{
		"protocol_version": "2",
		"issuer":           res.Issuer,
		"app_id":           res.App.Id,
		"app_name":         res.App.Name,
		"client_id":        res.App.ClientID,
		"client_secret":    res.ClientSecret,
		"target_origin":    res.App.TargetOrigin,
		"redirect_uri":     res.App.RedirectURI,
		"allowed_scopes":   res.App.AllowedScopes(),
		"permissions":      sub2APIAppPermissionsPayload(res.App),
		"site":             sub2APISitePayload(res.Issuer),
		"endpoints":        sub2APIEndpoints(res.Issuer),
		"paired_at":        time.Now().Unix(),
	})
}

func TestSub2APIConnection(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	app, issuer, ok := authenticateSub2APIServerClient(c)
	if !ok {
		return
	}
	var req struct {
		RedirectURI    string   `json:"redirect_uri"`
		TargetOrigin   string   `json:"target_origin"`
		ExpectedIssuer string   `json:"expected_issuer"`
		RequiredScopes []string `json:"required_scopes"`
	}
	if !strings.HasPrefix(strings.ToLower(c.ContentType()), "application/json") || c.ShouldBindJSON(&req) != nil || strings.TrimSpace(req.RedirectURI) == "" {
		writeSub2APIError(c, http.StatusBadRequest, "invalid_request", "redirect_uri is required.", false, nil)
		return
	}

	issuerMatch := true
	if strings.TrimSpace(req.ExpectedIssuer) != "" {
		issuerMatch = common.NormalizeSub2APIOrigin(strings.TrimSpace(req.ExpectedIssuer)) == issuer
	}
	targetMatch := true
	if strings.TrimSpace(req.TargetOrigin) != "" {
		targetMatch = common.NormalizeSub2APIOrigin(strings.TrimSpace(req.TargetOrigin)) == app.TargetOrigin
	}
	redirectMatch := strings.TrimSpace(req.RedirectURI) == app.RedirectURI

	allowed := app.AllowedScopes()
	missingScopes := make([]string, 0)
	for _, scope := range req.RequiredScopes {
		trimmed := strings.TrimSpace(scope)
		if trimmed != "" && !slices.Contains(allowed, trimmed) {
			missingScopes = append(missingScopes, trimmed)
		}
	}
	scopesSatisfied := len(missingScopes) == 0
	allOK := issuerMatch && targetMatch && redirectMatch && scopesSatisfied

	c.JSON(http.StatusOK, gin.H{
		"ok":             allOK,
		"issuer":         issuer,
		"app_id":         app.Id,
		"app_name":       app.Name,
		"app_enabled":    app.Enabled,
		"target_origin":  app.TargetOrigin,
		"allowed_scopes": allowed,
		"permissions":    sub2APIAppPermissionsPayload(app),
		"checks": gin.H{
			"credentials_valid":   true,
			"app_enabled":         app.Enabled,
			"issuer_match":        issuerMatch,
			"target_origin_match": targetMatch,
			"redirect_uri_match":  redirectMatch,
			"scopes_satisfied":    scopesSatisfied,
		},
		"missing_scopes": missingScopes,
		"site":           sub2APISitePayload(issuer),
		"checked_at":     time.Now().Unix(),
	})
}

func IntrospectSub2APIGrant(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	app, issuer, ok := authenticateSub2APIServerClient(c)
	if !ok {
		return
	}
	rawToken := extractBearerToken(c)
	if rawToken == "" {
		var body struct {
			Token string `json:"token"`
		}
		_ = c.ShouldBindJSON(&body)
		rawToken = strings.TrimSpace(body.Token)
	}
	if rawToken == "" {
		c.JSON(http.StatusOK, gin.H{"active": false, "reason": "invalid_token", "reauthorize_required": true})
		return
	}
	validation, err := model.ValidateSub2APIOAuthGrant(app, issuer, rawToken)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"active":               false,
			"reason":               sub2APIGrantReason(err),
			"reauthorize_required": true,
		})
		return
	}
	displayName := validation.User.DisplayName
	if strings.TrimSpace(displayName) == "" {
		displayName = validation.User.Username
	}
	c.JSON(http.StatusOK, gin.H{
		"active":               true,
		"grant_id":             validation.Grant.GrantID,
		"grant_category":       validation.Grant.Category,
		"iss":                  issuer,
		"sub":                  model.FormatSub2APISubject(validation.User.Id),
		"preferred_username":   validation.User.Username,
		"display_name":         displayName,
		"granted_scopes":       validation.Grant.GetScopes(),
		"effective_scopes":     validation.EffectiveScopes,
		"expires_at":           validation.Grant.ExpiresAt,
		"reauthorize_required": false,
	})
}

func RevokeSub2APIGrant(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	app, _, ok := authenticateSub2APIServerClient(c)
	if !ok {
		return
	}
	rawToken := extractBearerToken(c)
	if rawToken == "" {
		var body struct {
			Token string `json:"token"`
		}
		_ = c.ShouldBindJSON(&body)
		rawToken = strings.TrimSpace(body.Token)
	}
	grantID, err := model.RevokeSub2APIOAuthGrantByToken(app.Id, rawToken, "client_revoked")
	if err != nil {
		writeSub2APIError(c, http.StatusInternalServerError, "server_error", "Internal server error.", false, nil)
		return
	}
	resp := gin.H{"revoked": true}
	if grantID != "" {
		resp["grant_id"] = grantID
		auditParams := map[string]any{
			"app_id":   app.Id,
			"app_name": app.Name,
			"grant_id": grantID,
		}
		model.RecordAuditLog(c, model.AuditLog{
			UserId:     app.CreatedBy,
			ActorRole:  common.RoleRootUser,
			Category:   model.AuditCategorySecurity,
			Action:     "sub2api.grant_revoke_client",
			AuthMethod: "oauth_client",
			Status:     http.StatusOK,
			Success:    true,
			Content:    auditContentEN("sub2api.grant_revoke_client", auditParams),
			Other:      model.AuditOther{Op: &model.AuditOperation{Action: "sub2api.grant_revoke_client", Params: auditParams}},
		})
	}
	c.JSON(http.StatusOK, resp)
}

func GetSub2APIBalance(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	app, issuer, ok := authenticateSub2APIServerClient(c)
	if !ok {
		return
	}
	rawToken := extractBearerToken(c)
	if rawToken == "" {
		writeSub2APIError(c, http.StatusUnauthorized, "invalid_token", "Bearer access token is required.", true, nil)
		return
	}
	validation, err := model.ValidateSub2APIOAuthGrant(app, issuer, rawToken)
	if err != nil {
		writeSub2APIGrantError(c, err)
		return
	}
	if !requireSub2APIGrantScopes(c, app, validation, common.Sub2APIScopeBalanceRead) {
		return
	}
	if expectedSub := strings.TrimSpace(c.Query("expected_sub")); expectedSub != "" && expectedSub != model.FormatSub2APISubject(validation.User.Id) {
		writeSub2APIError(c, http.StatusForbidden, "subject_mismatch", "expected_sub does not match the authorized user.", false, nil)
		return
	}
	available, err := model.GetSub2APIUserAvailableQuota(validation.User.Id)
	if err != nil {
		writeSub2APIError(c, http.StatusInternalServerError, "server_error", "Internal server error.", false, nil)
		return
	}
	_, availableUSD, err := model.ComputeSub2APIQuotaUSD(available, common.QuotaPerUnit)
	if err != nil {
		writeSub2APIError(c, http.StatusInternalServerError, "server_error", "Quota unit is misconfigured.", false, nil)
		return
	}
	canMigrate := app.HasScope(common.Sub2APIScopeBalanceMigrate) && slices.Contains(validation.EffectiveScopes, common.Sub2APIScopeBalanceMigrate)
	displayName := validation.User.DisplayName
	if strings.TrimSpace(displayName) == "" {
		displayName = validation.User.Username
	}
	c.JSON(http.StatusOK, gin.H{
		"iss":                    issuer,
		"sub":                    model.FormatSub2APISubject(validation.User.Id),
		"preferred_username":     validation.User.Username,
		"display_name":           displayName,
		"grant_id":               validation.Grant.GrantID,
		"grant_category":         validation.Grant.Category,
		"available_quota":        available,
		"available_usd":          availableUSD,
		"quota_per_unit":         common.QuotaPerUnit,
		"quota_per_unit_decimal": decimal.NewFromFloat(common.QuotaPerUnit).String(),
		"min_migrate_quota":      model.MinSub2APIMigrateQuota(common.QuotaPerUnit),
		"max_migrate_quota":      min(available, int64(common.MaxWalletQuota)),
		"can_migrate":            canMigrate,
		"effective_scopes":       validation.EffectiveScopes,
		"fetched_at":             time.Now().Unix(),
	})
}

func MigrateSub2APIBalance(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	app, issuer, ok := authenticateSub2APIServerClient(c)
	if !ok {
		return
	}
	rawToken := extractBearerToken(c)
	if rawToken == "" {
		writeSub2APIError(c, http.StatusUnauthorized, "invalid_token", "Bearer access token is required.", true, nil)
		return
	}
	validation, err := model.ValidateSub2APIOAuthGrant(app, issuer, rawToken)
	if err != nil {
		writeSub2APIGrantError(c, err)
		return
	}
	if !requireSub2APIGrantScopes(c, app, validation, common.Sub2APIScopeBalanceRead, common.Sub2APIScopeBalanceMigrate) {
		return
	}
	if !strings.HasPrefix(strings.ToLower(c.ContentType()), "application/json") {
		writeSub2APIError(c, http.StatusUnsupportedMediaType, "invalid_request", "Content-Type must be application/json.", false, nil)
		return
	}
	var req struct {
		IdempotencyKey        string   `json:"idempotency_key"`
		ExpectedSub           string   `json:"expected_sub"`
		AmountQuota           int64    `json:"amount_quota"`
		ExpectedQuotaPerUnit  *float64 `json:"expected_quota_per_unit"`
		ExpectedAmountUSD     string   `json:"expected_amount_usd"`
		UserConfirmed         bool     `json:"user_confirmed"`
		ConfirmationScope     string   `json:"confirmation_scope"`
		ConfirmedAt           int64    `json:"confirmed_at"`
		TargetAccountID       string   `json:"target_account_id"`
		TargetAccountUsername string   `json:"target_account_username"`
		Note                  string   `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeSub2APIError(c, http.StatusBadRequest, "invalid_request", "Invalid balance migration payload.", false, nil)
		return
	}

	res, err := model.ExecuteSub2APIBalanceMigration(model.Sub2APIBalanceMigrationInput{
		App:                   app,
		Issuer:                issuer,
		Grant:                 validation.Grant,
		IdempotencyKey:        req.IdempotencyKey,
		ExpectedSub:           req.ExpectedSub,
		AmountQuota:           req.AmountQuota,
		ExpectedQuotaPerUnit:  req.ExpectedQuotaPerUnit,
		ExpectedAmountUSD:     req.ExpectedAmountUSD,
		UserConfirmed:         req.UserConfirmed,
		ConfirmationScope:     req.ConfirmationScope,
		ConfirmedAt:           req.ConfirmedAt,
		TargetAccountID:       req.TargetAccountID,
		TargetAccountUsername: req.TargetAccountUsername,
		Note:                  req.Note,
		RequestID:             c.GetString(common.RequestIdKey),
	})
	if err != nil {
		switch {
		case errors.Is(err, model.ErrSub2APIMigrationInvalidRequest):
			writeSub2APIError(c, http.StatusBadRequest, "invalid_request", "Invalid balance migration parameters.", false, nil)
		case errors.Is(err, model.ErrSub2APIMigrationSubjectMismatch):
			writeSub2APIError(c, http.StatusForbidden, "subject_mismatch", "expected_sub does not match the authorized user.", false, nil)
		case errors.Is(err, model.ErrSub2APIMigrationConfirmationReq):
			writeSub2APIError(c, http.StatusBadRequest, "confirmation_required", "Explicit user confirmation for balance:migrate is required.", false, nil)
		case errors.Is(err, model.ErrSub2APIMigrationConfirmationExpired):
			writeSub2APIError(c, http.StatusBadRequest, "confirmation_expired", "User confirmation timestamp is missing or expired.", false, nil)
		case errors.Is(err, model.ErrSub2APIMigrationQuotaRateChanged):
			writeSub2APIError(c, http.StatusBadRequest, "quota_rate_changed", "Quota conversion rate changed; refresh balance and re-confirm.", false, nil)
		case errors.Is(err, model.ErrSub2APIMigrationInvalidAmount):
			writeSub2APIError(c, http.StatusBadRequest, "invalid_amount", "Migration amount is invalid or truncates to zero at 6 decimals.", false, nil)
		case errors.Is(err, model.ErrSub2APIMigrationIdempotencyConflict):
			writeSub2APIError(c, http.StatusConflict, "idempotency_key_conflict", "idempotency_key was already used with different migration parameters.", false, nil)
		case errors.Is(err, model.ErrSub2APIMigrationInsufficientBalance):
			avail := int64(0)
			if res != nil {
				avail = res.AvailableQuota
			}
			c.JSON(http.StatusUnprocessableEntity, gin.H{
				"error":                "insufficient_balance",
				"error_description":    "Insufficient available balance.",
				"reauthorize_required": false,
				"available_quota":      avail,
				"requested_quota":      req.AmountQuota,
				"quota_per_unit":       common.QuotaPerUnit,
			})
		case errors.Is(err, model.ErrSub2APIUserDisabled), errors.Is(err, model.ErrSub2APIUserAuthInvalid):
			writeSub2APIGrantError(c, err)
		default:
			logger.LogError(c.Request.Context(), common.LogText("Sub2API balance migration failure: %s", err.Error()))
			writeSub2APIError(c, http.StatusInternalServerError, "server_error", "Internal server error.", false, nil)
		}
		return
	}
	if !res.IdempotentReplay {
		actorRole := validation.User.Role
		if actorRole == 0 {
			actorRole = common.RoleCommonUser
		}
		auditParams := map[string]any{
			"migration_id":      res.Migration.MigrationID,
			"idempotency_key":   res.Migration.IdempotencyKey,
			"app_id":            app.Id,
			"app_name":          app.Name,
			"amount_quota":      res.Migration.AmountQuota,
			"amount_usd":        res.Migration.AmountUSD,
			"target_account_id": res.Migration.TargetAccountID,
		}
		model.RecordAuditLog(c, model.AuditLog{
			UserId:     res.Migration.UserID,
			Username:   res.Migration.Username,
			ActorRole:  actorRole,
			Category:   model.AuditCategoryOperation,
			Action:     "sub2api.balance_migrate",
			AuthMethod: "oauth_grant",
			Status:     http.StatusOK,
			Success:    true,
			Content:    auditContentEN("sub2api.balance_migrate", auditParams),
			Other:      model.AuditOther{Op: &model.AuditOperation{Action: "sub2api.balance_migrate", Params: auditParams}},
		})
	}
	c.JSON(http.StatusOK, formatSub2APIMigrationResponse(res.Migration, res.IdempotentReplay))
}

func querySub2APIBalanceMigration(c *gin.Context, byID bool) {
	setSub2APISecurityHeaders(c)
	app, issuer, ok := authenticateSub2APIServerClient(c)
	if !ok {
		return
	}
	rawToken := extractBearerToken(c)
	if rawToken == "" {
		writeSub2APIError(c, http.StatusUnauthorized, "invalid_token", "Bearer access token is required.", true, nil)
		return
	}
	validation, err := model.ValidateSub2APIOAuthGrant(app, issuer, rawToken)
	if err != nil {
		writeSub2APIGrantError(c, err)
		return
	}
	// Minimum exposure: identity-only (profile/login) tokens must never read
	// migration balance details.
	if !requireSub2APIGrantScopes(c, app, validation, common.Sub2APIScopeBalanceRead) {
		return
	}
	if expectedSub := strings.TrimSpace(c.Query("expected_sub")); expectedSub != "" && expectedSub != model.FormatSub2APISubject(validation.User.Id) {
		writeSub2APIError(c, http.StatusForbidden, "subject_mismatch", "expected_sub does not match the authorized user.", false, nil)
		return
	}
	var migration *model.Sub2APIBalanceMigration
	if byID {
		migration, err = model.GetSub2APIBalanceMigrationByID(app.Id, validation.User.Id, c.Param("migration_id"))
	} else {
		migration, err = model.GetSub2APIBalanceMigrationByKey(app.Id, validation.User.Id, c.Param("idempotency_key"))
	}
	if err != nil {
		if errors.Is(err, model.ErrSub2APIMigrationNotFound) {
			writeSub2APIError(c, http.StatusNotFound, "migration_not_found", "No committed migration record was found for this key.", false, nil)
			return
		}
		writeSub2APIError(c, http.StatusInternalServerError, "server_error", "Internal server error.", false, nil)
		return
	}
	c.JSON(http.StatusOK, formatSub2APIMigrationResponse(migration, false))
}

func GetSub2APIBalanceMigrationByKey(c *gin.Context) {
	querySub2APIBalanceMigration(c, false)
}

func GetSub2APIBalanceMigrationByID(c *gin.Context) {
	querySub2APIBalanceMigration(c, true)
}
