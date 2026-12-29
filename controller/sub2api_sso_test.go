package controller

import (
	"encoding/base32"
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
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	ssoIssuer   = "https://new.example"
	ssoCallback = "https://sub.example/custom/finish?tenant=a%2Bb"
	ssoState    = "a+b /&?你好#=1"
	ssoConsent  = "/api/sso/sub2api/consent"
	ssoExchange = "/api/sso/sub2api/exchange"
	// RFC 7636, Appendix B.
	ssoVerifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	ssoChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
)

func configureSub2API(t *testing.T) {
	t.Helper()
	t.Setenv("SUB2API_SSO_ENABLED", "true")
	t.Setenv("SUB2API_SSO_ISSUER", ssoIssuer+"/")
	t.Setenv("SUB2API_SSO_CLIENT_ID", "trusted")
	t.Setenv("SUB2API_SSO_CLIENT_SECRET", "test-client-credential")
	t.Setenv("SUB2API_SSO_REDIRECT_URI", ssoCallback)
}

func sub2APIRequest() url.Values {
	return url.Values{
		"response_type": {"code"}, "client_id": {"trusted"}, "redirect_uri": {ssoCallback},
		"state": {ssoState}, "code_challenge": {ssoChallenge}, "code_challenge_method": {"S256"},
	}
}

func sub2APIForm(code string) url.Values {
	return url.Values{
		"grant_type": {"authorization_code"}, "client_id": {"trusted"}, "client_secret": {"test-client-credential"},
		"redirect_uri": {ssoCallback}, "code": {code}, "code_verifier": {ssoVerifier},
	}
}

func sub2APIRouter() *gin.Engine {
	engine := gin.New()
	engine.GET("/sso/sub2api/authorize", AuthorizeSub2API)
	engine.GET(ssoConsent, middleware.UserAuth(), GetSub2APIConsent)
	engine.POST(ssoConsent, middleware.UserAuth(), DecideSub2APIConsent)
	engine.POST(ssoExchange, ExchangeSub2API)
	engine.POST("/api/user/login", Login)
	engine.POST("/api/user/login/verify", VerifyLogin)
	return engine
}

func ssoHTTP(engine *gin.Engine, method, target, body, access, origin string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if target == ssoExchange {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
	} else {
		req.Header.Set("Content-Type", "application/json")
	}
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, req)
	return response
}

func TestSub2APISSORejectsInvalidRequestsLocally(t *testing.T) {
	configureSub2API(t)
	engine := sub2APIRouter()
	for _, tc := range []struct{ key, value string }{
		{"ENABLED", ""}, {"ENABLED", "false"}, {"CLIENT_ID", ""}, {"CLIENT_SECRET", " "},
		{"ISSUER", "http://new.example"}, {"ISSUER", "https://new.example/dashboard"},
		{"REDIRECT_URI", "http://localhost.example/finish"}, {"REDIRECT_URI", "//sub.example/finish"},
		{"REDIRECT_URI", "https://user@sub.example/finish"}, {"REDIRECT_URI", ssoCallback + "#part"},
		{"REDIRECT_URI", ssoCallback + "&state=fixed"}, {"REDIRECT_URI", "https://sub.example:65536/finish"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			t.Setenv("SUB2API_SSO_"+tc.key, tc.value)
			start := ssoHTTP(engine, "GET", "/sso/sub2api/authorize?"+sub2APIRequest().Encode(), "", "", "")
			assert.Equal(t, 404, start.Code)
			assert.Empty(t, start.Header().Get("Location"))
			assert.Equal(t, 404, ssoHTTP(engine, "POST", ssoExchange, sub2APIForm("unused").Encode(), "", "").Code)
		})
	}
	for _, tc := range []struct{ key, value string }{
		{"client_id", "Trusted"}, {"redirect_uri", ssoCallback + "&more=1"}, {"redirect_uri", "https://sub.example/custom/finish?tenant=a%2bb"},
		{"response_type", "token"}, {"state", ""}, {"state", " "}, {"code_challenge_method", "plain"},
		{"code_challenge", "short"}, {"code_challenge", ssoChallenge + "="}, {"code_challenge", strings.Repeat("_", 43)},
	} {
		params := sub2APIRequest()
		params.Set(tc.key, tc.value)
		response := ssoHTTP(engine, "GET", "/sso/sub2api/authorize?"+params.Encode(), "", "", "")
		assert.Equal(t, 400, response.Code, tc.key)
		assert.Empty(t, response.Header().Get("Location"))
	}
	params := sub2APIRequest()
	params.Add("redirect_uri", "https://other.example")
	assert.Equal(t, 400, ssoHTTP(engine, "GET", "/sso/sub2api/authorize?"+params.Encode(), "", "", "").Code)
	for _, host := range []string{"127.0.0.1", "localhost", "[::1]"} {
		t.Setenv("SUB2API_SSO_ISSUER", "http://"+host+":3000/")
		t.Setenv("SUB2API_SSO_REDIRECT_URI", "http://"+host+":8080/finish")
		config := common.LoadSub2APISSOConfig()
		require.NotNil(t, config)
		assert.Equal(t, "http://"+host+":3000", config.Issuer)
	}
}

type ssoFixture struct {
	engine *gin.Engine
	user   *model.User
	access string
}

func newSSOFixture(t *testing.T) ssoFixture {
	t.Helper()
	configureSub2API(t)
	user, identity := setupSecurityEnrollmentTest(t)
	access, _, err := service.IssueAccessToken(identity)
	require.NoError(t, err)
	return ssoFixture{engine: sub2APIRouter(), user: user, access: access}
}

func (s ssoFixture) start(t *testing.T) string {
	t.Helper()
	start := ssoHTTP(s.engine, "GET", "/sso/sub2api/authorize?"+sub2APIRequest().Encode(), "", "", "")
	require.Equal(t, 303, start.Code)
	location, err := url.Parse(start.Header().Get("Location"))
	require.NoError(t, err)
	require.Empty(t, location.Host)
	require.Equal(t, "/sso/sub2api/consent", location.Path)
	require.Len(t, location.Query(), 1)
	requestID := location.Query().Get("request")
	require.NotEmpty(t, requestID)
	return requestID
}

func (s ssoFixture) csrf(t *testing.T, requestID string) string {
	t.Helper()
	response := ssoHTTP(s.engine, "GET", ssoConsent+"?request="+requestID, "", s.access, "")
	require.Equal(t, 200, response.Code)
	var preview map[string]string
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &preview))
	assert.Equal(t, "https://sub.example", preview["client_origin"])
	assert.Equal(t, s.user.Username, preview["username"])
	require.NotEmpty(t, preview["csrf_token"])
	return preview["csrf_token"]
}

func (s ssoFixture) decide(t *testing.T, requestID, csrf, action, origin string) *httptest.ResponseRecorder {
	t.Helper()
	data, err := common.Marshal(map[string]string{"request": requestID, "csrf_token": csrf, "action": action})
	require.NoError(t, err)
	return ssoHTTP(s.engine, "POST", ssoConsent, string(data), s.access, origin)
}

func (s ssoFixture) callback(t *testing.T, requestID, action string) url.Values {
	t.Helper()
	csrf := s.csrf(t, requestID)
	response := s.decide(t, requestID, csrf, action, ssoIssuer)
	require.Equal(t, 200, response.Code)
	require.Empty(t, response.Header().Values("Set-Cookie"))
	var result map[string]string
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
	require.True(t, strings.HasPrefix(result["redirect_uri"], ssoCallback+"&"))
	redirect, err := url.Parse(result["redirect_uri"])
	require.NoError(t, err)
	require.Equal(t, ssoState, redirect.Query().Get("state"))
	assert.Equal(t, 400, s.decide(t, requestID, csrf, "approve", ssoIssuer).Code)
	return redirect.Query()
}

func (s ssoFixture) exchange(form url.Values) *httptest.ResponseRecorder {
	return ssoHTTP(s.engine, "POST", ssoExchange, form.Encode(), "", "")
}

func (s ssoFixture) verifyIdentity(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	require.Equal(t, 200, response.Code)
	assert.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	assert.Equal(t, "no-cache", response.Header().Get("Pragma"))
	assert.Empty(t, response.Header().Values("Set-Cookie"))
	var result map[string]any
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
	assert.Equal(t, map[string]any{"iss": ssoIssuer, "sub": strconv.Itoa(s.user.Id), "preferred_username": s.user.Username}, result)
}

func TestSub2APISSOApproveAndExchangeOnce(t *testing.T) {
	s := newSSOFixture(t)
	result := s.callback(t, s.start(t), "approve")
	code := result.Get("code")
	require.NotEmpty(t, code)
	require.Len(t, result, 3) // the registered tenant, state and code
	flow, err := model.GetAuthFlow(code, model.AuthFlowMatch{Purpose: model.AuthFlowPurposeSub2APICode})
	require.NoError(t, err)
	assert.NotEqual(t, code, flow.TokenHash)
	assert.NotContains(t, flow.Payload, code)
	assert.NotContains(t, flow.Payload, ssoVerifier)
	assert.NotContains(t, flow.Payload, "test-client-credential")
	for _, tc := range []struct {
		key, value string
		status     int
	}{
		{"grant_type", "password", 400}, {"client_id", "wrong", 401}, {"client_secret", "wrong", 401},
		{"redirect_uri", ssoCallback + "/", 400}, {"code", "other", 400}, {"code_verifier", strings.Repeat("A", 43), 400},
		{"code_verifier", strings.Repeat("A", 42), 400}, {"code_verifier", strings.Repeat("A", 129), 400},
		{"code_verifier", ssoVerifier + "+", 400},
	} {
		form := sub2APIForm(code)
		form.Set(tc.key, tc.value)
		response := s.exchange(form)
		assert.Equal(t, tc.status, response.Code, tc.key)
		assert.Empty(t, response.Header().Values("Set-Cookie"))
		assert.NotContains(t, response.Body.String(), code)
	}
	duplicated := sub2APIForm(code)
	duplicated.Add("client_id", "other")
	assert.Equal(t, 400, s.exchange(duplicated).Code)
	recorder := httptest.NewRecorder()
	s.engine.ServeHTTP(recorder, httptest.NewRequest("POST", ssoExchange, strings.NewReader("{}")))
	assert.Equal(t, 415, recorder.Code)
	t.Run("changed registration", func(t *testing.T) {
		t.Setenv("SUB2API_SSO_REDIRECT_URI", ssoCallback+"/new")
		form := sub2APIForm(code)
		form.Set("redirect_uri", ssoCallback+"/new")
		assert.Equal(t, 400, s.exchange(form).Code)
	})
	s.verifyIdentity(t, s.exchange(sub2APIForm(code)))
	assert.Equal(t, 400, s.exchange(sub2APIForm(code)).Code)
}

func TestSub2APISSOConsentBoundToSessionAndCancellationFinal(t *testing.T) {
	s := newSSOFixture(t)
	requestID := s.start(t)
	csrf := s.csrf(t, requestID)
	other, err := service.CreateLoginSession(s.user.Id, "password", "127.0.0.1", "other-browser")
	require.NoError(t, err)
	second := s
	second.access = other.AccessToken
	for _, action := range []string{"approve", "cancel"} {
		assert.Equal(t, 403, s.decide(t, requestID, "", action, ssoIssuer).Code)
		assert.Equal(t, 403, s.decide(t, requestID, csrf, action, "https://other.example").Code)
		assert.Equal(t, 403, second.decide(t, requestID, csrf, action, ssoIssuer).Code)
	}
	result := s.callback(t, requestID, "cancel")
	assert.Equal(t, "access_denied", result.Get("error"))
	assert.False(t, result.Has("code"))
	var codes int64
	require.NoError(t, model.DB.Model(&model.AuthFlow{}).Where("purpose = ?", model.AuthFlowPurposeSub2APICode).Count(&codes).Error)
	assert.Zero(t, codes)
}

func TestSub2APISSOConcurrentExchange(t *testing.T) {
	s := newSSOFixture(t)
	form := sub2APIForm(s.callback(t, s.start(t), "approve").Get("code"))
	responses := make([]*httptest.ResponseRecorder, 8)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range responses {
		wg.Go(func() {
			<-start
			responses[i] = s.exchange(form)
		})
	}
	close(start)
	wg.Wait()
	successes := 0
	for _, response := range responses {
		if response.Code == 200 {
			successes++
			s.verifyIdentity(t, response)
		} else {
			assert.Equal(t, 400, response.Code)
		}
	}
	assert.Equal(t, 1, successes)
}

func TestSub2APISSOExpiredOrDisabled(t *testing.T) {
	s := newSSOFixture(t)
	requestID := s.start(t)
	csrf := s.csrf(t, requestID)
	require.NoError(t, model.DB.Model(&model.AuthFlow{}).Where("purpose = ?", model.AuthFlowPurposeSub2APIConsent).Update("expires_at", time.Now().Add(-time.Minute)).Error)
	assert.Equal(t, 400, s.decide(t, requestID, csrf, "approve", ssoIssuer).Code)
	code := s.callback(t, s.start(t), "approve").Get("code")
	require.NoError(t, model.DB.Model(&model.AuthFlow{}).Where("purpose = ?", model.AuthFlowPurposeSub2APICode).Update("expires_at", time.Now().Add(-time.Minute)).Error)
	assert.Equal(t, 400, s.exchange(sub2APIForm(code)).Code)
	code = s.callback(t, s.start(t), "approve").Get("code")
	requestID = s.start(t)
	csrf = s.csrf(t, requestID)
	require.NoError(t, model.DB.Model(s.user).Update("status", common.UserStatusDisabled).Error)
	assert.GreaterOrEqual(t, s.decide(t, requestID, csrf, "approve", ssoIssuer).Code, 400)
	assert.Equal(t, 400, s.exchange(sub2APIForm(code)).Code)
	require.NoError(t, model.DB.Delete(s.user).Error)
	assert.Equal(t, 400, s.exchange(sub2APIForm(code)).Code)
}

func TestSub2APISSOResumesOnlyAfterMFA(t *testing.T) {
	s := newSSOFixture(t)
	factor := &model.TwoFA{UserId: s.user.Id, Secret: base32.StdEncoding.EncodeToString([]byte("sso-test-totp-secret")), IsEnabled: true}
	require.NoError(t, model.DB.Create(factor).Error)
	requestID := s.start(t)
	target := ssoConsent + "?request=" + requestID
	assert.Equal(t, 401, ssoHTTP(s.engine, "GET", target, "", "", "").Code)
	credentials, err := common.Marshal(map[string]string{"username": s.user.Username, "password": "enrollment-password"})
	require.NoError(t, err)
	login := ssoHTTP(s.engine, "POST", "/api/user/login", string(credentials), "", ssoIssuer)
	var first struct {
		Data service.LoginChallenge `json:"data"`
	}
	require.NoError(t, common.Unmarshal(login.Body.Bytes(), &first))
	require.True(t, first.Data.RequireVerification)
	require.Empty(t, login.Header().Values("Set-Cookie"))
	assert.Equal(t, 401, ssoHTTP(s.engine, "GET", target, "", first.Data.FlowToken, "").Code)
	otp, err := totp.GenerateCode(factor.Secret, time.Now())
	require.NoError(t, err)
	verify, err := common.Marshal(map[string]string{"flow_token": first.Data.FlowToken, "code": otp})
	require.NoError(t, err)
	completed := ssoHTTP(s.engine, "POST", "/api/user/login/verify", string(verify), "", ssoIssuer)
	var second struct {
		Data service.AuthBundle `json:"data"`
	}
	require.NoError(t, common.Unmarshal(completed.Body.Bytes(), &second))
	require.NotEmpty(t, second.Data.AccessToken)
	s.access = second.Data.AccessToken
	code := s.callback(t, requestID, "approve").Get("code")
	s.verifyIdentity(t, s.exchange(sub2APIForm(code)))
}
