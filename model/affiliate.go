package model

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"gorm.io/gorm"
)

// AffCommissionRecord 被邀请人充值到账后，给邀请人发放的一笔提成
type AffCommissionRecord struct {
	Id              int    `json:"id"`
	UserId          int    `json:"user_id" gorm:"index"` // 邀请人
	InviteeUserId   int    `json:"invitee_user_id" gorm:"index"`
	CreditedQuota   int    `json:"credited_quota"` // 该笔充值到账额度
	CommissionQuota int    `json:"commission_quota"`
	TradeNo         string `json:"trade_no" gorm:"type:varchar(255);default:''"`
	CreatedAt       int64  `json:"created_at" gorm:"bigint;index"`
}

func (r *AffCommissionRecord) TableName() string {
	return "aff_commission_records"
}

// AffTransferRecord 用户把推广账户奖励转入余额的一笔记录
type AffTransferRecord struct {
	Id            int   `json:"id"`
	UserId        int   `json:"user_id" gorm:"index"`
	TransferQuota int   `json:"transfer_quota"`
	CreatedAt     int64 `json:"created_at" gorm:"bigint;index"`
}

func (r *AffTransferRecord) TableName() string {
	return "aff_transfer_records"
}

// affTopupCommission 一笔已发放（或未发放）的充值提成，以及记录日志所需的被邀请人 ID
type affTopupCommission struct {
	CommissionQuota int
	InviterId       int
	InviteeId       int
}

// grantAffTopupCommission 在被邀请人充值到账后，按到账额度给邀请人发放提成，
// 并写入一条提成记录。必须在充值入账的同一事务内调用：发放出错时返回错误，
// 由调用方让整个充值事务回滚，保证充值与提成同成同败。
// 提成比例为 0、被邀请人没有邀请人、或合规未确认时不发放，返回零值。
// 本函数只在事务内读写数据库，日志由调用方在事务结束后调用 recordAffTopupCommissionLog 记录。
func grantAffTopupCommission(tx *gorm.DB, inviteeUserId int, creditedQuota int, tradeNo string) (affTopupCommission, error) {
	rate := operation_setting.GetAffTopupCommissionRate()
	if rate <= 0 || creditedQuota <= 0 || inviteeUserId <= 0 {
		return affTopupCommission{}, nil
	}
	if !operation_setting.IsPaymentComplianceConfirmed() {
		return affTopupCommission{}, nil
	}

	var invitee User
	if err := tx.Select("id", "inviter_id").Where("id = ?", inviteeUserId).First(&invitee).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return affTopupCommission{}, nil
		}
		return affTopupCommission{}, err
	}
	if invitee.InviterId <= 0 || invitee.InviterId == inviteeUserId {
		return affTopupCommission{}, nil
	}

	commission := common.QuotaFromFloat(float64(creditedQuota) * rate)
	if commission <= 0 {
		return affTopupCommission{}, nil
	}

	err := tx.Model(&User{}).Where("id = ?", invitee.InviterId).Updates(map[string]interface{}{
		"aff_quota":   gorm.Expr("aff_quota + ?", commission),
		"aff_history": gorm.Expr("aff_history + ?", commission),
	}).Error
	if err != nil {
		return affTopupCommission{}, err
	}
	if err := tx.Create(&AffCommissionRecord{
		UserId:          invitee.InviterId,
		InviteeUserId:   inviteeUserId,
		CreditedQuota:   creditedQuota,
		CommissionQuota: commission,
		TradeNo:         tradeNo,
		CreatedAt:       common.GetTimestamp(),
	}).Error; err != nil {
		return affTopupCommission{}, err
	}

	return affTopupCommission{
		CommissionQuota: commission,
		InviterId:       invitee.InviterId,
		InviteeId:       inviteeUserId,
	}, nil
}

// recordAffTopupCommissionLog 在充值事务提交后记录提成日志；未发放提成时不做任何事
func recordAffTopupCommissionLog(commission affTopupCommission) {
	if commission.CommissionQuota <= 0 {
		return
	}
	RecordLog(commission.InviterId, LogTypeSystem, fmt.Sprintf("邀请用户充值奖励 %s（被邀请人ID: %d）", logger.LogQuota(commission.CommissionQuota), commission.InviteeId))
}

// GrantAffTopupCommission 供不在数据库事务内入账的充值路径（易支付回调）调用：
// 在充值额度已入账后，于独立事务中发放提成并记录日志。返回错误表示提成未发放。
func GrantAffTopupCommission(inviteeUserId int, creditedQuota int, tradeNo string) error {
	if operation_setting.GetAffTopupCommissionRate() <= 0 {
		return nil
	}
	var granted affTopupCommission
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		granted, err = grantAffTopupCommission(tx, inviteeUserId, creditedQuota, tradeNo)
		return err
	})
	if err != nil {
		return err
	}
	recordAffTopupCommissionLog(granted)
	return nil
}

// AffCommissionRecordItem 返佣记录列表的一项，在提成记录基础上附带被邀请人用户名
type AffCommissionRecordItem struct {
	AffCommissionRecord
	InviteeName string `json:"invitee_name"`
}

// GetAffCommissionRecords 分页返回某用户的返佣记录，按时间倒序，并填充被邀请人用户名
func GetAffCommissionRecords(userId int, pageInfo *common.PageInfo) ([]*AffCommissionRecordItem, int64, error) {
	var records []*AffCommissionRecord
	var total int64
	if err := DB.Model(&AffCommissionRecord{}).Where("user_id = ?", userId).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := DB.Where("user_id = ?", userId).Order("created_at desc, id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&records).Error; err != nil {
		return nil, 0, err
	}

	names := map[int]string{}
	ids := make([]int, 0, len(records))
	for _, record := range records {
		if record.InviteeUserId > 0 {
			ids = append(ids, record.InviteeUserId)
		}
	}
	if len(ids) > 0 {
		var users []User
		if err := DB.Select("id", "username").Where("id IN ?", ids).Find(&users).Error; err != nil {
			return nil, 0, err
		}
		for _, user := range users {
			names[user.Id] = user.Username
		}
	}

	items := make([]*AffCommissionRecordItem, 0, len(records))
	for _, record := range records {
		items = append(items, &AffCommissionRecordItem{
			AffCommissionRecord: *record,
			InviteeName:         names[record.InviteeUserId], // 被邀请人已不存在时为空
		})
	}
	return items, total, nil
}

// GetAffTransferRecords 分页返回某用户的转入记录，按时间倒序
func GetAffTransferRecords(userId int, pageInfo *common.PageInfo) ([]*AffTransferRecord, int64, error) {
	var records []*AffTransferRecord
	var total int64
	if err := DB.Model(&AffTransferRecord{}).Where("user_id = ?", userId).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := DB.Where("user_id = ?", userId).Order("created_at desc, id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&records).Error; err != nil {
		return nil, 0, err
	}
	return records, total, nil
}
