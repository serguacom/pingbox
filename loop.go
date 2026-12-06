package main

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/gdamore/tcell/v3"

	"github.com/serguacom/pingbox/internal/probe"
	"github.com/serguacom/pingbox/internal/render"
	"github.com/serguacom/pingbox/internal/series"
)

// The steps of PgUp and PgDn in the history views.
const (
	hourPage   = 168
	minutePage = 60
)

// loop owns all series and the minute. Only one goroutine uses it.
type loop struct {
	hosts        []render.Host
	interval     time.Duration
	min, timeout time.Duration
	zone         *time.Location

	now       func() time.Time
	width     func() int
	show      func(render.Input) // the frame sink sets the size
	startTick func()
	send      func(host int, n int64) error

	minute      int64
	firstMinute int64
	samples     int64

	view           render.View
	hours, minutes position
}

// run returns nil on a quit key or a signal, and the error on a socket or terminal read error.
// Before it returns nil, it makes the samples that are past the timeout lost, for the summary.
func (l *loop) run(replies <-chan probe.Reply, readErr <-chan error, events <-chan tcell.Event,
	signals <-chan os.Signal) error {
	ticker := time.NewTicker(l.interval)
	defer ticker.Stop()
	l.tick(replies)
	for {
		select {
		case <-ticker.C:
			l.tick(replies)
		case r := <-replies:
			l.reply(r)
		case ev := <-events:
			quit, err := l.handleEvent(ev)
			if err != nil {
				return err
			}
			if quit {
				l.settle(l.now(), replies)
				return nil
			}
		case <-signals:
			l.settle(l.now(), replies)
			return nil
		case err := <-readErr:
			return fmt.Errorf("read from socket: %w", err)
		}
	}
}

func (l *loop) tick(replies <-chan probe.Reply) {
	now := l.now()
	l.minute = max(l.minute, now.Unix()/60)
	if l.samples == 0 {
		l.firstMinute = l.minute
	}
	l.settle(now, replies)
	l.frame()

	n := l.samples
	l.startTick()
	for i, h := range l.hosts {
		sendTime := l.now()
		if err := l.send(i, n); err != nil {
			h.Series.SendFailure(n, sendTime, l.minute, innermost(err).Error())
		} else {
			h.Series.Send(n, sendTime, l.minute)
		}
	}
	l.samples++
}

// settle applies the waiting replies before Expire, so that a reply received in time is not lost after a stall.
func (l *loop) settle(now time.Time, replies <-chan probe.Reply) {
	l.applyWaiting(replies)
	for _, h := range l.hosts {
		h.Series.Expire(now)
	}
}

func (l *loop) applyWaiting(replies <-chan probe.Reply) {
	for {
		select {
		case r := <-replies:
			l.reply(r)
		default:
			return
		}
	}
}

func (l *loop) reply(r probe.Reply) {
	l.hosts[r.Host].Series.Reply(r.N, r.At)
}

func (l *loop) frame() {
	in := render.Input{
		Hosts:       l.hosts,
		Minute:      l.minute,
		FirstMinute: l.firstMinute,
		Samples:     l.samples,
		Interval:    l.interval,
		Min:         l.min,
		Max:         l.timeout,
		Zone:        l.zone,
		View:        l.view,
	}
	if l.view != render.Live {
		pos, b := l.history()
		*pos = pos.normalize(b)
		in.Anchor = pos.anchor(b)
	}
	l.show(in)
}

// history gives the position and the bounds of the history view that shows.
func (l *loop) history() (*position, bounds) {
	b := bounds{slots: render.HistorySlots(l.width())}
	if l.view == render.Hours {
		b.oldest, b.newest = series.HourOf(l.firstMinute), series.HourOf(l.minute)
		return &l.hours, b
	}
	b.oldest, b.newest = max(l.firstMinute, l.minute-(series.KeptMinutes-1)), l.minute
	return &l.minutes, b
}

func (l *loop) handleEvent(ev tcell.Event) (quit bool, err error) {
	switch ev := ev.(type) {
	case *tcell.EventResize:
		l.frame()
	case *tcell.EventKey:
		return l.handleKey(ev), nil
	case *tcell.EventError:
		return false, fmt.Errorf("read from terminal: %w", ev)
	}
	return false, nil
}

// handleKey renders a frame when the key changes the view or is a movement key in a history view.
func (l *loop) handleKey(ev *tcell.EventKey) (quit bool) {
	switch {
	case isCtrlC(ev):
		return true
	case isQuitKey(ev):
		if l.view == render.Live {
			return true
		}
		l.view = render.Live
	case ev.Key() == tcell.KeyTab:
		l.view = (l.view + 1) % (render.Minutes + 1)
	case l.view != render.Live && isMoveKey(ev.Key()):
		l.move(ev.Key())
	default:
		return false
	}
	l.frame()
	return false
}

func isMoveKey(key tcell.Key) bool {
	switch key {
	case tcell.KeyLeft, tcell.KeyRight, tcell.KeyPgUp, tcell.KeyPgDn, tcell.KeyHome, tcell.KeyEnd:
		return true
	}
	return false
}

func (l *loop) move(key tcell.Key) {
	page := int64(minutePage)
	if l.view == render.Hours {
		page = hourPage
	}
	pos, b := l.history()
	switch key {
	case tcell.KeyLeft:
		*pos = pos.move(-1, b)
	case tcell.KeyRight:
		*pos = pos.move(1, b)
	case tcell.KeyPgUp:
		*pos = pos.move(-page, b)
	case tcell.KeyPgDn:
		*pos = pos.move(page, b)
	case tcell.KeyHome:
		*pos = b.home()
	case tcell.KeyEnd:
		*pos = b.end()
	}
}

// A kitty-protocol terminal sends Ctrl with the layout character с.
func isCtrlC(ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyCtrlC:
		return true
	case tcell.KeyRune:
		return ev.Modifiers()&tcell.ModCtrl != 0 && (ev.Str() == "c" || ev.Str() == "с")
	}
	return false
}

// q, й and Esc. A Ukrainian layout sends й for the q key.
func isQuitKey(ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyEscape:
		return true
	case tcell.KeyRune:
		return ev.Modifiers()&tcell.ModCtrl == 0 && (ev.Str() == "q" || ev.Str() == "й")
	}
	return false
}

func innermost(err error) error {
	for {
		inner := errors.Unwrap(err)
		if inner == nil {
			return err
		}
		err = inner
	}
}
