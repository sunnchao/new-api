package controller

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var sub2APIVerifier = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

func setSub2APISecurityHeaders(c *gin.Context) {
	setAuthNoStore(c)
	c.Header("Pragma", "no-cache")
	c.Header("Referrer-Policy", "no-referrer")
}

func sub2APIFlowError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrAuthFlowExpired), errors.Is(err, model.ErrAuthFlowConsumed), errors.Is(err, model.ErrAuthFlowInvalid),
		errors.Is(err, model.ErrUserSessionInactive), errors.Is(err, gorm.ErrRecordNotFound):
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant"})
	case errors.Is(err, model.ErrSub2APIAppDisabled):
		writeSub2APIError(c, http.StatusForbidden, "app_disabled", "The OAuth application is disabled.", false, nil)
	case errors.Is(err, model.ErrSub2APIPermissionDenied):
		writeSub2APIError(c, http.StatusForbidden, "permission_denied", "The OAuth application does not allow the requested permissions.", false, nil)
	case errors.Is(err, model.ErrSub2APIAppNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "unauthorized_client"})
	default:
		logger.LogError(c.Request.Context(), common.LogText("Sub2API SSO storage failure (%s)", c.FullPath()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
	}
}

func hasSingleSSOFields(values url.Values, fields ...string) bool {
	for _, field := range fields {
		if len(values[field]) != 1 || values.Get(field) == "" {
			return false
		}
	}
	return true
}

func parseSub2APIClientCredentials(c *gin.Context, formID, formSecret string) (clientID, clientSecret string, ok bool) {
	hasForm := formID != "" || formSecret != ""
	basicID, basicSecret, hasBasic := c.Request.BasicAuth()
	headerID := strings.TrimSpace(c.GetHeader("X-Chirou-Client-Id"))
	headerSecret := c.GetHeader("X-Chirou-Client-Secret")
	hasHeader := headerID != "" || headerSecret != ""

	sources := 0
	if hasForm {
		sources++
		clientID, clientSecret = formID, formSecret
	}
	if hasBasic {
		sources++
		clientID, clientSecret = basicID, basicSecret
	}
	if hasHeader {
		sources++
		clientID, clientSecret = headerID, headerSecret
	}
	if sources != 1 || clientID == "" || clientSecret == "" {
		return "", "", false
	}
	return clientID, clientSecret, true
}

func AuthorizeSub2API(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	runtime, err := model.GetSub2APIOAuthRuntime()
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}
	if runtime.Issuer == "" || (runtime.UsingLegacy && runtime.LegacyConfig == nil) || (!runtime.UsingLegacy && len(runtime.Apps) == 0) {
		c.JSON(http.StatusNotFound, gin.H{"error": "unauthorized_client"})
		return
	}

	params, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || !hasSingleSSOFields(params, "response_type", "client_id", "redirect_uri", "state", "code_challenge", "code_challenge_method") ||
		params.Get("response_type") != "code" || params.Get("code_challenge_method") != "S256" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	if len(params["scope"]) > 1 || len(params["intent"]) > 1 || len(params["prompt"]) > 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	if prompt := strings.TrimSpace(params.Get("prompt")); prompt != "" && prompt != "consent" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}

	clientID := params.Get("client_id")
	client, _, err := model.ResolveSub2APIClientByID(clientID)
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}
	if client == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	if !client.Enabled {
		writeSub2APIError(c, http.StatusForbidden, "app_disabled", "The OAuth application is disabled.", false, nil)
		return
	}
	if params.Get("redirect_uri") != client.RedirectURI {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}

	scopes, intent, category, legacyMode, err := common.ParseAndValidateSub2APIScopes(params.Get("scope"), params.Get("intent"))
	if err != nil {
		writeSub2APIError(c, http.StatusBadRequest, "invalid_scope", "The requested scope or intent is invalid.", false, nil)
		return
	}
	if !legacyMode {
		if client.IsLegacyEnv {
			for _, scope := range scopes {
				if scope != common.Sub2APIScopeProfile && scope != common.Sub2APIScopeLogin {
					writeSub2APIError(c, http.StatusForbidden, "permission_denied", "Legacy SSO environment configuration only supports profile and login scopes.", false, nil)
					return
				}
			}
		} else {
			for _, scope := range scopes {
				if !client.HasScope(scope) {
					writeSub2APIError(c, http.StatusForbidden, "permission_denied", "The OAuth application does not allow the requested scope.", false, []string{scope})
					return
				}
			}
		}
	}

	state, challenge := params.Get("state"), params.Get("code_challenge")
	digest, err := base64.RawURLEncoding.Strict().DecodeString(challenge)
	if err != nil || len(challenge) != 43 || len(digest) != sha256.Size ||
		!utf8.ValidString(state) || strings.TrimSpace(state) == "" || len(state) > 4096 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	payload, err := common.Marshal(model.Sub2APIAuthorization{
		Issuer: client.Issuer, ClientID: client.ClientID, RedirectURI: client.RedirectURI,
		State: state, Challenge: challenge, Method: "S256",
		AppID: client.AppID(), AppName: client.AppName, TargetOrigin: client.TargetOrigin,
		ConfigVersion: client.ConfigVersion, SecretVersion: client.SecretVersion,
		Scopes: scopes, Intent: intent, Category: category, LegacyMode: legacyMode,
	})
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}
	requestID, _, err := model.CreateAuthFlow(model.AuthFlowCreate{
		Purpose: model.AuthFlowPurposeSub2APIConsent, Payload: string(payload), ExpiresAt: time.Now().Add(common.Sub2APIConsentTTL),
	})
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}
	// Only a random request reference crosses the dashboard's login/MFA
	// redirect. The client, callback and state remain on the server.
	c.Redirect(http.StatusSeeOther, "/sso/sub2api/consent?request="+requestID)
}

func sub2APICSRF(requestID string, identity service.AuthIdentity) string {
	binding := fmt.Sprintf("%d:%s:%d:%d:%s", identity.UserID, identity.SessionID, identity.UserAuthVersion, identity.SessionVersion, requestID)
	return common.GenerateHMACWithKey([]byte("sub2api-consent-v1:"+common.SessionSecret), binding)
}

func GetSub2APIConsent(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	runtime, err := model.GetSub2APIOAuthRuntime()
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}
	if runtime.Issuer == "" || (runtime.UsingLegacy && runtime.LegacyConfig == nil) || (!runtime.UsingLegacy && len(runtime.Apps) == 0) {
		c.JSON(http.StatusNotFound, gin.H{"error": "unauthorized_client"})
		return
	}
	identity, ok := requireBrowserSession(c)
	if !ok {
		return
	}
	requestID := c.Query("request")
	authorization, client, err := model.GetSub2APIConsentFlow(requestID)
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}

	if authorization.LegacyMode || client.IsLegacyEnv {
		c.JSON(http.StatusOK, gin.H{
			"client_origin": client.RedirectOrigin,
			"username":      c.GetString("username"),
			"csrf_token":    sub2APICSRF(requestID, identity),
		})
		return
	}

	requestedScopes := authorization.Scopes
	if len(requestedScopes) == 0 {
		requestedScopes = []string{common.Sub2APIScopeLogin, common.Sub2APIScopeProfile}
	}
	existingScopes := []string{}
	if !client.IsLegacyEnv && authorization.Category != "" {
		if active := model.GetActiveSub2APIGrantScopes(client.App, client.Issuer, identity.UserID, authorization.Category); len(active) > 0 {
			existingScopes = active
		}
	}
	newScopes := make([]string, 0, len(requestedScopes))
	for _, s := range requestedScopes {
		if !slices.Contains(existingScopes, s) {
			newScopes = append(newScopes, s)
		}
	}
	_, logoURL := common.ResolveSub2APILogo(common.Logo, client.Issuer, system_setting.ServerAddress)
	displayName := c.GetString("username")
	var user model.User
	if err := model.DB.Select("display_name", "username").First(&user, identity.UserID).Error; err == nil {
		if strings.TrimSpace(user.DisplayName) != "" {
			displayName = user.DisplayName
		}
	}
	intent := authorization.Intent
	if intent == "" {
		intent = common.Sub2APIIntentLogin
	}
	category := authorization.Category
	if category == "" {
		category = common.Sub2APIGrantCategoryIdentity
	}
	c.JSON(http.StatusOK, gin.H{
		"app_name":                client.AppName,
		"client_origin":           client.RedirectOrigin,
		"target_origin":           client.TargetOrigin,
		"username":                c.GetString("username"),
		"display_name":            displayName,
		"user_id":                 identity.UserID,
		"intent":                  intent,
		"grant_category":          category,
		"requested_scopes":        requestedScopes,
		"existing_granted_scopes": existingScopes,
		"new_scopes":              newScopes,
		"site_name":               common.SystemName,
		"site_logo_url":           logoURL,
		"csrf_token":              sub2APICSRF(requestID, identity),
	})
}

func DecideSub2APIConsent(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	runtime, err := model.GetSub2APIOAuthRuntime()
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}
	if runtime.Issuer == "" || (runtime.UsingLegacy && runtime.LegacyConfig == nil) || (!runtime.UsingLegacy && len(runtime.Apps) == 0) {
		c.JSON(http.StatusNotFound, gin.H{"error": "unauthorized_client"})
		return
	}
	identity, ok := requireBrowserSession(c)
	if !ok {
		return
	}
	var decision struct {
		RequestID string `json:"request"`
		CSRF      string `json:"csrf_token"`
		Action    string `json:"action"`
	}
	if c.ContentType() != "application/json" || c.ShouldBindJSON(&decision) != nil || decision.RequestID == "" ||
		(decision.Action != "approve" && decision.Action != "cancel") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	_, client, err := model.GetSub2APIConsentFlow(decision.RequestID)
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}
	if len(c.Request.Header.Values("Origin")) != 1 || c.GetHeader("Origin") != client.Issuer ||
		subtle.ConstantTimeCompare([]byte(decision.CSRF), []byte(sub2APICSRF(decision.RequestID, identity))) != 1 {
		c.JSON(http.StatusForbidden, gin.H{"error": "access_denied"})
		return
	}
	state, code, err := model.DecideSub2APIConsent(decision.RequestID, client, identity, decision.Action == "approve")
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}
	result := url.Values{"state": {state}}
	if decision.Action == "approve" {
		result.Set("code", code)
	} else {
		result.Set("error", "access_denied")
	}
	// Leave the registered path and any fixed query bytes intact. The SPA
	// performs a top-level navigation so a credentialed XHR never follows it.
	separator := "?"
	if strings.Contains(client.RedirectURI, "?") {
		separator = "&"
	}
	logger.LogInfo(c.Request.Context(), common.LogText("Sub2API SSO decision=%s user_id=%d app_id=%d", decision.Action, identity.UserID, client.AppID()))
	c.JSON(http.StatusOK, gin.H{"redirect_uri": client.RedirectURI + separator + result.Encode()})
}

func ExchangeSub2API(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	runtime, err := model.GetSub2APIOAuthRuntime()
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}
	if runtime.Issuer == "" || (runtime.UsingLegacy && runtime.LegacyConfig == nil) || (!runtime.UsingLegacy && len(runtime.Apps) == 0) {
		c.JSON(http.StatusNotFound, gin.H{"error": "unauthorized_client"})
		return
	}
	contentType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || contentType != "application/x-www-form-urlencoded" {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"error": "invalid_request"})
		return
	}
	if c.Request.URL.RawQuery != "" || c.Request.ParseForm() != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	form := c.Request.PostForm
	if !hasSingleSSOFields(form, "grant_type", "redirect_uri", "code", "code_verifier") ||
		len(form["client_id"]) > 1 || len(form["client_secret"]) > 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	clientID, clientSecret, credOK := parseSub2APIClientCredentials(c, form.Get("client_id"), form.Get("client_secret"))
	if !credOK {
		// Keep legacy 400 when neither form nor header credentials were sent.
		if len(form["client_id"]) == 0 && len(form["client_secret"]) == 0 && c.GetHeader("Authorization") == "" &&
			c.GetHeader("X-Chirou-Client-Id") == "" && c.GetHeader("X-Chirou-Client-Secret") == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
			return
		}
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_client"})
		return
	}
	client, _, err := model.AuthenticateSub2APIClient(clientID, clientSecret)
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}
	if client == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_client"})
		return
	}
	if !client.Enabled {
		writeSub2APIError(c, http.StatusForbidden, "app_disabled", "The OAuth application is disabled.", false, nil)
		return
	}
	if form.Get("grant_type") != "authorization_code" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported_grant_type"})
		return
	}
	verifier := form.Get("code_verifier")
	if form.Get("redirect_uri") != client.RedirectURI || !sub2APIVerifier.MatchString(verifier) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant"})
		return
	}
	digest := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	result, err := model.ExchangeSub2APICode(form.Get("code"), challenge, client)
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}
	logger.LogInfo(c.Request.Context(), common.LogText("Sub2API SSO exchange succeeded user_id=%d app_id=%d", result.User.Id, client.AppID()))

	if result.Authorization.LegacyMode || client.IsLegacyEnv || result.Grant == nil {
		c.JSON(http.StatusOK, gin.H{
			"iss":                client.Issuer,
			"sub":                strconv.Itoa(result.User.Id),
			"preferred_username": result.User.Username,
		})
		return
	}
	grantedScopes := result.Grant.GetScopes()
	actorRole := result.User.Role
	if actorRole == 0 {
		actorRole = common.RoleCommonUser
	}
	auditParams := map[string]any{
		"app_id":         client.AppID(),
		"app_name":       client.AppName,
		"grant_id":       result.Grant.GrantID,
		"grant_category": result.Grant.Category,
		"scopes":         grantedScopes,
		"intent":         result.Grant.LastIntent,
	}
	model.RecordAuditLog(c, model.AuditLog{
		UserId:     result.User.Id,
		Username:   result.User.Username,
		ActorRole:  actorRole,
		Category:   model.AuditCategorySecurity,
		Action:     "sub2api.grant_issue",
		AuthMethod: "oauth_code",
		Status:     http.StatusOK,
		Success:    true,
		Content:    auditContentEN("sub2api.grant_issue", auditParams),
		Other:      model.AuditOther{Op: &model.AuditOperation{Action: "sub2api.grant_issue", Params: auditParams}},
	})
	displayName := result.User.DisplayName
	if strings.TrimSpace(displayName) == "" {
		displayName = result.User.Username
	}
	c.JSON(http.StatusOK, gin.H{
		"iss":                client.Issuer,
		"sub":                strconv.Itoa(result.User.Id),
		"preferred_username": result.User.Username,
		"display_name":       displayName,
		"token_type":         "Bearer",
		"access_token":       result.AccessToken,
		"expires_in":         int64(common.Sub2APIGrantTTL.Seconds()),
		"expires_at":         result.Grant.ExpiresAt,
		"scope":              strings.Join(grantedScopes, " "),
		"scopes":             grantedScopes,
		"grant_id":           result.Grant.GrantID,
		"grant_category":     result.Grant.Category,
		"intent":             result.Grant.LastIntent,
	})
}
