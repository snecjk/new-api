package controller

import (
	"fmt"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/thanhpk/randstr"
)

type SubscriptionAlipayPayRequest struct {
	SubscriptionId int `json:"subscription_id"`
	RPMTierId      int `json:"rpm_tier_id"`
	PlanId         int `json:"plan_id"`
}

func SubscriptionRequestAlipayPay(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}
	if !isAlipayTopUpEnabled() {
		common.ApiErrorMsg(c, "当前管理员未启用支付宝收款")
		return
	}

	var req SubscriptionAlipayPayRequest
	if err := c.ShouldBindJSON(&req); err != nil || (req.PlanId <= 0 && req.RPMTierId <= 0) {
		common.ApiErrorMsg(c, "参数错误")
		return
	}

	userID := c.GetInt("id")
	plan, rpmTier, err := resolveSubscriptionCheckout(userID, req.PlanId, req.SubscriptionId, req.RPMTierId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !plan.Enabled {
		common.ApiErrorMsg(c, "套餐未启用")
		return
	}

	payMoney := decimal.NewFromFloat(plan.PriceAmount).
		Mul(decimal.NewFromFloat(service.EffectiveAlipayUnitPrice())).
		Round(2)
	if payMoney.LessThan(decimal.NewFromFloat(0.01)) {
		common.ApiErrorMsg(c, "套餐金额过低")
		return
	}

	if rpmTier == nil && plan.MaxPurchasePerUser > 0 {
		count, err := model.CountUserSubscriptionsByPlan(userID, plan.Id)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if count >= int64(plan.MaxPurchasePerUser) {
			common.ApiErrorMsg(c, "已达到该套餐购买上限")
			return
		}
	}

	now := time.Now()
	tradeNo := fmt.Sprintf("%s%d_%d_%s", alipaySubscriptionTradePrefix, userID, now.UnixMilli(), randstr.String(6))

	order := &model.SubscriptionOrder{
		UserId:          userID,
		PlanId:          plan.Id,
		Money:           payMoney.InexactFloat64(),
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodAlipay,
		PaymentProvider: model.PaymentProviderAlipay,
		CreateTime:      now.Unix(),
		Status:          common.TopUpStatusPending,
	}
	setSubscriptionRPMOrder(order, req.SubscriptionId, rpmTier)
	if err := order.Insert(); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("支付宝 订阅订单创建失败 user_id=%d plan_id=%d trade_no=%s error=%q", userID, plan.Id, tradeNo, err.Error()))
		common.ApiErrorMsg(c, "创建订单失败")
		return
	}

	preRes, err := service.AlipayPreCreate(c.Request.Context(), service.AlipayPreCreateParams{
		OutTradeNo:     tradeNo,
		Subject:        fmt.Sprintf("订阅套餐:%s", plan.Title),
		TotalAmount:    payMoney.StringFixed(2),
		NotifyURL:      buildAlipayNotifyURL(),
		TimeoutExpress: "15m",
	})
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("支付宝 订阅预下单失败 user_id=%d plan_id=%d trade_no=%s money=%s error=%q", userID, plan.Id, tradeNo, payMoney.StringFixed(2), err.Error()))
		_ = model.ExpireSubscriptionOrder(tradeNo, model.PaymentProviderAlipay)
		common.ApiErrorMsg(c, "拉起支付宝收款码失败")
		return
	}

	expiresAt := now.Unix() + alipayQRCodeTTLSeconds
	logger.LogInfo(c.Request.Context(), fmt.Sprintf("支付宝 订阅订单创建成功 user_id=%d plan_id=%d trade_no=%s money=%s", userID, plan.Id, tradeNo, payMoney.StringFixed(2)))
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
