package backup

import (
	"errors"
	"testing"
	"time"
)

func TestCashflowFileValidatesWealthGoals(t *testing.T) {
	jan := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	midJan := time.Date(2025, time.January, 15, 0, 0, 0, 0, time.UTC)
	feb := time.Date(2025, time.February, 1, 0, 0, 0, 0, time.UTC)
	dec := time.Date(2024, time.December, 1, 0, 0, 0, 0, time.UTC)
	janAhead := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.FixedZone("CEST", 2*3600))

	cases := []struct {
		name  string
		goals []WealthGoal
		ok    bool
	}{
		{"a file from before goals travelled", nil, true},
		{"goals in different months", []WealthGoal{{jan, 0}, {feb, 100}}, true},
		{"a share above 100", []WealthGoal{{jan, 101}}, false},
		{"a negative share", []WealthGoal{{jan, -1}}, false},
		{"two goals in one month", []WealthGoal{{jan, 10}, {midJan, 20}}, false},
		{"an offset that is the month before in UTC", []WealthGoal{{dec, 10}, {janAhead, 20}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := (&CashflowFile{WealthGoals: tc.goals}).validate()
			if tc.ok && err != nil {
				t.Fatalf("validate: %v", err)
			}
			if !tc.ok && !errors.Is(err, ErrInvalidFile) {
				t.Fatalf("validate: err = %v, want ErrInvalidFile", err)
			}
		})
	}
}

func TestWealthGoalMonthIgnoresTheOffset(t *testing.T) {
	g := WealthGoal{EffectiveFrom: time.Date(2025, time.January, 1, 0, 0, 0, 0, time.FixedZone("CEST", 2*3600))}
	if want := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC); !g.month().Equal(want) {
		t.Fatalf("month = %s, want %s", g.month(), want)
	}
}
