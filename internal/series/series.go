// Package series holds the samples, minute boxes and session values of one host.
// It never reads a clock: the caller gives all times and minute numbers.
package series

import (
	"slices"
	"time"
)

const (
	ringSize    = 4096
	keptMinutes = 2048
)

type State int

const (
	Pending State = iota
	Ok
	Lost
)

// Sample is a read-only view of one sample in the ring.
type Sample struct {
	State State
	RTT   time.Duration // only for Ok
}

// Box holds the counts of one minute and, when Ok > 0, the values of its ok RTTs.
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

type minuteData struct {
	box     Box
	pending int
	raw     []time.Duration // sorted ok RTTs, kept while the minute is newest or has a pending sample
}

type Series struct {
	timeout time.Duration
	ring    [ringSize]slot

	minutes   map[int64]*minuteData
	newest    int64
	hasNewest bool
	sumRTT    time.Duration
	session   Session
	last      Last
	lastN     int64
	hasLast   bool
}

func New(timeout time.Duration) *Series {
	return &Series{timeout: timeout, minutes: make(map[int64]*minuteData)}
}

// Send adds sample n as pending.
func (s *Series) Send(n int64, sendTime time.Time, minute int64) {
	s.advance(minute)
	s.ring[ringIndex(n)] = slot{used: true, n: n, state: Pending, minute: minute, sendTime: sendTime}
	s.trackPending(minute)
}

func (s *Series) trackPending(minute int64) {
	if m := s.minutes[minute]; m != nil {
		m.pending++
	} else if s.kept(minute) {
		s.minutes[minute] = &minuteData{pending: 1}
	}
}

// SendFailure adds sample n as lost and makes it Last when it has the highest decided index.
func (s *Series) SendFailure(n int64, minute int64, errText string) {
	s.advance(minute)
	s.ring[ringIndex(n)] = slot{used: true, n: n, state: Lost, minute: minute}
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
	return Sample{State: sl.state, RTT: sl.rtt}, true
}

// Box returns false when the minute has no decided sample or left the kept range.
func (s *Series) Box(minute int64) (Box, bool) {
	m := s.minutes[minute]
	if m == nil || m.box.Ok+m.box.Lost == 0 {
		return Box{}, false
	}
	return m.box, true
}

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

func (s *Series) kept(minute int64) bool {
	return s.hasNewest && minute > s.newest-keptMinutes && minute <= s.newest
}

// advance moves the newest minute up, drops old boxes and drops raw RTTs that nothing needs.
func (s *Series) advance(minute int64) {
	if s.hasNewest && minute <= s.newest {
		return
	}
	s.newest, s.hasNewest = minute, true
	for k, m := range s.minutes {
		switch {
		case k <= s.newest-keptMinutes:
			delete(s.minutes, k)
		case k != s.newest && m.pending == 0:
			m.raw = nil
		}
	}
}

func (s *Series) countOk(minute int64, rtt time.Duration) {
	s.session.Ok++
	s.sumRTT += rtt
	s.session.Avg = s.sumRTT / time.Duration(s.session.Ok)
	if s.session.Ok == 1 || rtt < s.session.Min {
		s.session.Min = rtt
	}
	s.session.Max = max(s.session.Max, rtt)

	m := s.minutes[minute]
	if m == nil {
		return
	}
	m.pending--
	i, _ := slices.BinarySearch(m.raw, rtt)
	m.raw = slices.Insert(m.raw, i, rtt)
	m.box.Ok++
	m.recompute()
	s.releaseRaw(minute, m)
}

func (s *Series) countLost(minute int64) {
	s.session.Lost++
	m := s.minutes[minute]
	if m == nil {
		return
	}
	m.pending--
	m.box.Lost++
	s.releaseRaw(minute, m)
}

func (s *Series) releaseRaw(minute int64, m *minuteData) {
	if minute != s.newest && m.pending == 0 {
		m.raw = nil
	}
}

func (s *Series) setLast(n int64, l Last) {
	if s.hasLast && n < s.lastN {
		return
	}
	s.last, s.lastN, s.hasLast = l, n, true
}

// recompute fills the box values from the raw RTTs with the nearest-rank rule.
func (m *minuteData) recompute() {
	k := len(m.raw)
	rank := func(quarters int) time.Duration { return m.raw[(quarters*k+3)/4-1] }
	m.box.Min, m.box.Max = m.raw[0], m.raw[k-1]
	m.box.Q1, m.box.Median, m.box.Q3 = rank(1), rank(2), rank(3)
}
