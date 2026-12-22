package operation_setting

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGetAffTopupCommissionRate_RejectsOutOfRangeValues(t *testing.T) {
	tests := []struct {
		name  string
		value float64
		want  float64
	}{
		{name: "default is zero", value: 0, want: 0},
		{name: "ten percent", value: 0.1, want: 0.1},
		{name: "full amount", value: 1, want: 1},
		{name: "negative", value: -0.1, want: 0},
		{name: "above one", value: 1.5, want: 0},
		{name: "not a number", value: math.NaN(), want: 0},
	}

	previous := paymentSetting.AffTopupCommissionRate
	t.Cleanup(func() {
		paymentSetting.AffTopupCommissionRate = previous
	})

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			paymentSetting.AffTopupCommissionRate = tc.value
			assert.Equal(t, tc.want, GetAffTopupCommissionRate())
		})
	}
}
