package render

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
	"unicode/utf8"

	"github.com/serguacom/pingbox/internal/series"
)

const timeout = time.Second

var t0 = time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)

func ms(v float64) time.Duration { return time.Duration(v * float64(time.Millisecond)) }

// sendTime puts sends one hour apart, so that Expire for one sample does not expire a later one.
func sendTime(n int64) time.Time { return t0.Add(time.Duration(n) * time.Hour) }

func addOk(s *series.Series, n, minute int64, rtt time.Duration) {
	s.Send(n, sendTime(n), minute)
	s.Reply(n, sendTime(n).Add(rtt))
}

func addLost(s *series.Series, n, minute int64) {
	s.Send(n, sendTime(n), minute)
	s.Expire(sendTime(n).Add(timeout))
}

// utcMinute gives the minute number of hh:mm UTC on the test day.
func utcMinute(hh, mm int) int64 {
	return time.Date(2026, 11, 24, hh, mm, 0, 0, time.UTC).Unix() / 60
}

func host(name string, s *series.Series) Host {
	return Host{Name: name, Addr: netip.MustParseAddr("10.0.0.1"), Series: s}
}

func testInput(w, h int, minute, samples int64, hosts ...Host) Input {
	return Input{
		Hosts: hosts, Width: w, Height: h, Minute: minute, FirstMinute: minute, Samples: samples,
		Interval: time.Hour, Min: time.Millisecond, Max: timeout, Zone: time.UTC,
	}
}

func rowText(row []Cell) string {
	var b strings.Builder
	for _, c := range row {
		b.WriteRune(c.Rune)
	}
	return b.String()
}

func rowRed(row []Cell) string {
	var b strings.Builder
	for _, c := range row {
		if c.Red {
			b.WriteByte('R')
		} else {
			b.WriteByte('.')
		}
	}
	return b.String()
}

// assertFrame compares the frame with golden text rows and a same-size grid where R marks a red cell.
func assertFrame(t *testing.T, got [][]Cell, wantText, wantRed []string) {
	t.Helper()
	if len(wantText) != len(wantRed) {
		t.Fatalf("golden has %d text rows and %d red rows", len(wantText), len(wantRed))
	}
	if len(got) != len(wantText) {
		t.Fatalf("frame has %d rows, golden has %d", len(got), len(wantText))
	}
	for i, row := range got {
		if n := utf8.RuneCountInString(wantText[i]); n != len(row) || len(wantRed[i]) != len(row) {
			t.Fatalf("row %d: frame has %d cells, golden text has %d, golden red has %d",
				i, len(row), n, len(wantRed[i]))
		}
		if s := rowText(row); s != wantText[i] {
			t.Errorf("row %d text:\n got %q\nwant %q", i, s, wantText[i])
		}
		if s := rowRed(row); s != wantRed[i] {
			t.Errorf("row %d red:\n got %q\nwant %q", i, s, wantRed[i])
		}
	}
}

func TestLevel(t *testing.T) {
	const L = 8
	tests := []struct {
		name string
		v    time.Duration
		want int
	}{
		{"zero", 0, 0},
		{"negative", -time.Millisecond, 0},
		{"below min", 500 * time.Microsecond, 0},
		{"min", time.Millisecond, 0},
		{"max", time.Second, L - 1},
		{"above max", 2 * time.Second, L - 1},
		{"just below max", time.Second - time.Nanosecond, L - 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := level(tc.v, time.Millisecond, time.Second, L); got != tc.want {
				t.Fatalf("level(%v) = %d, want %d", tc.v, got, tc.want)
			}
		})
	}
}

// For these bounds the log quotient rounds up to the level count, so only the clamp keeps the level in range.
func TestLevelJustBelowMaxWithRoundUp(t *testing.T) {
	if got := level(10*time.Second-time.Nanosecond, time.Microsecond, 10*time.Second, 24); got != 23 {
		t.Fatalf("level = %d, want 23", got)
	}
}

func TestLevelMonotonic(t *testing.T) {
	const L = 24
	prev := 0
	for v := 100 * time.Microsecond; v <= 2*time.Second; v = v*21/20 + 1 {
		got := level(v, time.Millisecond, time.Second, L)
		if got < prev {
			t.Fatalf("level(%v) = %d is below the level %d of a smaller value", v, got, prev)
		}
		prev = got
	}
	if prev != L-1 {
		t.Fatalf("last level %d, want %d", prev, L-1)
	}
}

func TestLevelOfPowerOfTen(t *testing.T) {
	for _, L := range []int{8, 12, 16, 20, 24, 40, 400} {
		if got := level(100*time.Millisecond, 100*time.Microsecond, time.Second, L); got != 3*L/4 {
			t.Errorf("L=%d: level(100ms) = %d, want %d", L, got, 3*L/4)
		}
	}
	if got := level(10*time.Millisecond, time.Millisecond, time.Second, 24); got != 8 {
		t.Errorf("level(10ms) = %d, want 8", got)
	}
}

func TestLossLadder(t *testing.T) {
	const total = 10000
	tests := []struct {
		lost int
		want rune
	}{
		{0, ' '},
		{1, '▁'}, {99, '▁'},
		{100, '▂'}, {199, '▂'},
		{200, '▃'}, {499, '▃'},
		{500, '▄'}, {999, '▄'},
		{1000, '▅'}, {1999, '▅'},
		{2000, '▆'}, {4999, '▆'},
		{5000, '▇'}, {9999, '▇'},
		{10000, '█'},
	}
	for _, tc := range tests {
		if got := lossGlyph(total-tc.lost, tc.lost); got != tc.want {
			t.Errorf("lost %d of %d: got %q, want %q", tc.lost, total, got, tc.want)
		}
	}
}

func TestHeader(t *testing.T) {
	const w = 100
	empty := series.New(timeout)

	pending := series.New(timeout)
	pending.Send(0, sendTime(0), 1)

	lost := series.New(timeout)
	addOk(lost, 0, 1, ms(10))
	addOk(lost, 1, 1, ms(30))
	addLost(lost, 2, 1)

	failure := series.New(timeout)
	addOk(failure, 0, 1, ms(1.5))
	failure.SendFailure(1, sendTime(1), 1, "network is unreachable")

	tests := []struct {
		name    string
		host    Host
		samples int64
		want    string
	}{
		{"IP literal", host("10.0.0.1", empty), 0,
			"10.0.0.1  last      -  loss        -  min      -  avg      -  max      -"},
		{"no decided sample", host("h", pending), 1,
			"h (10.0.0.1)  last      -  loss        -  min      -  avg      -  max      -"},
		{"lost", host("h", lost), 3,
			"h (10.0.0.1)  last   lost  loss  33.333%  min 10.0ms  avg 20.0ms  max 30.0ms"},
		{"send failure", host("h", failure), 2,
			"h (10.0.0.1)  last send: network is unreachable  loss  50.000%  min 1.50ms  avg 1.50ms  max 1.50ms"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := rowText(Frame(testInput(w, 5, 1, tc.samples, tc.host))[0])
			if strings.TrimRight(got, " ") != tc.want {
				t.Fatalf("\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestHeaderValueWidthDoesNotMoveNextField(t *testing.T) {
	short := series.New(timeout)
	addOk(short, 0, 1, ms(212))
	addOk(short, 1, 1, ms(2))
	long := series.New(timeout)
	addOk(long, 0, 1, ms(2))
	addOk(long, 1, 1, ms(212))

	want := []string{
		"h (10.0.0.1)  last 2.00ms  loss   0.000%  min 2.00ms  avg  107ms  max  212ms",
		"h (10.0.0.1)  last  212ms  loss   0.000%  min 2.00ms  avg  107ms  max  212ms",
	}
	for i, s := range []*series.Series{short, long} {
		got := strings.TrimRight(rowText(Frame(testInput(80, 5, 1, 2, host("h", s)))[0]), " ")
		if got != want[i] {
			t.Errorf("\n got %q\nwant %q", got, want[i])
		}
	}
}

func TestHeaderCutAtNarrowWidth(t *testing.T) {
	s := series.New(timeout)
	addOk(s, 0, 1, 350*time.Microsecond)
	got := rowText(Frame(testInput(27, 5, 1, 1, host("хост", s)))[0])
	if want := "хост (10.0.0.1)  last  350µ"; got != want {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
}

func TestLayout(t *testing.T) {
	// The session starts at the beginning of an hour: 60 minutes are one hour.
	// A box pane with fewer than 2 buckets has width 0 and no separator.
	tests := []struct {
		w                    int
		minuteCount          int64
		hourW, minuteW, rawW int
	}{
		{26, 1, 0, 0, 20},
		{26, 2, 0, 4, 15},
		{26, 3, 0, 6, 13},
		{26, 4, 0, 6, 13},
		{26, 60, 0, 6, 13},
		{26, 120, 4, 6, 8},
		{26, 180, 6, 6, 6},
		{31, 1, 0, 0, 25},
		{31, 240, 6, 6, 11},
		{200, 1, 0, 0, 194},
		{200, 31, 0, 62, 131},
		{200, 32, 0, 64, 129},
		{200, 33, 0, 64, 129},
		{200, 12 * 60, 24, 64, 104},
		{200, 32 * 60, 64, 64, 64},
		{200, 33 * 60, 64, 64, 64},
		{201, 1, 0, 0, 195},
		{201, 32 * 60, 64, 64, 65},
	}
	for _, tc := range tests {
		t.Run(fmt.Sprintf("W=%d minutes=%d", tc.w, tc.minuteCount), func(t *testing.T) {
			m := utcMinute(12, 59)
			in := testInput(tc.w, 5, m, 0, host("h", series.New(timeout)))
			in.FirstMinute = m - (tc.minuteCount - 1)
			const lossRow = 3
			var seps []int
			for col, c := range Frame(in)[lossRow] {
				if c.Rune == '│' {
					seps = append(seps, col)
				}
			}
			// Only the hour pane can be hidden alone: 2 hours span at least 2 minutes.
			var got [3]int
			switch len(seps) {
			case 0:
				got = [3]int{0, 0, tc.w - hourX}
			case 1:
				got = [3]int{0, seps[0] - hourX, tc.w - seps[0] - 1}
			case 2:
				got = [3]int{seps[0] - hourX, seps[1] - seps[0] - 1, tc.w - seps[1] - 1}
			default:
				t.Fatalf("loss row has separators in columns %v, want at most two", seps)
			}
			if want := [3]int{tc.hourW, tc.minuteW, tc.rawW}; got != want {
				t.Fatalf("hour, minute, raw pane widths = %v, want %v", got, want)
			}
		})
	}
}

func TestTimeLabels(t *testing.T) {
	plus0545 := time.FixedZone("+0545", 5*3600+45*60)
	tests := []struct {
		name      string
		width     int
		minute    int64
		hourCount int64
		zone      *time.Location
		want      string
	}{
		// At 38 columns with one hour the hour pane is hidden and the minute pane is columns 6–15.
		{"tick with its text", 38, utcMinute(13, 13), 1, time.UTC,
			spaces(9) + "╵13:10" + spaces(23)},
		{"tick with no text, the text does not fit", 38, utcMinute(13, 12), 1, time.UTC,
			spaces(11) + "╵" + spaces(26)},
		{"newest minute slot with a tick only", 38, utcMinute(13, 10), 1, time.UTC,
			spaces(15) + "╵" + spaces(22)},
		// 12:18 UTC is 18:03 at +05:45, and hour 12 UTC starts at 17:45 there.
		{"minute label at a 45-minute offset", 38, utcMinute(12, 18), 1, plus0545,
			spaces(9) + "╵18:00" + spaces(23)},
		// With two hours the hour pane is columns 6–9.
		{"hour tick with no text", 38, utcMinute(12, 18), 2, time.UTC,
			spaces(9) + "╵" + spaces(28)},
		// At 80 columns with the hour pane at the cap: hour pane 6–29 (hours 2–13), minute pane 31–54.
		{"hour labels at hours divisible by 4", 80, utcMinute(13, 5), 20, time.UTC,
			spaces(11) + "╵04:00  ╵08:00  ╵" + spaces(16) + "╵13:00" + spaces(30)},
		// Hours 3, 7 and 11 UTC start at 08:45, 12:45 and 16:45 at +05:45. 13:05 UTC is 18:50 there.
		{"hour labels at a 45-minute offset", 80, utcMinute(13, 5), 20, plus0545,
			spaces(9) + "╵08:45  ╵12:45  ╵" + spaces(8) + "╵18:40" + spaces(14) + "╵" + spaces(25)},
		// utcMinute(24+hh, mm) is hh:mm on 25.11.
		{"hour slot at midnight shows the date", 80, utcMinute(24+5, 5), 20, time.UTC,
			spaces(11) + "╵20:00  ╵25.11  ╵" + spaces(16) + "╵05:00" + spaces(30)},
		{"minute slot at 00:00 shows the date", 38, utcMinute(24+0, 3), 1, time.UTC,
			spaces(7) + "╵25.11" + spaces(25)},
		{"minute slot at 00:10 keeps the time", 38, utcMinute(24+0, 13), 1, time.UTC,
			spaces(9) + "╵00:10" + spaces(23)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := testInput(tc.width, 5, tc.minute, 0, host("h", series.New(timeout)))
			in.FirstMinute = 60 * (series.HourOf(tc.minute) - (tc.hourCount - 1))
			in.Zone = tc.zone
			if got := rowText(Frame(in)[4]); got != tc.want {
				t.Fatalf("\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestSecondLabels(t *testing.T) {
	plus0545 := time.FixedZone("+0545", 5*3600+45*60)
	noon := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		interval  time.Duration
		firstSend time.Time
		zone      *time.Location
		want      string
	}{
		// At 38 columns in the first minute the raw pane is columns 6–37, one column for each pair.
		{"ticks with their text", 200 * time.Millisecond, noon.Add(time.Second), time.UTC,
			spaces(16) + "╵12:00:05" + spaces(4) + "╵12:00:10"},
		{"tick with no text, the text does not fit", 200 * time.Millisecond, noon.Add(ms(600)), time.UTC,
			spaces(17) + "╵12:00:05" + spaces(4) + "╵" + spaces(7)},
		// 12:00 UTC is 17:45 at +05:45. The 30-minute steps start at :00 and :30 there.
		{"step at a 45-minute offset", time.Minute, noon, plus0545,
			spaces(14) + "╵18:00:00" + spaces(6) + "╵18:30:00"},
		{"interval too long for the largest step", 4 * time.Minute, noon, time.UTC, spaces(38)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			const samples = 64
			m := utcMinute(12, 0)
			s := series.New(timeout)
			for n := range int64(samples) {
				s.Send(n, tc.firstSend.Add(time.Duration(n)*tc.interval), m)
			}
			in := testInput(38, 5, m, samples, host("h", s))
			in.Interval = tc.interval
			in.Zone = tc.zone
			if got := rowText(Frame(in)[4]); got != tc.want {
				t.Fatalf("\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// On 2026-03-29 at 01:00 UTC, Antarctica/Troll changes from +00 to +02. Hours 0 and 2 UTC are
// 00:00 and 04:00 there, two slots apart, so the tick of 04:00 cuts the date of 00:00.
func TestTimeLabelsAtZoneOffsetChange(t *testing.T) {
	troll, err := time.LoadLocation("Antarctica/Troll")
	if err != nil {
		t.Fatal(err)
	}
	minute := time.Date(2026, 3, 29, 6, 5, 0, 0, time.UTC).Unix() / 60
	in := testInput(80, 5, minute, 0, host("h", series.New(timeout)))
	in.FirstMinute = minute - 19*60
	in.Zone = troll
	want := spaces(9) + "╵20:00  ╵29.╵04:00  ╵" + spaces(14) + "╵08:00" + spaces(30)
	if got := rowText(Frame(in)[4]); got != want {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
}

// stabilitySeries has decided samples 0…count−1, 40 for each minute, the last minute is newest.
func stabilitySeries(count int64, newest int64) *series.Series {
	s := series.New(timeout)
	for n := range count {
		minute := newest - (count-1)/40 + n/40
		if n%7 == 3 {
			addLost(s, n, minute)
		} else {
			addOk(s, n, minute, time.Duration(1+(n*37)%900)*time.Millisecond)
		}
	}
	return s
}

func TestStability(t *testing.T) {
	const (
		w, h    = 47, 7 // third = 13, G = 4, one hour, the minute pane at the cap of 6 slots
		minuteX = hourX // the hour pane is hidden
		minuteW = 12
		rawX    = 19
		rawW    = 28
		S       = 180
	)
	minute := utcMinute(12, 5)
	s := stabilitySeries(S+2, minute)
	frame := func(minute, samples int64) [][]Cell {
		in := testInput(w, h, minute, samples, host("h", s))
		in.FirstMinute = utcMinute(12, 0)
		return Frame(in)
	}
	before := frame(minute, S)
	after := frame(minute, S+2)
	nextMinute := frame(minute+1, S+2)

	minuteDrawn, rawDrawn := 0, 0
	for row := 1; row <= 5; row++ {
		for c := range rawW - 1 {
			if after[row][rawX+c] != before[row][rawX+c+1] {
				t.Errorf("row %d: raw cell %d after S+2 is %v, cell %d before is %v",
					row, c, after[row][rawX+c], c+1, before[row][rawX+c+1])
			}
		}
		for c := range rawW {
			if before[row][rawX+c].Rune != ' ' {
				rawDrawn++
			}
		}
		for c := range minuteW {
			if after[row][minuteX+c] != before[row][minuteX+c] {
				t.Errorf("row %d: minute column %d changed in the same minute", row, c)
			}
			if before[row][minuteX+c].Rune != ' ' {
				minuteDrawn++
			}
		}
		for c := range minuteW - 2 {
			if nextMinute[row][minuteX+c] != after[row][minuteX+c+2] {
				t.Errorf("row %d: minute column %d in the next minute is %v, column %d before is %v",
					row, c, nextMinute[row][minuteX+c], c+2, after[row][minuteX+c+2])
			}
		}
		for c := minuteW - 2; c < minuteW; c++ {
			if nextMinute[row][minuteX+c] != (Cell{Rune: ' '}) {
				t.Errorf("row %d: minute column %d of the new minute is not empty", row, c)
			}
		}
	}
	if minuteDrawn == 0 || rawDrawn == 0 {
		t.Fatal("the panes are empty, the test proves nothing")
	}
}

func TestRawPaneDoesNotDependOnHourCount(t *testing.T) {
	const (
		w, h = 47, 7 // third = 13, the cap is 6 hours
		rawX = 32    // with both box panes at the cap
	)
	minute := utcMinute(12, 5)
	s := stabilitySeries(300, minute)
	ref := Frame(testInput(w, h, minute, 300, host("h", s)))
	if !slices.ContainsFunc(ref[1:5], func(row []Cell) bool { return row[rawX].Rune != ' ' }) {
		t.Fatal("the first raw column is empty, the test proves nothing")
	}
	for hourCount := int64(2); hourCount <= 8; hourCount++ {
		in := testInput(w, h, minute, 300, host("h", s))
		in.FirstMinute = minute - 60*(hourCount-1)
		got := Frame(in)
		for row := 1; row < h; row++ {
			for col := rawX; col < w; col++ {
				if got[row][col] != ref[row][col] {
					t.Errorf("hours %d: row %d column %d is %v, with one hour it is %v",
						hourCount, row, col, got[row][col], ref[row][col])
				}
			}
		}
	}
}

func TestMinuteSlotsDoNotDependOnPaneWidth(t *testing.T) {
	const (
		w, h        = 80, 5 // third = 24, the cap is 12 slots
		labelRow    = 4
		narrowSlots = 6
		narrowLastX = 17 // the minute pane is columns 6–17 with 6 slots, 6–29 with 12 slots
		wideLastX   = 29
	)
	minute := utcMinute(12, 13)
	s := stabilitySeries(40*24, minute)
	frame := func(firstMinute int64) [][]Cell {
		in := testInput(w, h, minute, 0, host("h", s))
		in.FirstMinute = firstMinute
		return Frame(in)
	}
	narrow := frame(minute - (narrowSlots - 1))
	wide := frame(utcMinute(12, 0))
	if narrow[labelRow][narrowLastX-6].Rune != '╵' || narrow[1][narrowLastX].Rune == ' ' {
		t.Fatal("no label or no box in the narrow pane, the test proves nothing")
	}
	for d := range 2 * narrowSlots {
		for row := 1; row <= labelRow; row++ {
			if narrow[row][narrowLastX-d] != wide[row][wideLastX-d] {
				t.Errorf("row %d, %d columns left of the pane end: narrow %v, wide %v",
					row, d, narrow[row][narrowLastX-d], wide[row][wideLastX-d])
			}
		}
	}
}

func TestHourPaneMovesOnlyWithTheHour(t *testing.T) {
	const (
		w, h        = 50, 5 // third = 14, the cap is 7 hours
		hourWInHour = 6     // hours 10, 11 and 12
	)
	first := utcMinute(10, 20)
	s := series.New(timeout)
	addOk(s, 0, utcMinute(10, 30), ms(2))
	addOk(s, 1, utcMinute(11, 0), ms(20))
	addLost(s, 2, utcMinute(12, 59))
	addOk(s, 3, utcMinute(12, 59), ms(200))
	addOk(s, 4, utcMinute(13, 40), ms(600))
	frame := func(minute int64) [][]Cell {
		in := testInput(w, h, minute, 0, host("h", s))
		in.FirstMinute = first
		return Frame(in)
	}
	last := frame(utcMinute(13, 59))
	// The hour pane is hidden before 11:00.
	for _, m := range []int64{utcMinute(11, 0), utcMinute(12, 30), utcMinute(13, 59)} {
		got := frame(m)
		for hour := first / 60; hour <= m/60; hour++ {
			col := hourX + 2*int(hour-first/60) + 1
			if last[1][col] == (Cell{Rune: ' '}) && last[2][col] == (Cell{Rune: ' '}) {
				t.Fatalf("hour %d has no box, the test proves nothing", hour-first/60)
			}
			for row := 1; row < h; row++ {
				if got[row][col] != last[row][col] {
					t.Errorf("minute %d: hour %d row %d is %v, at 13:59 it is %v",
						m-first, hour-first/60, row, got[row][col], last[row][col])
				}
			}
		}
	}
	early, late := frame(utcMinute(12, 0)), frame(utcMinute(12, 59))
	for row := 1; row < h; row++ {
		for col := hourX; col < hourX+hourWInHour; col++ {
			if early[row][col] != late[row][col] {
				t.Errorf("row %d column %d changed in the same hour", row, col)
			}
		}
	}
}

func TestRawPaneWiderThanSampleRing(t *testing.T) {
	const (
		width   = 2062 // rawW = 2050 pairs, more than the ring holds
		height  = 5
		samples = 5000
		minute  = 1
		lossRow = 3 // rows: header, two graph rows, loss row, time labels
	)
	s := series.New(timeout)
	for n := range int64(samples - 2) {
		if n%3 == 0 {
			addLost(s, n, minute)
		} else {
			addOk(s, n, minute, ms(10))
		}
	}
	s.Send(samples-2, sendTime(samples-2), minute)
	s.Send(samples-1, sendTime(samples-1), minute)

	in := testInput(width, height, minute, samples, host("a", s))
	cells := Frame(in)

	const rawX = hourX // both box panes are hidden
	const rawW = width - rawX
	newestPair := int64(samples-1) / 2
	oldestRingPair := int64(samples-4096) / 2
	if 2*rawW <= 4096 || int64(samples) <= 4096 {
		t.Fatalf("test does not make the pane wider than the ring: rawW %d", rawW)
	}
	for c := range rawW {
		pair := newestPair - int64(rawW-1-c)
		if pair >= oldestRingPair {
			break
		}
		for row := 1; row <= lossRow; row++ {
			if got := cells[row][rawX+c]; got != (Cell{Rune: emptyCell}) {
				t.Fatalf("pair %d out of the ring: row %d has %q, want empty", pair, row, got.Rune)
			}
		}
	}
	firstRingCol := rawX + int(oldestRingPair-(newestPair-int64(rawW-1)))
	if cells[lossRow-1][firstRingCol].Rune == emptyCell {
		t.Error("oldest pair in the ring has no dots")
	}
	lastCol := width - 1
	for row := 1; row <= lossRow; row++ {
		if got := cells[row][lastCol]; got != (Cell{Rune: emptyCell}) {
			t.Errorf("pending pair: row %d has %q, want empty", row, got.Rune)
		}
	}
}

func TestLiveTimeLabelRowHasNoCornerDate(t *testing.T) {
	minute := utcMinute(24+5, 5)
	in := testInput(80, 5, minute, 0, host("h", series.New(timeout)))
	in.FirstMinute = utcMinute(12, 0)
	in.Anchor = minute
	row := Frame(in)[4]
	for col := range hourX {
		if row[col].Rune != emptyCell {
			t.Errorf("column %d is %q, want blank", col, row[col].Rune)
		}
	}
}

func TestHistorySlots(t *testing.T) {
	tests := []struct{ w, slots, leftmostX int }{
		{26, 10, 7},
		{27, 11, 6},
		{120, 57, 7},
		{200, 97, 7},
	}
	for _, tc := range tests {
		t.Run(fmt.Sprintf("W=%d", tc.w), func(t *testing.T) {
			if got := HistorySlots(tc.w); got != tc.slots {
				t.Fatalf("HistorySlots(%d) = %d, want %d", tc.w, got, tc.slots)
			}
			const anchor, bottomGraphRow = 100000, 2
			s := series.New(timeout)
			addOk(s, 0, anchor-int64(tc.slots-1), ms(2)) // level 0
			frame := Frame(historyInput(tc.w, 5, Minutes, anchor, host("h", s)))
			for i, row := range frame {
				if len(row) != tc.w {
					t.Fatalf("row %d has %d columns, want %d", i, len(row), tc.w)
				}
			}
			for col := hourX; col < tc.w; col++ {
				want := emptyCell
				if col == tc.leftmostX {
					want = '⢀'
				}
				if got := frame[bottomGraphRow][col].Rune; got != want {
					t.Errorf("column %d is %q, want %q", col, got, want)
				}
			}
		})
	}
}

func TestHistoryAnchorInThePast(t *testing.T) {
	anchor := series.HourOf(utcMinute(12, 0))
	s := series.New(timeout)
	for n, hour := range []int64{anchor - 3, anchor - 2, anchor - 1, anchor, anchor + 1, anchor + 2} {
		addLost(s, int64(n), 60*hour)
	}
	got := rowText(Frame(historyInput(26, 5, Hours, anchor, host("h", s)))[3])
	if want := " loss" + spaces(14) + "█ █ █ █"; got != want {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
}

func TestHistoryPaneWithOneBucket(t *testing.T) {
	s := series.New(timeout)
	addOk(s, 0, utcMinute(13, 10), ms(2)) // level 0
	frame := Frame(historyInput(26, 5, Hours, series.HourOf(utcMinute(13, 0)), host("h", s)))
	// The slots before the first bucket have no box, and they have their labels.
	want := []string{
		"   1s┤" + spaces(20),
		" 10ms┤" + spaces(19) + "⢀",
		" loss" + spaces(21),
		"24.11  ╵04:00  ╵08:00  ╵  ",
	}
	for i, w := range want {
		if got := rowText(frame[i+1]); got != w {
			t.Errorf("row %d:\n got %q\nwant %q", i+1, got, w)
		}
	}
}

func TestHistoryTimeLabels(t *testing.T) {
	plus0545 := time.FixedZone("+0545", 5*3600+45*60)
	// At 26 columns the slots are in columns 7, 9, …, 25. utcMinute(24+hh, mm) is hh:mm on 25.11.
	tests := []struct {
		name   string
		view   View
		anchor int64
		zone   *time.Location
		want   string
	}{
		// The anchor is 03:00 on 25.11, the oldest slot is 18:00 on 24.11.
		{"hour slot at midnight and the corner show their dates", Hours, series.HourOf(utcMinute(24+3, 0)), time.UTC,
			"24.11" + spaces(6) + "╵20:00  ╵25.11 "},
		{"minute slot at 00:00 shows the date", Minutes, utcMinute(24+0, 5), time.UTC,
			"24.11" + spaces(10) + "╵25.11" + spaces(5)},
		{"minute slot at 00:10 keeps the time", Minutes, utcMinute(24+0, 13), time.UTC,
			"25.11" + spaces(14) + "╵00:10 "},
		// Hour 19 UTC on 24.11 starts at 00:45 on 25.11 at +05:45, hour 13 UTC at 18:45 on 24.11.
		{"hour slot at 00:45 at a 45-minute offset shows the date", Hours, series.HourOf(utcMinute(22, 0)), plus0545,
			"24.11" + spaces(6) + "╵20:45  ╵25.11 "},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := historyInput(26, 5, tc.view, tc.anchor, host("h", series.New(timeout)))
			in.Zone = tc.zone
			if got := rowText(Frame(in)[4]); got != tc.want {
				t.Fatalf("\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// historySeries has count buckets that end at bucket newest, with 0 to 3 samples in each.
// Some samples are lost.
func historySeries(view View, newest int64, count int) *series.Series {
	bucketMinutes := int64(1)
	if view == Hours {
		bucketMinutes = 60
	}
	s := series.New(timeout)
	var n int64
	for b := newest - int64(count) + 1; b <= newest; b++ {
		for i := range b % 4 {
			if (b+i)%7 == 3 {
				addLost(s, n, b*bucketMinutes)
			} else {
				addOk(s, n, b*bucketMinutes, time.Duration(1+(b*37+i*211)%900)*time.Millisecond)
			}
			n++
		}
	}
	return s
}

var historyViews = []struct {
	name string
	view View
}{{"hours", Hours}, {"minutes", Minutes}}

func historyAnchor(view View) int64 {
	if view == Hours {
		return series.HourOf(utcMinute(12, 0))
	}
	return utcMinute(12, 5)
}

func drawn(c Cell) bool { return c.Rune != emptyCell }

func TestHistoryDoesNotDependOnLiveFields(t *testing.T) {
	const w, h = 47, 7
	for _, tc := range historyViews {
		t.Run(tc.name, func(t *testing.T) {
			view := tc.view
			anchor := historyAnchor(view)
			s := historySeries(view, anchor+3, 40)
			sess := s.Session()
			ref := historyInput(w, h, view, anchor, host("h", s))
			ref.Minute, ref.FirstMinute = utcMinute(12, 5), utcMinute(11, 0)
			ref.Samples, ref.Interval = int64(sess.Ok+sess.Lost), 200*time.Millisecond
			other := ref
			other.Minute, other.FirstMinute = utcMinute(12, 5)+100000, 0
			other.Samples, other.Interval = 0, time.Hour
			want, got := Frame(ref), Frame(other)
			if !slices.ContainsFunc(want[1:5], func(row []Cell) bool { return slices.ContainsFunc(row[hourX:], drawn) }) {
				t.Fatal("the pane has no box, the test proves nothing")
			}
			for row := range want {
				for col := range want[row] {
					if got[row][col] != want[row][col] {
						t.Errorf("row %d column %d is %v, want %v", row, col, got[row][col], want[row][col])
					}
				}
			}
		})
	}
}

func TestHistoryAnchorPlusOneMovesEachSlotTwoColumnsLeft(t *testing.T) {
	const (
		w, h     = 47, 7 // G = 4
		lossRow  = 5
		labelRow = 6
	)
	for _, tc := range historyViews {
		t.Run(tc.name, func(t *testing.T) {
			view := tc.view
			anchor := historyAnchor(view)
			s := historySeries(view, anchor+1, 30)
			before := Frame(historyInput(w, h, view, anchor, host("h", s)))
			after := Frame(historyInput(w, h, view, anchor+1, host("h", s)))
			boxCells, ticks := 0, 0
			// Slot k before is slot k+1 after.
			for k := range HistorySlots(w) - 1 {
				col := w - 1 - 2*k
				for row := 1; row <= lossRow; row++ {
					if after[row][col-2] != before[row][col] {
						t.Errorf("slot %d row %d: after is %v, before is %v", k, row, after[row][col-2], before[row][col])
					}
					if drawn(before[row][col]) {
						boxCells++
					}
				}
				tick := before[labelRow][col].Rune == '╵'
				if tickAfter := after[labelRow][col-2].Rune == '╵'; tickAfter != tick {
					t.Errorf("slot %d: tick before is %t, after is %t", k, tick, tickAfter)
				}
				if tick {
					ticks++
				}
			}
			if boxCells == 0 || ticks == 0 {
				t.Fatal("no box or no tick, the test proves nothing")
			}
		})
	}
}
