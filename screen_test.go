package main

import (
	"net/netip"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"
	"github.com/gdamore/tcell/v3/vt"

	"github.com/serguacom/pingbox/internal/render"
	"github.com/serguacom/pingbox/internal/series"
)

func newMockScreen(t *testing.T, width, height int) (vt.MockTerm, tcell.Screen) {
	t.Helper()
	mt := vt.NewMockTerm(vt.MockOptSize{X: vt.Col(width), Y: vt.Row(height)})
	screen, err := tcell.NewTerminfoScreenFromTty(mt)
	if err != nil {
		t.Fatal(err)
	}
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(screen.Fini)
	return mt, screen
}

// drawOnResize calls sink on each resize event, as the loop does, until sink draws at the given size.
// With in-band resize reports, tcell gives the event before Size changes; Show changes it and sends a second event.
func drawOnResize(t *testing.T, screen tcell.Screen, sink func(render.Input), in render.Input, width, height int) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-screen.EventQ():
			if _, ok := ev.(*tcell.EventResize); !ok {
				continue
			}
			w, h := screen.Size()
			sink(in)
			if w == width && h == height {
				return
			}
		case <-deadline:
			t.Fatalf("no frame at %dx%d", width, height)
		}
	}
}

// checkCells compares the mock terminal cells with the frame of in at the given size.
func checkCells(t *testing.T, mt vt.MockTerm, in render.Input, width, height int) {
	t.Helper()
	if err := mt.Drain(); err != nil {
		t.Fatal(err)
	}
	in.Width, in.Height = width, height
	reds := 0
	for y, row := range render.Frame(in) {
		for x, c := range row {
			got := mt.GetCell(vt.Coord{X: vt.Col(x), Y: vt.Row(y)})
			text, red := got.C, got.S.Fg() == color.Red
			if text == "" { // a cleared cell
				text = " "
			}
			if text != string(c.Rune) || red != c.Red {
				t.Fatalf("cell %d,%d = %q red %v, want %q red %v", x, y, text, red, c.Rune, c.Red)
			}
			if c.Red {
				reds++
			}
		}
	}
	if reds == 0 {
		t.Error("frame has no red cell")
	}
}

func TestFrameSinkDrawsAtScreenSize(t *testing.T) {
	mt, screen := newMockScreen(t, 27, 5)
	s := series.New(time.Second)
	s.Send(0, t0, t0.Unix()/60)
	s.Expire(t0.Add(time.Second))
	addr := netip.MustParseAddr("192.0.2.1")
	in := render.Input{
		Hosts:   []render.Host{{Name: addr.String(), Addr: addr, Series: s}},
		Minute:  t0.Unix() / 60,
		Samples: 1,
		Min:     time.Millisecond,
		Max:     time.Second,
		Zone:    time.UTC,
	}
	sink := frameSink(screen)

	sink(in)
	checkCells(t, mt, in, 27, 5)

	mt.SetSize(vt.Coord{X: 31, Y: 7})
	drawOnResize(t, screen, sink, in, 31, 7)
	checkCells(t, mt, in, 31, 7)
}
