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
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var sub2APIVerifier = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

func sub2APIConfig(c *gin.Context) *common.Sub2APISSOConfig {
	setAuthNoStore(c)
	c.Header("Pragma", "no-cache")
	c.Header("Referrer-Policy", "no-referrer")
	config := common.LoadSub2APISSOConfig()
	if config == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "unauthorized_client"})
	}
	return config
}

func sub2APIFlowError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrAuthFlowExpired), errors.Is(err, model.ErrAuthFlowConsumed), errors.Is(err, model.ErrAuthFlowInvalid),
		errors.Is(err, model.ErrUserSessionInactive), errors.Is(err, gorm.ErrRecordNotFound):
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant"})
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

func AuthorizeSub2API(c *gin.Context) {
	config := sub2APIConfig(c)
	if config == nil {
		return
	}
	params, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || !hasSingleSSOFields(params, "response_type", "client_id", "redirect_uri", "state", "code_challenge", "code_challenge_method") ||
		params.Get("client_id") != config.ClientID || params.Get("redirect_uri") != config.RedirectURI ||
		params.Get("response_type") != "code" || params.Get("code_challenge_method") != "S256" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	state, challenge := params.Get("state"), params.Get("code_challenge")
	digest, err := base64.RawURLEncoding.Strict().DecodeString(challenge)
	if err != nil || len(challenge) != 43 || len(digest) != sha256.Size ||
		!utf8.ValidString(state) || strings.TrimSpace(state) == "" || len(state) > 4096 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	payload, err := common.Marshal(model.Sub2APIAuthorization{
		Issuer: config.Issuer, ClientID: config.ClientID, RedirectURI: config.RedirectURI,
		State: state, Challenge: challenge, Method: "S256",
	})
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}
	requestID, _, err := model.CreateAuthFlow(model.AuthFlowCreate{
		Purpose: model.AuthFlowPurposeSub2APIConsent, Payload: string(payload), ExpiresAt: time.Now().Add(10 * time.Minute),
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
	config := sub2APIConfig(c)
	if config == nil {
		return
	}
	identity, ok := requireBrowserSession(c)
	if !ok {
		return
	}
	requestID := c.Query("request")
	if err := model.CheckSub2APIConsent(requestID, config); err != nil {
		sub2APIFlowError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"client_origin": config.RedirectOrigin, "username": c.GetString("username"),
		"csrf_token": sub2APICSRF(requestID, identity),
	})
}

func DecideSub2APIConsent(c *gin.Context) {
	config := sub2APIConfig(c)
	if config == nil {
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
	if len(c.Request.Header.Values("Origin")) != 1 || c.GetHeader("Origin") != config.Issuer ||
		subtle.ConstantTimeCompare([]byte(decision.CSRF), []byte(sub2APICSRF(decision.RequestID, identity))) != 1 {
		c.JSON(http.StatusForbidden, gin.H{"error": "access_denied"})
		return
	}
	state, code, err := model.DecideSub2APIConsent(decision.RequestID, config, identity, decision.Action == "approve")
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
	if strings.Contains(config.RedirectURI, "?") {
		separator = "&"
	}
	logger.LogInfo(c.Request.Context(), common.LogText("Sub2API SSO decision=%s user_id=%d", decision.Action, identity.UserID))
	c.JSON(http.StatusOK, gin.H{"redirect_uri": config.RedirectURI + separator + result.Encode()})
}

func ExchangeSub2API(c *gin.Context) {
	config := sub2APIConfig(c)
	if config == nil {
		return
	}
	contentType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || contentType != "application/x-www-form-urlencoded" {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"error": "invalid_request"})
		return
	}
	if c.Request.URL.RawQuery != "" || c.Request.ParseForm() != nil ||
		!hasSingleSSOFields(c.Request.PostForm, "grant_type", "client_id", "client_secret", "redirect_uri", "code", "code_verifier") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	form := c.Request.PostForm
	if !config.AuthenticateClient(form.Get("client_id"), form.Get("client_secret")) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_client"})
		return
	}
	if form.Get("grant_type") != "authorization_code" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported_grant_type"})
		return
	}
	verifier := form.Get("code_verifier")
	if form.Get("redirect_uri") != config.RedirectURI || !sub2APIVerifier.MatchString(verifier) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant"})
		return
	}
	digest := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	id, username, err := model.ExchangeSub2APICode(form.Get("code"), challenge, config)
	if err != nil {
		sub2APIFlowError(c, err)
		return
	}
	logger.LogInfo(c.Request.Context(), common.LogText("Sub2API SSO exchange succeeded user_id=%d", id))
	c.JSON(http.StatusOK, gin.H{"iss": config.Issuer, "sub": strconv.Itoa(id), "preferred_username": username})
}
