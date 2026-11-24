package render

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
	"unicode/utf8"

	"pingbox/internal/series"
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
		Min: time.Millisecond, Max: timeout, Zone: time.UTC,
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
	failure.SendFailure(1, 1, "network is unreachable")

	tests := []struct {
		name    string
		host    Host
		samples int64
		want    string
	}{
		{"IP literal", host("10.0.0.1", empty), 0,
			"10.0.0.1  last      -  loss      -  min      -  avg      -  max      -"},
		{"no decided sample", host("h", pending), 1,
			"h (10.0.0.1)  last      -  loss      -  min      -  avg      -  max      -"},
		{"lost", host("h", lost), 3,
			"h (10.0.0.1)  last   lost  loss  33.3%  min 10.0ms  avg 20.0ms  max 30.0ms"},
		{"send failure", host("h", failure), 2,
			"h (10.0.0.1)  last send: network is unreachable  loss  50.0%  min 1.50ms  avg 1.50ms  max 1.50ms"},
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
		"h (10.0.0.1)  last 2.00ms  loss   0.0%  min 2.00ms  avg  107ms  max  212ms",
		"h (10.0.0.1)  last  212ms  loss   0.0%  min 2.00ms  avg  107ms  max  212ms",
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
	tests := []struct {
		w                    int
		hourCount            int64
		hourW, minuteW, rawW int
	}{
		{26, 1, 2, 10, 6},
		{26, 2, 4, 8, 6},
		{26, 3, 6, 6, 6},
		{31, 1, 2, 14, 7},
		{31, 2, 4, 12, 7},
		{31, 3, 6, 10, 7},
		{31, 4, 6, 10, 7},
		{200, 1, 2, 126, 64},
		{200, 12, 24, 104, 64},
		{200, 31, 62, 66, 64},
		{200, 32, 64, 64, 64},
		{200, 33, 64, 64, 64},
		{201, 1, 2, 127, 64},
		{201, 32, 64, 65, 64},
	}
	for _, tc := range tests {
		t.Run(fmt.Sprintf("W=%d hours=%d", tc.w, tc.hourCount), func(t *testing.T) {
			m := utcMinute(12, 5)
			in := testInput(tc.w, 5, m, 0, host("h", series.New(timeout)))
			in.FirstMinute = m - 60*(tc.hourCount-1)
			const lossRow = 3
			var seps []int
			for col, c := range Frame(in)[lossRow] {
				if c.Rune == '│' {
					seps = append(seps, col)
				}
			}
			if len(seps) != 2 {
				t.Fatalf("loss row has separators in columns %v, want two", seps)
			}
			got := [3]int{seps[0] - hourX, seps[1] - seps[0] - 1, tc.w - seps[1] - 1}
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
		// At 26 columns the hour pane is columns 6–7 and the minute pane is columns 9–18.
		{"tick with its text", 26, utcMinute(13, 13), 1, time.UTC,
			spaces(12) + "╵13:10" + spaces(8)},
		{"tick with no text, the text does not fit", 26, utcMinute(13, 12), 1, time.UTC,
			spaces(14) + "╵" + spaces(11)},
		// At 27 columns the minute pane is columns 9–19: slot 5 is in pane column 0.
		{"tick in pane column 0 of an odd pane", 27, utcMinute(13, 15), 1, time.UTC,
			spaces(9) + "╵13:10" + spaces(12)},
		{"newest minute slot with a tick only", 26, utcMinute(13, 10), 1, time.UTC,
			spaces(18) + "╵" + spaces(7)},
		{"hour tick with no text", 26, utcMinute(12, 18), 1, time.UTC,
			spaces(7) + "╵" + spaces(18)},
		// 12:18 UTC is 18:03 at +05:45, and hour 12 UTC starts at 17:45 there.
		{"minute label at a 45-minute offset", 26, utcMinute(12, 18), 1, plus0545,
			spaces(12) + "╵18:00" + spaces(8)},
		// At 80 columns with the hour pane at the cap: hour pane 6–29 (hours 2–13), minute pane 31–54.
		{"hour labels at hours divisible by 4", 80, utcMinute(13, 5), 20, time.UTC,
			spaces(11) + "╵04:00  ╵08:00  ╵" + spaces(16) + "╵13:00" + spaces(30)},
		// Hours 3, 7 and 11 UTC start at 08:45, 12:45 and 16:45 at +05:45. 13:05 UTC is 18:50 there.
		{"hour labels at a 45-minute offset", 80, utcMinute(13, 5), 20, plus0545,
			spaces(9) + "╵08:45  ╵12:45  ╵" + spaces(8) + "╵18:40" + spaces(14) + "╵" + spaces(25)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := testInput(tc.width, 5, tc.minute, 0, host("h", series.New(timeout)))
			in.FirstMinute = tc.minute - 60*(tc.hourCount-1)
			in.Zone = tc.zone
			if got := rowText(Frame(in)[4]); got != tc.want {
				t.Fatalf("\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// On 2026-03-29 at 01:00 UTC, Antarctica/Troll changes from +00 to +02. Hours 0 and 2 UTC are
// 00:00 and 04:00 there, two slots apart, so the text of 00:00 overlaps the tick of 04:00.
func TestTimeLabelsAtZoneOffsetChange(t *testing.T) {
	troll, err := time.LoadLocation("Antarctica/Troll")
	if err != nil {
		t.Fatal(err)
	}
	minute := time.Date(2026, 3, 29, 6, 5, 0, 0, time.UTC).Unix() / 60
	in := testInput(80, 5, minute, 0, host("h", series.New(timeout)))
	in.FirstMinute = minute - 19*60
	in.Zone = troll
	want := spaces(9) + "╵20:00  ╵00:╵04:00  ╵" + spaces(14) + "╵08:00" + spaces(30)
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
		w, h    = 47, 7 // third = 13, G = 4, one hour
		minuteX = 9
		minuteW = 24
		rawX    = 34
		rawW    = 13
		S       = 180
	)
	minute := utcMinute(12, 5)
	s := stabilitySeries(S+2, minute)
	before := Frame(testInput(w, h, minute, S, host("h", s)))
	after := Frame(testInput(w, h, minute, S+2, host("h", s)))
	nextIn := testInput(w, h, minute+1, S+2, host("h", s))
	nextIn.FirstMinute = minute
	nextMinute := Frame(nextIn)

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

func TestRawPaneAndLastMinuteColumnDoNotDependOnHourCount(t *testing.T) {
	const (
		w, h        = 47, 7 // third = 13, the cap is 6 hours
		lastMinuteX = 32
	)
	minute := utcMinute(12, 5)
	s := stabilitySeries(300, minute)
	ref := Frame(testInput(w, h, minute, 300, host("h", s)))
	if ref[4][lastMinuteX].Rune == ' ' {
		t.Fatal("the last minute column is empty, the test proves nothing")
	}
	for hourCount := int64(2); hourCount <= 8; hourCount++ {
		in := testInput(w, h, minute, 300, host("h", s))
		in.FirstMinute = minute - 60*(hourCount-1)
		got := Frame(in)
		for row := 1; row < h; row++ {
			for col := lastMinuteX; col < w; col++ {
				if got[row][col] != ref[row][col] {
					t.Errorf("hours %d: row %d column %d is %v, with one hour it is %v",
						hourCount, row, col, got[row][col], ref[row][col])
				}
			}
		}
	}
}

func TestMinuteSlotsDoNotDependOnFirstMinute(t *testing.T) {
	const (
		w, h       = 80, 5 // third = 24
		lastX      = 54    // the last column of the minute pane
		labelRow   = 4
		narrowW    = 24 // the hour pane is at the cap
		textLen    = 5
		olderTextX = 32 // in the narrow pane; the text of 12:00 covers it only in the wide pane
	)
	minute := utcMinute(12, 13)
	s := stabilitySeries(40*24, minute)
	wide := Frame(testInput(w, h, minute, 0, host("h", s)))
	narrowIn := testInput(w, h, minute, 0, host("h", s))
	narrowIn.FirstMinute = minute - 20*60
	narrow := Frame(narrowIn)
	if wide[labelRow][olderTextX] == narrow[labelRow][olderTextX] {
		t.Fatal("no older text in the columns of the narrow pane, the test proves nothing")
	}

	for k := range narrowW / 2 {
		col := lastX - 2*k
		for row := 1; row < labelRow; row++ {
			if wide[row][col] != narrow[row][col] {
				t.Errorf("slot %d row %d: wide %v, narrow %v", k, row, wide[row][col], narrow[row][col])
			}
		}
		if time.Unix((minute-int64(k))*60, 0).UTC().Minute()%10 != 0 {
			continue
		}
		for c := col; c <= min(col+textLen, lastX); c++ {
			if wide[labelRow][c] != narrow[labelRow][c] {
				t.Errorf("slot %d label column %d: wide %v, narrow %v", k, c, wide[labelRow][c], narrow[labelRow][c])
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
	for _, m := range []int64{first, utcMinute(10, 59), utcMinute(11, 0), utcMinute(12, 30), utcMinute(13, 59)} {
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
		width   = 6155 // rawW = 2049 pairs, more than the ring holds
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

	const rawW = (width - 8) / 3
	const rawX = width - rawW
	newestPair := int64(samples-1) / 2
	oldestRingPair := int64(samples-4096) / 2
	if 2*rawW <= 4096 || int64(samples) <= 4096 {
		t.Fatalf("test does not make the pane wider than the ring: rawW %d", rawW)
	}
	if cells[lossRow][rawX-1].Rune != '│' {
		t.Fatalf("no separator in column %d", rawX-1)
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
