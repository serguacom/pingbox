// Package series holds the samples, minute boxes, hour boxes and session values of one host.
// It never reads a clock: the caller gives all times and minute numbers.
package series

import (
	"math"
	"slices"
	"time"
)

const (
	ringSize      = 4096
	minutesInHour = 60
	allBuckets    = math.MaxInt64 // bucket numbers are not negative, so newest-kept does not wrap
)

// KeptMinutes is how many of the newest minute numbers keep their box.
const KeptMinutes = 10080

type State int

const (
	Pending State = iota
	Ok
	Lost
)

// Sample is a read-only view of one sample in the ring.
type Sample struct {
	State    State
	RTT      time.Duration // only for Ok
	SendTime time.Time
}

// Box holds the counts of one minute or hour and, when Ok > 0, the values of its ok RTTs.
type Box struct {
	Ok, Lost int
	Min, Q1  time.Duration
	Median   time.Duration
	Q3, Max  time.Duration
}

type Session struct {
	Ok, Lost      int
	Min, Avg, Max time.Duration
}

type LastKind int

const (
	LastRTT LastKind = iota
	LastLost
	LastSendFailure
)

// Last is the decided sample with the highest index.
type Last struct {
	Kind LastKind
	RTT  time.Duration // only for LastRTT
	Err  string        // only for LastSendFailure
}

type slot struct {
	used     bool
	n        int64
	state    State
	minute   int64
	sendTime time.Time
	rtt      time.Duration
}

type bucket struct {
	box     Box
	pending int
	raw     []time.Duration // sorted ok RTTs, kept while the bucket is newest or has a pending sample
}

// bucketRange holds the boxes of the newest `kept` bucket numbers. A bucket is a minute or an hour.
type bucketRange struct {
	kept      int64
	items     map[int64]*bucket
	newest    int64
	hasNewest bool
}

func newBucketRange(kept int64) bucketRange {
	return bucketRange{kept: kept, items: make(map[int64]*bucket)}
}

type Series struct {
	timeout time.Duration
	ring    [ringSize]slot

	minutes bucketRange
	hours   bucketRange
	sumRTT  time.Duration
	session Session
	last    Last
	lastN   int64
	hasLast bool
}

func New(timeout time.Duration) *Series {
	return &Series{timeout: timeout, minutes: newBucketRange(KeptMinutes), hours: newBucketRange(allBuckets)}
}

// Send adds sample n as pending.
func (s *Series) Send(n int64, sendTime time.Time, minute int64) {
	s.advance(minute)
	s.ring[ringIndex(n)] = slot{used: true, n: n, state: Pending, minute: minute, sendTime: sendTime}
	s.trackPending(minute)
}

func HourOf(minute int64) int64 { return minute / minutesInHour }

func (s *Series) advance(minute int64) {
	s.minutes.advance(minute)
	s.hours.advance(HourOf(minute))
}

func (s *Series) trackPending(minute int64) {
	s.minutes.trackPending(minute)
	s.hours.trackPending(HourOf(minute))
}

// SendFailure adds sample n as lost and makes it Last when it has the highest decided index.
func (s *Series) SendFailure(n int64, sendTime time.Time, minute int64, errText string) {
	s.advance(minute)
	s.ring[ringIndex(n)] = slot{used: true, n: n, state: Lost, minute: minute, sendTime: sendTime}
	s.trackPending(minute)
	s.countLost(minute)
	s.setLast(n, Last{Kind: LastSendFailure, Err: errText})
}

// Reply makes sample n ok when it is pending and the RTT is below the timeout.
func (s *Series) Reply(n int64, receiveTime time.Time) {
	sl := s.lookup(n)
	if sl == nil || sl.state != Pending {
		return
	}
	rtt := receiveTime.Sub(sl.sendTime)
	if rtt >= s.timeout {
		return
	}
	sl.state, sl.rtt = Ok, rtt
	s.countOk(sl.minute, rtt)
	s.setLast(sl.n, Last{Kind: LastRTT, RTT: rtt})
}

// Expire makes each pending sample that is at least timeout old lost.
func (s *Series) Expire(now time.Time) {
	for i := range s.ring {
		sl := &s.ring[i]
		if !sl.used || sl.state != Pending || now.Sub(sl.sendTime) < s.timeout {
			continue
		}
		sl.state = Lost
		s.countLost(sl.minute)
		s.setLast(sl.n, Last{Kind: LastLost})
	}
}

// Sample returns false when sample n is not in the ring.
func (s *Series) Sample(n int64) (Sample, bool) {
	sl := s.lookup(n)
	if sl == nil {
		return Sample{}, false
	}
	return Sample{State: sl.state, RTT: sl.rtt, SendTime: sl.sendTime}, true
}

// Box returns false when the minute has no decided sample or left the kept range.
func (s *Series) Box(minute int64) (Box, bool) { return s.minutes.box(minute) }

// HourBox returns false when the hour has no decided sample.
func (s *Series) HourBox(hour int64) (Box, bool) { return s.hours.box(hour) }

func (s *Series) Session() Session { return s.session }

// Last returns false when no sample is decided.
func (s *Series) Last() (Last, bool) { return s.last, s.hasLast }

func ringIndex(n int64) int { return int(((n % ringSize) + ringSize) % ringSize) }

func (s *Series) lookup(n int64) *slot {
	sl := &s.ring[ringIndex(n)]
	if !sl.used || sl.n != n {
		return nil
	}
	return sl
}

func (s *Series) countOk(minute int64, rtt time.Duration) {
	s.session.Ok++
	s.sumRTT += rtt
	s.session.Avg = s.sumRTT / time.Duration(s.session.Ok)
	if s.session.Ok == 1 || rtt < s.session.Min {
		s.session.Min = rtt
	}
	s.session.Max = max(s.session.Max, rtt)

	s.minutes.countOk(minute, rtt)
	s.hours.countOk(HourOf(minute), rtt)
}

func (s *Series) countLost(minute int64) {
	s.session.Lost++
	s.minutes.countLost(minute)
	s.hours.countLost(HourOf(minute))
}

func (s *Series) setLast(n int64, l Last) {
	if s.hasLast && n < s.lastN {
		return
	}
	s.last, s.lastN, s.hasLast = l, n, true
}

func (r *bucketRange) isKept(id int64) bool {
	return r.hasNewest && id > r.newest-r.kept && id <= r.newest
}

func (r *bucketRange) trackPending(id int64) {
	if bk := r.items[id]; bk != nil {
		bk.pending++
	} else if r.isKept(id) {
		r.items[id] = &bucket{pending: 1}
	}
}

// advance moves the newest bucket up, drops old boxes and drops raw RTTs that nothing needs.
func (r *bucketRange) advance(id int64) {
	if r.hasNewest && id <= r.newest {
		return
	}
	r.newest, r.hasNewest = id, true
	for k, bk := range r.items {
		switch {
		case k <= r.newest-r.kept:
			delete(r.items, k)
		case k != r.newest && bk.pending == 0:
			bk.raw = nil
		}
	}
}

func (r *bucketRange) countOk(id int64, rtt time.Duration) {
	bk := r.items[id]
	if bk == nil {
		return
	}
	bk.pending--
	i, _ := slices.BinarySearch(bk.raw, rtt)
	bk.raw = slices.Insert(bk.raw, i, rtt)
	bk.box.Ok++
	bk.recompute()
	r.releaseRaw(id, bk)
}

func (r *bucketRange) countLost(id int64) {
	bk := r.items[id]
	if bk == nil {
		return
	}
	bk.pending--
	bk.box.Lost++
	r.releaseRaw(id, bk)
}

func (r *bucketRange) releaseRaw(id int64, bk *bucket) {
	if id != r.newest && bk.pending == 0 {
		bk.raw = nil
	}
}

func (r *bucketRange) box(id int64) (Box, bool) {
	bk := r.items[id]
	if bk == nil || bk.box.Ok+bk.box.Lost == 0 {
		return Box{}, false
	}
	return bk.box, true
}

// recompute fills the box values from the raw RTTs with the nearest-rank rule.
func (bk *bucket) recompute() {
	k := len(bk.raw)
	rank := func(quarters int) time.Duration { return bk.raw[(quarters*k+3)/4-1] }
	bk.box.Min, bk.box.Max = bk.raw[0], bk.raw[k-1]
	bk.box.Q1, bk.box.Median, bk.box.Q3 = rank(1), rank(2), rank(3)
}
