package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedBatchBindUser(t *testing.T, username string) int {
	t.Helper()
	user := User{
		Username: username,
		Password: "unused-password-hash",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		Group:    "default",
		AffCode:  username,
	}
	require.NoError(t, DB.Create(&user).Error)
	return user.Id
}

func countUserPlanSubscriptions(t *testing.T, userId int, planId int) int64 {
	t.Helper()
	var count int64
	require.NoError(t, DB.Model(&UserSubscription{}).
		Where("user_id = ? AND plan_id = ?", userId, planId).Count(&count).Error)
	return count
}

func TestAdminBatchBindSubscriptionCreatesForAllUsers(t *testing.T) {
	truncateTables(t)
	plan := &SubscriptionPlan{
		Id:            9301,
		Title:         "Batch",
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		TotalAmount:   100,
		Enabled:       true,
	}
	require.NoError(t, DB.Create(plan).Error)
	InvalidateSubscriptionPlanCache(plan.Id)
	userA := seedBatchBindUser(t, "batch-bind-a")
	userB := seedBatchBindUser(t, "batch-bind-b")

	msg, err := AdminBatchBindSubscription([]int{userA, userB}, plan.Id)

	require.NoError(t, err)
	assert.Empty(t, msg)
	assert.EqualValues(t, 1, countUserPlanSubscriptions(t, userA, plan.Id))
	assert.EqualValues(t, 1, countUserPlanSubscriptions(t, userB, plan.Id))
}

func TestAdminBatchBindSubscriptionRollsBackWhenAnyUserFails(t *testing.T) {
	truncateTables(t)
	plan := &SubscriptionPlan{
		Id:                 9302,
		Title:              "Limited",
		DurationUnit:       SubscriptionDurationMonth,
		DurationValue:      1,
		TotalAmount:        100,
		MaxPurchasePerUser: 1,
		Enabled:            true,
	}
	require.NoError(t, DB.Create(plan).Error)
	InvalidateSubscriptionPlanCache(plan.Id)
	userA := seedBatchBindUser(t, "batch-limit-a")
	userB := seedBatchBindUser(t, "batch-limit-b")
	_, err := AdminBindSubscription(userB, plan.Id, "")
	require.NoError(t, err)

	_, err = AdminBatchBindSubscription([]int{userA, userB}, plan.Id)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "已达到该套餐购买上限")
	assert.Contains(t, err.Error(), "用户 ")
	assert.EqualValues(t, 0, countUserPlanSubscriptions(t, userA, plan.Id))
	assert.EqualValues(t, 1, countUserPlanSubscriptions(t, userB, plan.Id))
}

func TestAdminBatchBindSubscriptionRejectsMissingUser(t *testing.T) {
	truncateTables(t)
	plan := &SubscriptionPlan{
		Id:            9303,
		Title:         "Batch",
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		TotalAmount:   100,
		Enabled:       true,
	}
	require.NoError(t, DB.Create(plan).Error)
	InvalidateSubscriptionPlanCache(plan.Id)
	userA := seedBatchBindUser(t, "batch-missing-a")

	_, err := AdminBatchBindSubscription([]int{userA, 999999}, plan.Id)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "999999")
	assert.EqualValues(t, 0, countUserPlanSubscriptions(t, userA, plan.Id))
}
