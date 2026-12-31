package model

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	sqlitedriver "github.com/glebarez/go-sqlite"
	"github.com/glebarez/sqlite"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gormmysql "gorm.io/driver/mysql"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const testTopupCampaignKey = "campaign-test"

func setTestTopupCampaign(t *testing.T, now time.Time, tiers string, dayRate float64, active bool) {
	t.Helper()
	start := now.Add(-time.Hour).Unix()
	end := now.Add(time.Hour).Unix()
	values := map[string]string{
		"topup_campaign_setting.campaign_key":    testTopupCampaignKey,
		"topup_campaign_setting.start_time":      strconv.FormatInt(start, 10),
		"topup_campaign_setting.end_time":        strconv.FormatInt(end, 10),
		"topup_campaign_setting.day_bonus_start": strconv.FormatInt(start, 10),
		"topup_campaign_setting.day_bonus_end":   strconv.FormatInt(end, 10),
		"topup_campaign_setting.day_bonus_rate":  strconv.FormatFloat(dayRate, 'f', -1, 64),
		"topup_campaign_setting.tiers":           tiers,
	}
	if active {
		values["topup_campaign_setting.enabled"] = "true"
	} else {
		values["topup_campaign_setting.enabled"] = "false"
	}
	require.NoError(t, config.GlobalConfig.LoadFromDB(values))
	t.Cleanup(func() {
		_ = config.GlobalConfig.LoadFromDB(map[string]string{
			"topup_campaign_setting.enabled": "false",
		})
	})
}

func createCampaignTopUp(t *testing.T, userId int, amount int64) *TopUp {
	t.Helper()
	topUp := &TopUp{
		UserId:     userId,
		Amount:     amount,
		Money:      float64(amount),
		TradeNo:    fmt.Sprintf("campaign-%d-%d", userId, time.Now().UnixNano()),
		CreateTime: time.Now().Unix(),
		Status:     common.TopUpStatusSuccess,
	}
	require.NoError(t, DB.Create(topUp).Error)
	return topUp
}

func campaignBonusTotal(t *testing.T, userId int) int64 {
	t.Helper()
	return int64(getUserQuotaForPaymentGuardTest(t, userId))
}

func TestTopupCampaignGrantsEachReachedTierBonus(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	now := time.Now()
	// A lower bonus on a later tier is valid: each tier grants its own amount.
	setTestTopupCampaign(t, now,
		`[{"min_amount":100,"bonus_amount":10},{"min_amount":200,"bonus_amount":20},{"min_amount":400,"bonus_amount":10}]`,
		0, true)
	user := &User{Id: 3101, Username: "campaign-independent-tiers", Group: "default"}
	require.NoError(t, DB.Create(user).Error)

	first := createCampaignTopUp(t, user.Id, 100)
	firstGrant := grantTopupCampaignBonusAt(first, 100*int(common.QuotaPerUnit), now)
	assert.Equal(t, int64(10*common.QuotaPerUnit), firstGrant.TierBonusQuota)

	second := createCampaignTopUp(t, user.Id, 100)
	secondGrant := grantTopupCampaignBonusAt(second, 100*int(common.QuotaPerUnit), now)
	assert.Equal(t, int64(20*common.QuotaPerUnit), secondGrant.TierBonusQuota)
	assert.Equal(t, int64(30*common.QuotaPerUnit), campaignBonusTotal(t, user.Id))

	third := createCampaignTopUp(t, user.Id, 200)
	thirdGrant := grantTopupCampaignBonusAt(third, 200*int(common.QuotaPerUnit), now)
	assert.Equal(t, int64(10*common.QuotaPerUnit), thirdGrant.TierBonusQuota)
	assert.Equal(t, int64(40*common.QuotaPerUnit), campaignBonusTotal(t, user.Id))

	progress, err := GetTopupCampaignProgress(user.Id, operation_setting.GetTopupCampaignSetting().LatestPeriodAt(now))
	require.NoError(t, err)
	assert.Equal(t, int64(400*common.QuotaPerUnit), progress.AmountQuota)
	assert.Equal(t, int64(40*common.QuotaPerUnit), progress.TierBonusGranted)
}

func TestTopupCampaignGrantsAllTiersReachedByOneTopUp(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	now := time.Now()
	setTestTopupCampaign(t, now,
		`[{"min_amount":100,"bonus_amount":10},{"min_amount":200,"bonus_amount":20},{"min_amount":400,"bonus_amount":10}]`,
		0, true)
	user := &User{Id: 3108, Username: "campaign-tier-jump", Group: "default"}
	require.NoError(t, DB.Create(user).Error)

	topUp := createCampaignTopUp(t, user.Id, 400)
	grant := grantTopupCampaignBonusAt(topUp, 400*int(common.QuotaPerUnit), now)
	assert.Equal(t, int64(40*common.QuotaPerUnit), grant.TierBonusQuota)
	assert.Equal(t, int64(40*common.QuotaPerUnit), campaignBonusTotal(t, user.Id))

	repeated := grantTopupCampaignBonusAt(topUp, 400*int(common.QuotaPerUnit), now)
	assert.Zero(t, repeated.Total())
	assert.Equal(t, int64(40*common.QuotaPerUnit), campaignBonusTotal(t, user.Id))
}

func TestTopupCampaignGrantsDayBonusForEachTopUp(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	now := time.Now()
	setTestTopupCampaign(t, now, `[{"min_amount":100,"bonus_amount":10}]`, 0.05, true)
	user := &User{Id: 3102, Username: "campaign-day", Group: "default"}
	require.NoError(t, DB.Create(user).Error)

	topUp := createCampaignTopUp(t, user.Id, 100)
	grant := grantTopupCampaignBonusAt(topUp, 100*int(common.QuotaPerUnit), now)
	assert.Equal(t, int64(10*common.QuotaPerUnit), grant.TierBonusQuota)
	assert.Equal(t, int64(5*common.QuotaPerUnit), grant.DayBonusQuota)
	assert.Equal(t, int64(15*common.QuotaPerUnit), campaignBonusTotal(t, user.Id))

	second := createCampaignTopUp(t, user.Id, 50)
	secondGrant := grantTopupCampaignBonusAt(second, 50*int(common.QuotaPerUnit), now)
	assert.Zero(t, secondGrant.TierBonusQuota)
	assert.Equal(t, int64(50*common.QuotaPerUnit)*5/100, secondGrant.DayBonusQuota)
}

func TestTopupCampaignIgnoresInactiveCampaign(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	now := time.Now()
	setTestTopupCampaign(t, now, `[{"min_amount":100,"bonus_amount":10}]`, 0.05, false)
	user := &User{Id: 3103, Username: "campaign-off", Group: "default"}
	require.NoError(t, DB.Create(user).Error)

	topUp := createCampaignTopUp(t, user.Id, 100)
	grant := grantTopupCampaignBonusAt(topUp, 100*int(common.QuotaPerUnit), now)
	assert.Zero(t, grant.Total())
	assert.Zero(t, campaignBonusTotal(t, user.Id))

	var events int64
	require.NoError(t, DB.Model(&TopupCampaignEvent{}).Count(&events).Error)
	assert.Zero(t, events)
}

func TestTopupCampaignCountsRedemptionCodes(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	now := time.Now()
	setTestTopupCampaign(t, now, `[{"min_amount":100,"bonus_amount":10}]`, 0.05, true)
	user := &User{Id: 3104, Username: "campaign-redeem", Group: "default"}
	require.NoError(t, DB.Create(user).Error)

	quota := 100 * int(common.QuotaPerUnit)
	grant := grantRedemptionCampaignBonusAt(user.Id, 9001, quota, now)
	assert.Equal(t, int64(10*common.QuotaPerUnit), grant.TierBonusQuota)
	assert.Equal(t, int64(5*common.QuotaPerUnit), grant.DayBonusQuota)
	assert.Equal(t, int64(15*common.QuotaPerUnit), campaignBonusTotal(t, user.Id))

	// A retried settlement of the same code must not count it twice.
	repeated := grantRedemptionCampaignBonusAt(user.Id, 9001, quota, now)
	assert.Zero(t, repeated.Total())
	assert.Equal(t, int64(15*common.QuotaPerUnit), campaignBonusTotal(t, user.Id))

	progress, err := GetTopupCampaignProgress(user.Id, operation_setting.GetTopupCampaignSetting().LatestPeriodAt(time.Now()))
	require.NoError(t, err)
	assert.Equal(t, int64(quota), progress.AmountQuota)
	assert.Equal(t, int64(10*common.QuotaPerUnit), progress.TierBonusGranted)
}

func TestTopupCampaignSeparatesTopUpAndRedemptionIds(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	now := time.Now()
	setTestTopupCampaign(t, now, `[{"min_amount":100,"bonus_amount":10}]`, 0, true)
	user := &User{Id: 3105, Username: "campaign-id-space", Group: "default"}
	require.NoError(t, DB.Create(user).Error)

	topUp := createCampaignTopUp(t, user.Id, 100)
	quota := 100 * int(common.QuotaPerUnit)

	// A redemption code whose numeric id matches a top-up order must still be
	// counted on its own: the idempotency key is (source, source_id).
	redemptionGrant := grantRedemptionCampaignBonusAt(user.Id, topUp.Id, quota, now)
	assert.Equal(t, int64(10*common.QuotaPerUnit), redemptionGrant.TierBonusQuota)

	topUpGrant := grantTopupCampaignBonusAt(topUp, quota, now)
	assert.Zero(t, topUpGrant.TierBonusQuota)

	progress, err := GetTopupCampaignProgress(user.Id, operation_setting.GetTopupCampaignSetting().LatestPeriodAt(time.Now()))
	require.NoError(t, err)
	assert.Equal(t, int64(2*quota), progress.AmountQuota)

	var events int64
	require.NoError(t, DB.Model(&TopupCampaignEvent{}).Where("user_id = ?", user.Id).Count(&events).Error)
	assert.Equal(t, int64(2), events)
}

func TestTopupCampaignIgnoresEventsOutsideTheConfiguredWindow(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	now := time.Now()
	setTestTopupCampaign(t, now, `[{"min_amount":100,"bonus_amount":10}]`, 0, true)
	period := operation_setting.GetTopupCampaignSetting().LatestPeriodAt(now)
	user := &User{Id: 3106, Username: "campaign-window", Group: "default"}
	require.NoError(t, DB.Create(user).Error)

	// An event recorded before the window opened (e.g. the admin moved the
	// start time forward) must not count toward the campaign any more.
	require.NoError(t, DB.Create(&TopupCampaignEvent{
		Source:           TopupCampaignSourceRedemption,
		SourceId:         9101,
		UserId:           user.Id,
		CampaignKey:      period.CampaignKey,
		AmountQuota:      int64(300 * common.QuotaPerUnit),
		TierBonusGranted: int64(40 * common.QuotaPerUnit),
		CreatedAt:        period.StartTime - 60,
	}).Error)

	progress, err := GetTopupCampaignProgress(user.Id, period)
	require.NoError(t, err)
	assert.Zero(t, progress.AmountQuota)
	assert.Zero(t, progress.TierBonusGranted)

	// The first top-up inside the window starts a fresh cumulative total, so it
	// earns the full first tier again instead of a delta over the excluded row.
	topUp := createCampaignTopUp(t, user.Id, 100)
	grant := grantTopupCampaignBonusAt(topUp, 100*int(common.QuotaPerUnit), now)
	assert.Equal(t, int64(10*common.QuotaPerUnit), grant.TierBonusQuota)

	progress, err = GetTopupCampaignProgress(user.Id, period)
	require.NoError(t, err)
	assert.Equal(t, int64(100*common.QuotaPerUnit), progress.AmountQuota)
	assert.Equal(t, int64(10*common.QuotaPerUnit), progress.TierBonusGranted)
}

func TestTopupCampaignKeepsPeriodsSeparate(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	// The first period already ended; the running one starts an hour ago with
	// its own tiers, so the finished period's total must not carry over.
	now := time.Now()
	periods := fmt.Sprintf(
		`[{"campaign_key":"first","start_time":%d,"end_time":%d,"day_bonus_rate":0,"tiers":[{"min_amount":100,"bonus_amount":50}]},`+
			`{"campaign_key":"second","start_time":%d,"end_time":%d,"day_bonus_rate":0,"tiers":[{"min_amount":100,"bonus_amount":10}]}]`,
		now.Add(-48*time.Hour).Unix(), now.Add(-24*time.Hour).Unix(),
		now.Add(-time.Hour).Unix(), now.Add(time.Hour).Unix(),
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
	})

	user := &User{Id: 3107, Username: "campaign-periods", Group: "default"}
	require.NoError(t, DB.Create(user).Error)
	require.NoError(t, DB.Create(&TopupCampaignEvent{
		Source:           TopupCampaignSourceTopUp,
		SourceId:         9201,
		UserId:           user.Id,
		CampaignKey:      "first",
		AmountQuota:      int64(500 * common.QuotaPerUnit),
		TierBonusGranted: int64(50 * common.QuotaPerUnit),
		CreatedAt:        now.Add(-36 * time.Hour).Unix(),
	}).Error)

	second := operation_setting.GetTopupCampaignSetting().Periods[1]
	progress, err := GetTopupCampaignProgress(user.Id, second)
	require.NoError(t, err)
	assert.Zero(t, progress.AmountQuota)

	// The running period grants its own first tier from zero.
	topUp := createCampaignTopUp(t, user.Id, 100)
	grant := grantTopupCampaignBonusAt(topUp, 100*int(common.QuotaPerUnit), now)
	assert.Equal(t, int64(10*common.QuotaPerUnit), grant.TierBonusQuota)

	progress, err = GetTopupCampaignProgress(user.Id, second)
	require.NoError(t, err)
	assert.Equal(t, int64(100*common.QuotaPerUnit), progress.AmountQuota)
	assert.Equal(t, int64(10*common.QuotaPerUnit), progress.TierBonusGranted)

	// A top-up outside every period counts nowhere.
	inactive := grantTopupCampaignBonusAt(
		createCampaignTopUp(t, user.Id, 100),
		100*int(common.QuotaPerUnit),
		now.Add(48*time.Hour),
	)
	assert.Zero(t, inactive.Total())
}

func TestTopupCampaignWhitelistRestrictsParticipation(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	now := time.Now()
	periods := fmt.Sprintf(
		`[{"campaign_key":"whitelist","start_time":%d,"end_time":%d,"day_bonus_start":0,"day_bonus_end":0,"day_bonus_rate":0,"tiers":[{"min_amount":100,"bonus_amount":10}],"whitelist_user_ids":[3110]}]`,
		now.Add(-time.Hour).Unix(), now.Add(time.Hour).Unix(),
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
	})

	allowed := &User{Id: 3110, Username: "campaign-whitelisted", AffCode: "campaign-whitelisted", Group: "default"}
	blocked := &User{Id: 3111, Username: "campaign-not-whitelisted", AffCode: "campaign-not-whitelisted", Group: "default"}
	require.NoError(t, DB.Create(allowed).Error)
	require.NoError(t, DB.Create(blocked).Error)

	period := operation_setting.GetTopupCampaignSetting().Periods[0]
	assert.True(t, period.VisibleToUser(allowed.Id))
	assert.False(t, period.VisibleToUser(blocked.Id))

	grant := grantTopupCampaignBonusAt(
		createCampaignTopUp(t, allowed.Id, 100),
		100*int(common.QuotaPerUnit),
		now,
	)
	assert.Equal(t, int64(10*common.QuotaPerUnit), grant.TierBonusQuota)

	blockedGrant := grantTopupCampaignBonusAt(
		createCampaignTopUp(t, blocked.Id, 100),
		100*int(common.QuotaPerUnit),
		now,
	)
	assert.Zero(t, blockedGrant.Total())
	assert.Zero(t, campaignBonusTotal(t, blocked.Id))
}

func TestValidateTopupCampaignPeriodsKeepsEachRunSeparate(t *testing.T) {
	// Bonuses are independent per tier, so a higher threshold may grant less.
	independentBonuses := `[{"campaign_key":"november","start_time":100,"end_time":199,"day_bonus_start":0,"day_bonus_end":0,"day_bonus_rate":0,"tiers":[{"min_amount":100,"bonus_amount":10},{"min_amount":200,"bonus_amount":20},{"min_amount":400,"bonus_amount":10}]}]`
	require.NoError(t, operation_setting.ValidateTopupCampaignOption(
		operation_setting.TopupCampaignPeriodsOption, independentBonuses,
	))
	require.NoError(t, operation_setting.ValidateTopupCampaignOption(
		operation_setting.TopupCampaignTiersOption,
		`[{"min_amount":100,"bonus_amount":10},{"min_amount":200,"bonus_amount":20},{"min_amount":400,"bonus_amount":10}]`,
	))

	valid := `[` +
		`{"campaign_key":"november","start_time":100,"end_time":199,"day_bonus_start":0,"day_bonus_end":0,"day_bonus_rate":0,"tiers":[{"min_amount":100,"bonus_amount":10}]},` +
		`{"campaign_key":"december","start_time":200,"end_time":299,"day_bonus_start":250,"day_bonus_end":299,"day_bonus_rate":0.05,"tiers":[{"min_amount":100,"bonus_amount":10},{"min_amount":300,"bonus_amount":40}]}` +
		`]`
	require.NoError(t, operation_setting.ValidateTopupCampaignOption(
		operation_setting.TopupCampaignPeriodsOption, valid,
	))

	tests := []struct {
		name  string
		value string
		key   string
	}{
		{
			name: "overlapping periods",
			value: `[{"campaign_key":"a","start_time":100,"end_time":200,"tiers":[{"min_amount":100,"bonus_amount":10}]},` +
				`{"campaign_key":"b","start_time":200,"end_time":300,"tiers":[{"min_amount":100,"bonus_amount":10}]}]`,
			key: "Campaign periods cannot overlap",
		},
		{
			name:  "bonus day outside its period",
			value: `[{"campaign_key":"a","start_time":100,"end_time":200,"day_bonus_start":50,"day_bonus_end":150,"day_bonus_rate":0.05,"tiers":[{"min_amount":100,"bonus_amount":10}]}]`,
			key:   "Period {{index}}: bonus day window must be within the campaign period",
		},
		{
			name:  "period without tiers",
			value: `[{"campaign_key":"a","start_time":100,"end_time":200,"tiers":[]}]`,
			key:   "Period {{index}} has invalid tiers: {{error}}",
		},
		{
			name: "duplicate period keys",
			value: `[{"campaign_key":"a","start_time":100,"end_time":199,"tiers":[{"min_amount":100,"bonus_amount":10}]},` +
				`{"campaign_key":"a","start_time":200,"end_time":299,"tiers":[{"min_amount":100,"bonus_amount":10}]}]`,
			key: "Campaign keys must be unique across periods",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := operation_setting.ValidateTopupCampaignOption(
				operation_setting.TopupCampaignPeriodsOption, test.value,
			)
			require.Error(t, err)
			var message *common.Message
			require.True(t, errors.As(err, &message))
			assert.Equal(t, test.key, message.Key)
		})
	}
}

func TestMigrateTopupCampaignEventSourcesBackfillsLegacyRows(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Migrator().DropTable(&TopupCampaignEvent{}))
	t.Cleanup(func() {
		require.NoError(t, DB.Migrator().DropTable(&TopupCampaignEvent{}))
		require.NoError(t, DB.AutoMigrate(&TopupCampaignEvent{}))
	})

	require.NoError(t, DB.Exec(`CREATE TABLE topup_campaign_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		top_up_id integer NOT NULL,
		user_id integer NOT NULL,
		campaign_key varchar(64) NOT NULL,
		amount_quota bigint NOT NULL,
		tier_bonus_granted bigint NOT NULL DEFAULT 0,
		day_bonus_quota bigint NOT NULL DEFAULT 0,
		day_bonus_granted bigint NOT NULL DEFAULT 0,
		created_at bigint NOT NULL
	)`).Error)
	require.NoError(t, DB.Exec(`CREATE UNIQUE INDEX idx_topup_campaign_events_topup ON topup_campaign_events(top_up_id)`).Error)
	require.NoError(t, DB.Exec(`INSERT INTO topup_campaign_events (top_up_id, user_id, campaign_key, amount_quota, created_at) VALUES (11, 3201, 'legacy', 100, 1), (12, 3201, 'legacy', 200, 2)`).Error)

	require.NoError(t, migrateTopupCampaignEventSources())

	var events []TopupCampaignEvent
	require.NoError(t, DB.Order("top_up_id").Find(&events).Error)
	require.Len(t, events, 2)
	for _, event := range events {
		assert.Equal(t, TopupCampaignSourceTopUp, event.Source)
		assert.Equal(t, int64(event.TopUpId), event.SourceId)
	}
	assert.False(t, DB.Migrator().HasIndex(&TopupCampaignEvent{}, "idx_topup_campaign_events_topup"))

	// A second startup must be a no-op.
	require.NoError(t, migrateTopupCampaignEventSources())
}

func TestValidateTopupCampaignWhitelistUserIds(t *testing.T) {
	base := `[{"campaign_key":"whitelist","start_time":100,"end_time":199,"day_bonus_start":0,"day_bonus_end":0,"day_bonus_rate":0,"tiers":[{"min_amount":100,"bonus_amount":10}],"whitelist_user_ids":%s}]`
	require.NoError(t, operation_setting.ValidateTopupCampaignOption(
		operation_setting.TopupCampaignPeriodsOption,
		fmt.Sprintf(base, `[1001,1002]`),
	))
	require.Error(t, operation_setting.ValidateTopupCampaignOption(
		operation_setting.TopupCampaignPeriodsOption,
		fmt.Sprintf(base, `[0]`),
	))
}

func TestAdminAdjustUserTopupCampaignTierWithoutWalletGrant(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	now := time.Now()
	setTestTopupCampaign(t, now,
		`[{"min_amount":100,"bonus_amount":10},{"min_amount":300,"bonus_amount":40},{"min_amount":500,"bonus_amount":80}]`,
		0.05, true)
	user := &User{Id: 3301, Username: "admin-adjust-no-grant", AffCode: "admin-adjust-no-grant", Group: "default", Quota: 1234}
	require.NoError(t, DB.Create(user).Error)

	// Between tiers ($150 > Tier 1 $100, < Tier 2 $300), switch OFF:
	// records exact $150 amount, auto-matches Tier 1, marks $10 tier bonus claimed, no wallet credit and no day bonus.
	res, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      user.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   150,
		GrantBonus:  false,
		Reason:      "direct subscription grant",
	}, now)
	require.NoError(t, err)
	assert.Equal(t, TopupCampaignSourceAdmin, res.Event.Source)
	assert.Equal(t, int64(1), res.Event.SourceId)
	assert.Zero(t, res.Event.TopUpId)
	assert.Zero(t, res.Event.DayBonusQuota)
	assert.Zero(t, res.Event.DayBonusGranted)
	assert.Equal(t, int64(150*common.QuotaPerUnit), res.Event.AmountQuota)
	assert.Equal(t, int64(150*common.QuotaPerUnit), res.AmountDeltaQuota)
	assert.Equal(t, int64(10*common.QuotaPerUnit), res.TierBonusDeltaQuota)
	assert.Equal(t, 1, res.MatchedTierIndex)
	assert.Equal(t, 0, res.AfterTierIndex)
	assert.Zero(t, res.WalletCreditedQuota)
	assert.Equal(t, int64(1234), campaignBonusTotal(t, user.Id))

	// Subsequent real top-up of $100 (cumulative $250 < $300) grants zero tier bonus (never re-grants Tier 1).
	first := createCampaignTopUp(t, user.Id, 100)
	firstGrant := grantTopupCampaignBonusAt(first, 100*int(common.QuotaPerUnit), now)
	assert.Zero(t, firstGrant.TierBonusQuota)
	assert.Equal(t, int64(100*common.QuotaPerUnit)*5/100, firstGrant.DayBonusQuota)

	// Subsequent real top-up of $50 (cumulative $300) grants ONLY Tier 2 bonus ($40).
	second := createCampaignTopUp(t, user.Id, 50)
	secondGrant := grantTopupCampaignBonusAt(second, 50*int(common.QuotaPerUnit), now)
	assert.Equal(t, int64(40*common.QuotaPerUnit), secondGrant.TierBonusQuota)
	expectedQuota := int64(1234) + firstGrant.DayBonusQuota + secondGrant.DayBonusQuota + int64(40*common.QuotaPerUnit)
	assert.Equal(t, expectedQuota, campaignBonusTotal(t, user.Id))

	period := operation_setting.GetTopupCampaignSetting().LatestPeriodAt(now)
	progress, err := GetTopupCampaignProgress(user.Id, period)
	require.NoError(t, err)
	assert.Equal(t, int64(300*common.QuotaPerUnit), progress.AmountQuota)
	assert.Equal(t, int64(50*common.QuotaPerUnit), progress.TierBonusGranted)
}

func TestAdminAdjustUserTopupCampaignTierBelowFirstAndWithWalletGrant(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	now := time.Now()
	setTestTopupCampaign(t, now,
		`[{"min_amount":100,"bonus_amount":10},{"min_amount":300,"bonus_amount":40}]`,
		0.05, true)
	user := &User{Id: 3302, Username: "admin-adjust-grant", AffCode: "admin-adjust-grant", Group: "default", Quota: 500}
	require.NoError(t, DB.Create(user).Error)

	// Below Tier 1 ($60 < $100) with grant_bonus=true succeeds with zero bonus and unchanged wallet.
	belowRes, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      user.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   60,
		GrantBonus:  true,
	}, now)
	require.NoError(t, err)
	assert.Equal(t, int64(60*common.QuotaPerUnit), belowRes.Event.AmountQuota)
	assert.Zero(t, belowRes.TierBonusDeltaQuota)
	assert.Zero(t, belowRes.WalletCreditedQuota)
	assert.Equal(t, 0, belowRes.MatchedTierIndex)
	assert.Equal(t, -1, belowRes.AfterTierIndex)
	assert.Equal(t, int64(500), campaignBonusTotal(t, user.Id))

	// Subsequent real top-up of $40 reaches $100 and naturally unlocks Tier 1 ($10).
	topUp1 := createCampaignTopUp(t, user.Id, 40)
	grant1 := grantTopupCampaignBonusAt(topUp1, 40*int(common.QuotaPerUnit), now)
	assert.Equal(t, int64(10*common.QuotaPerUnit), grant1.TierBonusQuota)

	// Admin adjustment of $200 with grant_bonus=true reaches Tier 2 ($300) and credits $40 to wallet.
	grantRes, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      user.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   200,
		GrantBonus:  true,
	}, now)
	require.NoError(t, err)
	assert.Equal(t, 2, grantRes.MatchedTierIndex)
	assert.Equal(t, int64(40*common.QuotaPerUnit), grantRes.WalletCreditedQuota)
	assert.Zero(t, grantRes.Event.DayBonusQuota)
	assert.Zero(t, grantRes.Event.DayBonusGranted)
	assert.Equal(t, int64(500)+grant1.Total()+int64(40*common.QuotaPerUnit), campaignBonusTotal(t, user.Id))

	// Subsequent top-up after reaching Tier 2 yields zero additional tier bonus.
	topUp2 := createCampaignTopUp(t, user.Id, 100)
	grant2 := grantTopupCampaignBonusAt(topUp2, 100*int(common.QuotaPerUnit), now)
	assert.Zero(t, grant2.TierBonusQuota)

	// Ceiling protection rolls back both wallet update and event creation.
	cappedUser := &User{Id: 3303, Username: "admin-adjust-capped", AffCode: "admin-adjust-capped", Group: "default", Quota: common.MaxWalletQuota - 100}
	require.NoError(t, DB.Create(cappedUser).Error)

	_, err = adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      cappedUser.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   100,
		GrantBonus:  true,
	}, now)
	require.ErrorIs(t, err, ErrWalletQuotaLimitExceeded)
	assert.Equal(t, int64(common.MaxWalletQuota-100), campaignBonusTotal(t, cappedUser.Id))

	var eventCount int64
	require.NoError(t, DB.Model(&TopupCampaignEvent{}).Where("user_id = ?", cappedUser.Id).Count(&eventCount).Error)
	assert.Zero(t, eventCount)
}

func TestAdminAdjustUserTopupCampaignTierMultiJumpTopTierAndPrecision(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	now := time.Now()
	setTestTopupCampaign(t, now,
		`[{"min_amount":100,"bonus_amount":10},{"min_amount":300,"bonus_amount":40},{"min_amount":500,"bonus_amount":80}]`,
		0, true)

	// Single $350 adjustment jumps across Tier 1 and Tier 2.
	jumpUser := &User{Id: 3304, Username: "admin-jump", AffCode: "admin-jump", Group: "default"}
	require.NoError(t, DB.Create(jumpUser).Error)
	jumpRes, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      jumpUser.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   350,
		GrantBonus:  true,
	}, now)
	require.NoError(t, err)
	assert.Equal(t, int64(350*common.QuotaPerUnit), jumpRes.Event.AmountQuota)
	assert.Equal(t, 2, jumpRes.MatchedTierIndex)
	assert.Equal(t, int64(50*common.QuotaPerUnit), jumpRes.TierBonusDeltaQuota)
	assert.Equal(t, int64(50*common.QuotaPerUnit), campaignBonusTotal(t, jumpUser.Id))

	// Adjust $200 to reach Tier 3 ($550), then another $100 past highest tier: both succeed and record exact amount.
	topRes, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      jumpUser.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   200,
		GrantBonus:  false,
	}, now)
	require.NoError(t, err)
	assert.Equal(t, 3, topRes.MatchedTierIndex)
	assert.Equal(t, int64(80*common.QuotaPerUnit), topRes.TierBonusDeltaQuota)

	extraRes, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      jumpUser.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   100,
		GrantBonus:  true,
	}, now)
	require.NoError(t, err)
	assert.Equal(t, int64(100*common.QuotaPerUnit), extraRes.Event.AmountQuota)
	assert.Equal(t, int64(650*common.QuotaPerUnit), extraRes.After.AmountQuota)
	assert.Equal(t, 3, extraRes.MatchedTierIndex)
	assert.Zero(t, extraRes.TierBonusDeltaQuota)
	assert.Zero(t, extraRes.WalletCreditedQuota)

	// Large amount above int32 quota ($5000 * 500000 = 2.5e9 > math.MaxInt32) is never clamped.
	largeUser := &User{Id: 3305, Username: "admin-large", AffCode: "admin-large", Group: "default"}
	require.NoError(t, DB.Create(largeUser).Error)
	largeRes, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      largeUser.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   5000,
		GrantBonus:  false,
	}, now)
	require.NoError(t, err)
	assert.Equal(t, int64(5000)*int64(common.QuotaPerUnit), largeRes.Event.AmountQuota)
	assert.Greater(t, largeRes.Event.AmountQuota, int64(math.MaxInt32))
	assert.Equal(t, 3, largeRes.MatchedTierIndex)

	// Decimal precision: 99.99 + 0.01 hits exactly $100 tier; 150.25 stores exact quota.
	decUser := &User{Id: 3309, Username: "admin-dec", AffCode: "admin-dec", Group: "default"}
	require.NoError(t, DB.Create(decUser).Error)
	d1, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      decUser.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   99.99,
	}, now)
	require.NoError(t, err)
	assert.Equal(t, int64(49995000), d1.Event.AmountQuota)
	assert.Equal(t, 0, d1.MatchedTierIndex)

	d2, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      decUser.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   0.01,
		GrantBonus:  true,
	}, now)
	require.NoError(t, err)
	assert.Equal(t, int64(5000), d2.Event.AmountQuota)
	assert.Equal(t, int64(50000000), d2.After.AmountQuota)
	assert.Equal(t, 1, d2.MatchedTierIndex)
	assert.Equal(t, int64(10*common.QuotaPerUnit), d2.WalletCreditedQuota)

	d3, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      decUser.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   150.25,
	}, now)
	require.NoError(t, err)
	assert.Equal(t, int64(75125000), d3.Event.AmountQuota)

	// IEEE-754 classic case: 0.1 + 0.2 matches a $0.3 tier exactly.
	setTestTopupCampaign(t, now, `[{"min_amount":0.3,"bonus_amount":0.1}]`, 0, true)
	ieeeUser := &User{Id: 3310, Username: "admin-ieee", AffCode: "admin-ieee", Group: "default"}
	require.NoError(t, DB.Create(ieeeUser).Error)
	_, err = adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      ieeeUser.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   0.1,
	}, now)
	require.NoError(t, err)
	ieee2, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      ieeeUser.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   0.2,
		GrantBonus:  true,
	}, now)
	require.NoError(t, err)
	assert.Equal(t, int64(150000), ieee2.After.AmountQuota)
	assert.Equal(t, 1, ieee2.MatchedTierIndex)
	assert.Equal(t, int64(50000), ieee2.WalletCreditedQuota)
}

func TestAdminAdjustUserTopupCampaignTierSourceIDsAndRetry(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	now := time.Now()
	setTestTopupCampaign(t, now,
		`[{"min_amount":100,"bonus_amount":10},{"min_amount":300,"bonus_amount":40},{"min_amount":500,"bonus_amount":80}]`,
		0, true)

	// Sequential adjustments on the same user yield monotonic source_ids: 1, 2, 3.
	seqUser := &User{Id: 3306, Username: "admin-seq", AffCode: "admin-seq", Group: "default"}
	require.NoError(t, DB.Create(seqUser).Error)
	for i := range 3 {
		res, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
			UserId:      seqUser.Id,
			CampaignKey: testTopupCampaignKey,
			AmountUSD:   100,
		}, now)
		require.NoError(t, err)
		assert.Equal(t, int64(i+1), res.Event.SourceId)
	}

	// Forced duplicate source_id on the first attempt triggers clean retry and succeeds.
	retryUser := &User{Id: 3307, Username: "admin-retry", AffCode: "admin-retry", Group: "default"}
	require.NoError(t, DB.Create(retryUser).Error)
	attempts := 0
	adminTopupCampaignSourceIDHook = func(candidate int64) int64 {
		attempts++
		if attempts == 1 {
			return 1 // collide with existing source_id = 1
		}
		return candidate
	}
	t.Cleanup(func() { adminTopupCampaignSourceIDHook = nil })

	retryRes, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId:      retryUser.Id,
		CampaignKey: testTopupCampaignKey,
		AmountUSD:   100,
	}, now)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, attempts, 2)
	assert.Equal(t, int64(4), retryRes.Event.SourceId)
	adminTopupCampaignSourceIDHook = nil

	// Concurrent adjustments on different users never collide on (source, source_id).
	const workers = 6
	userIDs := make([]int, workers)
	for i := range workers {
		u := &User{Id: 3320 + i, Username: fmt.Sprintf("admin-conc-%d", i), AffCode: fmt.Sprintf("admin-conc-%d", i), Group: "default"}
		require.NoError(t, DB.Create(u).Error)
		userIDs[i] = u.Id
	}
	errs := make([]error, workers)
	sourceIDs := make([]int64, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			res, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
				UserId:      userIDs[i],
				CampaignKey: testTopupCampaignKey,
				AmountUSD:   100,
			}, now)
			errs[i] = err
			if res != nil {
				sourceIDs[i] = res.Event.SourceId
			}
		})
	}
	wg.Wait()
	seen := map[int64]bool{}
	for i := range workers {
		require.NoError(t, errs[i])
		assert.Positive(t, sourceIDs[i])
		assert.False(t, seen[sourceIDs[i]], "duplicate source_id %d", sourceIDs[i])
		seen[sourceIDs[i]] = true
	}
}

func TestIsTopupCampaignDuplicateKeyErrorMatrix(t *testing.T) {
	assert.False(t, isTopupCampaignDuplicateKeyError(nil))
	assert.False(t, isTopupCampaignDuplicateKeyError(errors.New("other error")))
	assert.True(t, isTopupCampaignDuplicateKeyError(gorm.ErrDuplicatedKey))
	assert.True(t, isTopupCampaignDuplicateKeyError(protectDatabaseError(&mysql.MySQLError{Number: 1062, Message: "Duplicate entry"})))
	assert.False(t, isTopupCampaignDuplicateKeyError(protectDatabaseError(&mysql.MySQLError{Number: 1064, Message: "Syntax error"})))
	assert.True(t, isTopupCampaignDuplicateKeyError(protectDatabaseError(&pgconn.PgError{Code: "23505", Message: "duplicate key"})))
	assert.False(t, isTopupCampaignDuplicateKeyError(protectDatabaseError(&pgconn.PgError{Code: "42601", Message: "syntax error"})))

	// Real SQLite duplicate constraint error wrapped through protectDatabaseError.
	memDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, memDB.AutoMigrate(&TopupCampaignEvent{}))
	first := TopupCampaignEvent{Source: TopupCampaignSourceAdmin, SourceId: 1, UserId: 1, CampaignKey: "k", AmountQuota: 10, CreatedAt: 1}
	require.NoError(t, memDB.Create(&first).Error)
	dupErr := memDB.Create(&TopupCampaignEvent{Source: TopupCampaignSourceAdmin, SourceId: 1, UserId: 2, CampaignKey: "k", AmountQuota: 10, CreatedAt: 1}).Error
	require.Error(t, dupErr)
	var sqliteErr *sqlitedriver.Error
	require.True(t, errors.As(dupErr, &sqliteErr))
	assert.True(t, isTopupCampaignDuplicateKeyError(protectDatabaseError(dupErr)))
}

func TestAdminTopupCampaignValidationAndBoundaries(t *testing.T) {
	truncateTables(t)
	originalQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = originalQuotaPerUnit })

	now := time.Now()
	periods := fmt.Sprintf(
		`[{"campaign_key":"ended","start_time":%d,"end_time":%d,"day_bonus_rate":0,"tiers":[{"min_amount":100,"bonus_amount":10}]},`+
			`{"campaign_key":"live","start_time":%d,"end_time":%d,"day_bonus_rate":0,"tiers":[{"min_amount":100,"bonus_amount":10},{"min_amount":300,"bonus_amount":40}],"whitelist_user_ids":[3340]},`+
			`{"campaign_key":"upcoming","start_time":%d,"end_time":%d,"day_bonus_rate":0,"tiers":[{"min_amount":100,"bonus_amount":10}]}]`,
		now.Add(-48*time.Hour).Unix(), now.Add(-24*time.Hour).Unix(),
		now.Add(-time.Hour).Unix(), now.Add(time.Hour).Unix(),
		now.Add(24*time.Hour).Unix(), now.Add(48*time.Hour).Unix(),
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
	})

	whitelisted := &User{Id: 3340, Username: "wl-ok", AffCode: "wl-ok", Group: "default"}
	blocked := &User{Id: 3341, Username: "wl-no", AffCode: "wl-no", Group: "default"}
	deleted := &User{Id: 3342, Username: "wl-del", AffCode: "wl-del", Group: "default"}
	require.NoError(t, DB.Create(whitelisted).Error)
	require.NoError(t, DB.Create(blocked).Error)
	require.NoError(t, DB.Create(deleted).Error)
	require.NoError(t, DB.Delete(deleted).Error)

	tests := []struct {
		name    string
		input   AdminTopupCampaignTierAdjustInput
		wantErr error
	}{
		{name: "unknown campaign", input: AdminTopupCampaignTierAdjustInput{UserId: whitelisted.Id, CampaignKey: "missing", AmountUSD: 100}, wantErr: ErrTopupCampaignPeriodNotFound},
		{name: "upcoming period", input: AdminTopupCampaignTierAdjustInput{UserId: whitelisted.Id, CampaignKey: "upcoming", AmountUSD: 100}, wantErr: ErrTopupCampaignPeriodNotStarted},
		{name: "ended period", input: AdminTopupCampaignTierAdjustInput{UserId: whitelisted.Id, CampaignKey: "ended", AmountUSD: 100}, wantErr: ErrTopupCampaignPeriodEnded},
		{name: "not whitelisted", input: AdminTopupCampaignTierAdjustInput{UserId: blocked.Id, CampaignKey: "live", AmountUSD: 100}, wantErr: ErrTopupCampaignUserNotWhitelisted},
		{name: "amount zero", input: AdminTopupCampaignTierAdjustInput{UserId: whitelisted.Id, CampaignKey: "live", AmountUSD: 0}, wantErr: ErrTopupCampaignInvalidAmount},
		{name: "amount negative", input: AdminTopupCampaignTierAdjustInput{UserId: whitelisted.Id, CampaignKey: "live", AmountUSD: -10}, wantErr: ErrTopupCampaignInvalidAmount},
		{name: "amount exceeds max", input: AdminTopupCampaignTierAdjustInput{UserId: whitelisted.Id, CampaignKey: "live", AmountUSD: 1_000_000.01}, wantErr: ErrTopupCampaignInvalidAmount},
		{name: "amount NaN", input: AdminTopupCampaignTierAdjustInput{UserId: whitelisted.Id, CampaignKey: "live", AmountUSD: math.NaN()}, wantErr: ErrTopupCampaignInvalidAmount},
		{name: "amount +Inf", input: AdminTopupCampaignTierAdjustInput{UserId: whitelisted.Id, CampaignKey: "live", AmountUSD: math.Inf(1)}, wantErr: ErrTopupCampaignInvalidAmount},
		{name: "amount -Inf", input: AdminTopupCampaignTierAdjustInput{UserId: whitelisted.Id, CampaignKey: "live", AmountUSD: math.Inf(-1)}, wantErr: ErrTopupCampaignInvalidAmount},
		{name: "amount below min quota", input: AdminTopupCampaignTierAdjustInput{UserId: whitelisted.Id, CampaignKey: "live", AmountUSD: 0.0000001}, wantErr: ErrTopupCampaignInvalidAmount},
		{name: "non-existent user", input: AdminTopupCampaignTierAdjustInput{UserId: 999999, CampaignKey: "live", AmountUSD: 100}, wantErr: ErrTopupCampaignUserNotFound},
		{name: "soft-deleted user", input: AdminTopupCampaignTierAdjustInput{UserId: deleted.Id, CampaignKey: "live", AmountUSD: 100}, wantErr: ErrTopupCampaignUserNotFound},
		{name: "reason too long", input: AdminTopupCampaignTierAdjustInput{UserId: whitelisted.Id, CampaignKey: "live", AmountUSD: 100, Reason: strings.Repeat("a", 201)}, wantErr: ErrTopupCampaignReasonTooLong},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := adminAdjustUserTopupCampaignTierAt(tc.input, now)
			require.ErrorIs(t, err, tc.wantErr)
		})
	}

	// Disabled campaign rejects adjustments.
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"topup_campaign_setting.enabled": "false",
	}))
	_, err := adminAdjustUserTopupCampaignTierAt(AdminTopupCampaignTierAdjustInput{
		UserId: whitelisted.Id, CampaignKey: "live", AmountUSD: 100,
	}, now)
	require.ErrorIs(t, err, ErrTopupCampaignDisabled)
}

func TestAdminTopupCampaignDryRunDialects(t *testing.T) {
	originalMainType := common.MainDatabaseType()
	originalLogType := common.LogDatabaseType()
	t.Cleanup(func() {
		common.SetDatabaseTypes(originalMainType, originalLogType)
	})

	for _, tc := range []struct {
		name       string
		dbType     common.DatabaseType
		dialector  gorm.Dialector
		wantLock   bool
		wantQuoted string
	}{
		{name: "sqlite", dbType: common.DatabaseTypeSQLite, dialector: sqlite.Open(":memory:"), wantLock: false, wantQuoted: "`group`"},
		{name: "mysql", dbType: common.DatabaseTypeMySQL, dialector: gormmysql.New(gormmysql.Config{DSN: "root:pass@tcp(127.0.0.1:3306)/db", SkipInitializeWithVersion: true}), wantLock: true, wantQuoted: "`group`"},
		{name: "postgres", dbType: common.DatabaseTypePostgreSQL, dialector: gormpostgres.New(gormpostgres.Config{DSN: "host=127.0.0.1 user=test dbname=test sslmode=disable", PreferSimpleProtocol: true}), wantLock: true, wantQuoted: `"group"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			common.SetDatabaseTypes(tc.dbType, tc.dbType)
			groupCol := "`group`"
			if tc.dbType == common.DatabaseTypePostgreSQL {
				groupCol = `"group"`
			}
			dryDB, err := gorm.Open(tc.dialector, &gorm.Config{DryRun: true, DisableAutomaticPing: true})
			require.NoError(t, err)
			var user User
			sqlStr := lockForUpdate(dryDB).
				Select("id", "username", "display_name", "email", groupCol, "quota", "status").
				First(&user, 1).Statement.SQL.String()
			assert.Contains(t, sqlStr, tc.wantQuoted)
			assert.Equal(t, tc.wantLock, strings.Contains(sqlStr, "FOR UPDATE"), sqlStr)
		})
	}
}
