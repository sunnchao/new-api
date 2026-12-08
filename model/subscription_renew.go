package model

import (
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// CompleteRenewalOrder completes a subscription renewal order.
// It extends the existing UserSubscription's validity and accumulates quota.
func CompleteRenewalOrder(tradeNo string, providerPayload string, expectedPaymentProvider string, actualPaymentMethod string, clientIP string) error {
	if tradeNo == "" {
		return errors.New("tradeNo is empty")
	}
	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	var logUserId int
	var logPlanTitle string
	var logMoney float64
	var logPaymentMethod string

	err := DB.Transaction(func(tx *gorm.DB) error {
		var order SubscriptionOrder
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(&order).Error; err != nil {
			return ErrSubscriptionOrderNotFound
		}
		if expectedPaymentProvider != "" && order.PaymentProvider != expectedPaymentProvider {
			return ErrPaymentMethodMismatch
		}
		if order.Status == common.TopUpStatusSuccess {
			return nil
		}
		if order.Status != common.TopUpStatusPending {
			return ErrSubscriptionOrderStatusInvalid
		}

		// Parse renewal metadata from ProviderPayload
		var renewMeta struct {
			Renew              bool `json:"renew"`
			UserSubscriptionId int  `json:"user_subscription_id"`
		}
		if err := common.Unmarshal([]byte(order.ProviderPayload), &renewMeta); err != nil || !renewMeta.Renew || renewMeta.UserSubscriptionId <= 0 {
			return errors.New("invalid renewal order metadata")
		}

		// Get the existing subscription
		var sub UserSubscription
		if err := lockForUpdate(tx).
			Where("id = ? AND user_id = ?", renewMeta.UserSubscriptionId, order.UserId).
			First(&sub).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("subscription not found")
			}
			return err
		}
		if !IsUserSubscriptionActive(&sub, getDBTimestamp(tx)) {
			return errors.New("subscription is not active")
		}

		// Verify the subscription's plan matches the order's plan
		if sub.PlanId != order.PlanId {
			return errors.New("subscription plan mismatch")
		}

		// Get the plan (use latest plan config for renewal)
		plan, err := getLatestSubscriptionPlanForRenewalTx(tx, order.PlanId)
		if err != nil {
			return err
		}

		nowUnix := getDBTimestamp(tx)

		// Create a scheduled subscription instead of mutating the current one.
		// The new subscription becomes active either automatically when the
		// existing subscription's end_time arrives or when the user manually
		// activates it. The existing subscription is left untouched so the user
		// keeps every minute they already paid for (subscriptions are
		// non-refundable).
		if _, err := CreateScheduledSubscriptionTx(tx, sub.UserId, plan, sub.EndTime, "order"); err != nil {
			return err
		}

		// Record top-up for billing history (same as normal subscription)
		if strings.TrimSpace(order.PaymentMethod) != "balance" {
			if err := upsertSubscriptionTopUpTx(tx, &order); err != nil {
				return err
			}
		}

		// Update order status
		order.Status = common.TopUpStatusSuccess
		order.CompleteTime = nowUnix
		if providerPayload != "" {
			order.ProviderPayload = providerPayload
		}
		if actualPaymentMethod != "" && order.PaymentMethod != actualPaymentMethod {
			order.PaymentMethod = actualPaymentMethod
		}
		if err := tx.Save(&order).Error; err != nil {
			return err
		}

		logUserId = order.UserId
		logPlanTitle = plan.Title
		logMoney = order.Money
		logPaymentMethod = order.PaymentMethod
		return nil
	})
	if err != nil {
		return err
	}

	if logUserId > 0 {
		otherParam := NewLogOther()
		otherParam.SetAdmin("RequestIp", clientIP)
		RecordLog(logUserId, LogTypeSubscriptionPay, common.NewMessage("订阅续费成功，已创建待生效订阅，套餐: {{PlanTitle}}，支付金额: {{Money}}，支付方式: {{PaymentMethod}}", map[string]interface{}{
			"PlanTitle":     logPlanTitle,
			"Money":         logMoney,
			"PaymentMethod": logPaymentMethod,
		}), otherParam)
	}
	return nil
}

type AdminRenewSubscriptionResult struct {
	UserSubscriptionId int    `json:"user_subscription_id"`
	UserId             int    `json:"user_id"`
	PlanId             int    `json:"plan_id"`
	PlanTitle          string `json:"plan_title"`
	OldEndTime         int64  `json:"old_end_time"`
	NewEndTime         int64  `json:"new_end_time"`
}

func AdminRenewUserSubscription(userSubscriptionId int, adminId int, callerIp string, ctx *gin.Context) (*AdminRenewSubscriptionResult, error) {
	if userSubscriptionId <= 0 {
		return nil, errors.New("invalid userSubscriptionId")
	}

	var result *AdminRenewSubscriptionResult
	err := DB.Transaction(func(tx *gorm.DB) error {
		var sub UserSubscription
		if err := lockForUpdate(tx).Where("id = ?", userSubscriptionId).First(&sub).Error; err != nil {
			return err
		}

		now := getDBTimestamp(tx)
		if !IsUserSubscriptionActive(&sub, now) {
			return errors.New("subscription is not active")
		}

		plan, err := getLatestSubscriptionPlanForRenewalTx(tx, sub.PlanId)
		if err != nil {
			return err
		}

		// Mirror the user-facing renewal flow: create a scheduled subscription
		// anchored at the existing subscription's end_time so admin-initiated
		// renewals also defer activation, instead of overwriting the active
		// subscription. The active subscription continues to serve traffic
		// until its natural expiry.
		newSub, err := CreateScheduledSubscriptionTx(tx, sub.UserId, plan, sub.EndTime, "admin")
		if err != nil {
			return err
		}

		result = &AdminRenewSubscriptionResult{
			UserSubscriptionId: newSub.Id,
			UserId:             newSub.UserId,
			PlanId:             plan.Id,
			PlanTitle:          plan.Title,
			OldEndTime:         sub.EndTime,
			NewEndTime:         newSub.EndTime,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, errors.New("subscription renewal failed")
	}

	// adminInfo *model.AuditAdminInfo

	adminInfoParams := map[string]interface{}{
		"admin_id":             adminId,
		"caller_ip":            callerIp,
		"user_subscription_id": result.UserSubscriptionId,
		"plan_id":              result.PlanId,
		"old_end_time":         result.OldEndTime,
		"new_end_time":         result.NewEndTime,
	}
	adminInfo := &AuditAdminInfo{
		AdminID:  adminId,
		CallerIp: callerIp,
		Params:   adminInfoParams,
	}
	RecordLogWithAdminInfo(result.UserId, LogTypeManage,
		fmt.Sprintf("管理员手动续费订阅，套餐: %s，待生效订阅ID: %d，预计生效时间: %d，预计到期时间: %d",
			result.PlanTitle, result.UserSubscriptionId, result.OldEndTime, result.NewEndTime),
		adminInfo,
		nil,
		ctx,
	)
	return result, nil
}
