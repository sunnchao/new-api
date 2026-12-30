package controller

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func buildSub2APISettingsView(runtime *model.Sub2APIOAuthRuntime) model.Sub2APIOAuthSettingsView {
	legacy := common.LoadSub2APISSOConfig()
	issuer := runtime.Issuer
	if runtime.UsingLegacy && legacy != nil {
		issuer = legacy.Issuer
	}
	logoRaw, logoURL := common.ResolveSub2APILogo(common.Logo, issuer, system_setting.ServerAddress)
	view := model.Sub2APIOAuthSettingsView{
		Issuer:            runtime.Issuer,
		Configured:        runtime.Configured,
		UsingLegacyEnv:    runtime.UsingLegacy,
		LegacyEnvDetected: legacy != nil,
		SiteName:          common.SystemName,
		LogoRaw:           logoRaw,
		LogoURL:           logoURL,
		ServerAddress:     system_setting.ServerAddress,
		QuotaPerUnit:      decimal.NewFromFloat(common.QuotaPerUnit).String(),
	}
	if legacy != nil {
		view.LegacyEnvIssuer = legacy.Issuer
		view.LegacyEnvClientID = legacy.ClientID
		view.LegacyEnvRedirect = legacy.RedirectURI
	}
	return view
}

func AdminGetSub2APIOAuthSettings(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	runtime, err := model.GetSub2APIOAuthRuntime()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": buildSub2APISettingsView(runtime)})
}

func AdminUpdateSub2APIOAuthSettings(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	if _, ok := requireBrowserSession(c); !ok {
		return
	}
	var req struct {
		Issuer string `json:"issuer"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	issuer, err := model.SaveSub2APIOAuthSettings(req.Issuer)
	if err != nil {
		if errors.Is(err, model.ErrSub2APIAppInvalid) {
			common.ApiErrorT(c, "Public issuer must be a valid HTTPS origin (or loopback HTTP for local testing)")
			return
		}
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "sub2api.settings_update", map[string]any{"issuer": issuer, "configured": true})
	runtime, err := model.GetSub2APIOAuthRuntime()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": buildSub2APISettingsView(runtime)})
}

func AdminListSub2APIOAuthApps(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	apps, err := model.ListSub2APIOAuthApps()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": apps})
}

func sub2APIAdminAppError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrSub2APIAppNotFound):
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": common.NewMessage("OAuth application not found").Error()})
	case errors.Is(err, model.ErrSub2APIAppDuplicateID):
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": common.NewMessage("An application with this Client ID already exists").Error()})
	case errors.Is(err, model.ErrSub2APIAppInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": common.NewMessage("Invalid OAuth application configuration").Error()})
	case errors.Is(err, model.ErrSub2APILegacyEnvMissing):
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": common.NewMessage("No valid legacy Sub2API SSO environment configuration found").Error()})
	case errors.Is(err, model.ErrSub2APIIssuerUnset):
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": common.NewMessage("Please save the public issuer origin before generating a pairing code").Error()})
	case errors.Is(err, model.ErrSub2APIAppDisabled):
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": common.NewMessage("Enable the OAuth application before generating a pairing code").Error()})
	default:
		common.ApiError(c, err)
	}
}

func AdminCreateSub2APIOAuthApp(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	if _, ok := requireBrowserSession(c); !ok {
		return
	}
	var req struct {
		Name                string `json:"name"`
		TargetOrigin        string `json:"target_origin"`
		RedirectURI         string `json:"redirect_uri"`
		Enabled             *bool  `json:"enabled"`
		AllowProfile        *bool  `json:"allow_profile"`
		AllowLoginLink      *bool  `json:"allow_login_link"`
		AllowBalanceRead    bool   `json:"allow_balance_read"`
		AllowBalanceMigrate bool   `json:"allow_balance_migrate"`
		Mode                string `json:"mode"`
		ClientID            string `json:"client_id"`
		ClientSecret        string `json:"client_secret"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	allowProfile := true
	if req.AllowProfile != nil {
		allowProfile = *req.AllowProfile
	}
	allowLoginLink := true
	if req.AllowLoginLink != nil {
		allowLoginLink = *req.AllowLoginLink
	}
	app, plainSecret, err := model.CreateSub2APIOAuthApp(model.Sub2APIOAuthAppInput{
		Name:                req.Name,
		TargetOrigin:        req.TargetOrigin,
		RedirectURI:         req.RedirectURI,
		Enabled:             enabled,
		AllowProfile:        allowProfile,
		AllowLoginLink:      allowLoginLink,
		AllowBalanceRead:    req.AllowBalanceRead,
		AllowBalanceMigrate: req.AllowBalanceMigrate,
		Mode:                req.Mode,
		ClientID:            req.ClientID,
		ClientSecret:        req.ClientSecret,
		CreatedBy:           c.GetInt("id"),
	})
	if err != nil {
		sub2APIAdminAppError(c, err)
		return
	}
	recordManageAudit(c, "sub2api.app_create", map[string]any{
		"app_id": app.Id, "app_name": app.Name, "mode": req.Mode,
		"client_id": app.ClientID, "target_origin": app.TargetOrigin, "enabled": app.Enabled,
	})
	data := gin.H{"app": app}
	if plainSecret != "" {
		data["client_secret"] = plainSecret
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": data})
}

func AdminUpdateSub2APIOAuthApp(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	if _, ok := requireBrowserSession(c); !ok {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var req struct {
		Name                string `json:"name"`
		TargetOrigin        string `json:"target_origin"`
		RedirectURI         string `json:"redirect_uri"`
		Enabled             bool   `json:"enabled"`
		AllowProfile        bool   `json:"allow_profile"`
		AllowLoginLink      bool   `json:"allow_login_link"`
		AllowBalanceRead    bool   `json:"allow_balance_read"`
		AllowBalanceMigrate bool   `json:"allow_balance_migrate"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	app, configChanged, err := model.UpdateSub2APIOAuthApp(id, model.Sub2APIOAuthAppInput{
		Name:                req.Name,
		TargetOrigin:        req.TargetOrigin,
		RedirectURI:         req.RedirectURI,
		Enabled:             req.Enabled,
		AllowProfile:        req.AllowProfile,
		AllowLoginLink:      req.AllowLoginLink,
		AllowBalanceRead:    req.AllowBalanceRead,
		AllowBalanceMigrate: req.AllowBalanceMigrate,
		CreatedBy:           c.GetInt("id"),
	})
	if err != nil {
		sub2APIAdminAppError(c, err)
		return
	}
	recordManageAudit(c, "sub2api.app_update", map[string]any{
		"app_id": app.Id, "app_name": app.Name, "target_origin": app.TargetOrigin,
		"enabled": app.Enabled, "grants_revoked": configChanged,
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"app": app, "grants_revoked": configChanged}})
}

func AdminToggleSub2APIOAuthAppStatus(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	if _, ok := requireBrowserSession(c); !ok {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	app, err := model.SetSub2APIOAuthAppEnabled(id, req.Enabled)
	if err != nil {
		sub2APIAdminAppError(c, err)
		return
	}
	recordManageAudit(c, "sub2api.app_status", map[string]any{
		"app_id": app.Id, "app_name": app.Name, "enabled": app.Enabled,
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": app})
}

func AdminResetSub2APIOAuthAppSecret(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	if _, ok := requireBrowserSession(c); !ok {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var req struct {
		ClientSecret string `json:"client_secret"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			common.ApiErrorT(c, "Invalid parameters")
			return
		}
	}
	app, newSecret, err := model.ResetSub2APIOAuthAppSecret(id, req.ClientSecret, c.GetInt("id"))
	if err != nil {
		sub2APIAdminAppError(c, err)
		return
	}
	recordManageAudit(c, "sub2api.app_reset_secret", map[string]any{
		"app_id": app.Id, "app_name": app.Name, "secret_version": app.SecretVersion,
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"app": app, "client_secret": newSecret}})
}

func AdminDeleteSub2APIOAuthApp(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	if _, ok := requireBrowserSession(c); !ok {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	app, err := model.DeleteSub2APIOAuthApp(id, c.GetInt("id"))
	if err != nil {
		sub2APIAdminAppError(c, err)
		return
	}
	recordManageAudit(c, "sub2api.app_delete", map[string]any{
		"app_id": app.Id, "app_name": app.Name, "client_id": app.ClientID,
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}

func AdminCreateSub2APIPairingCode(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	if _, ok := requireBrowserSession(c); !ok {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	code, expiresAt, app, issuer, err := model.CreateSub2APIPairingCode(id)
	if err != nil {
		sub2APIAdminAppError(c, err)
		return
	}
	recordManageAudit(c, "sub2api.pairing_create", map[string]any{
		"app_id": app.Id, "app_name": app.Name, "expires_at": expiresAt,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"pairing_code":  code,
			"expires_at":    expiresAt,
			"issuer":        issuer,
			"app_id":        app.Id,
			"app_name":      app.Name,
			"target_origin": app.TargetOrigin,
			"redirect_uri":  app.RedirectURI,
		},
	})
}

func AdminListSub2APIOAuthAppGrants(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("p", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	items, total, err := model.ListSub2APIOAuthAppGrants(id, c.Query("status"), page, pageSize)
	if err != nil {
		sub2APIAdminAppError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"items": items, "total": total}})
}

func AdminRevokeSub2APIOAuthGrant(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	if _, ok := requireBrowserSession(c); !ok {
		return
	}
	grantID := c.Param("grant_id")
	grant, err := model.RevokeSub2APIOAuthGrantByID(grantID, 0, c.GetInt("id"), "admin_revoked")
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": common.NewMessage("Authorization grant not found").Error()})
			return
		}
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "sub2api.grant_revoke", map[string]any{
		"grant_id": grant.GrantID, "app_id": grant.AppID, "target_user_id": grant.UserID,
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}

func AdminRevokeAllSub2APIOAuthAppGrants(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	if _, ok := requireBrowserSession(c); !ok {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	count, err := model.RevokeAllSub2APIOAuthAppGrants(id, c.GetInt("id"), "admin_revoked_all")
	if err != nil {
		sub2APIAdminAppError(c, err)
		return
	}
	recordManageAudit(c, "sub2api.grant_revoke_all", map[string]any{
		"app_id": id, "count": count,
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"revoked_count": count}})
}

func AdminListSub2APIBalanceMigrations(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	appID, _ := strconv.Atoi(c.Query("app_id"))
	userID, _ := strconv.Atoi(c.Query("user_id"))
	page, _ := strconv.Atoi(c.DefaultQuery("p", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	items, total, err := model.ListSub2APIBalanceMigrations(appID, userID, page, pageSize)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"items": items, "total": total}})
}

func GetSelfSub2APIOAuthGrants(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	identity, ok := requireBrowserSession(c)
	if !ok {
		return
	}
	items, err := model.ListUserSub2APIOAuthGrants(identity.UserID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": items})
}

func RevokeSelfSub2APIOAuthGrant(c *gin.Context) {
	setSub2APISecurityHeaders(c)
	identity, ok := requireBrowserSession(c)
	if !ok {
		return
	}
	grantID := c.Param("id")
	grant, err := model.RevokeSub2APIOAuthGrantByID(grantID, identity.UserID, identity.UserID, "user_revoked")
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": common.NewMessage("Authorization grant not found").Error()})
			return
		}
		common.ApiError(c, err)
		return
	}
	model.RecordOperationAuditLog(identity.UserID, c.GetInt("role"),
		auditContentEN("sub2api.grant_revoke_self", map[string]any{"grant_id": grant.GrantID}),
		c.ClientIP(), "sub2api.grant_revoke_self",
		map[string]any{"grant_id": grant.GrantID, "app_id": grant.AppID},
		auditOperatorInfo(c), nil, c,
	)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}
