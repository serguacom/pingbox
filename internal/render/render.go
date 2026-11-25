// Package render makes one frame from the data of all hosts. It is a pure function and does
// not know the terminal library.
package render

import (
	"fmt"
	"math"
	"net/netip"
	"time"

	"pingbox/internal/series"
)

// Cell holds one rune. Red is the only colour other than the default.
type Cell struct {
	Rune rune
	Red  bool
}

type Host struct {
	Name   string // the host argument
	Addr   netip.Addr
	Series *series.Series
}

type Input struct {
	Hosts         []Host // one or more
	Width, Height int
	Minute        int64         // the current minute number
	FirstMinute   int64         // the minute of the first tick; not more than Minute
	Samples       int64         // the sample count S
	Interval      time.Duration // between ticks; sets the step of the raw-pane labels
	Min, Max      time.Duration
	Zone          *time.Location // for the time labels
}

const (
	labelW    = 5 // columns 0–4
	axisX     = labelW
	hourX     = axisX + 1
	fixedW    = hourX + 2 // the scale label, the axis and the two separators
	minThird  = 6
	minGraphH = 2
	minBoxes  = 2 // a box pane with fewer buckets is hidden
	emptyCell = ' '
	dotRows   = 4 // in one Braille cell
)

// The raw pane uses the smallest step that keeps its labels apart.
var secondSteps = []time.Duration{
	time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second, 15 * time.Second, 30 * time.Second,
	time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute,
	time.Hour,
}

// Braille dot bits for dot rows 0 (bottom) to 3 (top).
var (
	leftDots  = [dotRows]rune{0x40, 0x04, 0x02, 0x01}
	rightDots = [dotRows]rune{0x80, 0x20, 0x10, 0x08}
)

// Frame returns Height rows of Width cells.
func Frame(in Input) [][]Cell {
	cells := make([][]Cell, in.Height)
	for i := range cells {
		cells[i] = make([]Cell, in.Width)
		for j := range cells[i] {
			cells[i][j].Rune = emptyCell
		}
	}
	p := painter{in: in, cells: cells}
	bandH := (in.Height - 1) / len(in.Hosts)
	p.graphH = bandH - 2
	third := (in.Width - fixedW) / 3
	if p.graphH < minGraphH || third < minThird {
		p.text(0, 0, fmt.Sprintf("need %dx%d", fixedW+3*minThird, 4*len(in.Hosts)+1), false)
		return cells
	}
	p.levels = dotRows * p.graphH
	paneW := func(count int64) int {
		if count < minBoxes {
			return 0
		}
		return int(min(2*count, int64(2*(third/2))))
	}

	hour := series.HourOf(in.Minute)
	p.hours = boxPane{
		x:       hourX,
		w:       paneW(hour - series.HourOf(in.FirstMinute) + 1),
		current: hour,
		seconds: int64(time.Hour / time.Second),
		lookup:  (*series.Series).HourBox,
		labeled: func(start time.Time) bool { return start.Hour()%4 == 0 },
	}
	p.minutes = boxPane{
		x:       p.hours.next(),
		w:       paneW(in.Minute - in.FirstMinute + 1),
		current: in.Minute,
		seconds: 60,
		lookup:  (*series.Series).Box,
		labeled: func(start time.Time) bool { return start.Minute()%10 == 0 },
	}
	p.rawX = p.minutes.next()
	p.rawW = in.Width - p.rawX

	for i, h := range in.Hosts {
		p.band(i*bandH, h)
	}
	labelRow := len(in.Hosts) * bandH
	p.timeLabels(labelRow, p.hours)
	p.timeLabels(labelRow, p.minutes)
	p.secondLabels(labelRow)
	return cells
}

// boxPane is the hour pane or the minute pane. Slot k shows bucket current−k.
type boxPane struct {
	x, w    int
	current int64
	seconds int64 // the length of one bucket
	lookup  func(*series.Series, int64) (series.Box, bool)
	labeled func(start time.Time) bool
}

func (b boxPane) slots() int { return (b.w + 1) / 2 }

func (b boxPane) hidden() bool { return b.w == 0 }

// next gives the first column after the pane and its separator.
func (b boxPane) next() int {
	if b.hidden() {
		return b.x
	}
	return b.x + b.w + 1
}

// col gives the screen column of the box of slot k.
func (b boxPane) col(k int) int { return b.x + b.w - 1 - 2*k }

type painter struct {
	in             Input
	cells          [][]Cell
	graphH, levels int
	hours, minutes boxPane
	rawX, rawW     int
}

func (p *painter) text(row, col int, s string, red bool) {
	if row >= len(p.cells) {
		return
	}
	for _, r := range s {
		if col >= len(p.cells[row]) {
			return
		}
		p.cells[row][col] = Cell{Rune: r, Red: red}
		col++
	}
}

func (p *painter) band(top int, h Host) {
	p.text(top, 0, header(h), false)
	lossRow := top + p.graphH + 1
	for _, pane := range []boxPane{p.hours, p.minutes} {
		if pane.hidden() {
			continue
		}
		for row := top + 1; row <= lossRow; row++ {
			p.cells[row][pane.x+pane.w].Rune = '│'
		}
	}
	p.text(lossRow, 0, fmt.Sprintf("%*s", labelW, "loss"), false)
	p.scaleLabels(top)
	p.boxes(top, h.Series, p.hours)
	p.boxes(top, h.Series, p.minutes)
	p.rawPane(top, h.Series)
}

func (p *painter) level(v time.Duration) int { return level(v, p.in.Min, p.in.Max, p.levels) }

// dot lights one dot of the Braille cell at screen column col and graph level k.
func (p *painter) dot(top, col, k int, dots *[dotRows]rune) {
	c := &p.cells[top+p.graphH-k/dotRows][col]
	if c.Rune == emptyCell {
		c.Rune = 0x2800
	}
	c.Rune |= dots[k%dotRows]
}

func (p *painter) scaleLabels(top int) {
	for row := top + 1; row <= top+p.graphH; row++ {
		p.cells[row][axisX].Rune = '│'
	}
	// Ascending order, so that the largest value on a row stays.
	for v := time.Duration(1); v <= p.in.Max; v *= 10 {
		if v >= p.in.Min {
			p.text(top+p.graphH-p.level(v)/dotRows, 0, fmt.Sprintf("%*s┤", labelW, scaleLabel(v)), false)
		}
	}
}

func scaleLabel(v time.Duration) string {
	switch {
	case v < time.Millisecond:
		return fmt.Sprintf("%dµs", v/time.Microsecond)
	case v < time.Second:
		return fmt.Sprintf("%dms", v/time.Millisecond)
	}
	return fmt.Sprintf("%ds", v/time.Second)
}

func (p *painter) rawPane(top int, s *series.Series) {
	if p.in.Samples == 0 {
		return
	}
	newest := (p.in.Samples - 1) / 2
	for c := range p.rawW {
		pair := newest - int64(p.rawW-1-c)
		if pair < 0 {
			continue
		}
		col := p.rawX + c
		evenLost := p.sample(top, col, s, 2*pair, &leftDots)
		oddLost := p.sample(top, col, s, 2*pair+1, &rightDots)
		var mark rune
		switch {
		case evenLost && oddLost:
			mark = '█'
		case evenLost:
			mark = '▌'
		case oddLost:
			mark = '▐'
		default:
			continue
		}
		p.cells[top+p.graphH+1][col] = Cell{Rune: mark, Red: true}
	}
}

// sample draws sample n in one dot column and reports whether it is lost.
func (p *painter) sample(top, col int, s *series.Series, n int64, dots *[dotRows]rune) bool {
	smp, ok := s.Sample(n)
	if !ok {
		return false
	}
	if smp.State == series.Ok {
		for k := range p.level(smp.RTT) + 1 {
			p.dot(top, col, k, dots)
		}
	}
	return smp.State == series.Lost
}

func (p *painter) boxes(top int, s *series.Series, pane boxPane) {
	for k := range pane.slots() {
		b, ok := pane.lookup(s, pane.current-int64(k))
		if !ok {
			continue
		}
		col := pane.col(k)
		if b.Ok > 0 {
			p.box(top, col, b)
		}
		if g := lossGlyph(b.Ok, b.Lost); g != emptyCell {
			p.cells[top+p.graphH+1][col] = Cell{Rune: g, Red: true}
		}
	}
}

func (p *painter) box(top, col int, b series.Box) {
	median, q1, q3 := p.level(b.Median), p.level(b.Q1), p.level(b.Q3)
	for k := p.level(b.Min); k <= p.level(b.Max); k++ {
		switch {
		case k == median:
			p.dot(top, col, k, &rightDots)
		case k >= q1 && k <= q3:
			p.dot(top, col, k, &leftDots)
			p.dot(top, col, k, &rightDots)
		default:
			p.dot(top, col, k, &leftDots)
		}
	}
}

func (p *painter) timeLabels(row int, pane boxPane) {
	end := pane.x + pane.w
	// Oldest slot first, so that the tick of a newer slot replaces the text of an older one.
	for k := pane.slots() - 1; k >= 0; k-- {
		start := time.Unix((pane.current-int64(k))*pane.seconds, 0).In(p.in.Zone)
		if !pane.labeled(start) {
			continue
		}
		p.label(row, pane.col(k), end, start.Format("15:04"))
	}
}

// secondLabels labels each raw-pane column whose first sample is the first one at or after a
// step boundary. The send times of the first host give the sample times.
func (p *painter) secondLabels(row int) {
	const format = "15:04:05"
	step, ok := secondStep(p.in.Interval, len(format)+2)
	if !ok || p.in.Samples == 0 {
		return
	}
	s := p.in.Hosts[0].Series
	newest := (p.in.Samples - 1) / 2
	for c := range p.rawW {
		pair := newest - int64(p.rawW-1-c)
		first, ok := s.Sample(2 * pair)
		prev, prevOK := s.Sample(2*pair - 2)
		if !ok || !prevOK {
			continue
		}
		start := wallStepStart(first.SendTime, step, p.in.Zone)
		if start.Equal(wallStepStart(prev.SendTime, step, p.in.Zone)) {
			continue
		}
		p.label(row, p.rawX+c, p.in.Width, start.Format(format))
	}
}

// secondStep returns false when no step is gap columns or more of two samples each.
func secondStep(interval time.Duration, gap int) (time.Duration, bool) {
	for _, step := range secondSteps {
		if step >= time.Duration(2*gap)*interval {
			return step, true
		}
	}
	return 0, false
}

// wallStepStart gives the start of the step that holds t on the wall clock of the zone.
func wallStepStart(t time.Time, step time.Duration, zone *time.Location) time.Time {
	_, offset := t.In(zone).Zone()
	wall := t.Unix() + int64(offset)
	return time.Unix(wall-wall%int64(step/time.Second)-int64(offset), 0).In(zone)
}

// label draws a tick and, when it fits before column end, the text right of the tick.
func (p *painter) label(row, col, end int, text string) {
	p.cells[row][col].Rune = '╵'
	if col+len(text) < end {
		p.text(row, col+1, text, false)
	}
}

func header(h Host) string {
	last := fmt.Sprintf("%6s", "-")
	if l, ok := h.Series.Last(); ok {
		switch l.Kind {
		case series.LastRTT:
			last = fmt.Sprintf("%6s", FormatDuration(l.RTT))
		case series.LastLost:
			last = fmt.Sprintf("%6s", "lost")
		case series.LastSendFailure:
			last = "send: " + l.Err
		}
	}
	sess := h.Series.Session()
	minRTT, avgRTT, maxRTT := "-", "-", "-"
	if sess.Ok > 0 {
		minRTT, avgRTT, maxRTT = FormatDuration(sess.Min), FormatDuration(sess.Avg), FormatDuration(sess.Max)
	}
	return fmt.Sprintf("%s  last %s  loss %8s  min %6s  avg %6s  max %6s",
		HostTitle(h.Name, h.Addr), last, FormatPercent(sess.Lost, sess.Ok+sess.Lost), minRTT, avgRTT, maxRTT)
}

// level maps v to 0…levels−1 on a logarithmic scale from lo to hi.
func level(v, lo, hi time.Duration, levels int) int {
	switch {
	case v <= lo:
		return 0
	case v >= hi:
		return levels - 1
	}
	// 1e-9 keeps a power of ten on its exact level when the quotient is just below an integer.
	k := int(math.Floor(math.Log(float64(v)/float64(lo))/math.Log(float64(hi)/float64(lo))*float64(levels) + 1e-9))
	return min(k, levels-1)
}

func lossGlyph(ok, lost int) rune {
	total := ok + lost
	switch {
	case lost == 0:
		return emptyCell
	case 100*lost < total:
		return '▁'
	case 50*lost < total:
		return '▂'
	case 20*lost < total:
		return '▃'
	case 10*lost < total:
		return '▄'
	case 5*lost < total:
		return '▅'
	case 2*lost < total:
		return '▆'
	case lost < total:
		return '▇'
	}
	return '█'
}
