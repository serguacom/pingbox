package main

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"

	"github.com/serguacom/pingbox/internal/render"
	"github.com/serguacom/pingbox/internal/series"
)

var moveKeys = []tcell.Key{tcell.KeyLeft, tcell.KeyRight, tcell.KeyPgUp, tcell.KeyPgDn, tcell.KeyHome, tcell.KeyEnd}

func keyEvent(k tcell.Key) *tcell.EventKey { return tcell.NewEventKey(k, "", tcell.ModNone) }

// press gives the key to the loop and returns the frames that the key renders.
func press(t *testing.T, l *loop, rec *recorder, ev *tcell.EventKey) []render.Input {
	t.Helper()
	before := len(rec.frames)
	quit, err := l.handleEvent(ev)
	if quit || err != nil {
		t.Fatalf("handleEvent(%s) = %v, %v, want false, nil", ev.Name(), quit, err)
	}
	return rec.frames[before:]
}

func pressKeys(t *testing.T, l *loop, rec *recorder, keys ...tcell.Key) {
	t.Helper()
	for _, k := range keys {
		press(t, l, rec, keyEvent(k))
	}
}

// pressOne gives the key to the loop and returns the anchor of the one frame that the key renders.
func pressOne(t *testing.T, l *loop, rec *recorder, ev *tcell.EventKey) int64 {
	t.Helper()
	frames := press(t, l, rec, ev)
	if len(frames) != 1 {
		t.Fatalf("%s renders %d frames, want 1", ev.Name(), len(frames))
	}
	return frames[0].Anchor
}

func lastFrame(t *testing.T, rec *recorder) render.Input {
	t.Helper()
	if len(rec.frames) == 0 {
		t.Fatal("no frame")
	}
	return rec.frames[len(rec.frames)-1]
}

// longRun is a test loop with ticks at t0 and 30 days later, so that each history pane can move.
type longRun struct {
	l     *loop
	rec   *recorder
	clock *testClock
}

func newLongRun() longRun {
	clock := &testClock{t: t0}
	rec := &recorder{}
	l := newTestLoop(clock, rec, 1)
	l.tick(noReplies())
	clock.t = t0.Add(30 * 24 * time.Hour)
	l.tick(noReplies())
	return longRun{l: l, rec: rec, clock: clock}
}

var (
	t0Minute      = t0.Unix() / 60
	longRunMinute = t0Minute + 30*24*60
	testSlots     = int64(render.HistorySlots(testWidth))
)

var historyViews = []struct {
	name              string
	tabs              int // from the live view
	newest, low, page int64
}{
	{name: "hours", tabs: 1,
		newest: longRunMinute / 60, low: t0Minute/60 + testSlots - 1, page: 168},
	{name: "minutes", tabs: 2,
		newest: longRunMinute, low: longRunMinute - (series.KeptMinutes - 1) + testSlots - 1, page: 60},
}

func goToView(t *testing.T, r longRun, tabs int) {
	t.Helper()
	for range tabs {
		pressKeys(t, r.l, r.rec, tcell.KeyTab)
	}
}

func TestTabCyclesViews(t *testing.T) {
	r := newLongRun()
	want := []struct {
		view   render.View
		anchor int64
	}{
		{render.Hours, longRunMinute / 60},
		{render.Minutes, longRunMinute},
		{render.Live, 0},
	}
	for _, w := range want {
		frames := press(t, r.l, r.rec, keyEvent(tcell.KeyTab))
		if len(frames) != 1 {
			t.Fatalf("Tab renders %d frames, want 1", len(frames))
		}
		if got := frames[0]; got.View != w.view || (w.view != render.Live && got.Anchor != w.anchor) {
			t.Errorf("Tab frame has view %d and anchor %d, want view %d and anchor %d",
				got.View, got.Anchor, w.view, w.anchor)
		}
	}
}

func TestMovementKeysInLiveViewDoNothing(t *testing.T) {
	r := newLongRun()
	pressKeys(t, r.l, r.rec, tcell.KeyTab, tcell.KeyLeft, tcell.KeyTab, tcell.KeyLeft, tcell.KeyTab)
	hours, minutes := r.l.hours, r.l.minutes
	for _, k := range moveKeys {
		if frames := press(t, r.l, r.rec, keyEvent(k)); len(frames) != 0 {
			t.Errorf("%s renders %d frames, want 0", tcell.KeyNames[k], len(frames))
		}
	}
	if r.l.hours != hours || r.l.minutes != minutes {
		t.Errorf("positions = %+v, %+v, want %+v, %+v", r.l.hours, r.l.minutes, hours, minutes)
	}
}

func TestBacktabDoesNothing(t *testing.T) {
	r := newLongRun()
	for _, view := range []render.View{render.Live, render.Hours, render.Minutes} {
		if frames := press(t, r.l, r.rec, keyEvent(tcell.KeyBacktab)); len(frames) != 0 {
			t.Errorf("view %d: Backtab renders %d frames, want 0", view, len(frames))
		}
		if r.l.view != view {
			t.Errorf("view after Backtab = %d, want %d", r.l.view, view)
		}
		pressKeys(t, r.l, r.rec, tcell.KeyTab)
	}
}

func TestMovementKeysInHistoryView(t *testing.T) {
	for _, vc := range historyViews {
		t.Run(vc.name, func(t *testing.T) {
			r := newLongRun()
			goToView(t, r, vc.tabs)
			steps := []struct {
				key    tcell.Key
				anchor int64
			}{
				{tcell.KeyHome, vc.low},
				{tcell.KeyLeft, vc.low},
				{tcell.KeyPgUp, vc.low},
				{tcell.KeyHome, vc.low},
				{tcell.KeyRight, vc.low + 1},
				{tcell.KeyPgDn, vc.low + 1 + vc.page},
				{tcell.KeyEnd, vc.newest},
				{tcell.KeyRight, vc.newest},
				{tcell.KeyPgDn, vc.newest},
				{tcell.KeyEnd, vc.newest},
				{tcell.KeyLeft, vc.newest - 1},
				{tcell.KeyPgUp, vc.newest - 1 - vc.page},
			}
			for i, s := range steps {
				if got := pressOne(t, r.l, r.rec, keyEvent(s.key)); got != s.anchor {
					t.Errorf("step %d %s: anchor = %d, want %d", i, tcell.KeyNames[s.key], got, s.anchor)
				}
			}
		})
	}
}

// rawKey sends the bytes to the terminal and returns the first key event that tcell makes of them.
func rawKey(t *testing.T, mt vt.MockTerm, screen tcell.Screen, raw string) *tcell.EventKey {
	t.Helper()
	mt.SendRaw([]byte(raw))
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-screen.EventQ():
			if key, ok := ev.(*tcell.EventKey); ok {
				return key
			}
		case <-deadline:
			t.Fatalf("no key event for %q", raw)
			return nil
		}
	}
}

func TestHistoryRawKeys(t *testing.T) {
	mt, screen := newMockScreen(t, 27, 5)
	r := newLongRun()
	newest := longRunMinute / 60
	steps := []struct {
		name, raw string
		frames    int
		anchor    int64
	}{
		{"Tab", "\t", 1, newest},
		{"Shift-Tab", "\x1b[Z", 0, 0},
		{"Shift-PgUp", "\x1b[5;2~", 1, newest - 168},
	}
	for _, s := range steps {
		frames := press(t, r.l, r.rec, rawKey(t, mt, screen, s.raw))
		if len(frames) != s.frames {
			t.Fatalf("%s renders %d frames, want %d", s.name, len(frames), s.frames)
		}
		if s.frames == 1 && (frames[0].View != render.Hours || frames[0].Anchor != s.anchor) {
			t.Errorf("%s frame has view %d and anchor %d, want view %d and anchor %d",
				s.name, frames[0].View, frames[0].Anchor, render.Hours, s.anchor)
		}
	}
}

func TestMovementKeyWithShift(t *testing.T) {
	for _, k := range moveKeys {
		t.Run(tcell.KeyNames[k], func(t *testing.T) {
			var anchors [2]int64
			for i, mod := range []tcell.ModMask{tcell.ModNone, tcell.ModShift} {
				r := newLongRun()
				pressKeys(t, r.l, r.rec, tcell.KeyTab, tcell.KeyPgUp)
				anchors[i] = pressOne(t, r.l, r.rec, tcell.NewEventKey(k, "", mod))
			}
			if anchors[0] != anchors[1] {
				t.Errorf("anchor with Shift = %d, want %d", anchors[1], anchors[0])
			}
		})
	}
}

func TestEachViewKeepsItsPosition(t *testing.T) {
	r := newLongRun()
	pressKeys(t, r.l, r.rec, tcell.KeyTab, tcell.KeyLeft, tcell.KeyLeft, tcell.KeyLeft,
		tcell.KeyTab, tcell.KeyPgUp, tcell.KeyLeft)
	want := map[render.View]int64{render.Hours: longRunMinute/60 - 3, render.Minutes: longRunMinute - 61}
	shown := map[render.View]int{}
	for range 6 {
		frames := press(t, r.l, r.rec, keyEvent(tcell.KeyTab))
		if len(frames) != 1 {
			t.Fatalf("Tab renders %d frames, want 1", len(frames))
		}
		in := frames[0]
		shown[in.View]++
		if w, ok := want[in.View]; ok && in.Anchor != w {
			t.Errorf("view %d: anchor = %d, want %d", in.View, in.Anchor, w)
		}
	}
	for view := range want {
		if shown[view] != 2 {
			t.Errorf("view %d shows %d times, want 2", view, shown[view])
		}
	}
}

func TestTickInLaterHour(t *testing.T) {
	newest := longRunMinute / 60
	cases := []struct {
		name   string
		keys   []tcell.Key
		anchor int64
	}{
		{"pinned", []tcell.Key{tcell.KeyTab, tcell.KeyLeft}, newest - 1},
		{"follow", []tcell.Key{tcell.KeyTab}, newest + 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newLongRun()
			pressKeys(t, r.l, r.rec, tc.keys...)
			r.clock.t = r.clock.t.Add(time.Hour)
			r.l.tick(noReplies())
			if got := lastFrame(t, r.rec).Anchor; got != tc.anchor {
				t.Errorf("anchor = %d, want %d", got, tc.anchor)
			}
		})
	}
}

func TestPinnedMinutePaneMovesWithExpiry(t *testing.T) {
	r := newLongRun()
	pressKeys(t, r.l, r.rec, tcell.KeyTab, tcell.KeyTab)
	limit := pressOne(t, r.l, r.rec, keyEvent(tcell.KeyHome))
	r.clock.t = r.clock.t.Add(time.Hour)
	r.l.tick(noReplies())
	if got := lastFrame(t, r.rec).Anchor; got != limit+60 {
		t.Errorf("anchor = %d, want %d", got, limit+60)
	}
}

func TestPinnedMinutePaneAboveLimitGoesToNewLimit(t *testing.T) {
	r := newLongRun()
	pressKeys(t, r.l, r.rec, tcell.KeyTab, tcell.KeyTab, tcell.KeyHome, tcell.KeyPgDn)
	jump := int64(series.KeptMinutes + 1440)
	r.clock.t = r.clock.t.Add(time.Duration(jump) * time.Minute)
	r.l.tick(noReplies())
	limit := longRunMinute + jump - (series.KeptMinutes - 1) + testSlots - 1
	if got := lastFrame(t, r.rec).Anchor; got != limit || !r.l.minutes.pinned {
		t.Errorf("anchor = %d, pinned = %t, want %d, true", got, r.l.minutes.pinned, limit)
	}
}

func TestMinuteLimitMatchesKeptRange(t *testing.T) {
	clock := &testClock{t: t0}
	rec := &recorder{sendErr: map[int]error{0: errors.New("no route to host")}}
	l := newTestLoop(clock, rec, 1)
	for _, m := range []time.Duration{0, 1, series.KeptMinutes} {
		clock.t = t0.Add(m * time.Minute)
		l.tick(noReplies())
	}
	pressKeys(t, l, rec, tcell.KeyTab, tcell.KeyTab)
	leftmost := pressOne(t, l, rec, keyEvent(tcell.KeyHome)) - (testSlots - 1)

	if _, ok := l.hosts[0].Series.Box(leftmost); !ok {
		t.Errorf("minute %d of the leftmost slot has no box", leftmost-t0Minute)
	}
	if box, ok := l.hosts[0].Series.Box(leftmost - 1); ok {
		t.Errorf("minute %d before the leftmost slot has box %+v, want none", leftmost-1-t0Minute, box)
	}
}

func TestWiderTerminalRaisesPinnedAnchor(t *testing.T) {
	r := newLongRun()
	pressKeys(t, r.l, r.rec, tcell.KeyTab)
	limit := pressOne(t, r.l, r.rec, keyEvent(tcell.KeyHome))
	resize := func(width int) int64 {
		t.Helper()
		r.l.width = func() int { return width }
		if _, err := r.l.handleEvent(tcell.NewEventResize(width, 24)); err != nil {
			t.Fatal(err)
		}
		return lastFrame(t, r.rec).Anchor
	}

	want := t0Minute/60 + int64(render.HistorySlots(120)) - 1
	if got := resize(120); got != want || got <= limit {
		t.Errorf("anchor at width 120 = %d, want %d, more than %d", got, want, limit)
	}
	if got := resize(testWidth); got != want {
		t.Errorf("anchor at width %d again = %d, want %d", testWidth, got, want)
	}
}

func TestQuitKeysInHistoryViewGoToLive(t *testing.T) {
	keys := map[string]*tcell.EventKey{
		"q":   tcell.NewEventKey(tcell.KeyRune, "q", tcell.ModNone),
		"й":   tcell.NewEventKey(tcell.KeyRune, "й", tcell.ModNone),
		"Esc": keyEvent(tcell.KeyEscape),
	}
	for _, vc := range historyViews {
		for name, ev := range keys {
			t.Run(vc.name+" "+name, func(t *testing.T) {
				r := newLongRun()
				pressKeys(t, r.l, r.rec, tcell.KeyTab, tcell.KeyLeft, tcell.KeyTab, tcell.KeyLeft, tcell.KeyTab)
				goToView(t, r, vc.tabs)
				hours, minutes := r.l.hours, r.l.minutes

				frames := press(t, r.l, r.rec, ev)
				if len(frames) != 1 || frames[0].View != render.Live {
					t.Errorf("frames = %+v, want one frame of the live view", frames)
				}
				if r.l.hours != hours || r.l.minutes != minutes {
					t.Errorf("positions = %+v, %+v, want %+v, %+v", r.l.hours, r.l.minutes, hours, minutes)
				}
				if quit, err := r.l.handleEvent(ev); !quit || err != nil {
					t.Errorf("second key gives %v, %v, want quit", quit, err)
				}
			})
		}
	}
}

func TestCtrlCQuitsInHistoryView(t *testing.T) {
	keys := map[string]*tcell.EventKey{
		"Ctrl-C legacy":   tcell.NewEventKey(tcell.KeyCtrlC, "", tcell.ModCtrl),
		"Ctrl-C advanced": tcell.NewEventKeyEx(tcell.KeyRune, "c", tcell.ModCtrl, true, tcell.KeyC, 1),
		"Ctrl-с Cyrillic": tcell.NewEventKey(tcell.KeyRune, "с", tcell.ModCtrl),
	}
	for _, vc := range historyViews {
		for name, ev := range keys {
			t.Run(vc.name+" "+name, func(t *testing.T) {
				r := newLongRun()
				goToView(t, r, vc.tabs)
				frames := len(r.rec.frames)
				if quit, err := r.l.handleEvent(ev); !quit || err != nil {
					t.Errorf("handleEvent = %v, %v, want quit", quit, err)
				}
				if len(r.rec.frames) != frames {
					t.Errorf("quit key renders %d frames, want 0", len(r.rec.frames)-frames)
				}
			})
		}
	}
}

func TestTickLogsSameSendsInEachView(t *testing.T) {
	logs := make([][]string, 3)
	for tabs := range logs {
		rec := &recorder{}
		l := newTestLoop(&testClock{t: t0}, rec, 2)
		l.tick(noReplies())
		for range tabs {
			pressKeys(t, l, rec, tcell.KeyTab)
		}
		rec.log = nil
		l.tick(noReplies())
		logs[tabs] = rec.log
	}
	for tabs := 1; tabs < len(logs); tabs++ {
		if !slices.Equal(logs[tabs], logs[0]) {
			t.Errorf("log after %d Tab = %q, want %q", tabs, logs[tabs], logs[0])
		}
	}
}
