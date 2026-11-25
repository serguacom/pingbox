package series_test

import (
	"testing"
	"time"

	"pingbox/internal/series"
)

const timeout = time.Second

var t0 = time.Now()

func ms(n int) time.Duration { return time.Duration(n) * time.Millisecond }

// sendReply sends sample n at send time and replies after rtt.
func sendReply(s *series.Series, n int64, minute int64, send time.Time, rtt time.Duration) {
	s.Send(n, send, minute)
	s.Reply(n, send.Add(rtt))
}

func TestQuantilesNearestRank(t *testing.T) {
	tests := []struct {
		name string
		rtts []int
		want [5]int // min Q1 median Q3 max
	}{
		{"one value", []int{7}, [5]int{7, 7, 7, 7, 7}},
		{"two values", []int{20, 10}, [5]int{10, 10, 10, 20, 20}},
		{"four values", []int{40, 10, 30, 20}, [5]int{10, 10, 20, 30, 40}},
		{"five values", []int{50, 10, 40, 20, 30}, [5]int{10, 20, 30, 40, 50}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := series.New(timeout)
			for i, r := range tc.rtts {
				sendReply(s, int64(i), 5, t0, ms(r))
			}
			b, ok := s.Box(5)
			if !ok || b.Ok == 0 {
				t.Fatalf("box missing: %+v", b)
			}
			got := [5]time.Duration{b.Min, b.Q1, b.Median, b.Q3, b.Max}
			for i := range got {
				if got[i] != ms(tc.want[i]) {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
			if b.Ok != len(tc.rtts) || b.Lost != 0 {
				t.Fatalf("counts: %+v", b)
			}
		})
	}
}

func TestLateReplyUpdatesSendMinuteBox(t *testing.T) {
	s := series.New(timeout)
	sendReply(s, 0, 10, t0, ms(10))
	s.Send(1, t0, 10)
	s.Send(2, t0, 11)
	s.Reply(1, t0.Add(ms(30)))

	b, _ := s.Box(10)
	if b.Ok != 2 || b.Min != ms(10) || b.Max != ms(30) {
		t.Fatalf("minute 10 box: %+v", b)
	}
	if _, ok := s.Box(11); ok {
		t.Fatal("minute 11 has no decided sample and must have no box")
	}
	s.Reply(2, t0.Add(ms(5)))
	if b, _ := s.Box(10); b.Ok != 2 {
		t.Fatalf("minute 10 changed by a reply of minute 11: %+v", b)
	}
	if b, _ := s.Box(11); b.Ok != 1 || b.Median != ms(5) {
		t.Fatalf("minute 11 box: %+v", b)
	}
}

func TestLateReplyKeepsRTTsOfOlderMinuteWithPendingSample(t *testing.T) {
	s := series.New(timeout)
	s.Send(0, t0, 10)
	sendReply(s, 1, 10, t0, ms(10))
	s.Send(2, t0, 11) // minute 10 is no longer the newest and has a pending sample
	s.Reply(0, t0.Add(ms(50)))
	b, _ := s.Box(10)
	if b.Ok != 2 || b.Min != ms(10) || b.Max != ms(50) {
		t.Fatalf("box: %+v", b)
	}
}

func TestExpireAtTimeout(t *testing.T) {
	s := series.New(timeout)
	s.Send(0, t0, 1)
	s.Expire(t0.Add(timeout - time.Nanosecond))
	if got, _ := s.Sample(0); got.State != series.Pending {
		t.Fatalf("state before timeout: %v", got.State)
	}
	s.Expire(t0.Add(timeout))
	if got, _ := s.Sample(0); got.State != series.Lost {
		t.Fatalf("state at timeout: %v", got.State)
	}
	if b, _ := s.Box(1); b.Lost != 1 || b.Ok != 0 {
		t.Fatalf("box: %+v", b)
	}
}

func TestReplyWithRTTAtTimeoutIsIgnoredBeforeExpire(t *testing.T) {
	s := series.New(timeout)
	s.Send(0, t0, 1)
	s.Reply(0, t0.Add(timeout))
	if got, _ := s.Sample(0); got.State != series.Pending {
		t.Fatalf("state: %v", got.State)
	}
	s.Expire(t0.Add(timeout))
	if got, _ := s.Sample(0); got.State != series.Lost {
		t.Fatalf("state: %v", got.State)
	}
}

func TestReplyAfterLossIsIgnored(t *testing.T) {
	s := series.New(timeout)
	s.Send(0, t0, 1)
	s.Expire(t0.Add(timeout))
	s.Reply(0, t0.Add(ms(10)))
	if got, _ := s.Sample(0); got.State != series.Lost {
		t.Fatalf("state: %v", got.State)
	}
	if ss := s.Session(); ss.Ok != 0 || ss.Lost != 1 {
		t.Fatalf("session: %+v", ss)
	}
}

func TestSecondReplyIsIgnored(t *testing.T) {
	s := series.New(timeout)
	sendReply(s, 0, 1, t0, ms(10))
	s.Reply(0, t0.Add(ms(20)))
	got, _ := s.Sample(0)
	if got.RTT != ms(10) {
		t.Fatalf("rtt: %v", got.RTT)
	}
	if ss := s.Session(); ss.Ok != 1 {
		t.Fatalf("session: %+v", ss)
	}
}

func TestReplyForSampleOutOfRingIsIgnored(t *testing.T) {
	s := series.New(timeout)
	s.Send(0, t0, 1)
	s.Send(4096, t0, 1) // takes the ring slot of sample 0
	s.Reply(0, t0.Add(ms(10)))
	if _, ok := s.Sample(0); ok {
		t.Fatal("sample 0 must have left the ring")
	}
	if got, _ := s.Sample(4096); got.State != series.Pending {
		t.Fatalf("sample 4096 state: %v", got.State)
	}
	if ss := s.Session(); ss.Ok != 0 {
		t.Fatalf("session: %+v", ss)
	}
	lastBefore, hadLast := s.Last()
	s.Reply(99999, t0.Add(ms(10)))
	s.Reply(-1, t0.Add(ms(10)))
	if ss := s.Session(); ss != (series.Session{}) {
		t.Fatalf("session after replies for unknown samples: %+v", ss)
	}
	if last, ok := s.Last(); last != lastBefore || ok != hadLast {
		t.Fatalf("last after replies for unknown samples: %+v, %v", last, ok)
	}
}

func TestSendFailureIsLostAndLast(t *testing.T) {
	s := series.New(timeout)
	s.SendFailure(0, t0, 3, "no route to host")
	got, ok := s.Sample(0)
	if !ok || got.State != series.Lost || !got.SendTime.Equal(t0) {
		t.Fatalf("sample: %+v", got)
	}
	last, ok := s.Last()
	if !ok || last.Kind != series.LastSendFailure || last.Err != "no route to host" {
		t.Fatalf("last: %+v", last)
	}
	if b, _ := s.Box(3); b.Lost != 1 {
		t.Fatalf("box: %+v", b)
	}
}

func TestLastIsDecidedSampleWithHighestIndex(t *testing.T) {
	s := series.New(timeout)
	if _, ok := s.Last(); ok {
		t.Fatal("no last expected")
	}
	s.Send(0, t0, 1)
	s.Send(1, t0, 1)
	s.Send(2, t0, 1)
	s.Reply(1, t0.Add(ms(10)))
	if l, _ := s.Last(); l.Kind != series.LastRTT || l.RTT != ms(10) {
		t.Fatalf("last: %+v", l)
	}
	s.Reply(0, t0.Add(ms(20)))
	if l, _ := s.Last(); l.RTT != ms(10) {
		t.Fatalf("older decision changed last: %+v", l)
	}
	s.Expire(t0.Add(timeout))
	if l, _ := s.Last(); l.Kind != series.LastLost {
		t.Fatalf("last: %+v", l)
	}
}

func TestSessionValues(t *testing.T) {
	s := series.New(timeout)
	if ss := s.Session(); ss != (series.Session{}) {
		t.Fatalf("empty session: %+v", ss)
	}
	sendReply(s, 0, 1, t0, ms(10))
	sendReply(s, 1, 1, t0, ms(40))
	sendReply(s, 2, 1, t0, ms(20))
	s.Send(3, t0, 1)
	s.Expire(t0.Add(timeout))
	want := series.Session{Ok: 3, Lost: 1, Min: ms(10), Avg: ms(70) / 3, Max: ms(40)}
	if ss := s.Session(); ss != want {
		t.Fatalf("got %+v, want %+v", ss, want)
	}
}

func TestBoxesOlderThan2048MinutesAreDropped(t *testing.T) {
	s := series.New(timeout)
	sendReply(s, 0, 100, t0, ms(10))
	sendReply(s, 1, 2147, t0, ms(10))
	if _, ok := s.Box(100); !ok {
		t.Fatal("minute 100 must stay while newest is 2147")
	}
	sendReply(s, 2, 2148, t0, ms(10))
	if _, ok := s.Box(100); ok {
		t.Fatal("minute 100 must be dropped when newest is 2148")
	}
	if _, ok := s.Box(2147); !ok {
		t.Fatal("minute 2147 must stay")
	}
}

func TestDecisionAfterMinuteLeftRangeChangesNoBox(t *testing.T) {
	s := series.New(timeout)
	s.Send(0, t0, 100)
	sendReply(s, 1, 3000, t0, ms(10))
	s.Reply(0, t0.Add(ms(10)))
	if _, ok := s.Box(100); ok {
		t.Fatal("box of a dropped minute must not return")
	}
	if got, _ := s.Sample(0); got.State != series.Ok {
		t.Fatalf("state: %v", got.State)
	}
	if ss := s.Session(); ss.Ok != 2 {
		t.Fatalf("session: %+v", ss)
	}
	s.Send(2, t0, 100)
	s.Expire(t0.Add(timeout))
	if _, ok := s.Box(100); ok {
		t.Fatal("box of a dropped minute must not return")
	}
}

func TestMinuteWithOnlyLossesHasCountsWithoutValues(t *testing.T) {
	s := series.New(timeout)
	s.SendFailure(0, t0, 1, "x")
	b, ok := s.Box(1)
	if !ok || b.Lost != 1 || b.Ok != 0 {
		t.Fatalf("box: %+v", b)
	}
}

func TestHourBoxQuantilesAcrossMinutes(t *testing.T) {
	s := series.New(timeout)
	for i, r := range []int{1, 2, 100} {
		sendReply(s, int64(i), 60, t0, ms(r))
	}
	for i, r := range []int{3, 4, 5} {
		sendReply(s, int64(3+i), 61, t0, ms(r))
	}
	b, ok := s.HourBox(1)
	if !ok {
		t.Fatal("hour 1 box missing")
	}
	got := [5]time.Duration{b.Min, b.Q1, b.Median, b.Q3, b.Max}
	want := [5]time.Duration{ms(1), ms(2), ms(3), ms(5), ms(100)}
	if got != want || b.Ok != 6 || b.Lost != 0 {
		t.Fatalf("got %v %+v, want %v", got, b, want)
	}
}

func TestLateReplyUpdatesSendHourBox(t *testing.T) {
	s := series.New(timeout)
	sendReply(s, 0, 59, t0, ms(10))
	s.Send(1, t0, 59)
	s.Send(2, t0, 60)
	s.Reply(1, t0.Add(ms(30)))

	b, _ := s.HourBox(0)
	if b.Ok != 2 || b.Min != ms(10) || b.Max != ms(30) {
		t.Fatalf("hour 0 box: %+v", b)
	}
	if _, ok := s.HourBox(1); ok {
		t.Fatal("hour 1 has no decided sample and must have no box")
	}
}

func TestHourBoxesOlderThan512HoursAreDropped(t *testing.T) {
	s := series.New(timeout)
	sendReply(s, 0, 10*60, t0, ms(10))
	sendReply(s, 1, 521*60, t0, ms(10))
	if _, ok := s.HourBox(10); !ok {
		t.Fatal("hour 10 must stay while newest is 521")
	}
	sendReply(s, 2, 522*60, t0, ms(10))
	if _, ok := s.HourBox(10); ok {
		t.Fatal("hour 10 must be dropped when newest is 522")
	}
	if _, ok := s.HourBox(521); !ok {
		t.Fatal("hour 521 must stay")
	}
}

func TestDecisionAfterHourLeftRangeChangesNoHourBox(t *testing.T) {
	s := series.New(timeout)
	s.Send(0, t0, 100)
	sendReply(s, 1, 600*60, t0, ms(10))
	s.Reply(0, t0.Add(ms(10)))
	if _, ok := s.HourBox(1); ok {
		t.Fatal("box of a dropped hour must not return")
	}
	s.Send(2, t0, 100)
	s.Expire(t0.Add(timeout))
	if _, ok := s.HourBox(1); ok {
		t.Fatal("box of a dropped hour must not return")
	}
	if b, ok := s.HourBox(600); !ok || b.Ok != 1 || b.Lost != 0 {
		t.Fatalf("hour 600 box: %+v, %v", b, ok)
	}
}

func TestDecisionAfterMinuteLeftRangeChangesHourBox(t *testing.T) {
	s := series.New(timeout)
	s.Send(0, t0, 100)
	sendReply(s, 1, 3000, t0, ms(10))
	s.Reply(0, t0.Add(ms(20)))
	b, ok := s.HourBox(1)
	if !ok || b.Ok != 1 || b.Max != ms(20) {
		t.Fatalf("hour 1 box: %+v, %v", b, ok)
	}
	s.Send(2, t0, 100)
	s.Expire(t0.Add(timeout))
	if b, _ := s.HourBox(1); b.Ok != 1 || b.Lost != 1 {
		t.Fatalf("hour 1 box: %+v", b)
	}
	if _, ok := s.Box(100); ok {
		t.Fatal("box of a dropped minute must not return")
	}
}

func TestHourWithOnlyLossesHasCountsWithoutValues(t *testing.T) {
	s := series.New(timeout)
	s.SendFailure(0, t0, 60, "x")
	b, ok := s.HourBox(1)
	if !ok || b.Lost != 1 || b.Ok != 0 || b.Max != 0 {
		t.Fatalf("box: %+v", b)
	}
}
