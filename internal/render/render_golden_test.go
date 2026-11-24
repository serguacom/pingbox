package render

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"pingbox/internal/series"
)

// Golden frames use the default scale, 1 ms to 1 s. At 27 columns: 0–4 label, 5 axis,
// 6–15 left pane, 16 separator, 17–26 right pane. With G = 2 there are 8 levels:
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
	assertFrame(t, Frame(testInput(27, 5, m, 8, host("h", s))), []string{
		"h (10.0.0.1)  last  600ms  ",
		"   1s┤       ⣀ ⣷│       ⡀⢰⢸",
		" 10ms┤       ⣾ ⣽│      ⣸⡇⣸⣾",
		" loss        ▆  │       ▐  ",
		"         12:00             ",
	}, []string{
		noRed(27),
		noRed(27),
		noRed(27),
		".............R..........R..",
		noRed(27),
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
	assertFrame(t, Frame(testInput(27, 9, m, 2, host("h", a), literal)), []string{
		"h (10.0.0.1)  last 20.0ms  ",
		"   1s┤          │          ",
		" 10ms┤         ⢿│         ⣸",
		" loss           │          ",
		"10.0.0.2  last   lost  loss",
		"   1s┤          │          ",
		" 10ms┤          │          ",
		" loss          █│         ▌",
		spaces(27),
	}, []string{
		noRed(27),
		noRed(27),
		noRed(27),
		noRed(27),
		noRed(27),
		noRed(27),
		noRed(27),
		"...............R..........R",
		noRed(27),
	})
}

func TestGoldenNoSamples(t *testing.T) {
	m := utcMinute(12, 5)
	assertFrame(t, Frame(testInput(27, 5, m, 0, host("h", series.New(timeout)))), []string{
		"h (10.0.0.1)  last      -  ",
		"   1s┤          │          ",
		" 10ms┤          │          ",
		" loss           │          ",
		spaces(27),
	}, []string{noRed(27), noRed(27), noRed(27), noRed(27), noRed(27)})
}

func TestGoldenOddSampleCount(t *testing.T) {
	m := utcMinute(12, 5)
	s := series.New(timeout)
	addOk(s, 0, m, ms(2))  // level 0
	addOk(s, 1, m, ms(2))  // level 0
	addOk(s, 2, m, ms(50)) // level 4, left dot column of pair 1
	// Box: min=Q1=median 2ms (0), Q3=max 50ms (4).
	assertFrame(t, Frame(testInput(27, 5, m, 3, host("h", s))), []string{
		"h (10.0.0.1)  last 50.0ms  ",
		"   1s┤         ⣀│         ⡀",
		" 10ms┤         ⢿│        ⣀⡇",
		" loss           │          ",
		spaces(27),
	}, []string{noRed(27), noRed(27), noRed(27), noRed(27), noRed(27)})
}

func TestGoldenPendingSample(t *testing.T) {
	m := utcMinute(12, 5)
	s := series.New(timeout)
	addOk(s, 0, m, ms(2))
	s.Send(1, sendTime(1), m)
	assertFrame(t, Frame(testInput(27, 5, m, 2, host("h", s))), []string{
		"h (10.0.0.1)  last 2.00ms  ",
		"   1s┤          │          ",
		" 10ms┤         ⢀│         ⡀",
		" loss           │          ",
		spaces(27),
	}, []string{noRed(27), noRed(27), noRed(27), noRed(27), noRed(27)})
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
	// Box: all values 2ms (0), 4 of 6 lost.
	assertFrame(t, Frame(testInput(27, 5, m, 6, host("h", s))), []string{
		"h (10.0.0.1)  last   lost  ",
		"   1s┤          │          ",
		" 10ms┤         ⢀│       ⢀⡀ ",
		" loss          ▇│       ▌▐█",
		spaces(27),
	}, []string{
		noRed(27),
		noRed(27),
		noRed(27),
		"...............R........RRR",
		noRed(27),
	})
}

func TestGoldenValueBelowMin(t *testing.T) {
	m := utcMinute(12, 5)
	s := series.New(timeout)
	addOk(s, 0, m, 500*time.Microsecond)
	assertFrame(t, Frame(testInput(27, 5, m, 1, host("h", s))), []string{
		"h (10.0.0.1)  last  500µs  ",
		"   1s┤          │          ",
		" 10ms┤         ⢀│         ⡀",
		" loss           │          ",
		spaces(27),
	}, []string{noRed(27), noRed(27), noRed(27), noRed(27), noRed(27)})
}

func TestGoldenTooSmall(t *testing.T) {
	m := utcMinute(12, 5)
	one := []Host{host("h", series.New(timeout))}
	two := []Host{host("a", series.New(timeout)), host("b", series.New(timeout))}
	tests := []struct {
		name  string
		w, h  int
		hosts []Host
		want  string
	}{
		{"graph height below 2", 27, 4, one, "need 27x5"},
		{"graph height below 2 for two hosts", 27, 8, two, "need 27x9"},
		{"left pane below 10", 26, 5, one, "need 27x5"},
		{"text cut at the width", 6, 5, one, "need 2"},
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
			assertFrame(t, Frame(in), wantText, wantRed)
		})
	}
}

// A sample count of 100 puts all samples out of the right pane, so only the boxes show.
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
	assertFrame(t, Frame(testInput(27, 5, m, samplesAfterBoxes, host("h", s))), []string{
		"h (10.0.0.1)  last  600ms  ",
		"   1s┤   ⢀ ⡆ ⣧ ⣣│          ",
		" 10ms┤ ⠈   ⡎ ⡝ ⡟│          ",
		" loss           │          ",
		spaces(27),
	}, []string{noRed(27), noRed(27), noRed(27), noRed(27), noRed(27)})
}

func TestGoldenBoxesWithoutValues(t *testing.T) {
	m := utcMinute(12, 5)
	s := series.New(timeout)
	addOk(s, 0, m-2, ms(2))
	addLost(s, 1, m-2) // 1 of 2 lost
	// Minute m-1 has no samples.
	addLost(s, 2, m) // only losses
	addLost(s, 3, m)
	assertFrame(t, Frame(testInput(27, 5, m, samplesAfterBoxes, host("h", s))), []string{
		"h (10.0.0.1)  last   lost  ",
		"   1s┤          │          ",
		" 10ms┤     ⢀    │          ",
		" loss      ▇   █│          ",
		spaces(27),
	}, []string{
		noRed(27),
		noRed(27),
		noRed(27),
		"...........R...R...........",
		noRed(27),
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
			"h (10.0.0.1)  last      -  ",
			"   1s┤          │          ",
			"100ms┤          │          ",
			"     │          │          ",
			" 10ms┤          │          ",
			"     │          │          ",
			"  1ms┤          │          ",
			" loss           │          ",
			spaces(27),
		}},
		{"min 100µs", 100 * time.Microsecond, 8, []string{
			"h (10.0.0.1)  last      -  ",
			"   1s┤          │          ",
			"100ms┤          │          ",
			" 10ms┤          │          ",
			"  1ms┤          │          ",
			"100µs┤          │          ",
			" loss           │          ",
			spaces(27),
		}},
		// 100ms and 1s share the top row, 1ms and 10ms share the bottom row.
		{"two labels on one row", time.Millisecond, 5, []string{
			"h (10.0.0.1)  last      -  ",
			"   1s┤          │          ",
			" 10ms┤          │          ",
			" loss           │          ",
			spaces(27),
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := testInput(27, tc.h, m, 0, host("h", series.New(timeout)))
			in.Min = tc.min
			wantRed := make([]string, tc.h)
			for i := range wantRed {
				wantRed[i] = noRed(27)
			}
			assertFrame(t, Frame(in), tc.want, wantRed)
		})
	}
}
