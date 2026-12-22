package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
)

// GetAffCommissionRecords 返回当前登录用户的返佣记录（分页，按时间倒序）
func GetAffCommissionRecords(c *gin.Context) {
	userId := c.GetInt("id")
	pageInfo := common.GetPageQuery(c)

	records, total, err := model.GetAffCommissionRecords(userId, pageInfo)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(records)
	common.ApiSuccess(c, pageInfo)
}

// GetAffTransferRecords 返回当前登录用户的转入余额记录（分页，按时间倒序）
func GetAffTransferRecords(c *gin.Context) {
	userId := c.GetInt("id")
	pageInfo := common.GetPageQuery(c)

	records, total, err := model.GetAffTransferRecords(userId, pageInfo)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(records)
	common.ApiSuccess(c, pageInfo)
}

// GetAffCommissionRate 返回当前的充值提成比例（0 到 1 的小数）
func GetAffCommissionRate(c *gin.Context) {
	common.ApiSuccess(c, gin.H{"rate": operation_setting.GetAffTopupCommissionRate()})
}
