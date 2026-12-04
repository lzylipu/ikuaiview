package collector

import (
	"testing"
	"time"
)

func TestPruneRunsOncePerDayAtThreeAM(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	at := func(day, hour, minute int) time.Time {
		return time.Date(2026, 12, day, hour, minute, 0, 0, loc)
	}
	cases := []struct {
		name string
		now  time.Time
		last time.Time
		want bool
	}{
		{"首次启动立刻补跑", at(4, 23, 0), time.Time{}, true},
		{"凌晨 2 点还没到 3 点，昨天的已经跑过", at(5, 2, 0), at(4, 3, 0), false},
		{"凌晨 2 点，昨天那轮没跑", at(5, 2, 0), at(3, 3, 0), true},
		{"刚过 3 点后应执行", at(5, 3, 1), at(4, 3, 0), true},
		{"3 点这一轮已执行过，不再重复", at(5, 3, 30), at(5, 3, 0), false},
		{"白天不应重复执行", at(5, 15, 0), at(5, 3, 0), false},
		{"第二天 3 点后再执行一次", at(6, 3, 5), at(5, 3, 0), true},
	}
	for _, c := range cases {
		if got := pruneDue(c.now, c.last); got != c.want {
			t.Fatalf("%s: pruneDue(%s, %s) = %v, want %v", c.name, c.now, c.last, got, c.want)
		}
	}
}
