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
	Minute        int64 // the current minute number
	Samples       int64 // the sample count S
	Min, Max      time.Duration
	Zone          *time.Location // for the time labels
}

const (
	labelW    = 5 // columns 0–4
	axisX     = labelW
	leftX     = axisX + 1
	minLeftW  = 10
	minGraphH = 2
	emptyCell = ' '
	dotRows   = 4 // in one Braille cell
)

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
	p.leftW = (in.Width - leftX - 1) / 2
	if p.graphH < minGraphH || p.leftW < minLeftW {
		p.text(0, 0, fmt.Sprintf("need 27x%d", 4*len(in.Hosts)+1), false)
		return cells
	}
	p.levels = dotRows * p.graphH
	p.sepX = leftX + p.leftW
	p.rightX = p.sepX + 1
	p.rightW = in.Width - p.rightX
	for i, h := range in.Hosts {
		p.band(i*bandH, h)
	}
	p.timeLabels(len(in.Hosts) * bandH)
	return cells
}

type painter struct {
	in             Input
	cells          [][]Cell
	graphH, levels int
	leftW, rightW  int
	sepX, rightX   int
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
	for row := top + 1; row <= lossRow; row++ {
		p.cells[row][p.sepX].Rune = '│'
	}
	p.text(lossRow, 0, fmt.Sprintf("%*s", labelW, "loss"), false)
	p.scaleLabels(top)
	p.leftPane(top, h.Series)
	p.rightPane(top, h.Series)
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

func (p *painter) rightPane(top int, s *series.Series) {
	if p.in.Samples == 0 {
		return
	}
	newest := (p.in.Samples - 1) / 2
	for c := range p.rightW {
		pair := newest - int64(p.rightW-1-c)
		if pair < 0 {
			continue
		}
		col := p.rightX + c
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

func (p *painter) leftPane(top int, s *series.Series) {
	for slot := 0; p.leftW-1-2*slot >= 0; slot++ {
		b, ok := s.Box(p.in.Minute - int64(slot))
		if !ok {
			continue
		}
		col := leftX + p.leftW - 1 - 2*slot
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

func (p *painter) timeLabels(row int) {
	const labelLen = len("15:04")
	for slot := 0; p.leftW-1-2*slot >= 0; slot++ {
		paneCol := p.leftW - 1 - 2*slot
		if paneCol+labelLen > p.leftW {
			continue
		}
		t := time.Unix((p.in.Minute-int64(slot))*60, 0).In(p.in.Zone)
		if t.Minute()%10 == 0 {
			p.text(row, leftX+paneCol, t.Format("15:04"), false)
		}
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
	return fmt.Sprintf("%s  last %s  loss %6s  min %6s  avg %6s  max %6s",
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
