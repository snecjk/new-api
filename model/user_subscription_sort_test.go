package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createSortTestUser(t *testing.T, username, aff string) *User {
	t.Helper()
	user := &User{
		Username: username,
		Password: "password123",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		Group:    "default",
		AffCode:  aff,
	}
	require.NoError(t, DB.Create(user).Error)
	return user
}

func createSortTestPlan(t *testing.T, title string, price float64) *SubscriptionPlan {
	t.Helper()
	plan := &SubscriptionPlan{
		Title:         title,
		PriceAmount:   price,
		DurationUnit:  SubscriptionDurationDay,
		DurationValue: 1,
		Enabled:       true,
	}
	require.NoError(t, DB.Create(plan).Error)
	return plan
}

func createSortTestSub(t *testing.T, userID, planID int, endTime int64) {
	t.Helper()
	now := time.Now().Unix()
	require.NoError(t, DB.Create(&UserSubscription{
		UserId:      userID,
		PlanId:      planID,
		AmountTotal: 100,
		Status:      "active",
		StartTime:   now - 10,
		EndTime:     endTime,
		Source:      "admin",
	}).Error)
}

func TestNewUserSortOptionsAcceptsSubscription(t *testing.T) {
	opts := NewUserSortOptions("subscription", "asc")
	assert.Equal(t, "subscription", opts.SortBy)
	assert.Equal(t, "asc", opts.SortOrder)

	opts = NewUserSortOptions("subscription", "DESC")
	assert.Equal(t, "subscription", opts.SortBy)
	assert.Equal(t, "desc", opts.SortOrder)

	opts = NewUserSortOptions("not-a-column", "asc")
	assert.Equal(t, "id", opts.SortBy)
	assert.Equal(t, "desc", opts.SortOrder)
}

func TestGetAllUsersSubscriptionSortByPresence(t *testing.T) {
	truncateTables(t)
	now := time.Now().Unix()

	noneA := createSortTestUser(t, "sort-none-a", "sortnonea")
	withA := createSortTestUser(t, "sort-with-a", "sortwitha")
	noneB := createSortTestUser(t, "sort-none-b", "sortnoneb")
	withB := createSortTestUser(t, "sort-with-b", "sortwithb")
	disabledOnly := createSortTestUser(t, "sort-disabled", "sortdis")

	plan := createSortTestPlan(t, "Plan", 10)
	disabledPlan := &SubscriptionPlan{
		Title:         "DisabledPlan",
		PriceAmount:   40,
		DurationUnit:  SubscriptionDurationDay,
		DurationValue: 1,
		Enabled:       false,
	}
	require.NoError(t, DB.Create(disabledPlan).Error)
	require.NoError(t, DB.Model(disabledPlan).Update("enabled", false).Error)
	createSortTestSub(t, withA.Id, plan.Id, now+1000)
	createSortTestSub(t, withB.Id, plan.Id, now+2000)
	createSortTestSub(t, disabledOnly.Id, disabledPlan.Id, now+3000)

	descUsers, total, err := GetAllUsers(
		&common.PageInfo{Page: 1, PageSize: 50},
		NewUserSortOptions("subscription", "desc"),
	)
	require.NoError(t, err)
	assert.Equal(t, int64(5), total)
	require.Len(t, descUsers, 5)
	// has_active DESC, then id DESC — disabled-plan-only counts as no subscription
	assert.Equal(t, []int{withB.Id, withA.Id, disabledOnly.Id, noneB.Id, noneA.Id}, collectUserIDs(descUsers))
	assert.Empty(t, descUsers[2].ActiveSubscriptions)

	ascUsers, _, err := GetAllUsers(
		&common.PageInfo{Page: 1, PageSize: 50},
		NewUserSortOptions("subscription", "asc"),
	)
	require.NoError(t, err)
	require.Len(t, ascUsers, 5)
	// has_active ASC, then id ASC
	assert.Equal(t, []int{noneA.Id, noneB.Id, disabledOnly.Id, withA.Id, withB.Id}, collectUserIDs(ascUsers))
}

func TestSearchUsersSubscriptionSortAndPagination(t *testing.T) {
	truncateTables(t)
	now := time.Now().Unix()

	none := createSortTestUser(t, "subsort-none", "ssnone")
	cheap := createSortTestUser(t, "subsort-cheap", "sscheap")
	pricey := createSortTestUser(t, "subsort-pricey", "sspricey")
	_ = createSortTestUser(t, "other-user", "ssother")

	cheapPlan := createSortTestPlan(t, "Cheap", 2)
	priceyPlan := createSortTestPlan(t, "Pricey", 20)
	createSortTestSub(t, cheap.Id, cheapPlan.Id, now+1000)
	createSortTestSub(t, pricey.Id, priceyPlan.Id, now+1000)

	pageOne, total, err := SearchUsers(
		"subsort",
		"",
		nil,
		nil,
		0,
		2,
		NewUserSortOptions("subscription", "desc"),
	)
	require.NoError(t, err)
	assert.Equal(t, int64(3), total)
	require.Len(t, pageOne, 2)
	// has_active DESC, id DESC → pricey then cheap
	assert.Equal(t, []int{pricey.Id, cheap.Id}, collectUserIDs(pageOne))
	require.NotEmpty(t, pageOne[0].ActiveSubscriptions)

	pageTwo, _, err := SearchUsers(
		"subsort",
		"",
		nil,
		nil,
		2,
		2,
		NewUserSortOptions("subscription", "desc"),
	)
	require.NoError(t, err)
	require.Len(t, pageTwo, 1)
	assert.Equal(t, none.Id, pageTwo[0].Id)
	assert.Empty(t, pageTwo[0].ActiveSubscriptions)
}

func TestSubscriptionSortPicksRepresentativeMatchingLabels(t *testing.T) {
	truncateTables(t)
	now := time.Now().Unix()

	user := createSortTestUser(t, "sort-rep", "sortrep")
	cheap := createSortTestPlan(t, "CheapRep", 1)
	expensive := createSortTestPlan(t, "ExpensiveRep", 99)
	// Earlier-expiring expensive should NOT be representative; later cheap should win end_time,
	// but if expensive ends later it is representative for both labels and sort.
	createSortTestSub(t, user.Id, cheap.Id, now+500)
	createSortTestSub(t, user.Id, expensive.Id, now+5000)

	users, _, err := GetAllUsers(
		&common.PageInfo{Page: 1, PageSize: 10},
		NewUserSortOptions("subscription", "desc"),
	)
	require.NoError(t, err)
	require.NotEmpty(t, users)
	var found *User
	for _, item := range users {
		if item.Id == user.Id {
			found = item
			break
		}
	}
	require.NotNil(t, found)
	require.NotEmpty(t, found.ActiveSubscriptions)
	assert.Equal(t, "ExpensiveRep", found.ActiveSubscriptions[0].Title)
	assert.Equal(t, 99.0, found.ActiveSubscriptions[0].PriceAmount)
}
