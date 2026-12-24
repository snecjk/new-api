package model

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAdminTopUpRecords(t *testing.T) {
	truncateTables(t)
	for i, provider := range []string{"alipay", "epay", "stripe", "test", "alipay", "alipay"} {
		row := TopUp{TradeNo: []string{"A1", "A2", "A3", "A4", "A5", "A6"}[i], PaymentProvider: provider, Status: "success", Money: 7, Amount: 999, CreateTime: int64(100 + i), CompleteTime: int64(100 + i)}
		if i == 4 {
			row.Status = "pending"
		}
		if i == 5 {
			row.Status = "failed"
		}
		require.NoError(t, DB.Create(&row).Error)
	}
	summary, err := GetTopUpSummary(101, 100, 110)
	require.NoError(t, err)
	require.Equal(t, TopUpSummary{Today: 7, Month: 14, Total: 14, Successful: 3, Pending: 1}, summary)
	rows, total, err := SearchFilteredTopUps("", &common.PageInfo{Page: 1, PageSize: 1}, TopUpFilter{Status: "success", Start: 101, End: 103})
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, rows, 1)
	require.Equal(t, "A3", rows[0].TradeNo)
}
