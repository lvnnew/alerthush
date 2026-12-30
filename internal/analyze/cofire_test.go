package analyze

import (
	"testing"
	"time"
)

func TestTimelineOverlapSameDayNotHourHistogram(t *testing.T) {
	day1 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	a := []Episode{{Start: day1, End: day1.Add(time.Hour)}}
	b := []Episode{{Start: day2, End: day2.Add(time.Hour)}}
	// Same hour-of-day, different days → histogram Jaccard would be high; timeline must be ~0.
	ov, co := timelineOverlapRatio(a, b)
	if ov > 0.01 || co != 0 {
		t.Fatalf("overlap=%v co=%d", ov, co)
	}
	// True overlap
	b2 := []Episode{{Start: day1.Add(30 * time.Minute), End: day1.Add(90 * time.Minute)}}
	ov2, co2 := timelineOverlapRatio(a, b2)
	if co2 < 1 || ov2 < 0.2 {
		t.Fatalf("expected real overlap ov=%v co=%d", ov2, co2)
	}
}
