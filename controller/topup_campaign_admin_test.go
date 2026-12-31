package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type topupCampaignAdminTestFixture struct {
	engine      *gin.Engine
	rootToken   string
	adminToken  string
	commonToken string
	targetUser  *model.User
	now         time.Time
	campaignKey string
}

func setupTopupCampaignAdminControllerTest(t *testing.T) topupCampaignAdminTestFixture {
	t.Helper()
	require.NoError(t, i18n.Init())

	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousRedisEnabled := common.RedisEnabled
	previousMemoryCache := common.MemoryCacheEnabled
	previousMaster := common.IsMasterNode
	previousSQLitePath := common.SQLitePath
	previousSecret := common.SessionSecret
	previousQuotaPerUnit := common.QuotaPerUnit
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()

	t.Setenv("SQL_DSN", "")
	t.Setenv("LOG_SQL_DSN", "")
	common.IsMasterNode = false
	common.MemoryCacheEnabled = false
	common.RedisEnabled = false
	common.SessionSecret = "topup-campaign-admin-test-secret"
	common.QuotaPerUnit = 500000
	common.SQLitePath = filepath.Join(t.TempDir(), "topup-campaign-admin.db")
	require.NoError(t, model.InitDB())
	db := model.DB
	model.LOG_DB = db
	common.SetLogDatabaseType(common.MainDatabaseType())
	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.UserSession{},
		&model.TopUp{},
		&model.TopupCampaignEvent{},
		&model.Log{},
		&model.AuditLog{},
		&model.Option{},
		&model.UserAccessToken{},
	))

	now := time.Now()
	campaignKey := "admin-ctrl-test"
	periods := fmt.Sprintf(
		`[{"campaign_key":%q,"start_time":%d,"end_time":%d,"day_bonus_start":%d,"day_bonus_end":%d,"day_bonus_rate":0.05,"tiers":[{"min_amount":100,"bonus_amount":10},{"min_amount":300,"bonus_amount":40}]}]`,
		campaignKey,
		now.Add(-time.Hour).Unix(),
		now.Add(time.Hour).Unix(),
		now.Add(-time.Hour).Unix(),
		now.Add(time.Hour).Unix(),
	)
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"topup_campaign_setting.enabled": "true",
		"topup_campaign_setting.periods": periods,
	}))

	t.Cleanup(func() {
		_ = config.GlobalConfig.LoadFromDB(map[string]string{
			"topup_campaign_setting.enabled": "false",
			"topup_campaign_setting.periods": "[]",
		})
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.RedisEnabled = previousRedisEnabled
		common.MemoryCacheEnabled = previousMemoryCache
		common.IsMasterNode = previousMaster
		common.SQLitePath = previousSQLitePath
		common.SessionSecret = previousSecret
		common.QuotaPerUnit = previousQuotaPerUnit
		common.SetDatabaseTypes(previousMainType, previousLogType)
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	createUserWithSession := func(username string, role int) (*model.User, string) {
		user := &model.User{
			Username:    username,
			DisplayName: username,
			Email:       username + "@example.com",
			Password:    "hashed-placeholder",
			Role:        role,
			Status:      common.UserStatusEnabled,
			Group:       "default",
			AffCode:     "aff-" + username,
			AuthVersion: 1,
		}
		require.NoError(t, model.DB.Create(user).Error)
		session, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "test-agent")
		require.NoError(t, err)
		return user, session.AccessToken
	}

	_, rootToken := createUserWithSession("campaign-root", common.RoleRootUser)
	_, adminToken := createUserWithSession("campaign-admin", common.RoleAdminUser)
	targetUser, commonToken := createUserWithSession("campaign-target", common.RoleCommonUser)

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	api := engine.Group("/api")
	api.GET("/topup/campaign", middleware.TryUserAuth(), middleware.DisableCache(), GetTopupCampaign)
	adminGroup := api.Group("/topup/campaign/admin")
	adminGroup.Use(middleware.DisableCache(), middleware.RootAuth())
	{
		adminGroup.GET("/user-progress", AdminGetUserTopupCampaignProgress)
		adminGroup.POST("/adjust-tier", AdminAdjustUserTopupCampaignTier)
	}

	return topupCampaignAdminTestFixture{
		engine:      engine,
		rootToken:   rootToken,
		adminToken:  adminToken,
		commonToken: commonToken,
		targetUser:  targetUser,
		now:         now,
		campaignKey: campaignKey,
	}
}

func (f topupCampaignAdminTestFixture) do(method, target, body, bearer string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, req)
	return rec
}

func TestAdminTopupCampaignAuthEnforcement(t *testing.T) {
	f := setupTopupCampaignAdminControllerTest(t)
	progressPath := fmt.Sprintf("/api/topup/campaign/admin/user-progress?user_id=%d&campaign_key=%s", f.targetUser.Id, f.campaignKey)
	adjustBody := fmt.Sprintf(`{"user_id":%d,"campaign_key":%q,"amount_usd":150,"grant_bonus":false}`, f.targetUser.Id, f.campaignKey)

	tests := []struct {
		name       string
		bearer     string
		wantStatus int
	}{
		{name: "anonymous", bearer: "", wantStatus: http.StatusUnauthorized},
		{name: "common user", bearer: f.commonToken, wantStatus: http.StatusForbidden},
		{name: "regular admin", bearer: f.adminToken, wantStatus: http.StatusForbidden},
		{name: "root user", bearer: f.rootToken, wantStatus: http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.do(http.MethodGet, progressPath, "", tc.bearer)
			assert.Equal(t, tc.wantStatus, rec.Code)
			if tc.wantStatus != http.StatusOK {
				recPost := f.do(http.MethodPost, "/api/topup/campaign/admin/adjust-tier", adjustBody, tc.bearer)
				assert.Equal(t, tc.wantStatus, recPost.Code)
			}
		})
	}
}

func TestAdminTopupCampaignProgressAndAdjustFlow(t *testing.T) {
	f := setupTopupCampaignAdminControllerTest(t)

	// Invalid query params return success:false.
	badRec := f.do(http.MethodGet, "/api/topup/campaign/admin/user-progress?user_id=0&campaign_key=", "", f.rootToken)
	require.Equal(t, http.StatusOK, badRec.Code)
	var badResp struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(badRec.Body.Bytes(), &badResp))
	assert.False(t, badResp.Success)

	// Invalid amount payloads return success:false.
	for _, rawAmount := range []string{"0", "-5", "1000001", "0.0000001", `"abc"`} {
		invalidBody := fmt.Sprintf(
			`{"user_id":%d,"campaign_key":%q,"amount_usd":%s,"grant_bonus":false}`,
			f.targetUser.Id, f.campaignKey, rawAmount,
		)
		rec := f.do(http.MethodPost, "/api/topup/campaign/admin/adjust-tier", invalidBody, f.rootToken)
		require.Equal(t, http.StatusOK, rec.Code)
		var resp struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		assert.False(t, resp.Success, "expected failure for amount_usd=%s", rawAmount)
	}

	// Below Tier 1 ($60) with grant_bonus: true succeeds with matched_tier_index=0, zero bonus, no LogTypeTopup row.
	adjustBelowBody := fmt.Sprintf(
		`{"user_id":%d,"campaign_key":%q,"amount_usd":60,"grant_bonus":true,"reason":"partial direct sub"}`,
		f.targetUser.Id, f.campaignKey,
	)
	rec0 := f.do(http.MethodPost, "/api/topup/campaign/admin/adjust-tier", adjustBelowBody, f.rootToken)
	require.Equal(t, http.StatusOK, rec0.Code)
	var resp0 struct {
		Success bool `json:"success"`
		Data    struct {
			EventID             int64   `json:"event_id"`
			AmountDeltaUSD      float64 `json:"amount_delta_usd"`
			CumulativeAmountUSD float64 `json:"cumulative_amount_usd"`
			MatchedTierIndex    int     `json:"matched_tier_index"`
			TierBonusDeltaUSD   float64 `json:"tier_bonus_delta_usd"`
			WalletCreditedUSD   float64 `json:"wallet_credited_usd"`
			GrantBonus          bool    `json:"grant_bonus"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(rec0.Body.Bytes(), &resp0))
	assert.True(t, resp0.Success)
	assert.Positive(t, resp0.Data.EventID)
	assert.Equal(t, 60.0, resp0.Data.AmountDeltaUSD)
	assert.Equal(t, 60.0, resp0.Data.CumulativeAmountUSD)
	assert.Equal(t, 0, resp0.Data.MatchedTierIndex)
	assert.Zero(t, resp0.Data.TierBonusDeltaUSD)
	assert.Zero(t, resp0.Data.WalletCreditedUSD)

	var topupLogs int64
	require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("user_id = ? AND type = ?", f.targetUser.Id, model.LogTypeTopup).Count(&topupLogs).Error)
	assert.Zero(t, topupLogs)

	// Crossing Tier 1 ($90 -> cumulative $150) with grant_bonus: false -> audit log only, no wallet credit.
	adjustNoGrantBody := fmt.Sprintf(
		`{"user_id":%d,"campaign_key":%q,"amount_usd":90,"grant_bonus":false,"reason":"direct sub tier 1"}`,
		f.targetUser.Id, f.campaignKey,
	)
	rec1 := f.do(http.MethodPost, "/api/topup/campaign/admin/adjust-tier", adjustNoGrantBody, f.rootToken)
	require.Equal(t, http.StatusOK, rec1.Code)
	var resp1 struct {
		Success bool `json:"success"`
		Data    struct {
			AmountDeltaUSD      float64 `json:"amount_delta_usd"`
			CumulativeAmountUSD float64 `json:"cumulative_amount_usd"`
			MatchedTierIndex    int     `json:"matched_tier_index"`
			TierBonusDeltaUSD   float64 `json:"tier_bonus_delta_usd"`
			WalletCreditedUSD   float64 `json:"wallet_credited_usd"`
			GrantBonus          bool    `json:"grant_bonus"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(rec1.Body.Bytes(), &resp1))
	assert.True(t, resp1.Success)
	assert.Equal(t, 90.0, resp1.Data.AmountDeltaUSD)
	assert.Equal(t, 150.0, resp1.Data.CumulativeAmountUSD)
	assert.Equal(t, 1, resp1.Data.MatchedTierIndex)
	assert.Equal(t, 10.0, resp1.Data.TierBonusDeltaUSD)
	assert.Zero(t, resp1.Data.WalletCreditedUSD)
	assert.False(t, resp1.Data.GrantBonus)

	var updatedUser model.User
	require.NoError(t, model.DB.First(&updatedUser, f.targetUser.Id).Error)
	assert.Zero(t, updatedUser.Quota)

	require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("user_id = ? AND type = ?", f.targetUser.Id, model.LogTypeTopup).Count(&topupLogs).Error)
	assert.Zero(t, topupLogs)

	var failedAuditLogs []model.AuditLog
	require.NoError(t, model.LOG_DB.Where("action = ? AND success = ?", "topup_campaign.tier_adjust", false).Find(&failedAuditLogs).Error)
	require.Len(t, failedAuditLogs, 5)
	for _, entry := range failedAuditLogs {
		assert.Equal(t, "Failed top-up campaign tier adjustment", entry.Content)
		assert.NotContains(t, entry.Content, "${")
		assert.NotContains(t, entry.Content, "{{")
		failedOther, marshalErr := common.Marshal(entry.Other)
		require.NoError(t, marshalErr)
		assert.Contains(t, string(failedOther), `"failure_reason":"`)
	}

	var auditLogs []model.AuditLog
	require.NoError(t, model.LOG_DB.Where("action = ? AND success = ?", "topup_campaign.tier_adjust", true).Order("id ASC").Find(&auditLogs).Error)
	require.Len(t, auditLogs, 2)
	assert.Contains(t, auditLogs[0].Content, "partial direct sub")
	assert.NotContains(t, auditLogs[0].Content, "${")
	assert.NotContains(t, auditLogs[0].Content, "{{")
	assert.NotContains(t, auditLogs[0].Content, "}}")
	assert.Contains(t, auditLogs[0].Content, f.targetUser.Username)
	assert.Contains(t, auditLogs[0].Content, f.campaignKey)
	assert.Contains(t, auditLogs[0].Content, "No tier yet")
	assert.Contains(t, auditLogs[0].Content, "60.00")
	auditOther0, err := common.Marshal(auditLogs[0].Other)
	require.NoError(t, err)
	assert.Contains(t, string(auditOther0), `"amount_delta_usd":60`)
	assert.Contains(t, string(auditOther0), `"matched_tier_index":0`)
	assert.Contains(t, string(auditOther0), `"target_tier_index":0`)
	assert.Contains(t, auditLogs[1].Content, "direct sub tier 1")
	assert.NotContains(t, auditLogs[1].Content, "${")
	assert.NotContains(t, auditLogs[1].Content, "{{")
	assert.NotContains(t, auditLogs[1].Content, "}}")
	assert.Contains(t, auditLogs[1].Content, f.targetUser.Username)
	assert.Contains(t, auditLogs[1].Content, f.campaignKey)
	assert.Contains(t, auditLogs[1].Content, "Tier 1")
	assert.Contains(t, auditLogs[1].Content, "90.00")
	assert.Contains(t, auditLogs[1].Content, "150.00")
	auditOther1, err := common.Marshal(auditLogs[1].Other)
	require.NoError(t, err)
	assert.Contains(t, string(auditOther1), `"amount_delta_usd":90`)
	assert.Contains(t, string(auditOther1), `"cumulative_amount_usd":150`)
	assert.Contains(t, string(auditOther1), `"matched_tier_index":1`)
	assert.Contains(t, string(auditOther1), `"target_tier_index":1`)

	// Crossing Tier 2 ($200 -> cumulative $350) with grant_bonus: true -> credits wallet, writes audit log AND LogTypeTopup row.
	adjustGrantBody := fmt.Sprintf(
		`{"user_id":%d,"campaign_key":%q,"amount_usd":200,"grant_bonus":true,"reason":"upgrade bonus"}`,
		f.targetUser.Id, f.campaignKey,
	)
	rec2 := f.do(http.MethodPost, "/api/topup/campaign/admin/adjust-tier", adjustGrantBody, f.rootToken)
	require.Equal(t, http.StatusOK, rec2.Code)
	var resp2 struct {
		Success bool `json:"success"`
		Data    struct {
			AmountDeltaUSD      float64 `json:"amount_delta_usd"`
			CumulativeAmountUSD float64 `json:"cumulative_amount_usd"`
			MatchedTierIndex    int     `json:"matched_tier_index"`
			TierBonusDeltaUSD   float64 `json:"tier_bonus_delta_usd"`
			WalletCreditedUSD   float64 `json:"wallet_credited_usd"`
			GrantBonus          bool    `json:"grant_bonus"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(rec2.Body.Bytes(), &resp2))
	assert.True(t, resp2.Success)
	assert.Equal(t, 200.0, resp2.Data.AmountDeltaUSD)
	assert.Equal(t, 350.0, resp2.Data.CumulativeAmountUSD)
	assert.Equal(t, 2, resp2.Data.MatchedTierIndex)
	assert.Equal(t, 40.0, resp2.Data.TierBonusDeltaUSD)
	assert.Equal(t, 40.0, resp2.Data.WalletCreditedUSD)
	assert.True(t, resp2.Data.GrantBonus)

	require.NoError(t, model.DB.First(&updatedUser, f.targetUser.Id).Error)
	assert.Equal(t, int(40*common.QuotaPerUnit), updatedUser.Quota)

	var userTopupLogs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ? AND type = ?", f.targetUser.Id, model.LogTypeTopup).Find(&userTopupLogs).Error)
	require.Len(t, userTopupLogs, 1)
	assert.NotContains(t, userTopupLogs[0].Content, "${")
	assert.NotContains(t, userTopupLogs[0].Content, "{{")
	assert.NotContains(t, userTopupLogs[0].Content, "}}")
	assert.Contains(t, userTopupLogs[0].Content, f.targetUser.Username)
	assert.Contains(t, userTopupLogs[0].Content, f.campaignKey)
	assert.Contains(t, userTopupLogs[0].Content, "Tier 2")
	assert.Contains(t, userTopupLogs[0].Content, "200.00")
	assert.Contains(t, userTopupLogs[0].Content, "350.00")
	assert.Contains(t, userTopupLogs[0].Content, "40.00")
	assert.Contains(t, userTopupLogs[0].Other, "admin_info")
	assert.Contains(t, userTopupLogs[0].Other, "topup_campaign.tier_adjust_grant")
	assert.Contains(t, userTopupLogs[0].Other, `"amount_delta_usd":200`)
	assert.Contains(t, userTopupLogs[0].Other, `"cumulative_amount_usd":350`)
	assert.Contains(t, userTopupLogs[0].Other, `"matched_tier_index":2`)
	assert.Contains(t, userTopupLogs[0].Other, `"target_tier_index":2`)

	var grantAuditLogs []model.AuditLog
	require.NoError(t, model.LOG_DB.Where("action = ?", "topup_campaign.tier_adjust_grant").Find(&grantAuditLogs).Error)
	require.Len(t, grantAuditLogs, 1)
	assert.NotContains(t, grantAuditLogs[0].Content, "${")
	assert.NotContains(t, grantAuditLogs[0].Content, "{{")
	assert.NotContains(t, grantAuditLogs[0].Content, "}}")
	assert.Contains(t, grantAuditLogs[0].Content, f.targetUser.Username)
	assert.Contains(t, grantAuditLogs[0].Content, f.campaignKey)
	assert.Contains(t, grantAuditLogs[0].Content, "Tier 2")
	assert.Contains(t, grantAuditLogs[0].Content, "200.00")
	assert.Contains(t, grantAuditLogs[0].Content, "350.00")
	assert.Contains(t, grantAuditLogs[0].Content, "40.00")
	grantAuditOther, err := common.Marshal(grantAuditLogs[0].Other)
	require.NoError(t, err)
	assert.Contains(t, string(grantAuditOther), `"matched_tier_index":2`)
	assert.Contains(t, string(grantAuditOther), `"target_tier_index":2`)

	// Admin progress endpoint reflects exact events, quota metadata, and reached top tier.
	progressPath := fmt.Sprintf("/api/topup/campaign/admin/user-progress?user_id=%d&campaign_key=%s", f.targetUser.Id, f.campaignKey)
	progRec := f.do(http.MethodGet, progressPath, "", f.rootToken)
	require.Equal(t, http.StatusOK, progRec.Code)
	var progResp struct {
		Success bool `json:"success"`
		Data    struct {
			Campaign struct {
				Adjustable   bool    `json:"adjustable"`
				QuotaPerUnit float64 `json:"quota_per_unit"`
				Tiers        []struct {
					TierIndex            int   `json:"tier_index"`
					MinQuota             int64 `json:"min_quota"`
					CumulativeBonusQuota int64 `json:"cumulative_bonus_quota"`
					Reached              bool  `json:"reached"`
					Selectable           bool  `json:"selectable"`
				} `json:"tiers"`
			} `json:"campaign"`
			Progress struct {
				CumulativeAmount float64 `json:"cumulative_amount"`
				TierBonusGranted float64 `json:"tier_bonus_granted"`
				CurrentTierIndex int     `json:"current_tier_index"`
				TopReached       bool    `json:"top_reached"`
			} `json:"progress"`
			Events []struct {
				Source    string  `json:"source"`
				SourceId  int64   `json:"source_id"`
				AmountUSD float64 `json:"amount_usd"`
			} `json:"events"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(progRec.Body.Bytes(), &progResp))
	assert.True(t, progResp.Success)
	assert.True(t, progResp.Data.Campaign.Adjustable)
	assert.Equal(t, 500000.0, progResp.Data.Campaign.QuotaPerUnit)
	require.Len(t, progResp.Data.Campaign.Tiers, 2)
	assert.Equal(t, int64(100*500000), progResp.Data.Campaign.Tiers[0].MinQuota)
	assert.Equal(t, int64(10*500000), progResp.Data.Campaign.Tiers[0].CumulativeBonusQuota)
	assert.True(t, progResp.Data.Campaign.Tiers[0].Reached)
	assert.False(t, progResp.Data.Campaign.Tiers[0].Selectable)
	assert.True(t, progResp.Data.Campaign.Tiers[1].Reached)
	assert.False(t, progResp.Data.Campaign.Tiers[1].Selectable)
	assert.Equal(t, 350.0, progResp.Data.Progress.CumulativeAmount)
	assert.Equal(t, 50.0, progResp.Data.Progress.TierBonusGranted)
	assert.Equal(t, 1, progResp.Data.Progress.CurrentTierIndex)
	assert.True(t, progResp.Data.Progress.TopReached)
	require.Len(t, progResp.Data.Events, 3)
	assert.Equal(t, model.TopupCampaignSourceAdmin, progResp.Data.Events[0].Source)
	assert.Equal(t, 200.0, progResp.Data.Events[0].AmountUSD)
	assert.Equal(t, 90.0, progResp.Data.Events[1].AmountUSD)
	assert.Equal(t, 60.0, progResp.Data.Events[2].AmountUSD)

	// User-facing endpoint stays fully consistent with admin adjustments.
	selfRec := f.do(http.MethodGet, "/api/topup/campaign", "", f.commonToken)
	require.Equal(t, http.StatusOK, selfRec.Code)
	var selfResp struct {
		Success bool `json:"success"`
		Data    struct {
			Self struct {
				CumulativeAmount float64 `json:"cumulative_amount"`
				TierBonusGranted float64 `json:"tier_bonus_granted"`
				CurrentTierIndex int     `json:"current_tier_index"`
				TopReached       bool    `json:"top_reached"`
			} `json:"self"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(selfRec.Body.Bytes(), &selfResp))
	assert.True(t, selfResp.Success)
	assert.Equal(t, 350.0, selfResp.Data.Self.CumulativeAmount)
	assert.Equal(t, 50.0, selfResp.Data.Self.TierBonusGranted)
	assert.Equal(t, 1, selfResp.Data.Self.CurrentTierIndex)
	assert.True(t, selfResp.Data.Self.TopReached)
}

func TestAdminTopupCampaignAdjustLogsRMBAndLegacyReadNormalization(t *testing.T) {
	f := setupTopupCampaignAdminControllerTest(t)

	general := operation_setting.GetGeneralSetting()
	previousDisplayType := general.QuotaDisplayType
	previousExchangeRate := operation_setting.USDExchangeRate
	general.QuotaDisplayType = operation_setting.QuotaDisplayTypeCNY
	operation_setting.USDExchangeRate = 7.2
	t.Cleanup(func() {
		general.QuotaDisplayType = previousDisplayType
		operation_setting.USDExchangeRate = previousExchangeRate
	})

	campaignKey := "yuandan-2027"
	periods := fmt.Sprintf(
		`[{"campaign_key":%q,"start_time":%d,"end_time":%d,"tiers":[{"min_amount":50,"bonus_amount":5},{"min_amount":100,"bonus_amount":10}]}]`,
		campaignKey,
		f.now.Add(-time.Hour).Unix(),
		f.now.Add(time.Hour).Unix(),
	)
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"topup_campaign_setting.enabled": "true",
		"topup_campaign_setting.periods": periods,
	}))

	blockUser := &model.User{
		Id:          4,
		Username:    "block",
		DisplayName: "block",
		Email:       "block@example.com",
		Password:    "hashed-placeholder",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
		Group:       "default",
		AffCode:     "aff-block",
		AuthVersion: 1,
	}
	require.NoError(t, model.DB.Create(blockUser).Error)
	require.Equal(t, 4, blockUser.Id)

	// Below tier 1 with grant_bonus=false -> matched_tier_index=0 and target_tier_index=0.
	belowBody := fmt.Sprintf(`{"user_id":%d,"campaign_key":%q,"amount_usd":20,"grant_bonus":false}`, blockUser.Id, campaignKey)
	recBelow := f.do(http.MethodPost, "/api/topup/campaign/admin/adjust-tier", belowBody, f.rootToken)
	require.Equal(t, http.StatusOK, recBelow.Code)
	assert.Contains(t, recBelow.Body.String(), `"success":true`)

	// Tier 1 non-grant adjustment on secondary user -> matched_tier_index=1 and target_tier_index=1.
	nonGrantBody := fmt.Sprintf(`{"user_id":%d,"campaign_key":%q,"amount_usd":50,"grant_bonus":false}`, f.targetUser.Id, campaignKey)
	recNonGrant := f.do(http.MethodPost, "/api/topup/campaign/admin/adjust-tier", nonGrantBody, f.rootToken)
	require.Equal(t, http.StatusOK, recNonGrant.Code)
	assert.Contains(t, recNonGrant.Body.String(), `"success":true`)

	// Crossing tier 2 ($80 -> cumulative $100) with grant_bonus=true -> $15 * 7.2 = ¥108.000000.
	grantBody := fmt.Sprintf(`{"user_id":%d,"campaign_key":%q,"amount_usd":80,"grant_bonus":true}`, blockUser.Id, campaignKey)
	recGrant := f.do(http.MethodPost, "/api/topup/campaign/admin/adjust-tier", grantBody, f.rootToken)
	require.Equal(t, http.StatusOK, recGrant.Code)
	assert.Contains(t, recGrant.Body.String(), `"success":true`)

	for _, viewerRole := range []int{common.RoleRootUser, common.RoleAdminUser} {
		audits, total, err := model.GetAuditLogs(model.AuditLogFilter{Category: model.AuditCategoryOperation}, 0, 20, viewerRole)
		require.NoError(t, err)
		if viewerRole == common.RoleRootUser {
			assert.EqualValues(t, 3, total)
			var sawTier0, sawTier1, sawGrant bool
			for _, entry := range audits {
				assert.NotContains(t, entry.Content, "${")
				assert.NotContains(t, entry.Content, "{{")
				assert.NotContains(t, entry.Content, "}}")
				encoded, marshalErr := common.Marshal(entry.Other)
				require.NoError(t, marshalErr)
				switch entry.Action {
				case "topup_campaign.tier_adjust":
					if strings.Contains(entry.Content, "block") {
						sawTier0 = true
						assert.Contains(t, string(encoded), `"matched_tier_index":0`)
						assert.Contains(t, string(encoded), `"target_tier_index":0`)
					} else {
						sawTier1 = true
						assert.Contains(t, string(encoded), `"matched_tier_index":1`)
						assert.Contains(t, string(encoded), `"target_tier_index":1`)
						assert.Contains(t, entry.Content, "¥36.000000")
					}
				case "topup_campaign.tier_adjust_grant":
					sawGrant = true
					assert.Contains(t, entry.Content, "block")
					assert.Contains(t, entry.Content, campaignKey)
					assert.Contains(t, entry.Content, "¥108.000000")
					assert.Contains(t, string(encoded), `"matched_tier_index":2`)
					assert.Contains(t, string(encoded), `"target_tier_index":2`)
				}
			}
			assert.True(t, sawTier0)
			assert.True(t, sawTier1)
			assert.True(t, sawGrant)
		}
	}

	allLogs, totalLogs, err := model.GetAllLogs(model.LogFilter{Type: model.LogTypeTopup}, 0, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, totalLogs)
	require.Len(t, allLogs, 1)
	model.FormatRootLogs(allLogs)
	assert.Contains(t, allLogs[0].Content, "block")
	assert.Contains(t, allLogs[0].Content, campaignKey)
	assert.Contains(t, allLogs[0].Content, "¥108.000000")
	assert.NotContains(t, allLogs[0].Content, "${")
	assert.NotContains(t, allLogs[0].Content, "{{")
	assert.NotContains(t, allLogs[0].Content, "}}")
	assert.Contains(t, allLogs[0].Other, `"matched_tier_index":2`)
	assert.Contains(t, allLogs[0].Other, `"target_tier_index":2`)

	model.FormatAdminLogs(allLogs)
	assert.Contains(t, allLogs[0].Other, `"matched_tier_index":2`)
	assert.Contains(t, allLogs[0].Other, `"target_tier_index":2`)

	userLogs, totalUserLogs, err := model.GetUserLogs(blockUser.Id, model.LogFilter{Type: model.LogTypeTopup}, 0, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, totalUserLogs)
	require.Len(t, userLogs, 1)
	assert.Contains(t, userLogs[0].Content, "¥108.000000")
	assert.Contains(t, userLogs[0].Other, `"matched_tier_index":2`)
	assert.Contains(t, userLogs[0].Other, `"target_tier_index":2`)

	// Stored v2 (missing target_tier_index), v1 (only target_tier_index), degraded (only matched_tier), and failed rows.
	nowUnix := f.now.Unix()
	storedAudits := []model.AuditLog{
		{
			EventId:   "legacy-v2-missing-target",
			UserId:    blockUser.Id,
			Username:  "block",
			ActorRole: common.RoleAdminUser,
			CreatedAt: nowUnix + 1,
			Category:  model.AuditCategoryOperation,
			Action:    "topup_campaign.tier_adjust_grant",
			Success:   true,
			RequestId: "req-v2-missing-target",
			Content:   "Stored v2 record",
			Other: model.AuditOther{
				Op: &model.AuditOperation{
					Action: "topup_campaign.tier_adjust_grant",
					Params: model.AuditFields{
						"campaign_key":       campaignKey,
						"target_username":    "block",
						"target_user_id":     4,
						"matched_tier_index": 2,
						"matched_tier":       "Tier 2",
						"quota":              "¥108.000000",
					},
				},
			},
		},
		{
			EventId:   "legacy-v1-only-target",
			UserId:    blockUser.Id,
			Username:  "block",
			ActorRole: common.RoleAdminUser,
			CreatedAt: nowUnix + 2,
			Category:  model.AuditCategoryOperation,
			Action:    "topup_campaign.tier_adjust_grant",
			Success:   true,
			RequestId: "req-v1-only-target",
			Content:   "Stored v1 record",
			Other: model.AuditOther{
				Op: &model.AuditOperation{
					Action: "topup_campaign.tier_adjust_grant",
					Params: model.AuditFields{
						"campaign_key":      campaignKey,
						"target_username":   "block",
						"target_user_id":    4,
						"target_tier_index": 2,
						"quota":             "¥108.000000",
					},
				},
			},
		},
		{
			EventId:   "legacy-label-only",
			UserId:    blockUser.Id,
			Username:  "block",
			ActorRole: common.RoleAdminUser,
			CreatedAt: nowUnix + 3,
			Category:  model.AuditCategoryOperation,
			Action:    "topup_campaign.tier_adjust",
			Success:   true,
			RequestId: "req-label-only",
			Content:   "Stored label-only record",
			Other: model.AuditOther{
				Op: &model.AuditOperation{
					Action: "topup_campaign.tier_adjust",
					Params: model.AuditFields{
						"campaign_key":    campaignKey,
						"target_username": "block",
						"target_user_id":  4,
						"matched_tier":    "Tier 2",
					},
				},
			},
		},
		{
			EventId:   "legacy-failed-no-tier",
			UserId:    blockUser.Id,
			Username:  "block",
			ActorRole: common.RoleAdminUser,
			CreatedAt: nowUnix + 4,
			Category:  model.AuditCategoryOperation,
			Action:    "topup_campaign.tier_adjust",
			Success:   false,
			RequestId: "req-failed-no-tier",
			Content:   "Failed top-up campaign tier adjustment",
			Other: model.AuditOther{
				Op: &model.AuditOperation{
					Action: "topup_campaign.tier_adjust",
					Params: model.AuditFields{
						"campaign_key":   campaignKey,
						"target_user_id": 4,
						"failure_reason": "not_whitelisted",
					},
				},
			},
		},
	}
	for i := range storedAudits {
		require.NoError(t, model.LOG_DB.Create(&storedAudits[i]).Error)
	}

	for _, viewerRole := range []int{common.RoleAdminUser, common.RoleRootUser} {
		for _, tc := range []struct {
			requestID   string
			expectTiers bool
		}{
			{"req-v2-missing-target", true},
			{"req-v1-only-target", true},
			{"req-label-only", true},
			{"req-failed-no-tier", false},
		} {
			rows, _, queryErr := model.GetAuditLogs(model.AuditLogFilter{RequestId: tc.requestID}, 0, 5, viewerRole)
			require.NoError(t, queryErr)
			require.Len(t, rows, 1)
			encoded, marshalErr := common.Marshal(rows[0].Other)
			require.NoError(t, marshalErr)
			if tc.expectTiers {
				assert.Contains(t, string(encoded), `"matched_tier_index":2`, tc.requestID)
				assert.Contains(t, string(encoded), `"target_tier_index":2`, tc.requestID)
			} else {
				assert.NotContains(t, string(encoded), `"target_tier_index"`, tc.requestID)
				assert.NotContains(t, string(encoded), `"matched_tier_index"`, tc.requestID)
			}
		}
	}

	storedLogs := []model.Log{
		{
			UserId:    blockUser.Id,
			Username:  "block",
			CreatedAt: nowUnix + 1,
			Type:      model.LogTypeTopup,
			RequestId: "log-v2-missing-target",
			Content:   "Stored v2 topup log",
			Other:     `{"admin_info":{"admin_id":1},"op":{"action":"topup_campaign.tier_adjust_grant","params":{"campaign_key":"yuandan-2027","target_username":"block","target_user_id":4,"matched_tier_index":2,"matched_tier":"Tier 2","quota":"¥108.000000"}}}`,
		},
		{
			UserId:    blockUser.Id,
			Username:  "block",
			CreatedAt: nowUnix + 2,
			Type:      model.LogTypeTopup,
			RequestId: "log-v1-only-target",
			Content:   "Stored v1 topup log",
			Other:     `{"admin_info":{"admin_id":1},"op":{"action":"topup_campaign.tier_adjust_grant","params":{"campaign_key":"yuandan-2027","target_username":"block","target_user_id":4,"target_tier_index":2,"quota":"¥108.000000"}}}`,
		},
		{
			UserId:    blockUser.Id,
			Username:  "block",
			CreatedAt: nowUnix + 3,
			Type:      model.LogTypeTopup,
			RequestId: "log-label-only",
			Content:   "Stored label-only topup log",
			Other:     `{"admin_info":{"admin_id":1},"op":{"action":"topup_campaign.tier_adjust_grant","params":{"campaign_key":"yuandan-2027","target_username":"block","target_user_id":4,"matched_tier":"Tier 2","quota":"¥108.000000"}}}`,
		},
	}
	for i := range storedLogs {
		require.NoError(t, model.LOG_DB.Create(&storedLogs[i]).Error)
	}

	for _, reqID := range []string{"log-v2-missing-target", "log-v1-only-target", "log-label-only"} {
		adminLogs, _, queryErr := model.GetAllLogs(model.LogFilter{RequestId: reqID}, 0, 5)
		require.NoError(t, queryErr)
		require.Len(t, adminLogs, 1)
		model.FormatAdminLogs(adminLogs)
		assert.Contains(t, adminLogs[0].Other, `"matched_tier_index":2`, reqID)
		assert.Contains(t, adminLogs[0].Other, `"target_tier_index":2`, reqID)

		rootLogs, _, queryErr := model.GetAllLogs(model.LogFilter{RequestId: reqID}, 0, 5)
		require.NoError(t, queryErr)
		require.Len(t, rootLogs, 1)
		model.FormatRootLogs(rootLogs)
		assert.Contains(t, rootLogs[0].Other, `"matched_tier_index":2`, reqID)
		assert.Contains(t, rootLogs[0].Other, `"target_tier_index":2`, reqID)

		selfLogs, _, queryErr := model.GetUserLogs(blockUser.Id, model.LogFilter{RequestId: reqID}, 0, 5)
		require.NoError(t, queryErr)
		require.Len(t, selfLogs, 1)
		assert.Contains(t, selfLogs[0].Other, `"matched_tier_index":2`, reqID)
		assert.Contains(t, selfLogs[0].Other, `"target_tier_index":2`, reqID)
	}
}
