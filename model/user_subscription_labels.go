package model

import (
	"fmt"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UserActiveSubscriptionLabel is a list-row summary of an active or paused user subscription.
type UserActiveSubscriptionLabel struct {
	SubscriptionId int     `json:"subscription_id"`
	PlanId         int     `json:"plan_id"`
	Title          string  `json:"title"`
	PriceAmount    float64 `json:"price_amount"`
	EndTime        int64   `json:"end_time,omitempty"`
	Paused         bool    `json:"paused,omitempty"`
}

type userActiveSubscriptionLabelRow struct {
	UserId         int
	SubscriptionId int
	PlanId         int
	Title          string
	PriceAmount    float64
	EndTime        int64
	Status         string
}

// FillUsersActiveSubscriptions attaches active subscription labels to the given users
// in one batch query (JOIN subscription_plans). Safe for empty or nil slices.
func FillUsersActiveSubscriptions(users []*User) error {
	if len(users) == 0 {
		return nil
	}

	ids := make([]int, 0, len(users))
	byID := make(map[int]*User, len(users))
	for _, user := range users {
		if user == nil || user.Id <= 0 {
			continue
		}
		ids = append(ids, user.Id)
		byID[user.Id] = user
		user.ActiveSubscriptions = nil
	}
	if len(ids) == 0 {
		return nil
	}

	// Use process time (same as GetAllActiveUserSubscriptions / admin dialog),
	// not GetDBTimestamp(): list labels should hide subscriptions the admin UI
	// already treats as expired when DB clock lags the app.
	now := common.GetTimestamp()

	var rows []userActiveSubscriptionLabelRow
	err := DB.Table("user_subscriptions").
		Select(
			"user_subscriptions.user_id as user_id, "+
				"user_subscriptions.id as subscription_id, "+
				"user_subscriptions.plan_id as plan_id, "+
				"COALESCE(subscription_plans.title, '') as title, "+
				"COALESCE(subscription_plans.price_amount, 0) as price_amount, "+
				"user_subscriptions.end_time as end_time, "+
				"user_subscriptions.status as status",
		).
		Joins("JOIN subscription_plans ON subscription_plans.id = user_subscriptions.plan_id").
		Where(
			// 已暂停的订阅不会过期，所以不按 end_time 过滤。
			"user_subscriptions.user_id IN ? AND user_subscriptions.status IN ? AND subscription_plans.enabled = ? AND (user_subscriptions.status = ? OR user_subscriptions.end_time > ?)",
			ids,
			[]string{SubscriptionStatusActive, SubscriptionStatusPaused},
			true,
			SubscriptionStatusPaused,
			now,
		).
		Order("user_subscriptions.end_time desc, user_subscriptions.id desc").
		Scan(&rows).Error
	if err != nil {
		return err
	}

	grouped := make(map[int][]UserActiveSubscriptionLabel, len(byID))
	for _, row := range rows {
		title := row.Title
		if title == "" {
			title = fmt.Sprintf("#%d", row.PlanId)
		}
		grouped[row.UserId] = append(grouped[row.UserId], UserActiveSubscriptionLabel{
			SubscriptionId: row.SubscriptionId,
			PlanId:         row.PlanId,
			Title:          title,
			PriceAmount:    row.PriceAmount,
			EndTime:        row.EndTime,
			Paused:         row.Status == SubscriptionStatusPaused,
		})
	}
	for userID, labels := range grouped {
		if user, ok := byID[userID]; ok {
			user.ActiveSubscriptions = labels
		}
	}
	return nil
}

// applyUserSubscriptionSort orders users by whether they have an active
// subscription, then by id for a stable order.
func applyUserSubscriptionSort(query *gorm.DB, ascending bool) *gorm.DB {
	dir := "DESC"
	idDesc := true
	if ascending {
		dir = "ASC"
		idDesc = false
	}
	// Use process time, not GetDBTimestamp(): Apply often runs inside an open
	// SQLite write transaction, and a side query on DB can deadlock.
	now := common.GetTimestamp()
	hasActive := fmt.Sprintf(
		`(SELECT CASE WHEN EXISTS (
			SELECT 1 FROM user_subscriptions us
			JOIN subscription_plans sp ON sp.id = us.plan_id
			WHERE us.user_id = users.id AND us.status = 'active' AND us.end_time > %d AND sp.enabled = %s
		) THEN 1 ELSE 0 END)`,
		now,
		commonTrueVal,
	)
	return query.
		Order(fmt.Sprintf("%s %s", hasActive, dir)).
		Order(clause.OrderByColumn{
			Column: clause.Column{Name: "id"},
			Desc:   idDesc,
		})
}
