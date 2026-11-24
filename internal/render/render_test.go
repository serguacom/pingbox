package render

import (
	"net/netip"
	"strings"
	"testing"
	"time"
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
		Hosts: hosts, Width: w, Height: h, Minute: minute, Samples: samples,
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

func TestTimeLabels(t *testing.T) {
	plus0545 := time.FixedZone("+0545", 5*3600+45*60)
	tests := []struct {
		name   string
		width  int
		minute int64
		zone   *time.Location
		want   string
	}{
		// 12:18 UTC is 18:03 at +05:45, so slot 3 is 18:00 there and 12:15 in UTC.
		{"45-minute offset", 27, utcMinute(12, 18), plus0545, "         18:00             "},
		{"same minute in UTC", 27, utcMinute(12, 18), time.UTC, "                           "},
		// leftW is 21: slot 10 (12:00) starts at pane column 0, slot 0 (12:10) is cut by the pane edge.
		{"cut by the pane edge", 49, utcMinute(12, 10), time.UTC,
			"      12:00                                      "},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := testInput(tc.width, 5, tc.minute, 0, host("h", series.New(timeout)))
			in.Zone = tc.zone
			if got := rowText(Frame(in)[4]); got != tc.want {
				t.Fatalf("\n got %q\nwant %q", got, tc.want)
			}
		})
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
		w, h   = 47, 7 // leftW = rightW = 20, G = 4
		leftX  = 6
		leftW  = 20
		rightX = 27
		rightW = 20
		S      = 180
	)
	minute := utcMinute(12, 5)
	s := stabilitySeries(S+2, minute)
	before := Frame(testInput(w, h, minute, S, host("h", s)))
	after := Frame(testInput(w, h, minute, S+2, host("h", s)))
	nextMinute := Frame(testInput(w, h, minute+1, S+2, host("h", s)))

	leftDrawn, rightDrawn := 0, 0
	for row := 1; row <= 5; row++ {
		for c := range rightW - 1 {
			if after[row][rightX+c] != before[row][rightX+c+1] {
				t.Errorf("row %d: right cell %d after S+2 is %v, cell %d before is %v",
					row, c, after[row][rightX+c], c+1, before[row][rightX+c+1])
			}
		}
		for c := range leftW {
			if after[row][leftX+c] != before[row][leftX+c] {
				t.Errorf("row %d: left column %d changed in the same minute", row, c)
			}
			if before[row][leftX+c].Rune != ' ' {
				leftDrawn++
			}
			if before[row][rightX+c].Rune != ' ' {
				rightDrawn++
			}
		}
		for c := range leftW - 2 {
			if nextMinute[row][leftX+c] != after[row][leftX+c+2] {
				t.Errorf("row %d: left column %d in the next minute is %v, column %d before is %v",
					row, c, nextMinute[row][leftX+c], c+2, after[row][leftX+c+2])
			}
		}
		for c := leftW - 2; c < leftW; c++ {
			if nextMinute[row][leftX+c] != (Cell{Rune: ' '}) {
				t.Errorf("row %d: left column %d of the new minute is not empty", row, c)
			}
		}
	}
	if leftDrawn == 0 || rightDrawn == 0 {
		t.Fatal("the panes are empty, the test proves nothing")
	}
}

func TestRightPaneWiderThanSampleRing(t *testing.T) {
	const (
		width   = 4200 // rightW = 2097 pairs, more than the ring holds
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

	const rightX = leftX + (width-leftX-1)/2 + 1
	rightW := width - rightX
	newestPair := int64(samples-1) / 2
	oldestRingPair := int64(samples-4096) / 2
	if 2*rightW <= 4096 || int64(samples) <= 4096 {
		t.Fatalf("test does not make the pane wider than the ring: rightW %d", rightW)
	}
	for c := range rightW {
		pair := newestPair - int64(rightW-1-c)
		if pair >= oldestRingPair {
			break
		}
		for row := 1; row <= lossRow; row++ {
			if got := cells[row][rightX+c]; got != (Cell{Rune: emptyCell}) {
				t.Fatalf("pair %d out of the ring: row %d has %q, want empty", pair, row, got.Rune)
			}
		}
	}
	firstRingCol := rightX + int(oldestRingPair-(newestPair-int64(rightW-1)))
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
