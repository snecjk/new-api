package service

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

const (
	BillingSourceWallet       = "wallet"
	BillingSourceSubscription = "subscription"
)

// PreConsumeBilling 根据用户计费偏好创建 BillingSession 并执行预扣费。
// 会话存储在 relayInfo.Billing 上，供后续 Settle / Refund 使用。
func PreConsumeBilling(c *gin.Context, preConsumedQuota int, relayInfo *relaycommon.RelayInfo) *types.NewAPIError {
	if relayInfo != nil && relayInfo.QuotaClamp != nil {
		return types.NewErrorWithStatusCode(
			relayInfo.QuotaClamp,
			types.ErrorCodeModelPriceError,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if preConsumedQuota < 0 {
		return types.NewErrorWithStatusCode(
			fmt.Errorf("pre-consume quota cannot be negative: %d", preConsumedQuota),
			types.ErrorCodeModelPriceError,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}
	session, apiErr := NewBillingSession(c, relayInfo, preConsumedQuota)
	if apiErr != nil {
		return apiErr
	}
	if apiErr = CheckSubscriptionRPM(c.Request.Context(), relayInfo); apiErr != nil {
		// Reject before dispatch and synchronously undo both funding and token reservations.
		refundErr := session.funding.Refund()
		if session.tokenConsumed > 0 && !relayInfo.IsPlayground {
			refundErr = errors.Join(refundErr, model.IncreaseTokenQuota(relayInfo.TokenId, relayInfo.TokenKey, session.tokenConsumed))
		}
		if refundErr != nil {
			logger.LogError(c, fmt.Sprintf("RPM rejection refund failed: %v", refundErr))
			return types.NewError(refundErr, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
		}
		session.refunded = true
		return apiErr
	}
	relayInfo.Billing = session
	relayInfo.BilledGroup = relayInfo.UsingGroup
	return nil
}

// RebindBillingForGroupRetry re-evaluates subscription eligibility against the
// concrete group selected for this attempt, before any upstream request is sent.
func RebindBillingForGroupRetry(c *gin.Context, relayInfo *relaycommon.RelayInfo, quota int) *types.NewAPIError {
	if relayInfo == nil || relayInfo.Billing == nil {
		return nil
	}
	session, ok := relayInfo.Billing.(*BillingSession)
	if !ok {
		return types.NewErrorWithStatusCode(fmt.Errorf("unsupported billing session on group retry"), types.ErrorCodeUpdateDataError, http.StatusInternalServerError, types.ErrOptionWithSkipRetry())
	}
	if err := session.RefundForGroupRetry(); err != nil {
		return types.NewErrorWithStatusCode(fmt.Errorf("refund before group retry: %w", err), types.ErrorCodeUpdateDataError, http.StatusInternalServerError, types.ErrOptionWithSkipRetry())
	}
	relayInfo.Billing = nil
	relayInfo.BillingSource = ""
	relayInfo.BilledGroup = ""
	relayInfo.SubscriptionId = 0
	relayInfo.SubscriptionPreConsumed = 0
	relayInfo.SubscriptionPostDelta = 0
	relayInfo.SubscriptionPlanId = 0
	relayInfo.SubscriptionPlanTitle = ""
	relayInfo.FinalPreConsumedQuota = 0
	// The original request ID remains the log correlation ID. Each pre-consume
	// attempt needs its own idempotency key because a refunded key cannot be reused.
	requestID := relayInfo.RequestId
	relayInfo.RequestId = requestID + "-retry-" + common.NewRequestId()
	err := PreConsumeBilling(c, quota, relayInfo)
	relayInfo.RequestId = requestID
	return err
}

// ---------------------------------------------------------------------------
// SettleBilling — 后结算辅助函数
// ---------------------------------------------------------------------------

// SettleBilling 执行计费结算。如果 RelayInfo 上有 BillingSession 则通过 session 结算，
// 否则回退到旧的 PostConsumeQuota 路径（兼容按次计费等场景）。
func SettleBilling(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, actualQuota int) error {
	if relayInfo.Billing != nil {
		preConsumed := relayInfo.Billing.GetPreConsumedQuota()
		delta := actualQuota - preConsumed

		if delta > 0 {
			logger.LogInfo(ctx, fmt.Sprintf("预扣费后补扣费：%s（实际消耗：%s，预扣费：%s）",
				logger.FormatQuota(delta),
				logger.FormatQuota(actualQuota),
				logger.FormatQuota(preConsumed),
			))
		} else if delta < 0 {
			logger.LogInfo(ctx, fmt.Sprintf("预扣费后返还扣费：%s（实际消耗：%s，预扣费：%s）",
				logger.FormatQuota(-delta),
				logger.FormatQuota(actualQuota),
				logger.FormatQuota(preConsumed),
			))
		} else {
			logger.LogInfo(ctx, fmt.Sprintf("预扣费与实际消耗一致，无需调整：%s（按次计费）",
				logger.FormatQuota(actualQuota),
			))
		}

		if err := relayInfo.Billing.Settle(actualQuota); err != nil {
			return err
		}

		// 发送额度通知（订阅计费使用订阅剩余额度）
		if actualQuota != 0 {
			if relayInfo.BillingSource == BillingSourceSubscription {
				checkAndSendSubscriptionQuotaNotify(relayInfo)
			} else {
				checkAndSendQuotaNotify(relayInfo, actualQuota-preConsumed, preConsumed)
			}
		}
		return nil
	}

	// 回退：无 BillingSession 时使用旧路径
	quotaDelta := actualQuota - relayInfo.FinalPreConsumedQuota
	if quotaDelta != 0 {
		return PostConsumeQuota(relayInfo, quotaDelta, relayInfo.FinalPreConsumedQuota, true)
	}
	return nil
}
