package main

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/gdamore/tcell/v3"

	"pingbox/internal/probe"
	"pingbox/internal/render"
)

// loop owns all series and the minute. Only one goroutine uses it.
type loop struct {
	hosts        []render.Host
	interval     time.Duration
	min, timeout time.Duration
	zone         *time.Location

	now       func() time.Time
	show      func(render.Input) // the frame sink sets the size
	startTick func()
	send      func(host int, n int64) error

	minute      int64
	firstMinute int64
	samples     int64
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
	l.show(render.Input{
		Hosts:       l.hosts,
		Minute:      l.minute,
		FirstMinute: l.firstMinute,
		Samples:     l.samples,
		Interval:    l.interval,
		Min:         l.min,
		Max:         l.timeout,
		Zone:        l.zone,
	})
}

func (l *loop) handleEvent(ev tcell.Event) (quit bool, err error) {
	switch ev := ev.(type) {
	case *tcell.EventResize:
		l.frame()
	case *tcell.EventKey:
		return isQuitKey(ev), nil
	case *tcell.EventError:
		return false, fmt.Errorf("read from terminal: %w", ev)
	}
	return false, nil
}

// A Ukrainian layout sends й for the q key; a kitty-protocol terminal sends Ctrl with the layout character с.
func isQuitKey(ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlC:
		return true
	case tcell.KeyRune:
		if ev.Modifiers()&tcell.ModCtrl != 0 {
			return ev.Str() == "c" || ev.Str() == "с"
		}
		return ev.Str() == "q" || ev.Str() == "й"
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
