package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/thanhpk/randstr"
)

const (
	alipayTopUpTradePrefix        = "ALIPAY_TOPUP_"
	alipaySubscriptionTradePrefix = "ALIPAY_SUB_"
	alipayQRCodeTTLSeconds        = 15 * 60
	alipayQueryThrottleDefault    = 3 * time.Second
	alipayQueryThrottleForced     = 1 * time.Second
)

var alipayQueryLastAt sync.Map

type AlipayPayRequest struct {
	Amount int64 `json:"amount"`
}

func getAlipayMinTopup() int64 {
	minTopup := setting.AlipayMinTopUp
	if minTopup < 1 {
		minTopup = 1
	}
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		dMin := decimal.NewFromInt(int64(minTopup))
		minTopup = int(dMin.Mul(decimal.NewFromFloat(common.QuotaPerUnit)).IntPart())
	}
	return int64(minTopup)
}

func normalizeAlipayTopUpAmount(amount int64) int64 {
	if operation_setting.GetQuotaDisplayType() != operation_setting.QuotaDisplayTypeTokens {
		return amount
	}
	normalized := decimal.NewFromInt(amount).
		Div(decimal.NewFromFloat(common.QuotaPerUnit)).
		IntPart()
	if normalized < 1 {
		return 1
	}
	return normalized
}

func getAlipayPayMoney(amount int64, group string) decimal.Decimal {
	dAmount := decimal.NewFromInt(amount)
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		dAmount = dAmount.Div(decimal.NewFromFloat(common.QuotaPerUnit))
	}

	topupGroupRatio := common.GetTopupGroupRatio(group)
	if topupGroupRatio == 0 {
		topupGroupRatio = 1
	}

	discount := 1.0
	if ds, ok := operation_setting.GetPaymentSetting().AmountDiscount[int(amount)]; ok && ds > 0 {
		discount = ds
	}

	return dAmount.
		Mul(decimal.NewFromFloat(service.EffectiveAlipayUnitPrice())).
		Mul(decimal.NewFromFloat(topupGroupRatio)).
		Mul(decimal.NewFromFloat(discount)).
		Round(2)
}

func buildAlipayNotifyURL() string {
	base := strings.TrimRight(strings.TrimSpace(service.GetCallbackAddress()), "/")
	if base == "" {
		return ""
	}
	return base + "/api/alipay/notify"
}

func isAlipayAmountExceedingQuotaLimit(amount int64) bool {
	normalized := normalizeAlipayTopUpAmount(amount)
	if normalized <= 0 {
		return false
	}
	projectedQuota := float64(normalized) * common.QuotaPerUnit * operation_setting.GetTopupUsdMultiplier()
	return projectedQuota > float64(common.MaxQuota)
}

func RequestAlipayAmount(c *gin.Context) {
	var req AlipayPayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "参数错误"})
		return
	}

	minTopup := getAlipayMinTopup()
	if req.Amount < minTopup {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": fmt.Sprintf("充值数量不能小于 %d", minTopup)})
		return
	}
	if isAlipayAmountExceedingQuotaLimit(req.Amount) {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "单次充值数量超出系统上限"})
		return
	}

	userID := c.GetInt("id")
	group, err := model.GetUserGroup(userID, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "获取用户分组失败"})
		return
	}

	payMoney := getAlipayPayMoney(req.Amount, group)
	if payMoney.LessThan(decimal.NewFromFloat(0.01)) {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "充值金额过低"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "success", "data": payMoney.StringFixed(2)})
}

func RequestAlipayPay(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}
	if !isAlipayTopUpEnabled() {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "当前管理员未启用支付宝收款"})
		return
	}

	var req AlipayPayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "参数错误"})
		return
	}

	minTopup := getAlipayMinTopup()
	if req.Amount < minTopup {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": fmt.Sprintf("充值数量不能小于 %d", minTopup)})
		return
	}
	if isAlipayAmountExceedingQuotaLimit(req.Amount) {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "单次充值数量超出系统上限"})
		return
	}

	userID := c.GetInt("id")
	group, err := model.GetUserGroup(userID, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "获取用户分组失败"})
		return
	}

	payMoney := getAlipayPayMoney(req.Amount, group)
	if payMoney.LessThan(decimal.NewFromFloat(0.01)) {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "充值金额过低"})
		return
	}

	now := time.Now()
	tradeNo := fmt.Sprintf("%s%d_%d_%s", alipayTopUpTradePrefix, userID, now.UnixMilli(), randstr.String(6))
	normalizedAmount := normalizeAlipayTopUpAmount(req.Amount)

	topUp := &model.TopUp{
		UserId:          userID,
		Amount:          normalizedAmount,
		Money:           payMoney.InexactFloat64(),
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodAlipay,
		PaymentProvider: model.PaymentProviderAlipay,
		CreateTime:      now.Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := topUp.Insert(); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("支付宝 创建充值订单失败 user_id=%d trade_no=%s amount=%d error=%q", userID, tradeNo, req.Amount, err.Error()))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "创建订单失败"})
		return
	}

	preRes, err := service.AlipayPreCreate(c.Request.Context(), service.AlipayPreCreateParams{
		OutTradeNo:     tradeNo,
		Subject:        fmt.Sprintf("余额充值 %d", normalizedAmount),
		TotalAmount:    payMoney.StringFixed(2),
		NotifyURL:      buildAlipayNotifyURL(),
		TimeoutExpress: "15m",
	})
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("支付宝 预下单失败 user_id=%d trade_no=%s money=%s error=%q", userID, tradeNo, payMoney.StringFixed(2), err.Error()))
		_ = model.UpdatePendingTopUpStatus(tradeNo, model.PaymentProviderAlipay, common.TopUpStatusFailed)
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "拉起支付宝收款码失败"})
		return
	}

	expiresAt := now.Unix() + alipayQRCodeTTLSeconds
	logger.LogInfo(c.Request.Context(), fmt.Sprintf("支付宝 充值订单创建成功 user_id=%d trade_no=%s amount=%d money=%s", userID, tradeNo, normalizedAmount, payMoney.StringFixed(2)))
	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"data": gin.H{
			"trade_no":   tradeNo,
			"qr_code":    preRes.QRCode,
			"pay_money":  payMoney.StringFixed(2),
			"expires_at": expiresAt,
		},
	})
}

func isAlipayTradePaidStatus(tradeStatus string) bool {
	return tradeStatus == service.AlipayTradeStatusTradeSuccess ||
		tradeStatus == service.AlipayTradeStatusTradeFinished
}

func settleAlipayOrder(ctx context.Context, tradeNo, totalAmount, rawPayload, clientIP string) error {
	tradeNo = strings.TrimSpace(tradeNo)
	if tradeNo == "" {
		return errors.New("未提供订单号")
	}

	LockOrder(tradeNo)
	defer UnlockOrder(tradeNo)
	defer alipayQueryLastAt.Delete(tradeNo)

	if strings.HasPrefix(tradeNo, alipaySubscriptionTradePrefix) {
		order := model.GetSubscriptionOrderByTradeNo(tradeNo)
		if order == nil {
			return model.ErrSubscriptionOrderNotFound
		}
		if order.PaymentProvider != model.PaymentProviderAlipay {
			return model.ErrPaymentMethodMismatch
		}
		paid, err := decimal.NewFromString(strings.TrimSpace(totalAmount))
		if err != nil {
			return errors.New("无效的支付宝订阅实付金额")
		}
		expected := decimal.NewFromFloat(order.Money).Round(2)
		if !paid.Round(2).Equal(expected) {
			return fmt.Errorf("支付宝订阅实付金额不匹配: expected=%s actual=%s", expected.StringFixed(2), paid.StringFixed(2))
		}
		if err := model.ValidateSubscriptionRPMReceipt(tradeNo, model.PaymentProviderAlipay, paid.StringFixed(2), "CNY"); err != nil {
			return err
		}
		if err := model.CompleteSubscriptionOrder(tradeNo, rawPayload, model.PaymentProviderAlipay, model.PaymentMethodAlipay); err != nil {
			return err
		}
		logger.LogInfo(ctx, fmt.Sprintf("支付宝 订阅订单完成 trade_no=%s money=%s client_ip=%s", tradeNo, paid.StringFixed(2), clientIP))
		return nil
	}

	if err := model.CompleteAlipayTopUp(tradeNo, totalAmount, clientIP); err != nil {
		return err
	}
	logger.LogInfo(ctx, fmt.Sprintf("支付宝 充值订单完成 trade_no=%s money=%s client_ip=%s", tradeNo, totalAmount, clientIP))
	return nil
}

func AlipayNotify(c *gin.Context) {
	if !isAlipayWebhookEnabled() {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("支付宝 webhook 被拒绝 reason=webhook_disabled path=%q client_ip=%s", c.Request.RequestURI, c.ClientIP()))
		c.String(http.StatusOK, "fail")
		return
	}

	if err := c.Request.ParseForm(); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("支付宝 webhook 表单解析失败 client_ip=%s error=%q", c.ClientIP(), err.Error()))
		c.String(http.StatusOK, "fail")
		return
	}

	notification, err := service.AlipayVerifyNotification(c.Request.PostForm)
	if err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("支付宝 webhook 验签失败 client_ip=%s error=%q", c.ClientIP(), err.Error()))
		c.String(http.StatusOK, "fail")
		return
	}

	if !isAlipayTradePaidStatus(notification.TradeStatus) {
		logger.LogInfo(c.Request.Context(), fmt.Sprintf("支付宝 webhook 忽略非支付完成状态 trade_no=%s trade_status=%s client_ip=%s", notification.OutTradeNo, notification.TradeStatus, c.ClientIP()))
		c.String(http.StatusOK, "success")
		return
	}

	if err := settleAlipayOrder(
		c.Request.Context(),
		notification.OutTradeNo,
		notification.TotalAmount,
		common.GetJsonString(notification),
		c.ClientIP(),
	); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("支付宝 webhook 结算失败 trade_no=%s total_amount=%s client_ip=%s error=%q", notification.OutTradeNo, notification.TotalAmount, c.ClientIP(), err.Error()))
		c.String(http.StatusOK, "fail")
		return
	}

	c.String(http.StatusOK, "success")
}

func shouldQueryAlipayGateway(tradeNo string, force bool) bool {
	minInterval := alipayQueryThrottleDefault
	if force {
		minInterval = alipayQueryThrottleForced
	}
	now := time.Now()
	if prev, ok := alipayQueryLastAt.Load(tradeNo); ok {
		if lastTime, ok := prev.(time.Time); ok && now.Sub(lastTime) < minInterval {
			return false
		}
	}
	alipayQueryLastAt.Store(tradeNo, now)
	return true
}

func GetAlipayOrderStatus(c *gin.Context) {
	tradeNo := strings.TrimSpace(c.Query("trade_no"))
	if tradeNo == "" {
		common.ApiErrorMsg(c, "参数错误")
		return
	}

	userID := c.GetInt("id")
	force := c.Query("force") == "1" || strings.EqualFold(c.Query("force"), "true")

	var status string
	if strings.HasPrefix(tradeNo, alipaySubscriptionTradePrefix) {
		order := model.GetSubscriptionOrderByTradeNo(tradeNo)
		if order == nil || order.UserId != userID || order.PaymentProvider != model.PaymentProviderAlipay {
			common.ApiErrorMsg(c, "订单不存在")
			return
		}
		status = order.Status
	} else {
		topUp := model.GetTopUpByTradeNo(tradeNo)
		if topUp == nil || topUp.UserId != userID || topUp.PaymentProvider != model.PaymentProviderAlipay {
			common.ApiErrorMsg(c, "订单不存在")
			return
		}
		status = topUp.Status
	}

	if status == common.TopUpStatusPending && isAlipayTopUpEnabled() && shouldQueryAlipayGateway(tradeNo, force) {
		queryRes, err := service.AlipayQueryTrade(c.Request.Context(), tradeNo)
		if err == nil && queryRes != nil {
			if isAlipayTradePaidStatus(queryRes.TradeStatus) {
				if settleErr := settleAlipayOrder(
					c.Request.Context(),
					tradeNo,
					queryRes.TotalAmount,
					common.GetJsonString(queryRes),
					c.ClientIP(),
				); settleErr == nil {
					status = common.TopUpStatusSuccess
				} else {
					logger.LogError(c.Request.Context(), fmt.Sprintf("支付宝 主动查单结算失败 trade_no=%s error=%q", tradeNo, settleErr.Error()))
				}
			} else if queryRes.TradeStatus == service.AlipayTradeStatusTradeClosed {
				if strings.HasPrefix(tradeNo, alipaySubscriptionTradePrefix) {
					_ = model.ExpireSubscriptionOrder(tradeNo, model.PaymentProviderAlipay)
				} else {
					_ = model.UpdatePendingTopUpStatus(tradeNo, model.PaymentProviderAlipay, common.TopUpStatusFailed)
				}
				status = common.TopUpStatusFailed
			}
		}
	}

	normalizedStatus := status
	if normalizedStatus == model.SubscriptionOrderRefundPending {
		normalizedStatus = common.TopUpStatusSuccess
	}

	common.ApiSuccess(c, gin.H{
		"trade_no": tradeNo,
		"status":   normalizedStatus,
	})
}
