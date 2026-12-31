package model

import (
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	sqlitedriver "github.com/glebarez/go-sqlite"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"gorm.io/gorm"
)

const (
	// TopupCampaignSourceTopUp marks an event created by a paid top-up order.
	TopupCampaignSourceTopUp = "topup"
	// TopupCampaignSourceRedemption marks an event credited by a redemption code.
	TopupCampaignSourceRedemption = "redemption"
	// TopupCampaignSourceAdmin marks an event created by an admin tier adjustment.
	TopupCampaignSourceAdmin = "admin"

	maxAdminTopupCampaignReasonRunes = 200
	maxAdminTopupCampaignEvents      = 50
	maxAdminSourceIDAttempts         = 32
)

var (
	ErrTopupCampaignDisabled           = common.NewMessage("Top-up campaign is currently disabled")
	ErrTopupCampaignPeriodNotFound     = common.NewMessage("Campaign period not found")
	ErrTopupCampaignPeriodNotStarted   = common.NewMessage("This campaign period has not started yet and cannot be adjusted")
	ErrTopupCampaignPeriodEnded        = common.NewMessage("This campaign period has already ended and cannot be adjusted")
	ErrTopupCampaignInvalidAmount      = common.NewMessage("Adjustment amount must be greater than 0 and cannot exceed 1,000,000 USD")
	ErrTopupCampaignReasonTooLong      = common.NewMessage("Reason cannot exceed 200 characters")
	ErrTopupCampaignUserNotFound       = common.NewMessage("User does not exist")
	ErrTopupCampaignUserNotWhitelisted = common.NewMessage("User is not in this campaign period's whitelist")

	// adminTopupCampaignSourceIDHook lets tests inject a duplicate source_id
	// candidate to verify retry handling deterministically.
	adminTopupCampaignSourceIDHook func(candidate int64) int64
)

// TopupCampaignEvent records one completed top-up counted toward a top-up
// campaign. AmountQuota is the credited quota of the order; the granted
// columns record how much tier/day bonus that event actually produced.
// (Source, SourceId) is unique so a retried settlement can never count the same
// order, or the same redemption code, twice.
type TopupCampaignEvent struct {
	Id               int64  `json:"id" gorm:"primaryKey"`
	Source           string `json:"source" gorm:"type:varchar(16);not null;default:'topup';uniqueIndex:idx_topup_campaign_events_source,priority:1"`
	SourceId         int64  `json:"source_id" gorm:"not null;default:0;uniqueIndex:idx_topup_campaign_events_source,priority:2"`
	TopUpId          int    `json:"top_up_id" gorm:"not null;default:0;index"`
	UserId           int    `json:"user_id" gorm:"not null;index:idx_topup_campaign_events_user,priority:1"`
	CampaignKey      string `json:"campaign_key" gorm:"type:varchar(64);not null;index:idx_topup_campaign_events_user,priority:2"`
	AmountQuota      int64  `json:"amount_quota" gorm:"not null"`
	TierBonusGranted int64  `json:"tier_bonus_granted" gorm:"not null;default:0"`
	DayBonusQuota    int64  `json:"day_bonus_quota" gorm:"not null;default:0"`
	DayBonusGranted  int64  `json:"day_bonus_granted" gorm:"not null;default:0"`
	CreatedAt        int64  `json:"created_at" gorm:"not null"`
}

func (TopupCampaignEvent) TableName() string {
	return "topup_campaign_events"
}

// TopupCampaignProgress is the user's running total in one campaign.
type TopupCampaignProgress struct {
	AmountQuota      int64 `json:"amount_quota" gorm:"column:amount_quota"`
	TierBonusGranted int64 `json:"tier_bonus_granted" gorm:"column:tier_bonus_granted"`
	DayBonusGranted  int64 `json:"day_bonus_granted" gorm:"column:day_bonus_granted"`
}

type TopupCampaignGrant struct {
	TierBonusQuota int64
	DayBonusQuota  int64
}

func (g TopupCampaignGrant) Total() int64 {
	return g.TierBonusQuota + g.DayBonusQuota
}

type topupCampaignEventSums struct {
	AmountQuota      int64
	TierBonusGranted int64
	DayBonusQuota    int64
	DayBonusGranted  int64
}

// GrantTopupCampaignBonus counts one completed top-up toward the running
// campaign and credits any newly unlocked bonus to the user's quota. It is
// best-effort: a failure is logged and never fails the top-up itself.
func GrantTopupCampaignBonus(topUp *TopUp, creditedQuota int) {
	grantTopupCampaignBonusAt(topUp, creditedQuota, time.Now())
}

// GrantRedemptionCampaignBonus counts quota credited by a redemption code the
// same way as a paid top-up. It is best-effort as well: a campaign failure
// never rolls back an already redeemed code.
func GrantRedemptionCampaignBonus(userId int, redemptionId int, creditedQuota int) {
	grantRedemptionCampaignBonusAt(userId, redemptionId, creditedQuota, time.Now())
}

func grantTopupCampaignBonusAt(topUp *TopUp, creditedQuota int, now time.Time) TopupCampaignGrant {
	if topUp == nil {
		return TopupCampaignGrant{}
	}
	return settleTopupCampaignEventAt(topupCampaignSettlement{
		source:        TopupCampaignSourceTopUp,
		sourceId:      int64(topUp.Id),
		topUpId:       topUp.Id,
		userId:        topUp.UserId,
		creditedQuota: creditedQuota,
	}, now)
}

func grantRedemptionCampaignBonusAt(userId int, redemptionId int, creditedQuota int, now time.Time) TopupCampaignGrant {
	return settleTopupCampaignEventAt(topupCampaignSettlement{
		source:        TopupCampaignSourceRedemption,
		sourceId:      int64(redemptionId),
		userId:        userId,
		creditedQuota: creditedQuota,
	}, now)
}

// topupCampaignSettlement describes one source record to count. Source and
// sourceId form the idempotency key, so a top-up order and a redemption code
// that happen to share a numeric id are still counted separately.
type topupCampaignSettlement struct {
	source        string
	sourceId      int64
	topUpId       int
	userId        int
	creditedQuota int
}

func settleTopupCampaignEventAt(settlement topupCampaignSettlement, now time.Time) TopupCampaignGrant {
	grant := TopupCampaignGrant{}
	if settlement.userId <= 0 || settlement.sourceId <= 0 || settlement.creditedQuota <= 0 {
		return grant
	}
	// Each period keeps its own key, window and tiers, so a period that is not
	// running neither receives events nor leaks totals into the next one.
	campaign, ok := operation_setting.GetTopupCampaignSetting().EnabledPeriodAt(now, settlement.userId)
	if !ok {
		return grant
	}

	err := DB.Transaction(func(tx *gorm.DB) error {
		// Serialize per user so two concurrent top-ups cannot both compute the
		// same "already granted" baseline and over-grant the same tier.
		var user User
		if err := lockForUpdate(tx).Select("id").Where("id = ?", settlement.userId).First(&user).Error; err != nil {
			return err
		}

		var existing int64
		if err := tx.Model(&TopupCampaignEvent{}).
			Where("source = ? AND source_id = ?", settlement.source, settlement.sourceId).
			Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return nil
		}

		sums := topupCampaignEventSums{}
		if err := tx.Model(&TopupCampaignEvent{}).
			Where("user_id = ? AND campaign_key = ? AND created_at >= ? AND created_at <= ?",
				settlement.userId, campaign.CampaignKey, campaign.StartTime, campaign.EndTime).
			Select("COALESCE(SUM(amount_quota), 0) AS amount_quota, COALESCE(SUM(tier_bonus_granted), 0) AS tier_bonus_granted, COALESCE(SUM(day_bonus_quota), 0) AS day_bonus_quota, COALESCE(SUM(day_bonus_granted), 0) AS day_bonus_granted").
			Scan(&sums).Error; err != nil {
			return err
		}

		cumulativeQuota := sums.AmountQuota + int64(settlement.creditedQuota)
		tierDelta := campaign.UnlockedTierBonusQuota(cumulativeQuota) - sums.TierBonusGranted
		if tierDelta < 0 {
			tierDelta = 0
		}
		dayBonus := int64(0)
		if campaign.DayBonusActiveAt(now) {
			dayBonus = campaign.DayBonusQuota(int64(settlement.creditedQuota))
		}
		// Recover any day bonus a previous event failed to grant.
		dayDelta := sums.DayBonusQuota + dayBonus - sums.DayBonusGranted
		if dayDelta < 0 {
			dayDelta = 0
		}

		event := &TopupCampaignEvent{
			Source:        settlement.source,
			SourceId:      settlement.sourceId,
			TopUpId:       settlement.topUpId,
			UserId:        settlement.userId,
			CampaignKey:   campaign.CampaignKey,
			AmountQuota:   int64(settlement.creditedQuota),
			DayBonusQuota: dayBonus,
			CreatedAt:     now.Unix(),
		}
		if err := tx.Create(event).Error; err != nil {
			return err
		}

		total := tierDelta + dayDelta
		if total > int64(common.MaxWalletQuota) {
			// The bonus is bounded by the wallet-safe quota range. Leave the
			// event recorded with zero granted so a later top-up can retry.
			common.SysError(common.LogText("topup campaign bonus exceeds quota range user_id=%d source=%s source_id=%d quota=%d", settlement.userId, settlement.source, settlement.sourceId, total))
			return nil
		}
		if total <= 0 {
			return nil
		}
		result := tx.Model(&User{}).
			Where("id = ? AND quota <= ?", settlement.userId, common.MaxWalletQuota-total).
			Update("quota", gorm.Expr("quota + ?", total))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			// The user reached the wallet ceiling (or no longer exists): keep
			// the event with zero granted so a later top-up can retry.
			common.SysError(common.LogText("topup campaign bonus credit failed user_id=%d source=%s source_id=%d quota=%d", settlement.userId, settlement.source, settlement.sourceId, total))
			return nil
		}
		if err := tx.Model(&TopupCampaignEvent{}).Where("id = ?", event.Id).Updates(map[string]any{
			"tier_bonus_granted": tierDelta,
			"day_bonus_granted":  dayDelta,
		}).Error; err != nil {
			return err
		}

		grant = TopupCampaignGrant{TierBonusQuota: tierDelta, DayBonusQuota: dayDelta}
		return nil
	})
	if err != nil {
		common.SysError(common.LogText("topup campaign settlement failed user_id=%d source=%s source_id=%d: %s", settlement.userId, settlement.source, settlement.sourceId, err.Error()))
		return TopupCampaignGrant{}
	}
	if grant.Total() > 0 {
		syncCreditUserQuotaCache(settlement.userId, int(grant.Total()), common.LogText("topup campaign bonus"))
		RecordLog(settlement.userId, LogTypeTopup, common.NewMessage("Top-up campaign bonus granted: {{quota}}", map[string]any{
			"quota": logger.FormatQuota(int(grant.Total())),
		}), nil)
		common.SysLog(common.LogText("topup campaign bonus granted user_id=%d source=%s source_id=%d tier_bonus=%d day_bonus=%d", settlement.userId, settlement.source, settlement.sourceId, grant.TierBonusQuota, grant.DayBonusQuota))
	}
	return grant
}

// migrateTopupCampaignEventSources upgrades tables created before redemption
// codes counted toward the campaign. That shape keyed events by top_up_id with
// a unique index; the new key is (source, source_id). Existing rows are
// backfilled as top-up events before AutoMigrate creates the composite unique
// index. It is idempotent and safe on SQLite, MySQL and PostgreSQL.
func migrateTopupCampaignEventSources() error {
	if !DB.Migrator().HasTable(&TopupCampaignEvent{}) {
		return nil
	}
	if DB.Migrator().HasIndex(&TopupCampaignEvent{}, "idx_topup_campaign_events_topup") {
		if err := DB.Migrator().DropIndex(&TopupCampaignEvent{}, "idx_topup_campaign_events_topup"); err != nil {
			return err
		}
	}
	if !DB.Migrator().HasColumn(&TopupCampaignEvent{}, "source") {
		if err := DB.Migrator().AddColumn(&TopupCampaignEvent{}, "Source"); err != nil {
			return err
		}
	}
	if !DB.Migrator().HasColumn(&TopupCampaignEvent{}, "source_id") {
		if err := DB.Migrator().AddColumn(&TopupCampaignEvent{}, "SourceId"); err != nil {
			return err
		}
	}
	return DB.Model(&TopupCampaignEvent{}).
		Where("source_id = ?", 0).
		Updates(map[string]any{
			"source":    TopupCampaignSourceTopUp,
			"source_id": gorm.Expr("top_up_id"),
		}).Error
}

// GetTopupCampaignProgress returns the user's totals in one campaign.
func GetTopupCampaignProgress(userId int, period operation_setting.TopupCampaignPeriod) (TopupCampaignProgress, error) {
	progress := TopupCampaignProgress{}
	err := DB.Model(&TopupCampaignEvent{}).
		Where("user_id = ? AND campaign_key = ? AND created_at >= ? AND created_at <= ?",
			userId, period.CampaignKey, period.StartTime, period.EndTime).
		Select("COALESCE(SUM(amount_quota), 0) AS amount_quota, COALESCE(SUM(tier_bonus_granted), 0) AS tier_bonus_granted, COALESCE(SUM(day_bonus_granted), 0) AS day_bonus_granted").
		Scan(&progress).Error
	return progress, err
}

// AdminTopupCampaignUser carries the user summary shown in the admin tier
// adjustment dialog.
type AdminTopupCampaignUser struct {
	Id          int    `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	Group       string `json:"group"`
	Quota       int    `json:"quota"`
	Status      int    `json:"status"`
}

// AdminTopupCampaignProgressSnapshot captures one user's state and recent
// campaign events for a configured period.
type AdminTopupCampaignProgressSnapshot struct {
	User            AdminTopupCampaignUser
	Period          operation_setting.TopupCampaignPeriod
	CampaignEnabled bool
	PeriodStatus    string
	Whitelisted     bool
	Progress        TopupCampaignProgress
	Events          []TopupCampaignEvent
}

// AdminTopupCampaignTierAdjustInput describes an admin manual amount adjustment.
// AmountUSD is expressed in system USD credit units, matching tier thresholds.
type AdminTopupCampaignTierAdjustInput struct {
	UserId      int
	CampaignKey string
	AmountUSD   float64
	GrantBonus  bool
	Reason      string
}

// AdminTopupCampaignTierAdjustResult reports the committed event and deltas.
// MatchedTierIndex is 1-based (0 means below tier 1, 1..N means tier 1..N).
type AdminTopupCampaignTierAdjustResult struct {
	Event               TopupCampaignEvent
	User                AdminTopupCampaignUser
	Period              operation_setting.TopupCampaignPeriod
	Before              TopupCampaignProgress
	After               TopupCampaignProgress
	BeforeTierIndex     int
	AfterTierIndex      int
	MatchedTierIndex    int
	AmountDeltaQuota    int64
	TierBonusDeltaQuota int64
	WalletCreditedQuota int64
	WalletQuotaBefore   int
	WalletQuotaAfter    int
	GrantBonus          bool
	Reason              string
}

func isTopupCampaignDuplicateKeyError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return true
	}
	var sqliteErr *sqlitedriver.Error
	if errors.As(err, &sqliteErr) && (sqliteErr.Code() == 2067 || strings.Contains(sqliteErr.Error(), "UNIQUE constraint failed")) {
		return true
	}
	return false
}

func toAdminTopupCampaignUser(user User) AdminTopupCampaignUser {
	return AdminTopupCampaignUser{
		Id:          user.Id,
		Username:    user.Username,
		DisplayName: user.DisplayName,
		Email:       user.Email,
		Group:       user.Group,
		Quota:       user.Quota,
		Status:      user.Status,
	}
}

// GetAdminUserTopupCampaignProgress returns one user's current progress and
// recent events inside the specified campaign period.
func GetAdminUserTopupCampaignProgress(userId int, campaignKey string) (*AdminTopupCampaignProgressSnapshot, error) {
	return getAdminUserTopupCampaignProgressAt(userId, campaignKey, time.Now())
}

func getAdminUserTopupCampaignProgressAt(userId int, campaignKey string, now time.Time) (*AdminTopupCampaignProgressSnapshot, error) {
	if userId <= 0 {
		return nil, ErrTopupCampaignUserNotFound
	}
	setting := operation_setting.GetTopupCampaignSetting()
	period, ok := setting.PeriodByKey(strings.TrimSpace(campaignKey))
	if !ok {
		return nil, ErrTopupCampaignPeriodNotFound
	}
	var user User
	err := DB.Select("id", "username", "display_name", "email", commonGroupCol, "quota", "status").
		First(&user, userId).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrTopupCampaignUserNotFound
		}
		return nil, err
	}
	progress, err := GetTopupCampaignProgress(user.Id, period)
	if err != nil {
		return nil, err
	}
	events := make([]TopupCampaignEvent, 0)
	err = DB.Model(&TopupCampaignEvent{}).
		Where("user_id = ? AND campaign_key = ? AND created_at >= ? AND created_at <= ?",
			user.Id, period.CampaignKey, period.StartTime, period.EndTime).
		Order("created_at DESC, id DESC").
		Limit(maxAdminTopupCampaignEvents).
		Find(&events).Error
	if err != nil {
		return nil, err
	}
	return &AdminTopupCampaignProgressSnapshot{
		User:            toAdminTopupCampaignUser(user),
		Period:          period,
		CampaignEnabled: setting.Enabled,
		PeriodStatus:    period.StatusAt(now),
		Whitelisted:     period.VisibleToUser(user.Id),
		Progress:        progress,
		Events:          events,
	}, nil
}

// AdminAdjustUserTopupCampaignTier records an incremental USD credit amount
// for one user in a running campaign period, automatically matches the highest
// reached tier, and records any newly unlocked tier bonus delta. When
// GrantBonus is true and the delta is positive, only the newly unlocked tier
// bonus delta is credited to the user's wallet quota in the same transaction;
// bonus day percentage rewards are never triggered by manual adjustments.
func AdminAdjustUserTopupCampaignTier(input AdminTopupCampaignTierAdjustInput) (*AdminTopupCampaignTierAdjustResult, error) {
	return adminAdjustUserTopupCampaignTierAt(input, time.Now())
}

func adminAdjustUserTopupCampaignTierAt(input AdminTopupCampaignTierAdjustInput, now time.Time) (*AdminTopupCampaignTierAdjustResult, error) {
	if input.UserId <= 0 {
		return nil, ErrTopupCampaignUserNotFound
	}
	reason := strings.TrimSpace(input.Reason)
	if utf8.RuneCountInString(reason) > maxAdminTopupCampaignReasonRunes {
		return nil, ErrTopupCampaignReasonTooLong
	}
	if math.IsNaN(input.AmountUSD) || math.IsInf(input.AmountUSD, 0) || input.AmountUSD <= 0 || input.AmountUSD > operation_setting.TopupCampaignMaxAmountUSD {
		return nil, ErrTopupCampaignInvalidAmount
	}
	if common.QuotaPerUnit <= 0 {
		return nil, ErrTopupCampaignInvalidAmount
	}
	amountDecimal := decimal.NewFromFloat(input.AmountUSD).Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	amountQuotaInt, err := common.WalletQuotaFromDecimalStrict(amountDecimal)
	if err != nil {
		return nil, ErrWalletQuotaLimitExceeded
	}
	amountQuota := int64(amountQuotaInt)
	if amountQuota <= 0 {
		return nil, ErrTopupCampaignInvalidAmount
	}
	setting := operation_setting.GetTopupCampaignSetting()
	if !setting.Enabled {
		return nil, ErrTopupCampaignDisabled
	}
	period, ok := setting.PeriodByKey(strings.TrimSpace(input.CampaignKey))
	if !ok {
		return nil, ErrTopupCampaignPeriodNotFound
	}
	nowUnix := now.Unix()
	switch period.StatusAt(now) {
	case operation_setting.TopupCampaignStatusUpcoming:
		return nil, ErrTopupCampaignPeriodNotStarted
	case operation_setting.TopupCampaignStatusEnded:
		return nil, ErrTopupCampaignPeriodEnded
	}
	if !period.ActiveAt(now) || nowUnix < period.StartTime || nowUnix > period.EndTime {
		return nil, ErrTopupCampaignPeriodEnded
	}

	var (
		adjustResult          AdminTopupCampaignTierAdjustResult
		lastAttemptedSourceID int64
		lastErr               error
	)
	for range maxAdminSourceIDAttempts {
		lastErr = DB.Transaction(func(tx *gorm.DB) error {
			var user User
			err := lockForUpdate(tx).
				Select("id", "username", "display_name", "email", commonGroupCol, "quota", "status").
				First(&user, input.UserId).Error
			if err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrTopupCampaignUserNotFound
				}
				return err
			}
			if !period.VisibleToUser(user.Id) {
				return ErrTopupCampaignUserNotWhitelisted
			}

			sums := topupCampaignEventSums{}
			if err := tx.Model(&TopupCampaignEvent{}).
				Where("user_id = ? AND campaign_key = ? AND created_at >= ? AND created_at <= ?",
					user.Id, period.CampaignKey, period.StartTime, period.EndTime).
				Select("COALESCE(SUM(amount_quota), 0) AS amount_quota, COALESCE(SUM(tier_bonus_granted), 0) AS tier_bonus_granted, COALESCE(SUM(day_bonus_quota), 0) AS day_bonus_quota, COALESCE(SUM(day_bonus_granted), 0) AS day_bonus_granted").
				Scan(&sums).Error; err != nil {
				return err
			}

			if sums.AmountQuota > int64(common.MaxWalletQuota)-amountQuota {
				return ErrWalletQuotaLimitExceeded
			}
			newCumulativeQuota := sums.AmountQuota + amountQuota
			tierBonusDelta := max(int64(0), period.UnlockedTierBonusQuota(newCumulativeQuota)-sums.TierBonusGranted)

			var maxSourceID int64
			if err := tx.Model(&TopupCampaignEvent{}).
				Where("source = ?", TopupCampaignSourceAdmin).
				Select("COALESCE(MAX(source_id), 0)").
				Scan(&maxSourceID).Error; err != nil {
				return err
			}
			candidate := max(maxSourceID, lastAttemptedSourceID) + 1
			if adminTopupCampaignSourceIDHook != nil {
				candidate = adminTopupCampaignSourceIDHook(candidate)
			}
			lastAttemptedSourceID = candidate

			event := &TopupCampaignEvent{
				Source:           TopupCampaignSourceAdmin,
				SourceId:         candidate,
				TopUpId:          0,
				UserId:           user.Id,
				CampaignKey:      period.CampaignKey,
				AmountQuota:      amountQuota,
				TierBonusGranted: tierBonusDelta,
				DayBonusQuota:    0,
				DayBonusGranted:  0,
				CreatedAt:        nowUnix,
			}
			if err := tx.Create(event).Error; err != nil {
				return err
			}

			walletCredited := int64(0)
			walletAfter := user.Quota
			if input.GrantBonus && tierBonusDelta > 0 {
				if tierBonusDelta > int64(common.MaxWalletQuota) || user.Quota > common.MaxWalletQuota {
					return ErrWalletQuotaLimitExceeded
				}
				updateRes := tx.Model(&User{}).
					Where("id = ? AND quota <= ?", user.Id, int64(common.MaxWalletQuota)-tierBonusDelta).
					Update("quota", gorm.Expr("quota + ?", tierBonusDelta))
				if updateRes.Error != nil {
					return updateRes.Error
				}
				if updateRes.RowsAffected == 0 {
					return ErrWalletQuotaLimitExceeded
				}
				walletCredited = tierBonusDelta
				walletAfter = int(int64(user.Quota) + tierBonusDelta)
			}

			before := TopupCampaignProgress{
				AmountQuota:      sums.AmountQuota,
				TierBonusGranted: sums.TierBonusGranted,
				DayBonusGranted:  sums.DayBonusGranted,
			}
			after := TopupCampaignProgress{
				AmountQuota:      newCumulativeQuota,
				TierBonusGranted: sums.TierBonusGranted + tierBonusDelta,
				DayBonusGranted:  sums.DayBonusGranted,
			}
			beforeTierIndex := period.ReachedTierIndex(before.AmountQuota)
			afterTierIndex := period.ReachedTierIndex(after.AmountQuota)
			userSnapshot := toAdminTopupCampaignUser(user)
			userSnapshot.Quota = walletAfter
			adjustResult = AdminTopupCampaignTierAdjustResult{
				Event:               *event,
				User:                userSnapshot,
				Period:              period,
				Before:              before,
				After:               after,
				BeforeTierIndex:     beforeTierIndex,
				AfterTierIndex:      afterTierIndex,
				MatchedTierIndex:    afterTierIndex + 1,
				AmountDeltaQuota:    amountQuota,
				TierBonusDeltaQuota: tierBonusDelta,
				WalletCreditedQuota: walletCredited,
				WalletQuotaBefore:   user.Quota,
				WalletQuotaAfter:    walletAfter,
				GrantBonus:          input.GrantBonus,
				Reason:              reason,
			}
			return nil
		})
		if lastErr == nil {
			break
		}
		if !isTopupCampaignDuplicateKeyError(lastErr) {
			return nil, lastErr
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	if adjustResult.WalletCreditedQuota > 0 {
		syncCreditUserQuotaCache(
			adjustResult.User.Id,
			int(adjustResult.WalletCreditedQuota),
			common.LogText("admin topup campaign tier bonus"),
		)
	}
	return &adjustResult, nil
}
