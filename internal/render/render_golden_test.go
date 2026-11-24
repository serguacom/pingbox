package render

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"pingbox/internal/series"
)

// Golden frames use the default scale, 1 ms to 1 s. At 26 columns with one hour and one minute:
// 0–4 label, 5 axis, 6–7 hour pane, 8 separator, 9–10 minute pane, 11 separator, 12–25 raw pane.
// With G = 2 there are 8 levels:
//
//	level 0: < 2.37ms   2: 5.62ms–13.3ms   4: 31.6ms–75.0ms   6: 178ms–422ms
//	level 1: < 5.62ms   3: 13.3ms–31.6ms   5: 75.0ms–178ms    7: ≥ 422ms
//
// Braille dot bits, bottom to top: left 40 04 02 01, right 80 20 10 08.

func spaces(n int) string { return strings.Repeat(" ", n) }

func noRed(n int) string { return strings.Repeat(".", n) }

// hourTickRow is the time-label row at 26 columns for a minute of hour 12 with no minute label.
var hourTickRow = spaces(7) + "╵" + spaces(18)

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
	// Hour 12: min 1ms (0), Q1 2ms (0), median 20ms (3), Q3 200ms (6), max 600ms (7), 1 of 8 lost.
	in := testInput(26, 5, m, 8, host("h", s))
	in.FirstMinute = m - 1
	assertFrame(t, Frame(in), []string{
		"h (10.0.0.1)  last  600ms ",
		"   1s┤ ⣷│ ⣀ ⣷│         ⡀⢰⢸",
		" 10ms┤ ⣾│ ⣾ ⣽│        ⣸⡇⣸⣾",
		" loss  ▅│ ▆  │         ▐  ",
		hourTickRow,
	}, []string{
		noRed(26),
		noRed(26),
		noRed(26),
		".......R..R............R..",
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
		"   1s┤  │  │              ",
		" 10ms┤ ⢿│ ⢿│             ⣸",
		" loss   │  │              ",
		"10.0.0.2  last   lost  los",
		"   1s┤  │  │              ",
		" 10ms┤  │  │              ",
		" loss  █│ █│             ▌",
		hourTickRow,
	}, []string{
		noRed(26),
		noRed(26),
		noRed(26),
		noRed(26),
		noRed(26),
		noRed(26),
		noRed(26),
		".......R..R..............R",
		noRed(26),
	})
}

func TestGoldenNoSamples(t *testing.T) {
	m := utcMinute(12, 5)
	assertFrame(t, Frame(testInput(26, 5, m, 0, host("h", series.New(timeout)))), []string{
		"h (10.0.0.1)  last      - ",
		"   1s┤  │  │              ",
		" 10ms┤  │  │              ",
		" loss   │  │              ",
		hourTickRow,
	}, []string{noRed(26), noRed(26), noRed(26), noRed(26), noRed(26)})
}

func TestGoldenOddSampleCount(t *testing.T) {
	m := utcMinute(12, 5)
	s := series.New(timeout)
	addOk(s, 0, m, ms(2))  // level 0
	addOk(s, 1, m, ms(2))  // level 0
	addOk(s, 2, m, ms(50)) // level 4, left dot column of pair 1
	// Minute and hour box: min=Q1=median 2ms (0), Q3=max 50ms (4).
	assertFrame(t, Frame(testInput(26, 5, m, 3, host("h", s))), []string{
		"h (10.0.0.1)  last 50.0ms ",
		"   1s┤ ⣀│ ⣀│             ⡀",
		" 10ms┤ ⢿│ ⢿│            ⣀⡇",
		" loss   │  │              ",
		hourTickRow,
	}, []string{noRed(26), noRed(26), noRed(26), noRed(26), noRed(26)})
}

func TestGoldenPendingSample(t *testing.T) {
	m := utcMinute(12, 5)
	s := series.New(timeout)
	addOk(s, 0, m, ms(2))
	s.Send(1, sendTime(1), m)
	assertFrame(t, Frame(testInput(26, 5, m, 2, host("h", s))), []string{
		"h (10.0.0.1)  last 2.00ms ",
		"   1s┤  │  │              ",
		" 10ms┤ ⢀│ ⢀│             ⡀",
		" loss   │  │              ",
		hourTickRow,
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
	// Minute and hour box: all values 2ms (0), 4 of 6 lost.
	assertFrame(t, Frame(testInput(26, 5, m, 6, host("h", s))), []string{
		"h (10.0.0.1)  last   lost ",
		"   1s┤  │  │              ",
		" 10ms┤ ⢀│ ⢀│           ⢀⡀ ",
		" loss  ▇│ ▇│           ▌▐█",
		hourTickRow,
	}, []string{
		noRed(26),
		noRed(26),
		noRed(26),
		".......R..R............RRR",
		noRed(26),
	})
}

func TestGoldenValueBelowMin(t *testing.T) {
	m := utcMinute(12, 5)
	s := series.New(timeout)
	addOk(s, 0, m, 500*time.Microsecond)
	assertFrame(t, Frame(testInput(26, 5, m, 1, host("h", s))), []string{
		"h (10.0.0.1)  last  500µs ",
		"   1s┤  │  │              ",
		" 10ms┤ ⢀│ ⢀│             ⡀",
		" loss   │  │              ",
		hourTickRow,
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
		want        string
	}{
		{"graph height below 2", 26, 4, m, one, "need 26x5"},
		{"graph height below 2 for two hosts", 26, 8, m, two, "need 26x9"},
		{"third below 6", 25, 5, m, one, "need 26x5"},
		{"third below 6 with the hour pane at the cap", 25, 5, 0, one, "need 26x5"},
		{"text cut at the width", 6, 5, m, one, "need 2"},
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
	// Hour 12, all 19 values: Q1 7ms (2), median 20ms (3), Q3 100ms (5), whiskers 0…7.
	in := testInput(38, 5, m, samplesAfterBoxes, host("h", s))
	in.FirstMinute = m - 4
	assertFrame(t, Frame(in), []string{
		"h (10.0.0.1)  last  600ms  loss   0.00",
		"   1s┤ ⣧│   ⢀ ⡆ ⣧ ⣣│                  ",
		" 10ms┤ ⡞│ ⠈   ⡎ ⡝ ⡟│                  ",
		" loss   │          │                  ",
		spaces(7) + "╵" + spaces(30),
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
	// Hour 12: 2ms (0), 3 of 4 lost.
	in := testInput(38, 5, m, samplesAfterBoxes, host("h", s))
	in.FirstMinute = m - 4
	assertFrame(t, Frame(in), []string{
		"h (10.0.0.1)  last   lost  loss  75.00",
		"   1s┤  │          │                  ",
		" 10ms┤ ⢀│     ⢀    │                  ",
		" loss  ▇│     ▇   █│                  ",
		spaces(7) + "╵" + spaces(30),
	}, []string{
		noRed(38),
		noRed(38),
		noRed(38),
		".......R......R...R...................",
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
			"   1s┤  │  │              ",
			"100ms┤  │  │              ",
			"     │  │  │              ",
			" 10ms┤  │  │              ",
			"     │  │  │              ",
			"  1ms┤  │  │              ",
			" loss   │  │              ",
			hourTickRow,
		}},
		{"min 100µs", 100 * time.Microsecond, 8, []string{
			"h (10.0.0.1)  last      - ",
			"   1s┤  │  │              ",
			"100ms┤  │  │              ",
			" 10ms┤  │  │              ",
			"  1ms┤  │  │              ",
			"100µs┤  │  │              ",
			" loss   │  │              ",
			hourTickRow,
		}},
		// 100ms and 1s share the top row, 1ms and 10ms share the bottom row.
		{"two labels on one row", time.Millisecond, 5, []string{
			"h (10.0.0.1)  last      - ",
			"   1s┤  │  │              ",
			" 10ms┤  │  │              ",
			" loss   │  │              ",
			hourTickRow,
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
