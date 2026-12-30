package model

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	Sub2APIMigrationStatusSucceeded = "succeeded"
	Sub2APIMigrationStatusFailed    = "failed"
	Sub2APIMigrationStatusReversed  = "reversed"
)

var (
	sub2APIIdempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{16,128}$`)
	sub2APIUSDDecimalPattern     = regexp.MustCompile(`^\d+(\.\d{1,6})?$`)

	ErrSub2APIMigrationInvalidRequest      = errors.New("invalid balance migration request")
	ErrSub2APIMigrationInvalidAmount       = errors.New("invalid balance migration amount")
	ErrSub2APIMigrationConfirmationReq     = errors.New("explicit user confirmation is required")
	ErrSub2APIMigrationConfirmationExpired = errors.New("user confirmation has expired")
	ErrSub2APIMigrationQuotaRateChanged    = errors.New("quota conversion rate changed")
	ErrSub2APIMigrationInsufficientBalance = errors.New("insufficient available balance")
	ErrSub2APIMigrationIdempotencyConflict = errors.New("idempotency key conflict with different parameters")
	ErrSub2APIMigrationSubjectMismatch     = errors.New("expected subject does not match grant user")
	ErrSub2APIMigrationNotFound            = errors.New("balance migration record not found")

	errSub2APIMigrationRace = errors.New("concurrent migration idempotency insert")
	sqliteSub2APIMigMu      sync.Mutex
)

// Sub2APIBalanceMigration is the immutable ledger of balance deductions
// executed through authorized Sub2API OAuth balance migration requests.
type Sub2APIBalanceMigration struct {
	Id                    int    `json:"id" gorm:"primaryKey"`
	MigrationID           string `json:"migration_id" gorm:"type:varchar(64);not null;uniqueIndex"`
	AppID                 int    `json:"app_id" gorm:"not null;uniqueIndex:idx_sub2api_mig_app_idem,priority:1;index"`
	IdempotencyKey        string `json:"idempotency_key" gorm:"type:varchar(128);not null;uniqueIndex:idx_sub2api_mig_app_idem,priority:2"`
	RequestFingerprint    string `json:"-" gorm:"type:char(64);not null"`
	ClientID              string `json:"client_id" gorm:"type:varchar(256);not null"`
	AppName               string `json:"app_name" gorm:"type:varchar(128);not null"`
	Issuer                string `json:"iss" gorm:"type:varchar(512);not null"`
	TargetOrigin          string `json:"target_origin" gorm:"type:varchar(512);not null"`
	UserID                int    `json:"user_id" gorm:"not null;index"`
	Username              string `json:"preferred_username" gorm:"type:varchar(128);not null"`
	GrantID               string `json:"grant_id" gorm:"type:varchar(64);not null"`
	AmountQuota           int64  `json:"amount_quota" gorm:"type:bigint;not null"`
	QuotaPerUnit          string `json:"quota_per_unit_decimal" gorm:"type:varchar(64);not null"`
	AmountUSD             string `json:"amount_usd" gorm:"type:varchar(32);not null"`
	BalanceBeforeQuota    int64  `json:"balance_before_quota" gorm:"type:bigint;not null"`
	BalanceAfterQuota     int64  `json:"balance_after_quota" gorm:"type:bigint;not null"`
	TargetAccountID       string `json:"target_account_id" gorm:"type:varchar(128);not null"`
	TargetAccountUsername string `json:"target_account_username" gorm:"type:varchar(128);not null"`
	Note                  string `json:"note" gorm:"type:varchar(256);not null"`
	Status                string `json:"status" gorm:"type:varchar(24);not null;index"`
	ConfirmedAt           int64  `json:"confirmed_at" gorm:"type:bigint;not null"`
	CreatedAt             int64  `json:"created_at" gorm:"type:bigint;not null;index"`
	CompletedAt           int64  `json:"completed_at" gorm:"type:bigint;not null"`
}

func (Sub2APIBalanceMigration) TableName() string {
	return "sub2api_balance_migrations"
}

type Sub2APIBalanceMigrationInput struct {
	App                   *Sub2APIOAuthApp
	Issuer                string
	Grant                 *Sub2APIOAuthGrant
	IdempotencyKey        string
	ExpectedSub           string
	AmountQuota           int64
	ExpectedQuotaPerUnit  *float64
	ExpectedAmountUSD     string
	UserConfirmed         bool
	ConfirmationScope     string
	ConfirmedAt           int64
	TargetAccountID       string
	TargetAccountUsername string
	Note                  string
	RequestID             string
}

type Sub2APIBalanceMigrationResult struct {
	Migration        *Sub2APIBalanceMigration
	IdempotentReplay bool
	AvailableQuota   int64
	QuotaPerUnit     float64
}

func sub2APIQuotaPerUnitDecimal(quotaPerUnit float64) (decimal.Decimal, error) {
	if quotaPerUnit <= 0 || math.IsNaN(quotaPerUnit) || math.IsInf(quotaPerUnit, 0) {
		return decimal.Zero, ErrSub2APIMigrationInvalidAmount
	}
	return decimal.NewFromFloat(quotaPerUnit), nil
}

// ComputeSub2APIQuotaUSD divides an integer quota amount by QuotaPerUnit using
// decimal arithmetic and truncates toward zero at 6 fractional digits.
func ComputeSub2APIQuotaUSD(quota int64, quotaPerUnit float64) (decimal.Decimal, string, error) {
	if quota < 0 || quota > common.MaxWalletQuota {
		return decimal.Zero, "", ErrSub2APIMigrationInvalidAmount
	}
	unit, err := sub2APIQuotaPerUnitDecimal(quotaPerUnit)
	if err != nil {
		return decimal.Zero, "", err
	}
	usd := decimal.NewFromInt(quota).Div(unit).Truncate(6)
	return usd, usd.StringFixed(6), nil
}

// MinSub2APIMigrateQuota returns the smallest positive integer quota that
// converts to at least $0.000001 USD after 6-decimal truncation.
func MinSub2APIMigrateQuota(quotaPerUnit float64) int64 {
	unit, err := sub2APIQuotaPerUnitDecimal(quotaPerUnit)
	if err != nil {
		return 1
	}
	minQuota := unit.Div(decimal.NewFromInt(1_000_000)).Ceil()
	if minQuota.LessThan(decimal.NewFromInt(1)) {
		return 1
	}
	return minQuota.IntPart()
}

func effectiveAvailableQuota(dbQuota int64, userID int) int64 {
	available := dbQuota
	if common.RedisEnabled && common.BatchUpdateEnabled {
		if cached, err := cacheGetUserBase(userID); err == nil {
			available = min(available, int64(cached.Quota))
		}
	}
	return max(int64(0), available)
}

func GetSub2APIUserAvailableQuota(userID int) (int64, error) {
	var user User
	if err := DB.Select("id", "quota").First(&user, userID).Error; err != nil {
		return 0, err
	}
	return effectiveAvailableQuota(int64(user.Quota), userID), nil
}

func computeMigrationFingerprint(appID, userID int, amountQuota int64, targetAccountID string, expectedRate *float64, expectedUSD string) string {
	ratePart := ""
	if expectedRate != nil {
		if d, err := sub2APIQuotaPerUnitDecimal(*expectedRate); err == nil {
			ratePart = d.String()
		} else {
			ratePart = fmt.Sprintf("invalid:%g", *expectedRate)
		}
	}
	usdPart := ""
	if trimmed := strings.TrimSpace(expectedUSD); trimmed != "" {
		if d, err := decimal.NewFromString(trimmed); err == nil {
			usdPart = d.StringFixed(6)
		} else {
			usdPart = "raw:" + trimmed
		}
	}
	canonical := fmt.Sprintf("%d|%d|%d|%s|%s|%s", appID, userID, amountQuota, strings.TrimSpace(targetAccountID), ratePart, usdPart)
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

func verifyExistingMigration(existing *Sub2APIBalanceMigration, userID int, fingerprint string) (*Sub2APIBalanceMigrationResult, error) {
	if existing.UserID != userID || existing.RequestFingerprint != fingerprint {
		return nil, ErrSub2APIMigrationIdempotencyConflict
	}
	return &Sub2APIBalanceMigrationResult{
		Migration:        existing,
		IdempotentReplay: true,
		QuotaPerUnit:     common.QuotaPerUnit,
	}, nil
}

// ExecuteSub2APIBalanceMigration performs an atomic, strictly idempotent
// balance deduction. Existing identical requests bypass confirmation expiry
// and live rate checks so clients can safely recover after timeouts.
func ExecuteSub2APIBalanceMigration(input Sub2APIBalanceMigrationInput) (*Sub2APIBalanceMigrationResult, error) {
	if input.App == nil || input.Grant == nil {
		return nil, ErrSub2APIMigrationInvalidRequest
	}
	idemKey := strings.TrimSpace(input.IdempotencyKey)
	if !sub2APIIdempotencyKeyPattern.MatchString(idemKey) {
		return nil, ErrSub2APIMigrationInvalidRequest
	}
	expectedSub := strings.TrimSpace(input.ExpectedSub)
	if expectedSub == "" || expectedSub != FormatSub2APISubject(input.Grant.UserID) {
		return nil, ErrSub2APIMigrationSubjectMismatch
	}
	if !input.UserConfirmed || strings.TrimSpace(input.ConfirmationScope) != common.Sub2APIScopeBalanceMigrate {
		return nil, ErrSub2APIMigrationConfirmationReq
	}
	targetAccountID := strings.TrimSpace(input.TargetAccountID)
	if targetAccountID == "" || len(targetAccountID) > 128 {
		return nil, ErrSub2APIMigrationInvalidRequest
	}
	targetUsername := strings.TrimSpace(input.TargetAccountUsername)
	if len(targetUsername) > 128 {
		return nil, ErrSub2APIMigrationInvalidRequest
	}
	note := strings.TrimSpace(input.Note)
	if len(note) > 256 {
		return nil, ErrSub2APIMigrationInvalidRequest
	}
	if input.AmountQuota <= 0 || input.AmountQuota > common.MaxWalletQuota {
		return nil, ErrSub2APIMigrationInvalidAmount
	}

	fingerprint := computeMigrationFingerprint(
		input.App.Id, input.Grant.UserID, input.AmountQuota, targetAccountID,
		input.ExpectedQuotaPerUnit, input.ExpectedAmountUSD,
	)

	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		sqliteSub2APIMigMu.Lock()
		defer sqliteSub2APIMigMu.Unlock()
	}

	var result *Sub2APIBalanceMigrationResult
	var insufficientAvailable int64
	currentRate := common.QuotaPerUnit

	txErr := DB.Transaction(func(tx *gorm.DB) error {
		// 1. Check idempotency record first so exact retries after timeouts
		// always succeed even after confirmed_at expires or rate changes.
		var existing Sub2APIBalanceMigration
		findErr := tx.Where("app_id = ? AND idempotency_key = ?", input.App.Id, idemKey).First(&existing).Error
		if findErr == nil {
			res, err := verifyExistingMigration(&existing, input.Grant.UserID, fingerprint)
			if err != nil {
				return err
			}
			result = res
			return nil
		}
		if !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return findErr
		}

		// 2. Enforce confirmation freshness and exact 6-decimal amount/rate
		// validation BEFORE acquiring the user row or debiting any balance.
		now := time.Now().Unix()
		window := int64(common.Sub2APIConfirmationWindow.Seconds())
		if input.ConfirmedAt <= 0 || input.ConfirmedAt < now-window || input.ConfirmedAt > now+window {
			return ErrSub2APIMigrationConfirmationExpired
		}
		unitDec, err := sub2APIQuotaPerUnitDecimal(currentRate)
		if err != nil {
			return ErrSub2APIMigrationInvalidAmount
		}
		if input.ExpectedQuotaPerUnit != nil {
			expectedUnit, rErr := sub2APIQuotaPerUnitDecimal(*input.ExpectedQuotaPerUnit)
			if rErr != nil || !expectedUnit.Equal(unitDec) {
				return ErrSub2APIMigrationQuotaRateChanged
			}
		}
		usdDec, usdStr, err := ComputeSub2APIQuotaUSD(input.AmountQuota, currentRate)
		if err != nil || usdDec.LessThanOrEqual(decimal.Zero) {
			return ErrSub2APIMigrationInvalidAmount
		}
		if expectedUSD := strings.TrimSpace(input.ExpectedAmountUSD); expectedUSD != "" {
			if !sub2APIUSDDecimalPattern.MatchString(expectedUSD) {
				return ErrSub2APIMigrationInvalidAmount
			}
			parsedExpected, pErr := decimal.NewFromString(expectedUSD)
			if pErr != nil || !parsedExpected.Equal(usdDec) {
				return ErrSub2APIMigrationInvalidAmount
			}
		}

		// 3. Lock the user row and re-verify live status and auth_version.
		var user User
		if err := lockForUpdate(tx).First(&user, input.Grant.UserID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSub2APIUserDisabled
			}
			return err
		}
		if user.Status != common.UserStatusEnabled {
			return ErrSub2APIUserDisabled
		}
		if user.AuthVersion != input.Grant.UserAuthVersion {
			return ErrSub2APIUserAuthInvalid
		}

		// Re-check idempotency with a locking current read after acquiring the
		// user row lock so concurrent identical retries of a full-balance
		// migration return idempotent_replay instead of insufficient_balance
		// under MySQL REPEATABLE READ or PostgreSQL READ COMMITTED.
		var existingAfterLock Sub2APIBalanceMigration
		recheckErr := lockForUpdate(tx).Where("app_id = ? AND idempotency_key = ?", input.App.Id, idemKey).First(&existingAfterLock).Error
		if recheckErr == nil {
			res, err := verifyExistingMigration(&existingAfterLock, input.Grant.UserID, fingerprint)
			if err != nil {
				return err
			}
			result = res
			return nil
		}
		if !errors.Is(recheckErr, gorm.ErrRecordNotFound) {
			return recheckErr
		}

		available := effectiveAvailableQuota(int64(user.Quota), user.Id)
		if available < input.AmountQuota {
			insufficientAvailable = available
			return ErrSub2APIMigrationInsufficientBalance
		}

		migrationID, err := sub2APIRandomToken(common.Sub2APIMigrationIDPrefix, 12)
		if err != nil {
			return err
		}
		beforeQuota := int64(user.Quota)
		afterQuota := beforeQuota - input.AmountQuota
		migration := &Sub2APIBalanceMigration{
			MigrationID:           migrationID,
			AppID:                 input.App.Id,
			IdempotencyKey:        idemKey,
			RequestFingerprint:    fingerprint,
			ClientID:              input.App.ClientID,
			AppName:               input.App.Name,
			Issuer:                input.Issuer,
			TargetOrigin:          input.App.TargetOrigin,
			UserID:                user.Id,
			Username:              user.Username,
			GrantID:               input.Grant.GrantID,
			AmountQuota:           input.AmountQuota,
			QuotaPerUnit:          unitDec.String(),
			AmountUSD:             usdStr,
			BalanceBeforeQuota:    beforeQuota,
			BalanceAfterQuota:     afterQuota,
			TargetAccountID:       targetAccountID,
			TargetAccountUsername: targetUsername,
			Note:                  note,
			Status:                Sub2APIMigrationStatusSucceeded,
			ConfirmedAt:           input.ConfirmedAt,
			CreatedAt:             now,
			CompletedAt:           now,
		}
		insertResult := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "app_id"}, {Name: "idempotency_key"}},
			DoNothing: true,
		}).Create(migration)
		if insertResult.Error != nil {
			return insertResult.Error
		}
		if insertResult.RowsAffected != 1 {
			return errSub2APIMigrationRace
		}

		// 4. Atomic conditional deduction inside the same transaction.
		debit := tx.Model(&User{}).
			Where("id = ? AND quota >= ?", user.Id, input.AmountQuota).
			Update("quota", gorm.Expr("quota - ?", input.AmountQuota))
		if debit.Error != nil {
			return debit.Error
		}
		if debit.RowsAffected != 1 {
			insufficientAvailable = effectiveAvailableQuota(int64(user.Quota), user.Id)
			return ErrSub2APIMigrationInsufficientBalance
		}

		result = &Sub2APIBalanceMigrationResult{
			Migration:        migration,
			IdempotentReplay: false,
			AvailableQuota:   afterQuota,
			QuotaPerUnit:     currentRate,
		}
		return nil
	})

	if errors.Is(txErr, errSub2APIMigrationRace) {
		var existing Sub2APIBalanceMigration
		if err := DB.Where("app_id = ? AND idempotency_key = ?", input.App.Id, idemKey).First(&existing).Error; err != nil {
			return nil, err
		}
		return verifyExistingMigration(&existing, input.Grant.UserID, fingerprint)
	}
	if errors.Is(txErr, ErrSub2APIMigrationInsufficientBalance) {
		return &Sub2APIBalanceMigrationResult{
			AvailableQuota: insufficientAvailable,
			QuotaPerUnit:   currentRate,
		}, ErrSub2APIMigrationInsufficientBalance
	}
	if txErr != nil {
		return nil, txErr
	}

	if !result.IdempotentReplay {
		if err := cacheDecrUserQuota(result.Migration.UserID, result.Migration.AmountQuota); err != nil {
			common.SysError(common.LogText("failed to decrease user quota cache after Sub2API balance migration: %s", err.Error()))
			if !common.BatchUpdateEnabled {
				if invErr := invalidateUserCache(result.Migration.UserID); invErr != nil {
					common.SysError(common.LogText("failed to invalidate user quota cache after Sub2API balance migration: %s", invErr.Error()))
				}
			}
		}
		recordSub2APIMigrationLog(result.Migration, input.RequestID)
	}
	return result, nil
}

// recordSub2APIMigrationLog writes a user-facing consume log (type=2) for a
// committed Sub2API balance migration.
//
// Quota intentionally stays 0 while the exact migrated quota and USD snapshot
// are recorded in Content and Other (amount_quota, amount_usd,
// balance_before_quota, balance_after_quota) so SUM(quota) in /api/log/stat
// and /api/log/self/stat is not polluted by non-API transfers and large int64
// migrations (up to MaxWalletQuota) cannot overflow 32-bit logs.quota columns
// such as ClickHouse Int32. Writing via createLog directly (instead of
// RecordConsumeLog) leaves quota_data dashboard metrics untouched and keeps
// financial deduction records even when common.LogConsumeEnabled is false.
func recordSub2APIMigrationLog(m *Sub2APIBalanceMigration, requestID string) {
	if LOG_DB == nil || m == nil {
		return
	}
	other := NewLogOther()
	content := other.setContent([]*common.Message{
		common.NewMessage("Balance migrated to {{app}} ({{target}}): {{quota}} ({{usd}} USD), migration ID {{id}}", map[string]any{
			"app":    m.AppName,
			"target": m.TargetAccountID,
			"quota":  m.AmountQuota,
			"usd":    m.AmountUSD,
			"id":     m.MigrationID,
		}),
	})
	other.SetPublic("migration_id", m.MigrationID)
	other.SetPublic("app_name", m.AppName)
	other.SetPublic("target_origin", m.TargetOrigin)
	other.SetPublic("target_account_id", m.TargetAccountID)
	other.SetPublic("amount_quota", m.AmountQuota)
	other.SetPublic("amount_usd", m.AmountUSD)
	other.SetPublic("balance_before_quota", m.BalanceBeforeQuota)
	other.SetPublic("balance_after_quota", m.BalanceAfterQuota)
	logEntry := &Log{
		UserId:    m.UserID,
		Username:  m.Username,
		CreatedAt: m.CompletedAt,
		Type:      LogTypeConsume,
		Content:   content,
		Quota:     0,
		RequestId: requestID,
		Other:     other.JSONString(),
	}
	if err := createLog(logEntry); err != nil {
		common.SysLog(common.LogText("failed to record Sub2API migration log: %s", err.Error()))
	}
}

// GetSub2APIBalanceMigrationByKey looks up a migration strictly scoped to
// (appID, userID) without tying it to a specific grant_id so re-authorized
// users can reconcile prior transactions.
func GetSub2APIBalanceMigrationByKey(appID, userID int, idempotencyKey string) (*Sub2APIBalanceMigration, error) {
	var migration Sub2APIBalanceMigration
	err := DB.Where("app_id = ? AND user_id = ? AND idempotency_key = ?", appID, userID, strings.TrimSpace(idempotencyKey)).First(&migration).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSub2APIMigrationNotFound
	}
	if err != nil {
		return nil, err
	}
	return &migration, nil
}

func GetSub2APIBalanceMigrationByID(appID, userID int, migrationID string) (*Sub2APIBalanceMigration, error) {
	var migration Sub2APIBalanceMigration
	err := DB.Where("app_id = ? AND user_id = ? AND migration_id = ?", appID, userID, strings.TrimSpace(migrationID)).First(&migration).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSub2APIMigrationNotFound
	}
	if err != nil {
		return nil, err
	}
	return &migration, nil
}

func ListSub2APIBalanceMigrations(appID, userID, page, pageSize int) ([]Sub2APIBalanceMigration, int64, error) {
	query := DB.Model(&Sub2APIBalanceMigration{})
	if appID > 0 {
		query = query.Where("app_id = ?", appID)
	}
	if userID > 0 {
		query = query.Where("user_id = ?", userID)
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
	rows := make([]Sub2APIBalanceMigration, 0)
	err := query.Order("id desc").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error
	return rows, total, err
}
