package model

import "fmt"

// UserActiveSubscriptionLabel is a list-row summary of an active user subscription.
type UserActiveSubscriptionLabel struct {
	SubscriptionId int     `json:"subscription_id"`
	PlanId         int     `json:"plan_id"`
	Title          string  `json:"title"`
	PriceAmount    float64 `json:"price_amount"`
	EndTime        int64   `json:"end_time,omitempty"`
}

type userActiveSubscriptionLabelRow struct {
	UserId         int
	SubscriptionId int
	PlanId         int
	Title          string
	PriceAmount    float64
	EndTime        int64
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

	var rows []userActiveSubscriptionLabelRow
	err := DB.Table("user_subscriptions").
		Select(
			"user_subscriptions.user_id as user_id, "+
				"user_subscriptions.id as subscription_id, "+
				"user_subscriptions.plan_id as plan_id, "+
				"COALESCE(subscription_plans.title, '') as title, "+
				"COALESCE(subscription_plans.price_amount, 0) as price_amount, "+
				"user_subscriptions.end_time as end_time",
		).
		Joins("LEFT JOIN subscription_plans ON subscription_plans.id = user_subscriptions.plan_id").
		Where(
			"user_subscriptions.user_id IN ? AND user_subscriptions.status = ? AND user_subscriptions.end_time > ?",
			ids,
			"active",
			GetDBTimestamp(),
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
		})
	}
	for userID, labels := range grouped {
		if user, ok := byID[userID]; ok {
			user.ActiveSubscriptions = labels
		}
	}
	return nil
}
