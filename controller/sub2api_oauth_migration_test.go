package controller

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	migTestIssuer   = "https://chirou.example"
	migTestOriginA  = "https://sub-a.example"
	migTestCallback = "https://sub-a.example/newapi/callback"
	migTestOriginB  = "https://sub-b.example"
	migTestCallB    = "https://sub-b.example/newapi/callback"
)

type migFixture struct {
	engine      *gin.Engine
	admin       *model.User
	adminAccess string
	user        *model.User
	userAccess  string
}

func newSub2APIMigrationFixture(t *testing.T, explicitSecrets bool) migFixture {
	t.Helper()
	if explicitSecrets {
		t.Setenv("SESSION_SECRET", "test-session-secret-explicit")
		t.Setenv("CRYPTO_SECRET", "test-crypto-secret-explicit")
	} else {
		t.Setenv("SESSION_SECRET", "")
		t.Setenv("CRYPTO_SECRET", "")
	}
	t.Setenv("SUB2API_SSO_ENABLED", "false")

	prevLogo := common.Logo
	prevName := common.SystemName
	prevUnit := common.QuotaPerUnit
	prevRedis := common.RedisEnabled
	prevBatch := common.BatchUpdateEnabled
	common.Logo = ""
	common.SystemName = "Chirou API Test"
	common.QuotaPerUnit = 500000
	common.RedisEnabled = false
	common.BatchUpdateEnabled = false
	t.Cleanup(func() {
		common.Logo = prevLogo
		common.SystemName = prevName
		common.QuotaPerUnit = prevUnit
		common.RedisEnabled = prevRedis
		common.BatchUpdateEnabled = prevBatch
	})

	middleware.ResetSub2APIRateLimitForTest()

	user, userIdentity := setupSecurityEnrollmentTest(t)
	require.NoError(t, model.DB.AutoMigrate(
		&model.Option{},
		&model.SystemTask{},
		&model.LoginEncryptionKey{},
		&model.Sub2APIOAuthApp{},
		&model.Sub2APIOAuthGrant{},
		&model.Sub2APIBalanceMigration{},
	))
	require.NoError(t, model.LOG_DB.AutoMigrate(&model.Log{}))
	require.NoError(t, model.DB.Model(user).Update("quota", 10_000_000).Error)
	require.NoError(t, model.ReloadSub2APIOAuthCache())

	userAccess, _, err := service.IssueAccessToken(userIdentity)
	require.NoError(t, err)

	admin := &model.User{
		Username: "root-admin", DisplayName: "Root Admin", Password: "hashed-placeholder",
		Role: common.RoleRootUser, Status: common.UserStatusEnabled, Group: "default",
		AffCode: "root-aff-code", AuthVersion: 1,
	}
	require.NoError(t, model.DB.Create(admin).Error)
	adminSession, err := service.CreateLoginSession(admin.Id, "password", "127.0.0.1", "admin-test")
	require.NoError(t, err)

	engine := gin.New()
	engine.GET("/sso/sub2api/authorize", AuthorizeSub2API)
	api := engine.Group("/api")
	{
		api.GET("/sso/sub2api/metadata", GetSub2APIMetadata)
		api.GET("/sso/sub2api/consent", middleware.UserAuth(), GetSub2APIConsent)
		api.POST("/sso/sub2api/consent", middleware.UserAuth(), DecideSub2APIConsent)
		api.POST("/sso/sub2api/exchange", ExchangeSub2API)
		api.POST("/sso/sub2api/pairing/exchange", middleware.Sub2APIPairingRateLimit(), ExchangeSub2APIPairing)
		api.POST("/sso/sub2api/connection/test", middleware.Sub2APIConnectionTestRateLimit(), TestSub2APIConnection)
		api.POST("/sso/sub2api/grants/introspect", IntrospectSub2APIGrant)
		api.POST("/sso/sub2api/grants/revoke", RevokeSub2APIGrant)
		api.GET("/sso/sub2api/balance", GetSub2APIBalance)
		api.POST("/sso/sub2api/balance/migrate", MigrateSub2APIBalance)
		api.GET("/sso/sub2api/balance/migrations/by-id/:migration_id", GetSub2APIBalanceMigrationByID)
		api.GET("/sso/sub2api/balance/migrations/:idempotency_key", GetSub2APIBalanceMigrationByKey)

		self := api.Group("/user", middleware.UserAuth())
		{
			self.GET("/oauth/sub2api/grants", GetSelfSub2APIOAuthGrants)
			self.DELETE("/oauth/sub2api/grants/:id", RevokeSelfSub2APIOAuthGrant)
			self.POST("/oauth/sub2api/grants/:id/revoke", RevokeSelfSub2APIOAuthGrant)
		}

		adminGroup := api.Group("/sub2api-oauth", middleware.RootAuth())
		{
			adminGroup.GET("/settings", AdminGetSub2APIOAuthSettings)
			adminGroup.PUT("/settings", AdminUpdateSub2APIOAuthSettings)
			adminGroup.GET("/apps", AdminListSub2APIOAuthApps)
			adminGroup.POST("/apps", AdminCreateSub2APIOAuthApp)
			adminGroup.PUT("/apps/:id", AdminUpdateSub2APIOAuthApp)
			adminGroup.POST("/apps/:id/status", AdminToggleSub2APIOAuthAppStatus)
			adminGroup.POST("/apps/:id/reset-secret", AdminResetSub2APIOAuthAppSecret)
			adminGroup.DELETE("/apps/:id", AdminDeleteSub2APIOAuthApp)
			adminGroup.POST("/apps/:id/pairing-code", AdminCreateSub2APIPairingCode)
			adminGroup.GET("/apps/:id/grants", AdminListSub2APIOAuthAppGrants)
			adminGroup.DELETE("/grants/:grant_id", AdminRevokeSub2APIOAuthGrant)
			adminGroup.POST("/apps/:id/grants/revoke-all", AdminRevokeAllSub2APIOAuthAppGrants)
			adminGroup.GET("/migrations", AdminListSub2APIBalanceMigrations)
		}
	}

	return migFixture{
		engine: engine, admin: admin, adminAccess: adminSession.AccessToken,
		user: user, userAccess: userAccess,
	}
}

func (f migFixture) doJSON(method, target, body, bearer string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, req)
	return rec
}

func (f migFixture) saveIssuer(t *testing.T, issuer string) {
	t.Helper()
	payload, _ := common.Marshal(map[string]string{"issuer": issuer})
	rec := f.doJSON(http.MethodPut, "/api/sub2api-oauth/settings", string(payload), f.adminAccess, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"success":true`, rec.Body.String())
}

func (f migFixture) createApp(t *testing.T, name, targetOrigin, redirectURI string, balRead, balMigrate bool) (model.Sub2APIOAuthApp, string) {
	t.Helper()
	body, _ := common.Marshal(map[string]any{
		"mode":                  "generate",
		"name":                  name,
		"target_origin":         targetOrigin,
		"redirect_uri":          redirectURI,
		"enabled":               true,
		"allow_profile":         true,
		"allow_login_link":      true,
		"allow_balance_read":    balRead,
		"allow_balance_migrate": balMigrate,
	})
	rec := f.doJSON(http.MethodPost, "/api/sub2api-oauth/apps", string(body), f.adminAccess, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"success":true`, rec.Body.String())
	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			App          model.Sub2APIOAuthApp `json:"app"`
			ClientSecret string                `json:"client_secret"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
	require.True(t, resp.Success)
	require.NotEmpty(t, resp.Data.ClientSecret)
	return resp.Data.App, resp.Data.ClientSecret
}

func (f migFixture) issueGrant(t *testing.T, clientID, clientSecret, redirectURI, scope, intent string, legacy bool) (map[string]any, string) {
	t.Helper()
	verifier := ssoVerifier
	digest := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {redirectURI},
		"state":                 {"state-123"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	if !legacy {
		if scope != "" {
			q.Set("scope", scope)
		}
		if intent != "" {
			q.Set("intent", intent)
		}
	}
	start := f.doJSON(http.MethodGet, "/sso/sub2api/authorize?"+q.Encode(), "", "", nil)
	require.Equal(t, http.StatusSeeOther, start.Code, start.Body.String())
	loc, err := url.Parse(start.Header().Get("Location"))
	require.NoError(t, err)
	requestID := loc.Query().Get("request")
	require.NotEmpty(t, requestID)

	preview := f.doJSON(http.MethodGet, "/api/sso/sub2api/consent?request="+requestID, "", f.userAccess, nil)
	require.Equal(t, http.StatusOK, preview.Code, preview.Body.String())
	var prevObj map[string]any
	require.NoError(t, common.Unmarshal(preview.Body.Bytes(), &prevObj))
	csrf, _ := prevObj["csrf_token"].(string)
	require.NotEmpty(t, csrf)

	decideBody, _ := common.Marshal(map[string]string{
		"request": requestID, "csrf_token": csrf, "action": "approve",
	})
	dec := f.doJSON(http.MethodPost, "/api/sso/sub2api/consent", string(decideBody), f.userAccess, map[string]string{"Origin": migTestIssuer})
	require.Equal(t, http.StatusOK, dec.Code, dec.Body.String())
	var decObj map[string]string
	require.NoError(t, common.Unmarshal(dec.Body.Bytes(), &decObj))
	cbURL, err := url.Parse(decObj["redirect_uri"])
	require.NoError(t, err)
	code := cbURL.Query().Get("code")
	require.NotEmpty(t, code)

	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"redirect_uri":  {redirectURI},
		"code":          {code},
		"code_verifier": {verifier},
	}
	exReq := httptest.NewRequest(http.MethodPost, "/api/sso/sub2api/exchange", strings.NewReader(form.Encode()))
	exReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	exRec := httptest.NewRecorder()
	f.engine.ServeHTTP(exRec, exReq)
	require.Equal(t, http.StatusOK, exRec.Code, exRec.Body.String())
	var out map[string]any
	require.NoError(t, common.Unmarshal(exRec.Body.Bytes(), &out))
	token, _ := out["access_token"].(string)
	return out, token
}

func clientHeaders(clientID, secret, accessToken string) map[string]string {
	h := map[string]string{
		"X-Chirou-Client-Id":     clientID,
		"X-Chirou-Client-Secret": secret,
	}
	if accessToken != "" {
		h["Authorization"] = "Bearer " + accessToken
	}
	return h
}

func TestSub2APILegacyImportAndSavedDisabledPrecedence(t *testing.T) {
	f := newSub2APIMigrationFixture(t, true)
	t.Setenv("SUB2API_SSO_ENABLED", "true")
	t.Setenv("SUB2API_SSO_ISSUER", migTestIssuer)
	t.Setenv("SUB2API_SSO_CLIENT_ID", "legacy-client")
	t.Setenv("SUB2API_SSO_CLIENT_SECRET", "legacy-secret-value")
	t.Setenv("SUB2API_SSO_REDIRECT_URI", migTestCallback)

	// Before DB config exists, legacy env works cleanly.
	metaRec := f.doJSON(http.MethodGet, "/api/sso/sub2api/metadata", "", "", nil)
	require.Equal(t, http.StatusOK, metaRec.Code)
	assert.Contains(t, metaRec.Body.String(), `"configured":true`)
	assert.Contains(t, metaRec.Body.String(), migTestIssuer+"/logo.png")

	legacyOut, legacyTok := f.issueGrant(t, "legacy-client", "legacy-secret-value", migTestCallback, "", "", true)
	assert.Empty(t, legacyTok)
	assert.Len(t, legacyOut, 3)

	// Import legacy env without revealing the secret.
	impBody, _ := common.Marshal(map[string]any{"mode": "import_legacy_env", "enabled": true})
	impRec := f.doJSON(http.MethodPost, "/api/sub2api-oauth/apps", string(impBody), f.adminAccess, nil)
	require.Equal(t, http.StatusOK, impRec.Code, impRec.Body.String())
	assert.NotContains(t, impRec.Body.String(), "legacy-secret-value")
	var impResp struct {
		Data struct {
			App model.Sub2APIOAuthApp `json:"app"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(impRec.Body.Bytes(), &impResp))

	// Disable and delete the DB app: saved disabled state MUST take precedence
	// and NEVER fall back to legacy env vars.
	disRec := f.doJSON(http.MethodPost, "/api/sub2api-oauth/apps/"+strconv.Itoa(impResp.Data.App.Id)+"/status", `{"enabled":false}`, f.adminAccess, nil)
	require.Equal(t, http.StatusOK, disRec.Code)
	authRec := f.doJSON(http.MethodGet, "/sso/sub2api/authorize?client_id=legacy-client&redirect_uri="+url.QueryEscape(migTestCallback)+"&response_type=code&state=s&code_challenge="+ssoChallenge+"&code_challenge_method=S256", "", "", nil)
	assert.Equal(t, http.StatusForbidden, authRec.Code)

	delRec := f.doJSON(http.MethodDelete, "/api/sub2api-oauth/apps/"+strconv.Itoa(impResp.Data.App.Id), "", f.adminAccess, nil)
	require.Equal(t, http.StatusOK, delRec.Code)
	authAfterDel := f.doJSON(http.MethodGet, "/sso/sub2api/authorize?client_id=legacy-client&redirect_uri="+url.QueryEscape(migTestCallback)+"&response_type=code&state=s&code_challenge="+ssoChallenge+"&code_challenge_method=S256", "", "", nil)
	assert.Equal(t, http.StatusNotFound, authAfterDel.Code)
}

func TestSub2APIPairingConcurrencyExpiryMismatchRateLimitAndDBKeyFallback(t *testing.T) {
	// Exercise DB-persisted AES-GCM wrap key fallback with empty env secrets.
	f := newSub2APIMigrationFixture(t, false)
	f.saveIssuer(t, migTestIssuer)
	app, secret := f.createApp(t, "Sub2API A", migTestOriginA, migTestCallback, true, true)

	// Confirm the DB fallback key was persisted and secret is redacted in list responses.
	var keyRow model.LoginEncryptionKey
	require.NoError(t, model.DB.Where("slot = ?", "sub2api_oauth_secret").First(&keyRow).Error)
	listRec := f.doJSON(http.MethodGet, "/api/sub2api-oauth/apps", "", f.adminAccess, nil)
	require.Equal(t, http.StatusOK, listRec.Code)
	assert.NotContains(t, listRec.Body.String(), secret)

	// Create pairing code and verify concurrent race allows strictly 1 success.
	pRec := f.doJSON(http.MethodPost, "/api/sub2api-oauth/apps/"+strconv.Itoa(app.Id)+"/pairing-code", "{}", f.adminAccess, nil)
	require.Equal(t, http.StatusOK, pRec.Code)
	var pResp struct {
		Data struct {
			PairingCode string `json:"pairing_code"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(pRec.Body.Bytes(), &pResp))
	pairBody, _ := common.Marshal(map[string]string{
		"pairing_code":    pResp.Data.PairingCode,
		"target_origin":   migTestOriginA,
		"redirect_uri":    migTestCallback,
		"expected_issuer": migTestIssuer,
	})
	results := make([]int, 8)
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := range results {
		wg.Go(func() {
			<-gate
			r := f.doJSON(http.MethodPost, "/api/sso/sub2api/pairing/exchange", string(pairBody), "", nil)
			results[i] = r.Code
			if r.Code == http.StatusOK {
				assert.Contains(t, r.Body.String(), secret)
				assert.Contains(t, r.Body.String(), migTestIssuer+"/logo.png")
			}
		})
	}
	close(gate)
	wg.Wait()
	okCount, usedCount := 0, 0
	for _, code := range results {
		if code == http.StatusOK {
			okCount++
		} else if code == http.StatusConflict {
			usedCount++
		}
	}
	assert.Equal(t, 1, okCount)
	assert.Equal(t, 7, usedCount)

	// Expired code returns 410.
	middleware.ResetSub2APIRateLimitForTest()
	pRec2 := f.doJSON(http.MethodPost, "/api/sub2api-oauth/apps/"+strconv.Itoa(app.Id)+"/pairing-code", "{}", f.adminAccess, nil)
	require.Equal(t, http.StatusOK, pRec2.Code)
	require.NoError(t, common.Unmarshal(pRec2.Body.Bytes(), &pResp))
	require.NoError(t, model.DB.Model(&model.AuthFlow{}).Where("purpose = ?", model.AuthFlowPurposeSub2APIPairing).Update("expires_at", time.Now().Add(-time.Minute)).Error)
	expBody, _ := common.Marshal(map[string]string{
		"pairing_code": pResp.Data.PairingCode, "target_origin": migTestOriginA, "redirect_uri": migTestCallback,
	})
	assert.Equal(t, http.StatusGone, f.doJSON(http.MethodPost, "/api/sso/sub2api/pairing/exchange", string(expBody), "", nil).Code)

	// 5 mismatched redirect URIs void the pairing code without leaking expected URI.
	middleware.ResetSub2APIRateLimitForTest()
	pRec3 := f.doJSON(http.MethodPost, "/api/sub2api-oauth/apps/"+strconv.Itoa(app.Id)+"/pairing-code", "{}", f.adminAccess, nil)
	require.Equal(t, http.StatusOK, pRec3.Code)
	require.NoError(t, common.Unmarshal(pRec3.Body.Bytes(), &pResp))
	badBody, _ := common.Marshal(map[string]string{
		"pairing_code": pResp.Data.PairingCode, "target_origin": migTestOriginA, "redirect_uri": migTestOriginA + "/wrong",
	})
	for range 5 {
		r := f.doJSON(http.MethodPost, "/api/sso/sub2api/pairing/exchange", string(badBody), "", nil)
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.NotContains(t, r.Body.String(), migTestCallback)
	}
	goodBody, _ := common.Marshal(map[string]string{
		"pairing_code": pResp.Data.PairingCode, "target_origin": migTestOriginA, "redirect_uri": migTestCallback,
	})
	assert.Equal(t, http.StatusGone, f.doJSON(http.MethodPost, "/api/sso/sub2api/pairing/exchange", string(goodBody), "", nil).Code)

	// Connection test returns checks without mutating balance.
	testBody, _ := common.Marshal(map[string]any{
		"redirect_uri": migTestCallback, "target_origin": migTestOriginA,
		"expected_issuer": migTestIssuer, "required_scopes": []string{"profile", "balance:read", "balance:migrate"},
	})
	connRec := f.doJSON(http.MethodPost, "/api/sso/sub2api/connection/test", string(testBody), "", clientHeaders(app.ClientID, secret, ""))
	require.Equal(t, http.StatusOK, connRec.Code)
	assert.Contains(t, connRec.Body.String(), `"ok":true`)

	// Rate limit triggers 429 with Retry-After.
	got429 := false
	for range 12 {
		r := f.doJSON(http.MethodPost, "/api/sso/sub2api/pairing/exchange", `{"pairing_code":"chpair_bad","target_origin":"https://sub-a.example","redirect_uri":"https://sub-a.example/newapi/callback"}`, "", nil)
		if r.Code == http.StatusTooManyRequests {
			got429 = true
			assert.NotEmpty(t, r.Header().Get("Retry-After"))
			break
		}
	}
	assert.True(t, got429)

	// Audit trail includes pairing create/exchange without leaking secrets or pairing codes.
	var audits []model.AuditLog
	require.NoError(t, model.LOG_DB.Find(&audits).Error)
	actions := make(map[string]bool, len(audits))
	for _, entry := range audits {
		actions[entry.Action] = true
		otherJSON, err := common.Marshal(entry.Other)
		require.NoError(t, err)
		assert.NotContains(t, entry.Content, secret)
		assert.NotContains(t, entry.Content, pResp.Data.PairingCode)
		assert.NotContains(t, string(otherJSON), secret)
		assert.NotContains(t, string(otherJSON), pResp.Data.PairingCode)
	}
	assert.True(t, actions["sub2api.pairing_create"])
	assert.True(t, actions["sub2api.pairing_exchange"])
}

func TestSub2APIGrantIsolationMultiAppAndReauthReconciliation(t *testing.T) {
	f := newSub2APIMigrationFixture(t, true)
	f.saveIssuer(t, migTestIssuer)
	appA, secretA := f.createApp(t, "App A", migTestOriginA, migTestCallback, true, true)
	appB, secretB := f.createApp(t, "App B", migTestOriginB, migTestCallB, true, true)

	// 1. User grants balance:read + balance:migrate.
	balOut, balToken := f.issueGrant(t, appA.ClientID, secretA, migTestCallback, "profile balance:read balance:migrate", "balance_migrate", false)
	assert.Equal(t, "balance", balOut["grant_category"])
	assert.NotContains(t, balOut, "email")

	// 2. Ordinary login & link MUST NOT absorb balance scopes AND MUST NOT revoke balance grant.
	loginOut, loginToken := f.issueGrant(t, appA.ClientID, secretA, migTestCallback, "profile login", "login", false)
	assert.Equal(t, "identity", loginOut["grant_category"])
	assert.Equal(t, []any{"login", "profile"}, loginOut["scopes"])

	// Legacy SSO call on same app also leaves balance grant active.
	_, _ = f.issueGrant(t, appA.ClientID, secretA, migTestCallback, "", "", true)

	// Identity token cannot read balance or migrations.
	balDenied := f.doJSON(http.MethodGet, "/api/sso/sub2api/balance", "", "", clientHeaders(appA.ClientID, secretA, loginToken))
	assert.Equal(t, http.StatusForbidden, balDenied.Code)
	assert.Contains(t, balDenied.Body.String(), `"insufficient_scope"`)
	assert.Contains(t, balDenied.Body.String(), `"reauthorize_required":true`)

	// Balance token STILL works!
	balOK := f.doJSON(http.MethodGet, "/api/sso/sub2api/balance?expected_sub="+strconv.Itoa(f.user.Id), "", "", clientHeaders(appA.ClientID, secretA, balToken))
	require.Equal(t, http.StatusOK, balOK.Code, balOK.Body.String())

	// Cross-app & cross-subject isolation.
	assert.Equal(t, http.StatusUnauthorized, f.doJSON(http.MethodGet, "/api/sso/sub2api/balance", "", "", clientHeaders(appB.ClientID, secretB, balToken)).Code)
	assert.Equal(t, http.StatusForbidden, f.doJSON(http.MethodGet, "/api/sso/sub2api/balance?expected_sub=999999", "", "", clientHeaders(appA.ClientID, secretA, balToken)).Code)

	// Execute one migration.
	idemKey := "s2a_mig_reconcile_key_0001"
	migBody, _ := common.Marshal(map[string]any{
		"idempotency_key":         idemKey,
		"expected_sub":            strconv.Itoa(f.user.Id),
		"amount_quota":            2_000_000,
		"expected_quota_per_unit": 500000,
		"expected_amount_usd":     "4.000000",
		"user_confirmed":          true,
		"confirmation_scope":      "balance:migrate",
		"confirmed_at":            time.Now().Unix(),
		"target_account_id":       "sub_user_42",
	})
	migRec := f.doJSON(http.MethodPost, "/api/sso/sub2api/balance/migrate", string(migBody), "", clientHeaders(appA.ClientID, secretA, balToken))
	require.Equal(t, http.StatusOK, migRec.Code, migRec.Body.String())
	var migResp map[string]any
	require.NoError(t, common.Unmarshal(migRec.Body.Bytes(), &migResp))
	migrationID := migResp["migration_id"].(string)

	// Identity-only token CANNOT query migration details (minimum exposure).
	assert.Equal(t, http.StatusForbidden, f.doJSON(http.MethodGet, "/api/sso/sub2api/balance/migrations/"+idemKey, "", "", clientHeaders(appA.ClientID, secretA, loginToken)).Code)
	assert.Equal(t, http.StatusForbidden, f.doJSON(http.MethodGet, "/api/sso/sub2api/balance/migrations/by-id/"+migrationID, "", "", clientHeaders(appA.ClientID, secretA, loginToken)).Code)

	// User revokes old balance grant via self-service endpoint.
	grantID := balOut["grant_id"].(string)
	revRec := f.doJSON(http.MethodDelete, "/api/user/oauth/sub2api/grants/"+grantID, "", f.userAccess, nil)
	require.Equal(t, http.StatusOK, revRec.Code)
	assert.Equal(t, http.StatusUnauthorized, f.doJSON(http.MethodGet, "/api/sso/sub2api/balance", "", "", clientHeaders(appA.ClientID, secretA, balToken)).Code)

	// Re-authorize same (appA, user) with balance:read ONLY -> retrieves old migration by key & ID.
	_, readOnlyToken := f.issueGrant(t, appA.ClientID, secretA, migTestCallback, "profile balance:read", "balance_read", false)
	qByKey := f.doJSON(http.MethodGet, "/api/sso/sub2api/balance/migrations/"+idemKey, "", "", clientHeaders(appA.ClientID, secretA, readOnlyToken))
	require.Equal(t, http.StatusOK, qByKey.Code, qByKey.Body.String())
	assert.Contains(t, qByKey.Body.String(), migrationID)
	qByID := f.doJSON(http.MethodGet, "/api/sso/sub2api/balance/migrations/by-id/"+migrationID, "", "", clientHeaders(appA.ClientID, secretA, readOnlyToken))
	require.Equal(t, http.StatusOK, qByID.Code, qByID.Body.String())

	// Re-authorizing balance_read rotated ONLY balance grant; identity token stays active!
	introspectID := f.doJSON(http.MethodPost, "/api/sso/sub2api/grants/introspect", "{}", "", clientHeaders(appA.ClientID, secretA, loginToken))
	require.Equal(t, http.StatusOK, introspectID.Code)
	assert.Contains(t, introspectID.Body.String(), `"active":true`)

	// Client-side revoke immediately invalidates the identity token.
	cliRevRec := f.doJSON(http.MethodPost, "/api/sso/sub2api/grants/revoke", "{}", "", clientHeaders(appA.ClientID, secretA, loginToken))
	require.Equal(t, http.StatusOK, cliRevRec.Code, cliRevRec.Body.String())
	assert.Contains(t, cliRevRec.Body.String(), `"revoked":true`)
	assert.Equal(t, http.StatusUnauthorized, f.doJSON(http.MethodGet, "/api/sso/sub2api/balance", "", "", clientHeaders(appA.ClientID, secretA, loginToken)).Code)

	// Disabling allow_balance_migrate keeps balance read working while rejecting migration.
	_, permToken := f.issueGrant(t, appA.ClientID, secretA, migTestCallback, "profile balance:read balance:migrate", "balance_migrate", false)
	downgradeBody, _ := common.Marshal(map[string]any{
		"name":                  appA.Name,
		"target_origin":         migTestOriginA,
		"redirect_uri":          migTestCallback,
		"enabled":               true,
		"allow_profile":         true,
		"allow_login_link":      true,
		"allow_balance_read":    true,
		"allow_balance_migrate": false,
	})
	downRec := f.doJSON(http.MethodPut, "/api/sub2api-oauth/apps/"+strconv.Itoa(appA.Id), string(downgradeBody), f.adminAccess, nil)
	require.Equal(t, http.StatusOK, downRec.Code, downRec.Body.String())
	assert.Equal(t, http.StatusOK, f.doJSON(http.MethodGet, "/api/sso/sub2api/balance", "", "", clientHeaders(appA.ClientID, secretA, permToken)).Code)
	deniedMigBody, _ := common.Marshal(map[string]any{
		"idempotency_key":         "s2a_mig_perm_denied_01",
		"expected_sub":            strconv.Itoa(f.user.Id),
		"amount_quota":            500000,
		"expected_quota_per_unit": 500000,
		"user_confirmed":          true,
		"confirmation_scope":      "balance:migrate",
		"confirmed_at":            time.Now().Unix(),
		"target_account_id":       "sub_user_42",
	})
	deniedMigRec := f.doJSON(http.MethodPost, "/api/sso/sub2api/balance/migrate", string(deniedMigBody), "", clientHeaders(appA.ClientID, secretA, permToken))
	assert.Equal(t, http.StatusForbidden, deniedMigRec.Code)
	assert.Contains(t, deniedMigRec.Body.String(), `"permission_denied"`)

	// Disabling app rejects balance read with 403 app_disabled; re-enabling restores access.
	disAppRec := f.doJSON(http.MethodPost, "/api/sub2api-oauth/apps/"+strconv.Itoa(appA.Id)+"/status", `{"enabled":false}`, f.adminAccess, nil)
	require.Equal(t, http.StatusOK, disAppRec.Code)
	disBalRec := f.doJSON(http.MethodGet, "/api/sso/sub2api/balance", "", "", clientHeaders(appA.ClientID, secretA, permToken))
	assert.Equal(t, http.StatusForbidden, disBalRec.Code)
	assert.Contains(t, disBalRec.Body.String(), `"app_disabled"`)
	enAppRec := f.doJSON(http.MethodPost, "/api/sub2api-oauth/apps/"+strconv.Itoa(appA.Id)+"/status", `{"enabled":true}`, f.adminAccess, nil)
	require.Equal(t, http.StatusOK, enAppRec.Code)
	assert.Equal(t, http.StatusOK, f.doJSON(http.MethodGet, "/api/sso/sub2api/balance", "", "", clientHeaders(appA.ClientID, secretA, permToken)).Code)

	// Incrementing user auth_version immediately invalidates active grants.
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", f.user.Id).Update("auth_version", f.user.AuthVersion+1).Error)
	authInvRec := f.doJSON(http.MethodGet, "/api/sso/sub2api/balance", "", "", clientHeaders(appA.ClientID, secretA, permToken))
	assert.Equal(t, http.StatusUnauthorized, authInvRec.Code)
	assert.Contains(t, authInvRec.Body.String(), `"user_auth_invalidated"`)
	assert.Contains(t, authInvRec.Body.String(), `"reauthorize_required":true`)
	// Sync fixture user auth version back for subsequent checks.
	f.user.AuthVersion++

	// Update redirect_uri on appA -> returns grants_revoked:true and rejects old grant with 403 app_config_changed.
	newCallbackA := migTestOriginA + "/newapi/callback-v2"
	updCBBody, _ := common.Marshal(map[string]any{
		"name":                  appA.Name,
		"target_origin":         migTestOriginA,
		"redirect_uri":          newCallbackA,
		"enabled":               true,
		"allow_profile":         true,
		"allow_login_link":      true,
		"allow_balance_read":    true,
		"allow_balance_migrate": false,
	})
	updCBRec := f.doJSON(http.MethodPut, "/api/sub2api-oauth/apps/"+strconv.Itoa(appA.Id), string(updCBBody), f.adminAccess, nil)
	require.Equal(t, http.StatusOK, updCBRec.Code, updCBRec.Body.String())
	assert.Contains(t, updCBRec.Body.String(), `"grants_revoked":true`)
	cfgChangedRec := f.doJSON(http.MethodGet, "/api/sso/sub2api/balance", "", "", clientHeaders(appA.ClientID, secretA, permToken))
	assert.Equal(t, http.StatusForbidden, cfgChangedRec.Code)
	assert.Contains(t, cfgChangedRec.Body.String(), `"app_config_changed"`)
	assert.Contains(t, cfgChangedRec.Body.String(), `"reauthorize_required":true`)

	// Admin revoke-all revokes active grants for appB immediately.
	// Note: user's session retains old auth_version, so mint a fresh session after auth_version bump.
	freshSession, err := service.CreateLoginSession(f.user.Id, "password", "127.0.0.1", "reauth-test")
	require.NoError(t, err)
	f.userAccess = freshSession.AccessToken
	_, appBToken := f.issueGrant(t, appB.ClientID, secretB, migTestCallB, "profile balance:read", "balance_read", false)
	assert.Equal(t, http.StatusOK, f.doJSON(http.MethodGet, "/api/sso/sub2api/balance", "", "", clientHeaders(appB.ClientID, secretB, appBToken)).Code)
	revAllRec := f.doJSON(http.MethodPost, "/api/sub2api-oauth/apps/"+strconv.Itoa(appB.Id)+"/grants/revoke-all", "{}", f.adminAccess, nil)
	require.Equal(t, http.StatusOK, revAllRec.Code, revAllRec.Body.String())
	assert.Equal(t, http.StatusUnauthorized, f.doJSON(http.MethodGet, "/api/sso/sub2api/balance", "", "", clientHeaders(appB.ClientID, secretB, appBToken)).Code)

	// Secret reset immediately invalidates all grants.
	_, preResetToken := f.issueGrant(t, appA.ClientID, secretA, newCallbackA, "profile balance:read", "balance_read", false)
	resetRec := f.doJSON(http.MethodPost, "/api/sub2api-oauth/apps/"+strconv.Itoa(appA.Id)+"/reset-secret", "{}", f.adminAccess, nil)
	require.Equal(t, http.StatusOK, resetRec.Code)
	var resetResp struct {
		Data struct {
			ClientSecret string `json:"client_secret"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(resetRec.Body.Bytes(), &resetResp))
	assert.Equal(t, http.StatusForbidden, f.doJSON(http.MethodGet, "/api/sso/sub2api/balance", "", "", clientHeaders(appA.ClientID, resetResp.Data.ClientSecret, preResetToken)).Code)
}

func TestSub2APIBalanceValidationConcurrencyTimeoutAndLedgerConsistency(t *testing.T) {
	f := newSub2APIMigrationFixture(t, true)
	f.saveIssuer(t, migTestIssuer)
	app, secret := f.createApp(t, "App Bal", migTestOriginA, migTestCallback, true, true)
	_, token := f.issueGrant(t, app.ClientID, secret, migTestCallback, "profile balance:read balance:migrate", "balance_migrate", false)

	// Unknown key returns 404.
	assert.Equal(t, http.StatusNotFound, f.doJSON(http.MethodGet, "/api/sso/sub2api/balance/migrations/nonexistent_key_1234", "", "", clientHeaders(app.ClientID, secret, token)).Code)

	// 6-decimal truncation to 0.000000 rejected BEFORE deduction (when QuotaPerUnit=5_000_000, quota=1 -> 0.0000002 -> "0.000000").
	common.QuotaPerUnit = 5_000_000
	tinyBody, _ := common.Marshal(map[string]any{
		"idempotency_key":         "s2a_mig_tiny_zero_0001",
		"expected_sub":            strconv.Itoa(f.user.Id),
		"amount_quota":            1,
		"expected_quota_per_unit": 5_000_000,
		"user_confirmed":          true,
		"confirmation_scope":      "balance:migrate",
		"confirmed_at":            time.Now().Unix(),
		"target_account_id":       "sub_tiny",
	})
	tinyRec := f.doJSON(http.MethodPost, "/api/sso/sub2api/balance/migrate", string(tinyBody), "", clientHeaders(app.ClientID, secret, token))
	assert.Equal(t, http.StatusBadRequest, tinyRec.Code)
	assert.Contains(t, tinyRec.Body.String(), `"invalid_amount"`)
	common.QuotaPerUnit = 500000

	// Rate change & USD mismatch rejected before deduction.
	rateBody, _ := common.Marshal(map[string]any{
		"idempotency_key":         "s2a_mig_rate_bad_00001",
		"expected_sub":            strconv.Itoa(f.user.Id),
		"amount_quota":            500000,
		"expected_quota_per_unit": 100000,
		"user_confirmed":          true,
		"confirmation_scope":      "balance:migrate",
		"confirmed_at":            time.Now().Unix(),
		"target_account_id":       "sub_rate",
	})
	assert.Equal(t, http.StatusBadRequest, f.doJSON(http.MethodPost, "/api/sso/sub2api/balance/migrate", string(rateBody), "", clientHeaders(app.ClientID, secret, token)).Code)

	usdBad, _ := common.Marshal(map[string]any{
		"idempotency_key":     "s2a_mig_usd_bad_000001",
		"expected_sub":        strconv.Itoa(f.user.Id),
		"amount_quota":        500000,
		"expected_amount_usd": "9.999999",
		"user_confirmed":      true,
		"confirmation_scope":  "balance:migrate",
		"confirmed_at":        time.Now().Unix(),
		"target_account_id":   "sub_usd",
	})
	assert.Equal(t, http.StatusBadRequest, f.doJSON(http.MethodPost, "/api/sso/sub2api/balance/migrate", string(usdBad), "", clientHeaders(app.ClientID, secret, token)).Code)

	// Concurrent same-key retries: all 200 OK, strictly 1 deduction.
	idemKey := "s2a_mig_concurrent_001"
	reqBody, _ := common.Marshal(map[string]any{
		"idempotency_key":         idemKey,
		"expected_sub":            strconv.Itoa(f.user.Id),
		"amount_quota":            4_000_000,
		"expected_quota_per_unit": 500000,
		"expected_amount_usd":     "8.000000",
		"user_confirmed":          true,
		"confirmation_scope":      "balance:migrate",
		"confirmed_at":            time.Now().Unix(),
		"target_account_id":       "sub_target_1",
	})
	recs := make([]*httptest.ResponseRecorder, 8)
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := range recs {
		wg.Go(func() {
			<-gate
			recs[i] = f.doJSON(http.MethodPost, "/api/sso/sub2api/balance/migrate", string(reqBody), "", clientHeaders(app.ClientID, secret, token))
		})
	}
	close(gate)
	wg.Wait()
	freshCount, replayCount := 0, 0
	for _, r := range recs {
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		if strings.Contains(r.Body.String(), `"idempotent_replay":true`) {
			replayCount++
		} else {
			freshCount++
		}
	}
	assert.Equal(t, 1, freshCount)
	assert.Equal(t, 7, replayCount)

	// Post-commit timeout recovery: replay with expired confirmed_at STILL succeeds!
	expiredReplay, _ := common.Marshal(map[string]any{
		"idempotency_key":         idemKey,
		"expected_sub":            strconv.Itoa(f.user.Id),
		"amount_quota":            4_000_000,
		"expected_quota_per_unit": 500000,
		"expected_amount_usd":     "8.000000",
		"user_confirmed":          true,
		"confirmation_scope":      "balance:migrate",
		"confirmed_at":            time.Now().Add(-2 * time.Hour).Unix(),
		"target_account_id":       "sub_target_1",
	})
	recReplay := f.doJSON(http.MethodPost, "/api/sso/sub2api/balance/migrate", string(expiredReplay), "", clientHeaders(app.ClientID, secret, token))
	require.Equal(t, http.StatusOK, recReplay.Code)
	assert.Contains(t, recReplay.Body.String(), `"idempotent_replay":true`)

	// Same key with tampered amount -> 409 idempotency_key_conflict.
	tampered, _ := common.Marshal(map[string]any{
		"idempotency_key":         idemKey,
		"expected_sub":            strconv.Itoa(f.user.Id),
		"amount_quota":            5_000_000,
		"expected_quota_per_unit": 500000,
		"user_confirmed":          true,
		"confirmation_scope":      "balance:migrate",
		"confirmed_at":            time.Now().Unix(),
		"target_account_id":       "sub_target_1",
	})
	conflictRec := f.doJSON(http.MethodPost, "/api/sso/sub2api/balance/migrate", string(tampered), "", clientHeaders(app.ClientID, secret, token))
	assert.Equal(t, http.StatusConflict, conflictRec.Code)
	assert.Contains(t, conflictRec.Body.String(), `"idempotency_key_conflict"`)

	// Concurrent different-key overdraft race: remaining 6_000_000, 4 requests of 4_000_000 -> strictly 1 succeeds.
	overdraftCodes := make([]int, 4)
	gate2 := make(chan struct{})
	for i := range overdraftCodes {
		wg.Go(func() {
			<-gate2
			b, _ := common.Marshal(map[string]any{
				"idempotency_key":         "s2a_mig_overdraft_000" + strconv.Itoa(i),
				"expected_sub":            strconv.Itoa(f.user.Id),
				"amount_quota":            4_000_000,
				"expected_quota_per_unit": 500000,
				"user_confirmed":          true,
				"confirmation_scope":      "balance:migrate",
				"confirmed_at":            time.Now().Unix(),
				"target_account_id":       "sub_target_ov",
			})
			overdraftCodes[i] = f.doJSON(http.MethodPost, "/api/sso/sub2api/balance/migrate", string(b), "", clientHeaders(app.ClientID, secret, token)).Code
		})
	}
	close(gate2)
	wg.Wait()
	ovOK, ovInsuff := 0, 0
	for _, code := range overdraftCodes {
		if code == http.StatusOK {
			ovOK++
		} else if code == http.StatusUnprocessableEntity {
			ovInsuff++
		}
	}
	assert.Equal(t, 1, ovOK)
	assert.Equal(t, 3, ovInsuff)

	// Verify final balance, ledger count, logs, and zero secret/token leakage.
	var storedUser model.User
	require.NoError(t, model.DB.First(&storedUser, f.user.Id).Error)
	assert.Equal(t, 2_000_000, storedUser.Quota)

	var migCount int64
	require.NoError(t, model.DB.Model(&model.Sub2APIBalanceMigration{}).Count(&migCount).Error)
	assert.Equal(t, int64(2), migCount)

	// 100%-balance concurrent identical-key retry: strictly 1 fresh + 7 replays,
	// zero spurious 422 insufficient_balance under MySQL REPEATABLE READ / PG READ COMMITTED.
	fullDrainBody, _ := common.Marshal(map[string]any{
		"idempotency_key":         "s2a_mig_full_drain_001",
		"expected_sub":            strconv.Itoa(f.user.Id),
		"amount_quota":            2_000_000,
		"expected_quota_per_unit": 500000,
		"expected_amount_usd":     "4.000000",
		"user_confirmed":          true,
		"confirmation_scope":      "balance:migrate",
		"confirmed_at":            time.Now().Unix(),
		"target_account_id":       "sub_target_drain",
	})
	drainRecs := make([]*httptest.ResponseRecorder, 8)
	gate3 := make(chan struct{})
	for i := range drainRecs {
		wg.Go(func() {
			<-gate3
			drainRecs[i] = f.doJSON(http.MethodPost, "/api/sso/sub2api/balance/migrate", string(fullDrainBody), "", clientHeaders(app.ClientID, secret, token))
		})
	}
	close(gate3)
	wg.Wait()
	drainFresh, drainReplay := 0, 0
	for _, r := range drainRecs {
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		if strings.Contains(r.Body.String(), `"idempotent_replay":true`) {
			drainReplay++
		} else {
			drainFresh++
		}
	}
	assert.Equal(t, 1, drainFresh)
	assert.Equal(t, 7, drainReplay)

	require.NoError(t, model.DB.First(&storedUser, f.user.Id).Error)
	assert.Equal(t, 0, storedUser.Quota)
	require.NoError(t, model.DB.Model(&model.Sub2APIBalanceMigration{}).Count(&migCount).Error)
	assert.Equal(t, int64(3), migCount)
	var totalDeducted int64
	require.NoError(t, model.DB.Model(&model.Sub2APIBalanceMigration{}).Select("COALESCE(SUM(amount_quota), 0)").Scan(&totalDeducted).Error)
	assert.Equal(t, int64(10_000_000), totalDeducted)
	assert.Equal(t, int64(10_000_000)-totalDeducted, int64(storedUser.Quota))

	var logs []model.Log
	require.NoError(t, model.LOG_DB.Find(&logs).Error)
	require.Len(t, logs, 3)
	for _, entry := range logs {
		assert.Equal(t, model.LogTypeConsume, entry.Type)
		assert.Zero(t, entry.Quota)
		assert.Empty(t, entry.ModelName)
		assert.Empty(t, entry.TokenName)
		assert.Zero(t, entry.TokenId)
		assert.Zero(t, entry.ChannelId)
		assert.Zero(t, entry.PromptTokens)
		assert.Zero(t, entry.CompletionTokens)
		assert.NotContains(t, entry.Content, secret)
		assert.NotContains(t, entry.Content, token)
		assert.NotContains(t, entry.Other, secret)
		assert.NotContains(t, entry.Other, token)
		var other map[string]any
		require.NoError(t, common.UnmarshalJsonStr(entry.Other, &other))
		assert.NotEmpty(t, other["migration_id"])
		assert.NotNil(t, other["amount_quota"])
		assert.NotEmpty(t, other["amount_usd"])
		assert.NotEmpty(t, other["content_parts"])
	}
	assert.Zero(t, storedUser.UsedQuota)
	assert.Zero(t, storedUser.RequestCount)
	// Historical migration query preserves original committed quota_per_unit snapshot.
	common.QuotaPerUnit = 1_000_000
	histRec := f.doJSON(http.MethodGet, "/api/sso/sub2api/balance/migrations/"+idemKey, "", "", clientHeaders(app.ClientID, secret, token))
	require.Equal(t, http.StatusOK, histRec.Code, histRec.Body.String())
	var histResp map[string]any
	require.NoError(t, common.Unmarshal(histRec.Body.Bytes(), &histResp))
	assert.Equal(t, float64(500000), histResp["quota_per_unit"])
	assert.Equal(t, "500000", histResp["quota_per_unit_decimal"])
	common.QuotaPerUnit = 500000

	var audits []model.AuditLog
	require.NoError(t, model.LOG_DB.Find(&audits).Error)
	auditActions := make(map[string]bool, len(audits))
	for _, entry := range audits {
		auditActions[entry.Action] = true
		otherJSON, err := common.Marshal(entry.Other)
		require.NoError(t, err)
		assert.NotContains(t, entry.Content, secret)
		assert.NotContains(t, entry.Content, token)
		assert.NotContains(t, string(otherJSON), secret)
		assert.NotContains(t, string(otherJSON), token)
	}
	assert.True(t, auditActions["sub2api.app_create"])
	assert.True(t, auditActions["sub2api.grant_issue"])
	assert.True(t, auditActions["sub2api.balance_migrate"])

	// Re-running AutoMigrate is idempotent and preserves ledger rows.
	require.NoError(t, model.DB.AutoMigrate(&model.Sub2APIOAuthApp{}, &model.Sub2APIOAuthGrant{}, &model.Sub2APIBalanceMigration{}))
	require.NoError(t, model.DB.Model(&model.Sub2APIBalanceMigration{}).Count(&migCount).Error)
	assert.Equal(t, int64(3), migCount)
}

func TestSub2APILogoResolutionSafety(t *testing.T) {
	raw, resolved := common.ResolveSub2APILogo("", migTestIssuer, "")
	assert.Equal(t, "", raw)
	assert.Equal(t, migTestIssuer+"/logo.png", resolved)

	_, resolved = common.ResolveSub2APILogo("/custom/brand.svg", migTestIssuer, "")
	assert.Equal(t, migTestIssuer+"/custom/brand.svg", resolved)

	_, resolved = common.ResolveSub2APILogo("https://cdn.example/logo.png", migTestIssuer, "")
	assert.Equal(t, "https://cdn.example/logo.png", resolved)

	_, resolved = common.ResolveSub2APILogo("javascript:alert(1)", migTestIssuer, "")
	assert.Equal(t, migTestIssuer+"/logo.png", resolved)

	_, resolved = common.ResolveSub2APILogo("//evil.example/logo.png", migTestIssuer, "")
	assert.Equal(t, migTestIssuer+"/logo.png", resolved)
}

func TestSub2APIMigrationLogTypeQueryAndStats(t *testing.T) {
	f := newSub2APIMigrationFixture(t, true)
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}))
	logGroup := f.engine.Group("/api/log")
	{
		logGroup.GET("/", middleware.AdminAuth(), GetAllLogs)
		logGroup.GET("/self", middleware.UserAuth(), GetUserLogs)
		logGroup.GET("/stat", middleware.AdminAuth(), GetLogsStat)
		logGroup.GET("/self/stat", middleware.UserAuth(), GetLogsSelfStat)
		logGroup.GET("/export", middleware.AdminAuth(), ExportAllLogs)
	}

	prevExport := common.DataExportEnabled
	prevConsumeLog := common.LogConsumeEnabled
	common.DataExportEnabled = true
	common.LogConsumeEnabled = true
	model.CacheQuotaDataLock.Lock()
	prevQuotaCache := model.CacheQuotaData
	model.CacheQuotaData = make(map[string]*model.QuotaData)
	model.CacheQuotaDataLock.Unlock()
	t.Cleanup(func() {
		common.DataExportEnabled = prevExport
		common.LogConsumeEnabled = prevConsumeLog
		model.CacheQuotaDataLock.Lock()
		model.CacheQuotaData = prevQuotaCache
		model.CacheQuotaDataLock.Unlock()
	})

	f.saveIssuer(t, migTestIssuer)
	app, secret := f.createApp(t, "App Log Check", migTestOriginA, migTestCallback, true, true)
	_, token := f.issueGrant(t, app.ClientID, secret, migTestCallback, "profile balance:read balance:migrate", "balance_migrate", false)

	now := time.Now().Unix()
	apiLog := &model.Log{
		UserId:           f.user.Id,
		Username:         f.user.Username,
		CreatedAt:        now - 300,
		Type:             model.LogTypeConsume,
		ModelName:        "gpt-4o",
		TokenName:        "api-key",
		TokenId:          9,
		ChannelId:        7,
		Quota:            12345,
		PromptTokens:     100,
		CompletionTokens: 50,
		RequestId:        "req-normal-api",
	}
	require.NoError(t, model.LOG_DB.Create(apiLog).Error)

	// Execute one balance migration and replay it with the same idempotency key.
	idemKey := "s2a_mig_log_type_0001"
	migBody, _ := common.Marshal(map[string]any{
		"idempotency_key":         idemKey,
		"expected_sub":            strconv.Itoa(f.user.Id),
		"amount_quota":            2_000_000,
		"expected_quota_per_unit": 500000,
		"expected_amount_usd":     "4.000000",
		"user_confirmed":          true,
		"confirmation_scope":      "balance:migrate",
		"confirmed_at":            now,
		"target_account_id":       "sub_user_log_1",
	})
	migRec := f.doJSON(http.MethodPost, "/api/sso/sub2api/balance/migrate", string(migBody), "", clientHeaders(app.ClientID, secret, token))
	require.Equal(t, http.StatusOK, migRec.Code, migRec.Body.String())
	var migResp map[string]any
	require.NoError(t, common.Unmarshal(migRec.Body.Bytes(), &migResp))
	migrationID, _ := migResp["migration_id"].(string)
	require.NotEmpty(t, migrationID)

	replayRec := f.doJSON(http.MethodPost, "/api/sso/sub2api/balance/migrate", string(migBody), "", clientHeaders(app.ClientID, secret, token))
	require.Equal(t, http.StatusOK, replayRec.Code, replayRec.Body.String())
	assert.Contains(t, replayRec.Body.String(), `"idempotent_replay":true`)

	rangeQuery := "start_timestamp=" + strconv.FormatInt(now-3600, 10) + "&end_timestamp=" + strconv.FormatInt(now+600, 10)

	// Personal consume log list includes both the API log and the migration log.
	selfConsumeRec := f.doJSON(http.MethodGet, "/api/log/self?type=2&"+rangeQuery, "", f.userAccess, nil)
	require.Equal(t, http.StatusOK, selfConsumeRec.Code, selfConsumeRec.Body.String())
	var selfConsume struct {
		Success bool `json:"success"`
		Data    struct {
			Total int         `json:"total"`
			Items []model.Log `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(selfConsumeRec.Body.Bytes(), &selfConsume))
	require.True(t, selfConsume.Success)
	require.Equal(t, 2, selfConsume.Data.Total)
	var migLog model.Log
	foundMig := false
	for _, item := range selfConsume.Data.Items {
		if strings.Contains(item.Other, migrationID) {
			migLog = item
			foundMig = true
		}
	}
	require.True(t, foundMig)
	assert.Equal(t, model.LogTypeConsume, migLog.Type)
	assert.Zero(t, migLog.Quota)
	assert.Empty(t, migLog.ModelName)
	assert.Zero(t, migLog.ChannelId)
	assert.Empty(t, migLog.ChannelName)
	var migOther map[string]any
	require.NoError(t, common.UnmarshalJsonStr(migLog.Other, &migOther))
	assert.Equal(t, migrationID, migOther["migration_id"])
	assert.Equal(t, float64(2_000_000), migOther["amount_quota"])
	assert.Equal(t, "4.000000", migOther["amount_usd"])
	assert.NotEmpty(t, migOther["content_parts"])
	assert.NotContains(t, migOther, "admin_info")

	// Migration log no longer appears under Top-up (type=1).
	selfTopupRec := f.doJSON(http.MethodGet, "/api/log/self?type=1&"+rangeQuery, "", f.userAccess, nil)
	require.Equal(t, http.StatusOK, selfTopupRec.Code, selfTopupRec.Body.String())
	var selfTopup struct {
		Success bool `json:"success"`
		Data    struct {
			Total int `json:"total"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(selfTopupRec.Body.Bytes(), &selfTopup))
	require.True(t, selfTopup.Success)
	assert.Zero(t, selfTopup.Data.Total)

	// Admin log list returns both records with channel=0/channel_name="" for the migration log.
	adminConsumeRec := f.doJSON(http.MethodGet, "/api/log/?type=2&username="+url.QueryEscape(f.user.Username)+"&"+rangeQuery, "", f.adminAccess, nil)
	require.Equal(t, http.StatusOK, adminConsumeRec.Code, adminConsumeRec.Body.String())
	var adminConsume struct {
		Success bool `json:"success"`
		Data    struct {
			Total int         `json:"total"`
			Items []model.Log `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(adminConsumeRec.Body.Bytes(), &adminConsume))
	require.True(t, adminConsume.Success)
	require.Equal(t, 2, adminConsume.Data.Total)
	foundAdminMig := false
	for _, item := range adminConsume.Data.Items {
		if strings.Contains(item.Other, migrationID) {
			foundAdminMig = true
			assert.Equal(t, model.LogTypeConsume, item.Type)
			assert.Zero(t, item.ChannelId)
			assert.Empty(t, item.ChannelName)
		}
	}
	assert.True(t, foundAdminMig)

	// Stat endpoints stay unpolluted by the migrated amount (quota=12345, tpm=0).
	selfStatRec := f.doJSON(http.MethodGet, "/api/log/self/stat?"+rangeQuery, "", f.userAccess, nil)
	require.Equal(t, http.StatusOK, selfStatRec.Code, selfStatRec.Body.String())
	var selfStat struct {
		Success bool       `json:"success"`
		Data    model.Stat `json:"data"`
	}
	require.NoError(t, common.Unmarshal(selfStatRec.Body.Bytes(), &selfStat))
	require.True(t, selfStat.Success)
	assert.Equal(t, 12345, selfStat.Data.Quota)
	assert.Zero(t, selfStat.Data.Tpm)

	adminStatRec := f.doJSON(http.MethodGet, "/api/log/stat?username="+url.QueryEscape(f.user.Username)+"&"+rangeQuery, "", f.adminAccess, nil)
	require.Equal(t, http.StatusOK, adminStatRec.Code, adminStatRec.Body.String())
	var adminStat struct {
		Success bool       `json:"success"`
		Data    model.Stat `json:"data"`
	}
	require.NoError(t, common.Unmarshal(adminStatRec.Body.Bytes(), &adminStat))
	require.True(t, adminStat.Success)
	assert.Equal(t, 12345, adminStat.Data.Quota)
	assert.Zero(t, adminStat.Data.Tpm)

	// Export streams both consume logs and ends with count=2.
	exportRec := f.doJSON(http.MethodGet, "/api/log/export?type=2&username="+url.QueryEscape(f.user.Username)+"&"+rangeQuery, "", f.adminAccess, nil)
	require.Equal(t, http.StatusOK, exportRec.Code, exportRec.Body.String())
	lines := strings.Split(strings.TrimSpace(exportRec.Body.String()), "\n")
	require.Len(t, lines, 3)
	var exportTail map[string]any
	require.NoError(t, common.UnmarshalJsonStr(lines[2], &exportTail))
	assert.Equal(t, true, exportTail["success"])
	assert.Equal(t, map[string]any{"count": float64(2)}, exportTail["data"])

	// Reconciliation queries still return the committed migration record.
	qByKey := f.doJSON(http.MethodGet, "/api/sso/sub2api/balance/migrations/"+idemKey, "", "", clientHeaders(app.ClientID, secret, token))
	require.Equal(t, http.StatusOK, qByKey.Code, qByKey.Body.String())
	assert.Contains(t, qByKey.Body.String(), migrationID)
	qByID := f.doJSON(http.MethodGet, "/api/sso/sub2api/balance/migrations/by-id/"+migrationID, "", "", clientHeaders(app.ClientID, secret, token))
	require.Equal(t, http.StatusOK, qByID.Code, qByID.Body.String())
	assert.Contains(t, qByID.Body.String(), migrationID)

	// Disabling LogConsumeEnabled still writes financial balance migration logs
	// and never pollutes dashboard CacheQuotaData.
	common.LogConsumeEnabled = false
	secondBody, _ := common.Marshal(map[string]any{
		"idempotency_key":         "s2a_mig_log_type_0002",
		"expected_sub":            strconv.Itoa(f.user.Id),
		"amount_quota":            500_000,
		"expected_quota_per_unit": 500000,
		"expected_amount_usd":     "1.000000",
		"user_confirmed":          true,
		"confirmation_scope":      "balance:migrate",
		"confirmed_at":            now,
		"target_account_id":       "sub_user_log_2",
	})
	secondRec := f.doJSON(http.MethodPost, "/api/sso/sub2api/balance/migrate", string(secondBody), "", clientHeaders(app.ClientID, secret, token))
	require.Equal(t, http.StatusOK, secondRec.Code, secondRec.Body.String())

	var totalConsumeLogs int64
	require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("user_id = ? AND type = ?", f.user.Id, model.LogTypeConsume).Count(&totalConsumeLogs).Error)
	assert.Equal(t, int64(3), totalConsumeLogs)

	model.CacheQuotaDataLock.Lock()
	cacheLen := len(model.CacheQuotaData)
	model.CacheQuotaDataLock.Unlock()
	assert.Zero(t, cacheLen)
}
