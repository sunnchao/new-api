package controller

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type adminTopupCampaignAdjustTierRequest struct {
	UserId      int     `json:"user_id"`
	CampaignKey string  `json:"campaign_key"`
	AmountUSD   float64 `json:"amount_usd"`
	GrantBonus  bool    `json:"grant_bonus"`
	Reason      string  `json:"reason"`
}

// GetTopupCampaign returns the latest campaign period — the one running, else
// the next one, else the most recently finished one — together with its status
// and, when the request carries a valid session, the caller's progress in it.
// The endpoint is public so the activity page works before sign-in.
func GetTopupCampaign(c *gin.Context) {
	campaign := operation_setting.GetTopupCampaignSetting()
	now := time.Now()
	userId := c.GetInt("id")
	period := campaign.LatestPeriodAt(now)
	enabled := campaign.Enabled && period.VisibleToUser(userId)
	data := gin.H{
		"enabled":         enabled,
		"campaign_key":    period.CampaignKey,
		"start_time":      period.StartTime,
		"end_time":        period.EndTime,
		"day_bonus_start": period.DayBonusStart,
		"day_bonus_end":   period.DayBonusEnd,
		"day_bonus_rate":  period.DayBonusRate,
		"tiers":           period.Tiers,
		"status":          topupCampaignStatus(enabled, period, now),
		"server_time":     now.Unix(),
	}
	if userId > 0 && enabled {
		self, err := buildTopupCampaignSelf(userId, period)
		if err != nil {
			common.SysError(common.LogText("failed to load topup campaign progress user_id=%d: %s", userId, err.Error()))
		} else {
			data["self"] = self
		}
	}
	common.ApiSuccess(c, data)
}

// AdminGetUserTopupCampaignProgress returns a user's progress, per-tier delta
// preview, whitelist status, and recent events for one campaign period.
func AdminGetUserTopupCampaignProgress(c *gin.Context) {
	userIdStr := strings.TrimSpace(c.Query("user_id"))
	campaignKey := strings.TrimSpace(c.Query("campaign_key"))
	userId, err := strconv.Atoi(userIdStr)
	if err != nil || userId <= 0 || campaignKey == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	snapshot, err := model.GetAdminUserTopupCampaignProgress(userId, campaignKey)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, buildAdminTopupCampaignProgressResponse(snapshot, time.Now()))
}

// AdminAdjustUserTopupCampaignTier records an incremental USD credit amount
// for one user in a running campaign period, automatically matches the reached
// tier, and optionally credits only the newly unlocked tier bonus delta to the
// user's wallet balance.
func AdminAdjustUserTopupCampaignTier(c *gin.Context) {
	var req adminTopupCampaignAdjustTierRequest
	action := "topup_campaign.tier_adjust"
	params := model.AuditFields{}
	success := false
	auditReason := ""
	defer func() {
		content := "Failed top-up campaign tier adjustment"
		if success {
			content = auditContentEN(action, params)
			if auditReason != "" {
				content += " — Reason: " + auditReason
			}
		}
		model.RecordOperationAuditLog(
			c.GetInt("id"),
			c.GetInt("role"),
			content,
			c.ClientIP(),
			action,
			params,
			auditOperatorInfo(c),
			&model.AuditRequestInfo{
				Method:  c.Request.Method,
				Route:   c.FullPath(),
				Status:  c.Writer.Status(),
				Success: success,
			},
			c,
		)
		markAuditLogged(c)
	}()

	if err := c.ShouldBindJSON(&req); err != nil {
		params["failure_reason"] = "invalid_parameters"
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	req.CampaignKey = strings.TrimSpace(req.CampaignKey)
	req.Reason = strings.TrimSpace(req.Reason)
	params["target_user_id"] = req.UserId
	params["campaign_key"] = req.CampaignKey
	params["amount_delta_usd"] = req.AmountUSD
	params["grant_bonus"] = req.GrantBonus
	if req.Reason != "" {
		params["reason"] = req.Reason
		auditReason = req.Reason
	}

	res, err := model.AdminAdjustUserTopupCampaignTier(model.AdminTopupCampaignTierAdjustInput{
		UserId:      req.UserId,
		CampaignKey: req.CampaignKey,
		AmountUSD:   req.AmountUSD,
		GrantBonus:  req.GrantBonus,
		Reason:      req.Reason,
	})
	if err != nil {
		params["failure_reason"] = topupCampaignAdjustFailureReason(err)
		common.ApiError(c, err)
		return
	}

	matchedTierLabel := "No tier yet"
	if res.MatchedTierIndex > 0 {
		matchedTierLabel = fmt.Sprintf("Tier %d", res.MatchedTierIndex)
	}
	params["target_username"] = res.User.Username
	params["amount_delta"] = logger.FormatQuota(int(res.AmountDeltaQuota))
	params["amount_delta_usd"] = topupCampaignQuotaToUSD(res.AmountDeltaQuota)
	params["cumulative_amount"] = logger.FormatQuota(int(res.After.AmountQuota))
	params["cumulative_amount_usd"] = topupCampaignQuotaToUSD(res.After.AmountQuota)
	params["matched_tier_index"] = res.MatchedTierIndex
	params["target_tier_index"] = res.MatchedTierIndex
	params["matched_tier"] = matchedTierLabel
	params["tier_bonus_delta"] = logger.FormatQuota(int(res.TierBonusDeltaQuota))
	params["tier_bonus_delta_usd"] = topupCampaignQuotaToUSD(res.TierBonusDeltaQuota)
	params["wallet_credited"] = logger.FormatQuota(int(res.WalletCreditedQuota))
	params["wallet_credited_usd"] = topupCampaignQuotaToUSD(res.WalletCreditedQuota)
	if res.GrantBonus && res.WalletCreditedQuota > 0 {
		action = "topup_campaign.tier_adjust_grant"
		params["quota"] = logger.FormatQuota(int(res.WalletCreditedQuota))
	}
	success = true

	if res.GrantBonus && res.WalletCreditedQuota > 0 {
		logContent := auditContentEN(action, params)
		if res.Reason != "" {
			logContent += " — Reason: " + res.Reason
		}
		operation := model.AuditOperation{Action: action, Params: params}
		model.RecordLogWithAdminInfo(res.User.Id, model.LogTypeTopup, logContent, auditOperatorInfo(c), &operation, c)
	}

	var refreshed gin.H
	snapshot, refreshErr := model.GetAdminUserTopupCampaignProgress(res.User.Id, res.Period.CampaignKey)
	if refreshErr != nil {
		common.SysError(common.LogText("failed to refresh admin topup campaign progress user_id=%d campaign_key=%s: %s", res.User.Id, res.Period.CampaignKey, refreshErr.Error()))
	} else {
		refreshed = buildAdminTopupCampaignProgressResponse(snapshot, time.Now())
	}

	common.ApiSuccess(c, gin.H{
		"event_id":                res.Event.Id,
		"source_id":               res.Event.SourceId,
		"amount_delta_quota":      res.AmountDeltaQuota,
		"amount_delta_usd":        topupCampaignQuotaToUSD(res.AmountDeltaQuota),
		"cumulative_amount_quota": res.After.AmountQuota,
		"cumulative_amount_usd":   topupCampaignQuotaToUSD(res.After.AmountQuota),
		"matched_tier_index":      res.MatchedTierIndex,
		"tier_bonus_delta_quota":  res.TierBonusDeltaQuota,
		"tier_bonus_delta_usd":    topupCampaignQuotaToUSD(res.TierBonusDeltaQuota),
		"wallet_credited_quota":   res.WalletCreditedQuota,
		"wallet_credited_usd":     topupCampaignQuotaToUSD(res.WalletCreditedQuota),
		"grant_bonus":             res.GrantBonus,
		"progress":                refreshed,
	})
}

func topupCampaignAdjustFailureReason(err error) string {
	switch {
	case errors.Is(err, model.ErrTopupCampaignDisabled):
		return "campaign_disabled"
	case errors.Is(err, model.ErrTopupCampaignPeriodNotFound):
		return "period_not_found"
	case errors.Is(err, model.ErrTopupCampaignPeriodNotStarted):
		return "period_not_started"
	case errors.Is(err, model.ErrTopupCampaignPeriodEnded):
		return "period_ended"
	case errors.Is(err, model.ErrTopupCampaignInvalidAmount):
		return "invalid_amount"
	case errors.Is(err, model.ErrTopupCampaignReasonTooLong):
		return "reason_too_long"
	case errors.Is(err, model.ErrTopupCampaignUserNotFound):
		return "target_not_found"
	case errors.Is(err, model.ErrTopupCampaignUserNotWhitelisted):
		return "not_whitelisted"
	case errors.Is(err, model.ErrWalletQuotaLimitExceeded):
		return "quota_limit_exceeded"
	default:
		return "database_error"
	}
}

func buildAdminTopupCampaignProgressResponse(snapshot *model.AdminTopupCampaignProgressSnapshot, now time.Time) gin.H {
	period := snapshot.Period
	progress := snapshot.Progress
	currentIndex := period.ReachedTierIndex(progress.AmountQuota)

	adjustable := true
	unadjustableReason := ""
	switch {
	case !snapshot.CampaignEnabled:
		adjustable = false
		unadjustableReason = model.ErrTopupCampaignDisabled.Key
	case snapshot.PeriodStatus == operation_setting.TopupCampaignStatusUpcoming:
		adjustable = false
		unadjustableReason = model.ErrTopupCampaignPeriodNotStarted.Key
	case snapshot.PeriodStatus == operation_setting.TopupCampaignStatusEnded || !period.ActiveAt(now):
		adjustable = false
		unadjustableReason = model.ErrTopupCampaignPeriodEnded.Key
	case !snapshot.Whitelisted:
		adjustable = false
		unadjustableReason = model.ErrTopupCampaignUserNotWhitelisted.Key
	}

	tiers := make([]gin.H, 0, len(period.Tiers))
	for i, tier := range period.Tiers {
		minQuota := period.TierMinQuota(tier)
		cumulativeBonusQuota := period.UnlockedTierBonusQuota(minQuota)
		amountDeltaQuota := max(int64(0), minQuota-progress.AmountQuota)
		tierBonusDeltaQuota := max(int64(0), cumulativeBonusQuota-progress.TierBonusGranted)
		tiers = append(tiers, gin.H{
			"tier_index":              i + 1,
			"min_amount":              tier.MinAmount,
			"min_quota":               minQuota,
			"bonus_amount":            tier.BonusAmount,
			"cumulative_bonus_amount": topupCampaignQuotaToUSD(cumulativeBonusQuota),
			"cumulative_bonus_quota":  cumulativeBonusQuota,
			"reached":                 i <= currentIndex,
			"amount_delta_quota":      amountDeltaQuota,
			"amount_delta_usd":        topupCampaignQuotaToUSD(amountDeltaQuota),
			"tier_bonus_delta_quota":  tierBonusDeltaQuota,
			"tier_bonus_delta_usd":    topupCampaignQuotaToUSD(tierBonusDeltaQuota),
			"selectable":              amountDeltaQuota > 0 || tierBonusDeltaQuota > 0,
		})
	}

	events := make([]gin.H, 0, len(snapshot.Events))
	for _, event := range snapshot.Events {
		events = append(events, gin.H{
			"id":                     event.Id,
			"source":                 event.Source,
			"source_id":              event.SourceId,
			"top_up_id":              event.TopUpId,
			"amount_quota":           event.AmountQuota,
			"amount_usd":             topupCampaignQuotaToUSD(event.AmountQuota),
			"tier_bonus_granted":     event.TierBonusGranted,
			"tier_bonus_granted_usd": topupCampaignQuotaToUSD(event.TierBonusGranted),
			"day_bonus_granted":      event.DayBonusGranted,
			"day_bonus_granted_usd":  topupCampaignQuotaToUSD(event.DayBonusGranted),
			"created_at":             event.CreatedAt,
		})
	}

	return gin.H{
		"user": gin.H{
			"id":           snapshot.User.Id,
			"username":     snapshot.User.Username,
			"display_name": snapshot.User.DisplayName,
			"email":        snapshot.User.Email,
			"group":        snapshot.User.Group,
			"quota":        snapshot.User.Quota,
			"quota_usd":    topupCampaignQuotaToUSD(int64(snapshot.User.Quota)),
			"status":       snapshot.User.Status,
		},
		"campaign": gin.H{
			"enabled":             snapshot.CampaignEnabled,
			"campaign_key":        period.CampaignKey,
			"start_time":          period.StartTime,
			"end_time":            period.EndTime,
			"day_bonus_start":     period.DayBonusStart,
			"day_bonus_end":       period.DayBonusEnd,
			"day_bonus_rate":      period.DayBonusRate,
			"status":              snapshot.PeriodStatus,
			"has_whitelist":       len(period.WhitelistUserIds) > 0,
			"whitelisted":         snapshot.Whitelisted,
			"adjustable":          adjustable,
			"unadjustable_reason": unadjustableReason,
			"quota_per_unit":      common.QuotaPerUnit,
			"tiers":               tiers,
		},
		"progress": gin.H{
			"cumulative_amount":        topupCampaignQuotaToUSD(progress.AmountQuota),
			"cumulative_quota":         progress.AmountQuota,
			"tier_bonus_granted":       topupCampaignQuotaToUSD(progress.TierBonusGranted),
			"tier_bonus_granted_quota": progress.TierBonusGranted,
			"day_bonus_granted":        topupCampaignQuotaToUSD(progress.DayBonusGranted),
			"day_bonus_granted_quota":  progress.DayBonusGranted,
			"current_tier_index":       currentIndex,
			"current_tier_number":      currentIndex + 1,
			"top_reached":              len(period.Tiers) > 0 && currentIndex == len(period.Tiers)-1,
		},
		"events":      events,
		"server_time": now.Unix(),
	}
}

func topupCampaignStatus(enabled bool, period operation_setting.TopupCampaignPeriod, now time.Time) string {
	if !enabled {
		return operation_setting.TopupCampaignStatusDisable
	}
	return period.StatusAt(now)
}

func buildTopupCampaignSelf(userId int, period operation_setting.TopupCampaignPeriod) (gin.H, error) {
	progress, err := model.GetTopupCampaignProgress(userId, period)
	if err != nil {
		return nil, err
	}
	currentIndex := period.ReachedTierIndex(progress.AmountQuota)
	self := gin.H{
		"cumulative_amount":  topupCampaignQuotaToUSD(progress.AmountQuota),
		"tier_bonus_granted": topupCampaignQuotaToUSD(progress.TierBonusGranted),
		"day_bonus_granted":  topupCampaignQuotaToUSD(progress.DayBonusGranted),
		"current_tier_index": currentIndex,
		"top_reached":        len(period.Tiers) > 0 && currentIndex == len(period.Tiers)-1,
	}
	if currentIndex+1 < len(period.Tiers) {
		next := period.Tiers[currentIndex+1]
		gapQuota := period.TierMinQuota(next) - progress.AmountQuota
		self["next_tier_amount"] = next.MinAmount
		self["next_tier_bonus"] = next.BonusAmount
		self["gap_to_next"] = topupCampaignQuotaToUSD(max(gapQuota, 0))
	}
	return self, nil
}

func topupCampaignQuotaToUSD(quota int64) float64 {
	if common.QuotaPerUnit <= 0 {
		return 0
	}
	return decimal.NewFromInt(quota).
		Div(decimal.NewFromFloat(common.QuotaPerUnit)).
		InexactFloat64()
}
