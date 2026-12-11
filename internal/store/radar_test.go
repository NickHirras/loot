package store

import (
	"testing"
	"time"
)

func TestRadarSignals(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		counts map[int]int
		want   string
	}{
		{"missing day", map[int]int{0: 50, 8: 31, 14: 30}, "pending"},
		{"small sample", map[int]int{0: 9, 7: 1, 14: 0}, "steady"},
		{"acceleration", map[int]int{0: 30, 7: 12, 14: 0}, "accelerating"},
		{"slowing", map[int]int{0: 12, 7: 11, 14: 0}, "slowing"},
		{"possible reset", map[int]int{0: 50, 1: 12, 7: 20, 14: 15}, "reset"},
		{"stale", map[int]int{2: 77, 9: 19, 16: 10}, "pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := RadarTarget{Metric: "ratings"}
			for i := 16; i >= 0; i-- {
				if n, ok := tc.counts[i]; ok {
					item.History = append(item.History, RadarPoint{Day: now.AddDate(0, 0, -i).Format(time.DateOnly), Value: &n})
				}
			}
			item.assessRadar(now)
			if item.Signal != tc.want {
				t.Fatalf("got %s; want %s", item.Signal, tc.want)
			}
		})
	}
}
