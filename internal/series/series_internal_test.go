package series

import (
	"testing"
	"time"
)

func TestRawRTTsReleasedAfterLastDecision(t *testing.T) {
	s := New(time.Second)
	t0 := time.Now()
	hasRaw := func(step string, minute int64, want bool) {
		t.Helper()
		buckets := map[string]*bucket{"minute": s.minutes.items[minute], "hour": s.hours.items[HourOf(minute)]}
		for kind, bk := range buckets {
			if bk == nil || (bk.raw != nil) != want {
				t.Fatalf("%s: %s bucket of minute %d: has raw RTTs != %v", step, kind, minute, want)
			}
		}
	}
	s.Send(0, t0, 0)
	s.Reply(0, t0.Add(time.Millisecond))
	s.Send(1, t0, 0)
	s.Send(2, t0, 60)
	hasRaw("older bucket with a pending sample", 0, true)
	s.Reply(1, t0.Add(time.Millisecond))
	hasRaw("older bucket after its last decision", 0, false)
	s.Reply(2, t0.Add(time.Millisecond))
	hasRaw("newest bucket", 60, true)
	s.Send(3, t0, 120)
	hasRaw("bucket with no pending sample when a newer bucket starts", 60, false)
}
