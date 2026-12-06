package render

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/serguacom/pingbox/internal/series"
)

// Golden frames use the default scale, 1 ms to 1 s. At 26 columns in the first minute both box
// panes are hidden: 0–4 label, 5 axis, 6–25 raw pane. At 26 columns a history pane has 10 slots,
// in columns 7, 9, …, 25.
// With G = 2 there are 8 levels:
//
//	level 0: < 2.37ms   2: 5.62ms–13.3ms   4: 31.6ms–75.0ms   6: 178ms–422ms
//	level 1: < 5.62ms   3: 13.3ms–31.6ms   5: 75.0ms–178ms    7: ≥ 422ms
//
// Braille dot bits, bottom to top: left 40 04 02 01, right 80 20 10 08.

func spaces(n int) string { return strings.Repeat(" ", n) }

func noRed(n int) string { return strings.Repeat(".", n) }

func TestGoldenOneHost(t *testing.T) {
	m := utcMinute(12, 3)
	s := series.New(timeout)
	addOk(s, 0, m-1, ms(2))  // level 0
	addOk(s, 1, m-1, ms(20)) // level 3
	addOk(s, 2, m-1, ms(50)) // level 4
	addLost(s, 3, m-1)
	addOk(s, 4, m, ms(1))   // level 0
	addOk(s, 5, m, ms(200)) // level 6
	addOk(s, 6, m, ms(7))   // level 2
	addOk(s, 7, m, ms(600)) // level 7
	// Minute m-1: min=Q1 2ms (0), median 20ms (3), Q3=max 50ms (4), 1 of 4 lost.
	// Minute m: min=Q1 1ms (0), median 7ms (2), Q3 200ms (6), max 600ms (7).
	// One hour: the hour pane is hidden, the minute pane is columns 6–9.
	in := testInput(26, 5, m, 8, host("h", s))
	in.FirstMinute = m - 1
	assertFrame(t, Frame(in), []string{
		"h (10.0.0.1)  last  600ms ",
		"   1s┤ ⣀ ⣷│            ⡀⠐⠈",
		" 10ms┤ ⣾ ⣽│           ⡈ ⡀⠂",
		" loss  ▆  │            ▐  ",
		spaces(26),
	}, []string{
		noRed(26),
		noRed(26),
		noRed(26),
		".......R...............R..",
		noRed(26),
	})
}

func TestGoldenTwoHosts(t *testing.T) {
	m := utcMinute(12, 5)
	a := series.New(timeout)
	addOk(a, 0, m, ms(2))  // level 0
	addOk(a, 1, m, ms(20)) // level 3
	b := series.New(timeout)
	addLost(b, 0, m)
	b.Send(1, sendTime(1), m)
	literal := Host{Name: "10.0.0.2", Addr: netip.MustParseAddr("10.0.0.2"), Series: b}
	assertFrame(t, Frame(testInput(26, 9, m, 2, host("h", a), literal)), []string{
		"h (10.0.0.1)  last 20.0ms ",
		"   1s┤                    ",
		" 10ms┤                   ⡈",
		" loss                     ",
		"10.0.0.2  last   lost  los",
		"   1s┤                    ",
		" 10ms┤                    ",
		" loss                    ▌",
		spaces(26),
	}, []string{
		noRed(26),
		noRed(26),
		noRed(26),
		noRed(26),
		noRed(26),
		noRed(26),
		noRed(26),
		".........................R",
		noRed(26),
	})
}

func TestGoldenNoSamples(t *testing.T) {
	m := utcMinute(12, 5)
	assertFrame(t, Frame(testInput(26, 5, m, 0, host("h", series.New(timeout)))), []string{
		"h (10.0.0.1)  last      - ",
		"   1s┤                    ",
		" 10ms┤                    ",
		" loss                     ",
		spaces(26),
	}, []string{noRed(26), noRed(26), noRed(26), noRed(26), noRed(26)})
}

func TestGoldenOddSampleCount(t *testing.T) {
	m := utcMinute(12, 5)
	s := series.New(timeout)
	addOk(s, 0, m, ms(2))  // level 0
	addOk(s, 1, m, ms(2))  // level 0
	addOk(s, 2, m, ms(50)) // level 4, left dot column of pair 1
	assertFrame(t, Frame(testInput(26, 5, m, 3, host("h", s))), []string{
		"h (10.0.0.1)  last 50.0ms ",
		"   1s┤                   ⡀",
		" 10ms┤                  ⣀ ",
		" loss                     ",
		spaces(26),
	}, []string{noRed(26), noRed(26), noRed(26), noRed(26), noRed(26)})
}

func TestGoldenPendingSample(t *testing.T) {
	m := utcMinute(12, 5)
	s := series.New(timeout)
	addOk(s, 0, m, ms(2))
	s.Send(1, sendTime(1), m)
	assertFrame(t, Frame(testInput(26, 5, m, 2, host("h", s))), []string{
		"h (10.0.0.1)  last 2.00ms ",
		"   1s┤                    ",
		" 10ms┤                   ⡀",
		" loss                     ",
		spaces(26),
	}, []string{noRed(26), noRed(26), noRed(26), noRed(26), noRed(26)})
}

func TestGoldenLossInPair(t *testing.T) {
	m := utcMinute(12, 5)
	s := series.New(timeout)
	addLost(s, 0, m)
	addOk(s, 1, m, ms(2))
	addOk(s, 2, m, ms(2))
	addLost(s, 3, m)
	addLost(s, 4, m)
	addLost(s, 5, m)
	assertFrame(t, Frame(testInput(26, 5, m, 6, host("h", s))), []string{
		"h (10.0.0.1)  last   lost ",
		"   1s┤                    ",
		" 10ms┤                 ⢀⡀ ",
		" loss                  ▌▐█",
		spaces(26),
	}, []string{
		noRed(26),
		noRed(26),
		noRed(26),
		".......................RRR",
		noRed(26),
	})
}

func TestGoldenValueBelowMin(t *testing.T) {
	m := utcMinute(12, 5)
	s := series.New(timeout)
	addOk(s, 0, m, 500*time.Microsecond)
	assertFrame(t, Frame(testInput(26, 5, m, 1, host("h", s))), []string{
		"h (10.0.0.1)  last  500µs ",
		"   1s┤                    ",
		" 10ms┤                   ⡀",
		" loss                     ",
		spaces(26),
	}, []string{noRed(26), noRed(26), noRed(26), noRed(26), noRed(26)})
}

func TestGoldenTooSmall(t *testing.T) {
	m := utcMinute(12, 5)
	one := []Host{host("h", series.New(timeout))}
	two := []Host{host("a", series.New(timeout)), host("b", series.New(timeout))}
	tests := []struct {
		name        string
		w, h        int
		firstMinute int64
		hosts       []Host
		view        View
		want        string
	}{
		{"graph height below 2", 26, 4, m, one, Live, "need 26x5"},
		{"graph height below 2 for two hosts", 26, 8, m, two, Live, "need 26x9"},
		{"third below 6", 25, 5, m, one, Live, "need 26x5"},
		{"third below 6 with the hour pane at the cap", 25, 5, 0, one, Live, "need 26x5"},
		{"text cut at the width", 6, 5, m, one, Live, "need 2"},
		{"hour history, graph height below 2", 26, 4, m, one, Hours, "need 26x5"},
		{"minute history, graph height below 2 for two hosts", 26, 8, m, two, Minutes, "need 26x9"},
		{"hour history, third below 6", 25, 5, m, one, Hours, "need 26x5"},
		{"minute history, third below 6", 25, 5, m, one, Minutes, "need 26x5"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			wantText := make([]string, tc.h)
			wantRed := make([]string, tc.h)
			for i := range wantText {
				wantText[i], wantRed[i] = spaces(tc.w), noRed(tc.w)
			}
			wantText[0] = tc.want + spaces(tc.w-len(tc.want))
			in := testInput(tc.w, tc.h, m, 0, tc.hosts...)
			in.FirstMinute = tc.firstMinute
			in.View, in.Anchor = tc.view, m
			assertFrame(t, Frame(in), wantText, wantRed)
		})
	}
}

// A sample count of 100 puts all samples out of the raw pane, so only the boxes show.
const samplesAfterBoxes = 100

func TestGoldenBoxShapes(t *testing.T) {
	m := utcMinute(12, 5)
	s := series.New(timeout)
	var n int64
	add := func(minute int64, rtts ...float64) {
		for _, r := range rtts {
			addOk(s, n, minute, ms(r))
			n++
		}
	}
	add(m-4, 20)                 // one sample: median only, level 3
	add(m-3, 50, 50, 50)         // min = max: median only, level 4
	add(m-2, 2, 20, 20, 20, 200) // Q1 = median = Q3 (3), whiskers 0…6
	add(m-1, 1, 7, 7, 100, 600)  // median = Q1 (2) < Q3 (5), whiskers 0…7
	add(m, 1, 7, 100, 100, 600)  // median = Q3 (5) > Q1 (2), whiskers 0…7
	in := testInput(38, 5, m, samplesAfterBoxes, host("h", s))
	in.FirstMinute = m - 4
	assertFrame(t, Frame(in), []string{
		"h (10.0.0.1)  last  600ms  loss   0.00",
		"   1s┤   ⢀ ⡆ ⣧ ⣣│                     ",
		" 10ms┤ ⠈   ⡎ ⡝ ⡟│                     ",
		" loss           │                     ",
		spaces(38),
	}, []string{noRed(38), noRed(38), noRed(38), noRed(38), noRed(38)})
}

func TestGoldenBoxesWithoutValues(t *testing.T) {
	m := utcMinute(12, 5)
	s := series.New(timeout)
	addOk(s, 0, m-2, ms(2))
	addLost(s, 1, m-2) // 1 of 2 lost
	// Minute m-1 has no samples.
	addLost(s, 2, m) // only losses
	addLost(s, 3, m)
	in := testInput(38, 5, m, samplesAfterBoxes, host("h", s))
	in.FirstMinute = m - 4
	assertFrame(t, Frame(in), []string{
		"h (10.0.0.1)  last   lost  loss  75.00",
		"   1s┤          │                     ",
		" 10ms┤     ⢀    │                     ",
		" loss      ▇   █│                     ",
		spaces(38),
	}, []string{
		noRed(38),
		noRed(38),
		noRed(38),
		"...........R...R......................",
		noRed(38),
	})
}

func TestGoldenScaleLabels(t *testing.T) {
	m := utcMinute(12, 5)
	tests := []struct {
		name string
		min  time.Duration
		h    int
		want []string
	}{
		{"default bounds", time.Millisecond, 9, []string{
			"h (10.0.0.1)  last      - ",
			"   1s┤                    ",
			"100ms┤                    ",
			"     │                    ",
			" 10ms┤                    ",
			"     │                    ",
			"  1ms┤                    ",
			" loss                     ",
			spaces(26),
		}},
		{"min 100µs", 100 * time.Microsecond, 8, []string{
			"h (10.0.0.1)  last      - ",
			"   1s┤                    ",
			"100ms┤                    ",
			" 10ms┤                    ",
			"  1ms┤                    ",
			"100µs┤                    ",
			" loss                     ",
			spaces(26),
		}},
		// 100ms and 1s share the top row, 1ms and 10ms share the bottom row.
		{"two labels on one row", time.Millisecond, 5, []string{
			"h (10.0.0.1)  last      - ",
			"   1s┤                    ",
			" 10ms┤                    ",
			" loss                     ",
			spaces(26),
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := testInput(26, tc.h, m, 0, host("h", series.New(timeout)))
			in.Min = tc.min
			wantRed := make([]string, tc.h)
			for i := range wantRed {
				wantRed[i] = noRed(26)
			}
			assertFrame(t, Frame(in), tc.want, wantRed)
		})
	}
}

func TestGoldenHourPane(t *testing.T) {
	s := series.New(timeout)
	var n int64
	add := func(minute int64, rtts ...float64) {
		for _, r := range rtts {
			addOk(s, n, minute, ms(r))
			n++
		}
	}
	add(utcMinute(9, 30), 20) // left the pane
	add(utcMinute(10, 1), 2, 20)
	add(utcMinute(10, 59), 20, 200, 20) // hour 10: Q1 = median = Q3 (3), whiskers 0…6
	// Hour 11 has no samples.
	add(utcMinute(12, 0), 1, 600)
	add(utcMinute(12, 40), 100, 7, 100) // hour 12: median = Q3 (5) > Q1 (2), whiskers 0…7
	addLost(s, n, utcMinute(13, 0))     // hour 13: only losses
	addLost(s, n+1, utcMinute(13, 0))
	m := utcMinute(13, 5)
	in := testInput(32, 5, m, samplesAfterBoxes, host("h", s))
	in.FirstMinute = utcMinute(8, 0) // 6 hours, the cap is 4
	// Hour pane 6–13 (hours 10–13), minute pane 15–22 (13:02–13:05), raw pane 24–31.
	assertFrame(t, Frame(in), []string{
		"h (10.0.0.1)  last   lost  loss ",
		"   1s┤ ⡆   ⣣  │        │        ",
		" 10ms┤ ⡎   ⡟  │        │        ",
		" loss        █│        │        ",
		spaces(11) + "╵" + spaces(20),
	}, []string{
		noRed(32),
		noRed(32),
		noRed(32),
		".............R..................",
		noRed(32),
	})
}

// sampler adds decided samples to one series with consecutive sample numbers.
type sampler struct {
	s *series.Series
	n int64
}

func newSampler() *sampler { return &sampler{s: series.New(timeout)} }

func (a *sampler) ok(minute int64, rtts ...float64) {
	for _, r := range rtts {
		addOk(a.s, a.n, minute, ms(r))
		a.n++
	}
}

func (a *sampler) lost(minute int64, count int) {
	for range count {
		addLost(a.s, a.n, minute)
		a.n++
	}
}

func historyInput(w, h int, view View, anchor int64, hosts ...Host) Input {
	in := testInput(w, h, 0, 0, hosts...)
	in.View, in.Anchor = view, anchor
	return in
}

func TestGoldenHourHistory(t *testing.T) {
	a := newSampler()
	a.ok(utcMinute(9, 10), 2)
	a.lost(utcMinute(9, 50), 1)                // hour 9: 1 of 2 lost
	a.ok(utcMinute(10, 0), 2, 20, 20, 20, 200) // hour 10: Q1 = median = Q3 (3), whiskers 0…6
	// Hour 11 has no samples.
	a.ok(utcMinute(12, 30), 1, 7, 100, 100, 600) // hour 12: median = Q3 (5) > Q1 (2), whiskers 0…7
	a.lost(utcMinute(13, 0), 2)                  // hour 13: only losses
	in := historyInput(26, 5, Hours, series.HourOf(utcMinute(13, 0)), host("h", a.s))
	assertFrame(t, Frame(in), []string{
		"h (10.0.0.1)  last   lost ",
		"   1s┤" + spaces(13) + "⡆   ⣣  ",
		" 10ms┤" + spaces(11) + "⢀ ⡎   ⡟  ",
		" loss" + spaces(12) + "▇" + spaces(7) + "█",
		"24.11  ╵04:00  ╵08:00  ╵  ",
	}, []string{
		noRed(26),
		noRed(26),
		noRed(26),
		".................R.......R",
		noRed(26),
	})
}

func TestGoldenMinuteHistory(t *testing.T) {
	a := newSampler()
	a.ok(utcMinute(11, 59), 20) // one sample: median only, level 3
	a.lost(utcMinute(12, 0), 1) // only losses
	// Minute 12:01 has no samples.
	a.ok(utcMinute(12, 2), 2)
	a.lost(utcMinute(12, 2), 1)               // 1 of 2 lost
	a.ok(utcMinute(12, 3), 1, 7, 7, 100, 600) // median = Q1 (2) < Q3 (5), whiskers 0…7
	a.ok(utcMinute(12, 4), 50, 50, 50)        // min = max: median only, level 4
	a.ok(utcMinute(12, 5), 20)
	in := historyInput(26, 5, Minutes, utcMinute(12, 5), host("h", a.s))
	assertFrame(t, Frame(in), []string{
		"h (10.0.0.1)  last 20.0ms ",
		"   1s┤" + spaces(15) + "⣧ ⢀  ",
		" 10ms┤" + spaces(7) + "⠈" + spaces(5) + "⢀ ⡝   ⠈",
		" loss" + spaces(10) + "█   ▇" + spaces(6),
		"24.11" + spaces(10) + "╵12:00" + spaces(5),
	}, []string{
		noRed(26),
		noRed(26),
		noRed(26),
		"...............R...R......",
		noRed(26),
	})
}

func TestGoldenHourHistoryTwoHosts(t *testing.T) {
	// utcMinute(24+hh, mm) is hh:mm on 25.11.
	a := newSampler()
	a.ok(utcMinute(20, 0), 2, 20, 20, 20, 200)
	a.ok(utcMinute(23, 0), 50, 50, 50)
	a.lost(utcMinute(24+0, 0), 1)
	b := newSampler()
	b.ok(utcMinute(22, 0), 1, 7, 100, 100, 600)
	b.ok(utcMinute(24+2, 0), 2)
	b.lost(utcMinute(24+2, 0), 1)
	literal := Host{Name: "10.0.0.2", Addr: netip.MustParseAddr("10.0.0.2"), Series: b.s}
	in := historyInput(26, 9, Hours, series.HourOf(utcMinute(24+3, 0)), host("h", a.s), literal)
	assertFrame(t, Frame(in), []string{
		"h (10.0.0.1)  last   lost ",
		"   1s┤" + spaces(5) + "⡆" + spaces(5) + "⢀" + spaces(8),
		" 10ms┤" + spaces(5) + "⡎" + spaces(14),
		" loss" + spaces(14) + "█" + spaces(6),
		"10.0.0.2  last   lost  los",
		"   1s┤" + spaces(9) + "⣣" + spaces(10),
		" 10ms┤" + spaces(9) + "⡟" + spaces(7) + "⢀  ",
		" loss" + spaces(18) + "▇  ",
		"24.11" + spaces(6) + "╵20:00  ╵25.11 ",
	}, []string{
		noRed(26),
		noRed(26),
		noRed(26),
		"...................R......",
		noRed(26),
		noRed(26),
		noRed(26),
		".......................R..",
		noRed(26),
	})
}
