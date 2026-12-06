package main

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"

	"github.com/serguacom/pingbox/internal/probe"
	"github.com/serguacom/pingbox/internal/render"
	"github.com/serguacom/pingbox/internal/series"
)

var t0 = time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)

type testClock struct{ t time.Time }

func (c *testClock) now() time.Time { return c.t }

type recorder struct {
	log          []string
	frames       []render.Input
	sendErr      map[int]error
	clock        *testClock
	sendDuration time.Duration // each send moves the clock by this value
}

func (r *recorder) show(in render.Input) {
	r.frames = append(r.frames, in)
	r.log = append(r.log, fmt.Sprintf("frame S=%d", in.Samples))
}

func (r *recorder) startTick() { r.log = append(r.log, "start tick") }

func (r *recorder) send(host int, n int64) error {
	r.log = append(r.log, fmt.Sprintf("send host=%d n=%d", host, n))
	r.clock.t = r.clock.t.Add(r.sendDuration)
	return r.sendErr[host]
}

const testWidth = 80 // gives 37 history slots

func newTestLoop(clock *testClock, rec *recorder, hostCount int) *loop {
	rec.clock = clock
	hosts := make([]render.Host, hostCount)
	for i := range hosts {
		addr := netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)})
		hosts[i] = render.Host{Name: addr.String(), Addr: addr, Series: series.New(time.Second)}
	}
	return &loop{
		hosts:     hosts,
		interval:  time.Hour,
		min:       time.Millisecond,
		timeout:   time.Second,
		zone:      time.UTC,
		now:       clock.now,
		width:     func() int { return testWidth },
		show:      rec.show,
		startTick: rec.startTick,
		send:      rec.send,
	}
}

func noReplies() <-chan probe.Reply { return make(chan probe.Reply) }

func TestTickAppliesWaitingReplyAfterStall(t *testing.T) {
	clock := &testClock{t: t0}
	l := newTestLoop(clock, &recorder{}, 1)
	l.tick(noReplies())

	replies := make(chan probe.Reply, 1)
	replies <- probe.Reply{Host: 0, N: 0, At: t0.Add(5 * time.Millisecond)}
	clock.t = t0.Add(5 * time.Second)
	l.tick(replies)

	got, _ := l.hosts[0].Series.Sample(0)
	want := series.Sample{State: series.Ok, RTT: 5 * time.Millisecond, SendTime: t0}
	if got != want {
		t.Errorf("sample 0 = %+v, want %+v", got, want)
	}
}

func TestTickRendersFrameBeforeSend(t *testing.T) {
	rec := &recorder{}
	l := newTestLoop(&testClock{t: t0}, rec, 2)
	l.tick(noReplies())
	l.tick(noReplies())

	want := []string{
		"frame S=0", "start tick", "send host=0 n=0", "send host=1 n=0",
		"frame S=1", "start tick", "send host=0 n=1", "send host=1 n=1",
	}
	if !slices.Equal(rec.log, want) {
		t.Errorf("log = %q, want %q", rec.log, want)
	}
	in := rec.frames[0]
	if len(in.Hosts) != 2 || in.Min != time.Millisecond || in.Max != time.Second || in.Zone != time.UTC ||
		in.Interval != time.Hour {
		t.Errorf("frame input = %+v", in)
	}
}

func TestTickTakesSendTimeBeforeEachSend(t *testing.T) {
	l := newTestLoop(&testClock{t: t0}, &recorder{sendDuration: time.Millisecond}, 2)
	l.tick(noReplies()) // host 0 sends at t0 and host 1 at t0+1ms

	l.reply(probe.Reply{Host: 0, N: 0, At: t0.Add(10 * time.Millisecond)})
	l.reply(probe.Reply{Host: 1, N: 0, At: t0.Add(10 * time.Millisecond)})

	for host, rtt := range []time.Duration{10 * time.Millisecond, 9 * time.Millisecond} {
		got, _ := l.hosts[host].Series.Sample(0)
		if got.State != series.Ok || got.RTT != rtt {
			t.Errorf("host %d sample 0 = %+v, want ok with RTT %v", host, got, rtt)
		}
	}
}

func TestTickAfterSleepLongerThanTimeout(t *testing.T) {
	clock := &testClock{t: t0}
	rec := &recorder{}
	l := newTestLoop(clock, rec, 2)
	for range 3 {
		l.tick(noReplies())
		clock.t = clock.t.Add(200 * time.Millisecond)
	}
	clock.t = clock.t.Add(time.Hour)
	rec.log = nil
	l.tick(noReplies())

	if want := []string{"frame S=3", "start tick", "send host=0 n=3", "send host=1 n=3"}; !slices.Equal(rec.log, want) {
		t.Errorf("wake tick log = %q, want %q", rec.log, want)
	}
	sleepMinute := t0.Unix() / 60
	if l.minute != sleepMinute+60 {
		t.Fatalf("minute = %d, want %d", l.minute, sleepMinute+60)
	}
	for host, h := range l.hosts {
		if got := h.Series.Session(); got.Lost != 3 || got.Ok != 0 {
			t.Errorf("host %d session = %+v, want 3 lost", host, got)
		}
		if box, ok := h.Series.Box(sleepMinute); !ok || box.Lost != 3 {
			t.Errorf("host %d box of the sleep minute = %+v, %v, want 3 lost", host, box, ok)
		}
		if box, ok := h.Series.HourBox(sleepMinute / 60); !ok || box.Lost != 3 {
			t.Errorf("host %d box of the sleep hour = %+v, %v, want 3 lost", host, box, ok)
		}
		for m := sleepMinute + 1; m <= l.minute; m++ {
			if box, ok := h.Series.Box(m); ok {
				t.Errorf("host %d minute %d has box %+v, want none", host, m-sleepMinute, box)
			}
		}
	}
}

func TestRunExitDecidesSamplesPastTimeout(t *testing.T) {
	exits := map[string]func(events chan tcell.Event, signals chan os.Signal){
		"signal": func(_ chan tcell.Event, signals chan os.Signal) { signals <- syscall.SIGTERM },
		"quit key": func(events chan tcell.Event, _ chan os.Signal) {
			events <- tcell.NewEventKey(tcell.KeyRune, "q", tcell.ModNone)
		},
	}
	for name, exit := range exits {
		t.Run(name, func(t *testing.T) {
			clock := &testClock{t: t0}
			rec := &recorder{sendDuration: 500 * time.Millisecond}
			l := newTestLoop(clock, rec, 3) // send times: t0, t0+0.5s, t0+1s; the exit reading is t0+1.5s

			replies := make(chan probe.Reply, 1)
			l.now = func() time.Time {
				if len(replies) == 0 && slices.Contains(rec.log, "send host=2 n=0") { // the exit reading
					replies <- probe.Reply{Host: 0, N: 0, At: t0.Add(900 * time.Millisecond)}
				}
				return clock.now()
			}
			events := make(chan tcell.Event, 1)
			signals := make(chan os.Signal, 1)
			exit(events, signals)
			if err := l.run(replies, nil, events, signals); err != nil {
				t.Fatalf("run = %v, want nil", err)
			}

			want := []series.Session{
				{Ok: 1, Min: 900 * time.Millisecond, Avg: 900 * time.Millisecond, Max: 900 * time.Millisecond},
				{Lost: 1},
				{},
			}
			for host, w := range want {
				if got := l.hosts[host].Series.Session(); got != w {
					t.Errorf("host %d session = %+v, want %+v", host, got, w)
				}
			}
			if len(rec.frames) != 1 {
				t.Errorf("frames = %d, want 1 from the first tick", len(rec.frames))
			}
		})
	}
}

// The test loop has an interval that does not fire during a test, so each frame after the first comes from an event.
func runAsync(l *loop, readErr <-chan error, events <-chan tcell.Event, signals <-chan os.Signal) <-chan error {
	done := make(chan error, 1)
	go func() { done <- l.run(noReplies(), readErr, events, signals) }()
	return done
}

func waitRun(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("run does not return")
		return nil
	}
}

func TestRunDrawsFirstTickAndResize(t *testing.T) {
	mt, screen := newMockScreen(t, 27, 5)
	rec := &recorder{sendErr: map[int]error{0: errors.New("no route to host")}} // a red loss mark
	l := newTestLoop(&testClock{t: t0}, rec, 1)
	sink := frameSink(screen)
	sizes := make(chan [2]int, 16)
	l.show = func(in render.Input) {
		w, h := screen.Size() // the size that sink draws at
		sink(in)
		sizes <- [2]int{w, h}
	}
	signals := make(chan os.Signal, 1)
	done := runAsync(l, nil, screen.EventQ(), signals)

	waitSize := func(want [2]int) {
		t.Helper()
		for {
			select {
			case got := <-sizes:
				if got == want {
					return
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("no frame at size %v", want)
			}
		}
	}
	waitSize([2]int{27, 5})
	mt.SetSize(vt.Coord{X: 31, Y: 7})
	waitSize([2]int{31, 7})
	signals <- syscall.SIGINT
	if err := waitRun(t, done); err != nil {
		t.Fatalf("run after a signal = %v, want nil", err)
	}

	var last render.Input
	l.show = func(in render.Input) { last = in }
	l.frame()
	checkCells(t, mt, last, 31, 7)
}

func TestRunQuitsOnRawKeys(t *testing.T) {
	cases := map[string]string{"й": "й", "Ctrl-с kitty": "\x1b[1089;5u"}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			mt, screen := newMockScreen(t, 27, 5)
			rec := &recorder{}
			l := newTestLoop(&testClock{t: t0}, rec, 1)
			done := runAsync(l, nil, screen.EventQ(), nil)
			mt.SendRaw([]byte(raw))
			if err := waitRun(t, done); err != nil {
				t.Fatalf("run = %v, want nil", err)
			}
			if !slices.Contains(rec.log, "send host=0 n=0") {
				t.Errorf("log = %q, want the send of the first tick", rec.log)
			}
		})
	}
}

func TestRunSocketReadErrorIsWrapped(t *testing.T) {
	inner := errors.New("connection reset")
	readErr := make(chan error, 1)
	readErr <- inner
	l := newTestLoop(&testClock{t: t0}, &recorder{}, 1)
	err := l.run(noReplies(), readErr, nil, nil)
	if !errors.Is(err, inner) || err.Error() != "read from socket: connection reset" {
		t.Errorf("run = %v, want %q that wraps %v", err, "read from socket: connection reset", inner)
	}
}

func TestReplyAndEvents(t *testing.T) {
	rec := &recorder{}
	l := newTestLoop(&testClock{t: t0}, rec, 1)
	l.tick(noReplies())

	l.reply(probe.Reply{Host: 0, N: 0, At: t0.Add(3 * time.Millisecond)})
	if len(rec.frames) != 1 {
		t.Errorf("frames after reply = %d, want 1", len(rec.frames))
	}
	if got, _ := l.hosts[0].Series.Sample(0); got.State != series.Ok {
		t.Errorf("sample 0 after reply = %+v, want ok", got)
	}

	if quit, err := l.handleEvent(tcell.NewEventResize(80, 24)); quit || err != nil {
		t.Errorf("resize event gives quit %v, error %v", quit, err)
	}
	if len(rec.frames) != 2 {
		t.Errorf("frames after resize = %d, want 2", len(rec.frames))
	}
	if rec.frames[1].Samples != 1 || rec.frames[1].Minute != rec.frames[0].Minute {
		t.Errorf("resize frame = %+v, want S=1 and the same minute", rec.frames[1])
	}
}

func TestQuitKeys(t *testing.T) {
	cases := []struct {
		name string
		ev   *tcell.EventKey
		quit bool
	}{
		{"q", tcell.NewEventKey(tcell.KeyRune, "q", tcell.ModNone), true},
		{"й", tcell.NewEventKey(tcell.KeyRune, "й", tcell.ModNone), true},
		{"Esc", tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone), true},
		{"Ctrl-C legacy", tcell.NewEventKey(tcell.KeyCtrlC, "", tcell.ModCtrl), true},
		{"Ctrl-C from byte", tcell.NewEventKey(tcell.KeyRune, "\x03", tcell.ModNone), true},
		{"Ctrl-C advanced", tcell.NewEventKeyEx(tcell.KeyRune, "c", tcell.ModCtrl, true, tcell.KeyC, 1), true},
		{"Ctrl-с Cyrillic", tcell.NewEventKey(tcell.KeyRune, "с", tcell.ModCtrl), true},
		{"x", tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone), false},
		{"c", tcell.NewEventKey(tcell.KeyRune, "c", tcell.ModNone), false},
		{"с Cyrillic", tcell.NewEventKey(tcell.KeyRune, "с", tcell.ModNone), false},
		{"Ctrl-Q", tcell.NewEventKey(tcell.KeyCtrlQ, "", tcell.ModCtrl), false},
		{"Enter", tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &recorder{}
			l := newTestLoop(&testClock{t: t0}, rec, 1)
			quit, err := l.handleEvent(tc.ev)
			if quit != tc.quit || err != nil {
				t.Errorf("handleEvent = %v, %v, want %v, nil", quit, err, tc.quit)
			}
			if len(rec.frames) != 0 {
				t.Errorf("key event renders %d frames, want 0", len(rec.frames))
			}
		})
	}
}

func TestTerminalReadErrorIsFatal(t *testing.T) {
	inner := errors.New("input/output error")
	rec := &recorder{}
	l := newTestLoop(&testClock{t: t0}, rec, 1)
	quit, err := l.handleEvent(tcell.NewEventError(inner))
	if quit || !errors.Is(err, inner) {
		t.Fatalf("handleEvent = %v, %v, want false and an error that wraps %v", quit, err, inner)
	}
	if want := "read from terminal: input/output error"; err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
	if len(rec.frames) != 0 {
		t.Errorf("error event renders %d frames, want 0", len(rec.frames))
	}
}

func TestTickSendErrorGivesSendFailure(t *testing.T) {
	inner := errors.New("no route to host")
	rec := &recorder{sendErr: map[int]error{0: fmt.Errorf("write: %w", fmt.Errorf("sendto: %w", inner))}}
	l := newTestLoop(&testClock{t: t0}, rec, 2)
	l.tick(noReplies())

	last, ok := l.hosts[0].Series.Last()
	want := series.Last{Kind: series.LastSendFailure, Err: "no route to host"}
	if !ok || last != want {
		t.Errorf("host 0 last = %+v, %v, want %+v", last, ok, want)
	}
	if got, _ := l.hosts[1].Series.Sample(0); got.State != series.Pending {
		t.Errorf("host 1 sample 0 = %+v, want pending", got)
	}
	if l.samples != 1 {
		t.Errorf("samples = %d, want 1", l.samples)
	}
}

func TestTickKeepsFirstMinute(t *testing.T) {
	clock := &testClock{t: t0.Add(30 * time.Second)}
	rec := &recorder{}
	l := newTestLoop(clock, rec, 1)
	l.tick(noReplies())
	clock.t = t0.Add(3 * time.Hour)
	l.tick(noReplies())
	if _, err := l.handleEvent(tcell.NewEventResize(80, 24)); err != nil {
		t.Fatal(err)
	}

	if len(rec.frames) != 3 {
		t.Fatalf("frames = %d, want 3", len(rec.frames))
	}
	first := t0.Unix() / 60
	for i, in := range rec.frames {
		if in.FirstMinute != first {
			t.Errorf("frame %d first minute = %d, want %d", i, in.FirstMinute, first)
		}
	}
	if got := rec.frames[1].Minute; got != first+180 {
		t.Errorf("frame 1 minute = %d, want %d", got, first+180)
	}
}

func TestTickMinuteStaysWhenClockGoesBack(t *testing.T) {
	clock := &testClock{t: t0.Add(30 * time.Second)}
	rec := &recorder{}
	l := newTestLoop(clock, rec, 1)
	l.tick(noReplies())
	clock.t = t0.Add(-30 * time.Second)
	l.tick(noReplies())
	clock.t = t0.Add(90 * time.Second)
	l.tick(noReplies())

	minute := t0.Unix() / 60
	got := []int64{rec.frames[0].Minute, rec.frames[1].Minute, rec.frames[2].Minute}
	want := []int64{minute, minute, minute + 1}
	if !slices.Equal(got, want) {
		t.Errorf("frame minutes = %v, want %v", got, want)
	}
}
