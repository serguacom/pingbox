// Package render makes one frame from the data of all hosts. It is a pure function and does
// not know the terminal library.
package render

import (
	"fmt"
	"math"
	"net/netip"
	"time"

	"github.com/serguacom/pingbox/internal/series"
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
	View          View
	Anchor        int64 // the bucket in slot 0 of the history pane; not used in the live view
}

// View selects the live panes or one history pane of hour boxes or minute boxes.
type View int

const (
	Live View = iota
	Hours
	Minutes
)

const (
	labelW     = 5 // columns 0–4
	axisX      = labelW
	hourX      = axisX + 1
	fixedW     = hourX + 2 // the scale label, the axis and the two separators
	minThird   = 6
	minGraphH  = 2
	minBoxes   = 2 // a live box pane with fewer buckets is hidden
	emptyCell  = ' '
	dotRows    = 4 // in one Braille cell
	timeLayout = "15:04"
	dateLayout = "02.01"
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
	if in.View == Live {
		p.liveLayout(third)
	} else {
		p.panes = []boxPane{historyPane(in)}
	}

	for i, h := range in.Hosts {
		p.band(i*bandH, h)
	}
	labelRow := len(in.Hosts) * bandH
	for _, pane := range p.panes {
		p.timeLabels(labelRow, pane)
	}
	if in.View == Live {
		p.secondLabels(labelRow)
	} else {
		p.cornerDate(labelRow)
	}
	return cells
}

func (p *painter) liveLayout(third int) {
	paneW := func(count int64) int {
		if count < minBoxes {
			return 0
		}
		return int(min(2*count, int64(2*(third/2))))
	}
	hour := series.HourOf(p.in.Minute)
	hours := hourPane(hourX, paneW(hour-series.HourOf(p.in.FirstMinute)+1), hour)
	minutes := minutePane(hours.next(), paneW(p.in.Minute-p.in.FirstMinute+1), p.in.Minute)
	p.panes = []boxPane{hours, minutes}
	p.rawX = minutes.next()
	p.rawW = p.in.Width - p.rawX
}

// HistorySlots gives the number of slots in a history pane.
func HistorySlots(width int) int { return historyPane(Input{Width: width, View: Hours}).slots() }

// historyPane spans from column hourX to the last column.
func historyPane(in Input) boxPane {
	if in.View == Minutes {
		return minutePane(hourX, in.Width-hourX, in.Anchor)
	}
	return hourPane(hourX, in.Width-hourX, in.Anchor)
}

func hourPane(x, w int, current int64) boxPane {
	return boxPane{x: x, w: w, current: current, seconds: int64(time.Hour / time.Second),
		lookup: (*series.Series).HourBox, label: hourLabel}
}

func minutePane(x, w int, current int64) boxPane {
	return boxPane{x: x, w: w, current: current, seconds: 60,
		lookup: (*series.Series).Box, label: minuteLabel}
}

func hourLabel(start time.Time) string {
	switch {
	case start.Hour() == 0:
		return start.Format(dateLayout)
	case start.Hour()%4 == 0:
		return start.Format(timeLayout)
	}
	return ""
}

func minuteLabel(start time.Time) string {
	switch {
	case start.Hour() == 0 && start.Minute() == 0:
		return start.Format(dateLayout)
	case start.Minute()%10 == 0:
		return start.Format(timeLayout)
	}
	return ""
}

// boxPane is a box pane of the live view or the history pane. Slot k shows bucket current−k.
type boxPane struct {
	x, w    int
	current int64
	seconds int64 // the length of one bucket
	lookup  func(*series.Series, int64) (series.Box, bool)
	label   func(start time.Time) string // "" for a slot with no label
}

func (b boxPane) slots() int { return (b.w + 1) / 2 }

// start gives the start of the bucket of slot k.
func (b boxPane) start(k int, zone *time.Location) time.Time {
	return time.Unix((b.current-int64(k))*b.seconds, 0).In(zone)
}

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
	panes          []boxPane
	rawX, rawW     int // live view only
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
	p.text(lossRow, 0, fmt.Sprintf("%*s", labelW, "loss"), false)
	p.scaleLabels(top)
	for _, pane := range p.panes {
		p.boxes(top, h.Series, pane)
	}
	if p.in.View == Live {
		p.separators(top+1, lossRow)
		p.rawPane(top, h.Series)
	}
}

func (p *painter) separators(firstRow, lastRow int) {
	for _, pane := range p.panes {
		if pane.hidden() {
			continue
		}
		for row := firstRow; row <= lastRow; row++ {
			p.cells[row][pane.x+pane.w].Rune = '│'
		}
	}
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
		p.dot(top, col, p.level(smp.RTT), dots)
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
		if text := pane.label(pane.start(k, p.in.Zone)); text != "" {
			p.label(row, pane.col(k), end, text)
		}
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

// cornerDate shows the date of the oldest slot of the history pane in columns 0–4.
func (p *painter) cornerDate(row int) {
	pane := p.panes[0]
	p.text(row, 0, pane.start(pane.slots()-1, p.in.Zone).Format(dateLayout), false)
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
