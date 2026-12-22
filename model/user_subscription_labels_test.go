package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserActiveSubscriptionsJSONOmitEmpty(t *testing.T) {
	emptyUser := &User{Id: 1, Username: "empty"}
	payload, err := common.Marshal(emptyUser)
	require.NoError(t, err)
	assert.NotContains(t, string(payload), "active_subscriptions")

	emptyUser.ActiveSubscriptions = []UserActiveSubscriptionLabel{}
	payload, err = common.Marshal(emptyUser)
	require.NoError(t, err)
	assert.NotContains(t, string(payload), "active_subscriptions")

	emptyUser.ActiveSubscriptions = []UserActiveSubscriptionLabel{{
		SubscriptionId: 9,
		PlanId:         3,
		Title:          "Pro",
		PriceAmount:    9.99,
	}}
	payload, err = common.Marshal(emptyUser)
	require.NoError(t, err)
	assert.Contains(t, string(payload), `"active_subscriptions"`)
	assert.Contains(t, string(payload), `"title":"Pro"`)
	assert.Contains(t, string(payload), `"price_amount":9.99`)
}

func TestFillUsersActiveSubscriptionsMixedStates(t *testing.T) {
	truncateTables(t)
	now := time.Now().Unix()

	withMany := &User{
		Username: "label-many",
		Password: "password123",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		Group:    "default",
		AffCode:  "lblmany",
	}
	expiredOnly := &User{
		Username: "label-expired",
		Password: "password123",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		Group:    "default",
		AffCode:  "lblexp",
	}
	none := &User{
		Username: "label-none",
		Password: "password123",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		Group:    "default",
		AffCode:  "lblnone",
	}
	missingPlan := &User{
		Username: "label-orphan",
		Password: "password123",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		Group:    "default",
		AffCode:  "lblorph",
	}
	for _, user := range []*User{withMany, expiredOnly, none, missingPlan} {
		require.NoError(t, DB.Create(user).Error)
	}

	dayPlan := &SubscriptionPlan{
		Title:         "日卡",
		PriceAmount:   0,
		DurationUnit:  SubscriptionDurationDay,
		DurationValue: 1,
		Enabled:       true,
	}
	proPlan := &SubscriptionPlan{
		Title:         "Pro",
		PriceAmount:   9.99,
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		Enabled:       true,
	}
	disabledPlan := &SubscriptionPlan{
		Title:         "日卡测试",
		PriceAmount:   40,
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		Enabled:       false,
	}
	require.NoError(t, DB.Create(dayPlan).Error)
	require.NoError(t, DB.Create(proPlan).Error)
	require.NoError(t, DB.Create(disabledPlan).Error)
	// GORM zero-value bool + default:true can persist as enabled; force disable.
	require.NoError(t, DB.Model(disabledPlan).Update("enabled", false).Error)

	require.NoError(t, DB.Create(&UserSubscription{
		UserId:      withMany.Id,
		PlanId:      dayPlan.Id,
		AmountTotal: 0,
		Status:      "active",
		StartTime:   now - 10,
		EndTime:     now + 1000,
		Source:      "admin",
	}).Error)
	require.NoError(t, DB.Create(&UserSubscription{
		UserId:      withMany.Id,
		PlanId:      proPlan.Id,
		AmountTotal: 100,
		Status:      "active",
		StartTime:   now - 10,
		EndTime:     now + 2000,
		Source:      "order",
	}).Error)
	require.NoError(t, DB.Create(&UserSubscription{
		UserId:      withMany.Id,
		PlanId:      disabledPlan.Id,
		AmountTotal: 0,
		Status:      "active",
		StartTime:   now - 10,
		EndTime:     now + 5000,
		Source:      "admin",
	}).Error)
	require.NoError(t, DB.Create(&UserSubscription{
		UserId:      withMany.Id,
		PlanId:      dayPlan.Id,
		AmountTotal: 0,
		Status:      "cancelled",
		StartTime:   now - 100,
		EndTime:     now + 500,
		Source:      "admin",
	}).Error)
	require.NoError(t, DB.Create(&UserSubscription{
		UserId:      expiredOnly.Id,
		PlanId:      proPlan.Id,
		AmountTotal: 100,
		Status:      "active",
		StartTime:   now - 200,
		EndTime:     now - 1,
		Source:      "order",
	}).Error)
	require.NoError(t, DB.Create(&UserSubscription{
		UserId:      missingPlan.Id,
		PlanId:      999001,
		AmountTotal: 0,
		Status:      "active",
		StartTime:   now - 10,
		EndTime:     now + 3000,
		Source:      "admin",
	}).Error)

	users := []*User{withMany, expiredOnly, none, missingPlan}
	require.NoError(t, FillUsersActiveSubscriptions(users))

	require.Len(t, withMany.ActiveSubscriptions, 2)
	assert.Equal(t, "Pro", withMany.ActiveSubscriptions[0].Title)
	assert.Equal(t, 9.99, withMany.ActiveSubscriptions[0].PriceAmount)
	assert.Equal(t, "日卡", withMany.ActiveSubscriptions[1].Title)
	assert.Equal(t, 0.0, withMany.ActiveSubscriptions[1].PriceAmount)
	for _, label := range withMany.ActiveSubscriptions {
		assert.NotEqual(t, "日卡测试", label.Title)
	}

	assert.Empty(t, expiredOnly.ActiveSubscriptions)
	assert.Empty(t, none.ActiveSubscriptions)
	assert.Empty(t, missingPlan.ActiveSubscriptions)
}

func TestGetAllUsersAndSearchUsersAttachActiveSubscriptionLabels(t *testing.T) {
	truncateTables(t)
	now := time.Now().Unix()

	alice := &User{
		Username: "label-alice",
		Password: "password123",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		Group:    "default",
		AffCode:  "lblalice",
	}
	bob := &User{
		Username: "label-bob",
		Password: "password123",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		Group:    "default",
		AffCode:  "lblbob",
	}
	require.NoError(t, DB.Create(alice).Error)
	require.NoError(t, DB.Create(bob).Error)

	plan := &SubscriptionPlan{
		Title:         "Starter",
		PriceAmount:   1.5,
		DurationUnit:  SubscriptionDurationDay,
		DurationValue: 1,
		Enabled:       true,
	}
	require.NoError(t, DB.Create(plan).Error)
	require.NoError(t, DB.Create(&UserSubscription{
		UserId:      alice.Id,
		PlanId:      plan.Id,
		AmountTotal: 10,
		Status:      "active",
		StartTime:   now - 5,
		EndTime:     now + 3600,
		Source:      "order",
	}).Error)

	listed, total, err := GetAllUsers(&common.PageInfo{Page: 1, PageSize: 50}, NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.Equal(t, int64(2), total)

	byUsername := map[string]*User{}
	for _, user := range listed {
		byUsername[user.Username] = user
	}
	require.Contains(t, byUsername, "label-alice")
	require.Contains(t, byUsername, "label-bob")
	require.Len(t, byUsername["label-alice"].ActiveSubscriptions, 1)
	assert.Equal(t, "Starter", byUsername["label-alice"].ActiveSubscriptions[0].Title)
	assert.Equal(t, 1.5, byUsername["label-alice"].ActiveSubscriptions[0].PriceAmount)
	assert.Empty(t, byUsername["label-bob"].ActiveSubscriptions)

	searched, searchTotal, err := SearchUsers("label-alice", "", nil, nil, 0, 20, NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.Equal(t, int64(1), searchTotal)
	require.Len(t, searched, 1)
	require.Len(t, searched[0].ActiveSubscriptions, 1)
	assert.Equal(t, "Starter", searched[0].ActiveSubscriptions[0].Title)
}

func TestFillUsersActiveSubscriptionsIncludesPausedWithFlag(t *testing.T) {
	truncateTables(t)
	now := common.GetTimestamp()
	user := &User{Username: "label-paused", Password: "password123", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", AffCode: "lblpaused"}
	require.NoError(t, DB.Create(user).Error)
	plan := &SubscriptionPlan{Title: "Pro", DurationUnit: SubscriptionDurationMonth, DurationValue: 1, Enabled: true}
	require.NoError(t, DB.Create(plan).Error)
	// end_time 已过，但订阅处于暂停状态，仍应显示并带暂停标记。
	require.NoError(t, DB.Create(&UserSubscription{UserId: user.Id, PlanId: plan.Id, Status: SubscriptionStatusPaused, StartTime: now - 5000, EndTime: now - 1000, PausedAt: now - 2000}).Error)

	require.NoError(t, FillUsersActiveSubscriptions([]*User{user}))
	require.Len(t, user.ActiveSubscriptions, 1)
	assert.Equal(t, "Pro", user.ActiveSubscriptions[0].Title)
	assert.True(t, user.ActiveSubscriptions[0].Paused)
}
