package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedPauseFixture(t *testing.T) (*SubscriptionPlan, *SubscriptionPlan, *User) {
	t.Helper()
	truncateTables(t)
	t.Cleanup(func() { _ = getSubscriptionPlanCache().Purge() })
	plan := &SubscriptionPlan{Title: "Pro", DurationUnit: SubscriptionDurationMonth, DurationValue: 1, TotalAmount: 1000, QuotaResetPeriod: SubscriptionResetDaily}
	otherPlan := &SubscriptionPlan{Title: "Basic", DurationUnit: SubscriptionDurationMonth, DurationValue: 1, TotalAmount: 100}
	user := &User{Username: "pause-user", Group: "default"}
	require.NoError(t, DB.Create(plan).Error)
	require.NoError(t, DB.Create(otherPlan).Error)
	require.NoError(t, DB.Create(user).Error)
	return plan, otherPlan, user
}

func TestAdminPauseAndResumeUserSubscriptionShiftsTimesAndRestoresGroup(t *testing.T) {
	plan, _, user := seedPauseFixture(t)
	now := GetDBTimestamp()
	sub := &UserSubscription{
		UserId: user.Id, PlanId: plan.Id, Status: "active",
		StartTime: now - 3600, EndTime: now + 30*24*3600,
		LastResetTime: now - 3600, NextResetTime: now + 120,
		UpgradeGroup: "vip", PrevUserGroup: "default",
	}
	require.NoError(t, DB.Create(sub).Error)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", user.Id).Update("group", "default").Error)

	_, pauseErr := AdminPauseUserSubscription(sub.Id)
	require.NoError(t, pauseErr)
	paused := getSubscriptionResetSub(t, sub.Id)
	assert.Equal(t, SubscriptionStatusPaused, paused.Status)
	assert.GreaterOrEqual(t, paused.PausedAt, now)
	require.NoError(t, DB.Exec("UPDATE user_subscriptions SET paused_at = ? WHERE id = ?", now-3*24*3600, sub.Id).Error)

	// Pausing again keeps the original pause time.
	_, pauseErr = AdminPauseUserSubscription(sub.Id)
	require.NoError(t, pauseErr)
	assert.EqualValues(t, now-3*24*3600, getSubscriptionResetSub(t, sub.Id).PausedAt)

	msg, _, err := AdminResumeUserSubscription(sub.Id)
	require.NoError(t, err)
	assert.Equal(t, "用户分组将升级到 vip", msg)
	resumed := getSubscriptionResetSub(t, sub.Id)
	assert.Equal(t, SubscriptionStatusActive, resumed.Status)
	assert.Zero(t, resumed.PausedAt)
	assert.Equal(t, sub.EndTime+3*24*3600, resumed.EndTime)
	assert.Equal(t, sub.NextResetTime+3*24*3600, resumed.NextResetTime)
	assert.Equal(t, sub.LastResetTime+3*24*3600, resumed.LastResetTime)
	var group string
	require.NoError(t, DB.Model(&User{}).Where("id = ?", user.Id).Select(commonGroupCol).Find(&group).Error)
	assert.Equal(t, "vip", group)
	assert.Equal(t, "default", resumed.PrevUserGroup)

	// Resuming an unpaused subscription is a no-op.
	_, _, err = AdminResumeUserSubscription(sub.Id)
	require.NoError(t, err)
	assert.Equal(t, resumed.EndTime, getSubscriptionResetSub(t, sub.Id).EndTime)
}

func TestAdminPauseUserSubscriptionRejectsNonActive(t *testing.T) {
	plan, _, user := seedPauseFixture(t)
	now := GetDBTimestamp()
	sub := &UserSubscription{UserId: user.Id, PlanId: plan.Id, Status: "active", StartTime: now - 10, EndTime: now - 1}
	require.NoError(t, DB.Create(sub).Error)
	_, err := AdminPauseUserSubscription(sub.Id)
	assert.EqualError(t, err, "订阅已失效，无法暂停")
}

func TestAdminSetPlanSubscriptionsPausedAffectsOnlyActiveSubscriptionsOfPlan(t *testing.T) {
	plan, otherPlan, user := seedPauseFixture(t)
	now := GetDBTimestamp()
	end := now + 20*24*3600
	active := &UserSubscription{UserId: user.Id, PlanId: plan.Id, Status: "active", StartTime: now - 10, EndTime: end, NextResetTime: now + 600}
	other := &UserSubscription{UserId: user.Id, PlanId: otherPlan.Id, Status: "active", StartTime: now - 10, EndTime: end}
	cancelled := &UserSubscription{UserId: user.Id, PlanId: plan.Id, Status: "cancelled", StartTime: now - 10, EndTime: end}
	require.NoError(t, DB.Create(active).Error)
	require.NoError(t, DB.Create(other).Error)
	require.NoError(t, DB.Create(cancelled).Error)

	result, err := AdminSetPlanSubscriptionsPaused(plan.Id, true)
	require.NoError(t, err)
	assert.Equal(t, []int{active.Id}, result.AffectedIds)
	assert.Equal(t, []int{user.Id}, result.UserIds)
	assert.True(t, result.Paused)
	assert.Equal(t, SubscriptionStatusPaused, getSubscriptionResetSub(t, active.Id).Status)
	assert.Equal(t, "active", getSubscriptionResetSub(t, other.Id).Status)
	assert.Equal(t, "cancelled", getSubscriptionResetSub(t, cancelled.Id).Status)

	// Resume shifts times by the real pause duration.
	require.NoError(t, DB.Exec("UPDATE user_subscriptions SET paused_at = ? WHERE id = ?", now-86400, active.Id).Error)
	result, err = AdminSetPlanSubscriptionsPaused(plan.Id, false)
	require.NoError(t, err)
	assert.Equal(t, []int{active.Id}, result.AffectedIds)
	resumed := getSubscriptionResetSub(t, active.Id)
	assert.Equal(t, SubscriptionStatusActive, resumed.Status)
	assert.Greater(t, resumed.EndTime, end)
	assert.Greater(t, resumed.NextResetTime, now+600)
}

func TestExpireDueSubscriptionsKeepsPausedSubscriptions(t *testing.T) {
	_, _, user := seedPauseFixture(t)
	now := GetDBTimestamp()
	sub := &UserSubscription{UserId: user.Id, PlanId: 1, Status: SubscriptionStatusPaused, StartTime: now - 10, EndTime: now - 1, PausedAt: now - 5}
	require.NoError(t, DB.Create(sub).Error)
	_, err := ExpireDueSubscriptions(200)
	require.NoError(t, err)
	assert.Equal(t, SubscriptionStatusPaused, getSubscriptionResetSub(t, sub.Id).Status)
}
