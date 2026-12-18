package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/serguacom/pingbox/internal/probe"
	"github.com/serguacom/pingbox/internal/render"
	"github.com/serguacom/pingbox/internal/series"
)

const (
	usageLine       = "usage: pingbox [flags] host [host...]"
	defaultInterval = 200 * time.Millisecond
	defaultTimeout  = time.Second
	defaultMin      = time.Millisecond
	minInterval     = 10 * time.Millisecond
	maxTimeout      = 10 * time.Second // keeps all pending samples in the sample ring
	minMin          = time.Microsecond
)

var errUsage = errors.New("usage error")

type config struct {
	interval, timeout, min time.Duration
	hosts                  []string
}

func run(args []string, stdout, stderr io.Writer) int {
	cfg, err := parseArgs(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}

	hosts := make([]render.Host, len(cfg.hosts))
	addrs := make([]netip.Addr, len(cfg.hosts))
	for i, name := range cfg.hosts {
		addr, err := resolveHost(name)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "pingbox: %v\n", err)
			return 1
		}
		addrs[i] = addr
		hosts[i] = render.Host{Name: name, Addr: addr, Series: series.New(cfg.timeout)}
	}

	prober, err := probe.Open(addrs, cfg.timeout, cfg.interval)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, openErrorText(err, runtime.GOOS))
		return 1
	}
	defer func() { _ = prober.Close() }()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)

	screen, err := openScreen()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pingbox: start screen: %v\n", err)
		return 1
	}
	defer screen.Fini() // restores the terminal on a panic; a second Fini does nothing
	l := &loop{
		hosts:     hosts,
		interval:  cfg.interval,
		min:       cfg.min,
		timeout:   cfg.timeout,
		zone:      time.Local,
		now:       time.Now,
		width:     func() int { w, _ := screen.Size(); return w },
		show:      frameSink(screen),
		startTick: prober.StartTick,
		send:      prober.Send,
	}
	err = l.run(prober.Replies(), prober.Err(), screen.EventQ(), signals)
	screen.Fini()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pingbox: %v\n", err)
		return 1
	}
	writeSummary(stdout, hosts)
	return 0
}

// parseArgs writes the usage text to stderr when it returns an error.
func parseArgs(args []string, stderr io.Writer) (config, error) {
	var cfg config
	fs := flag.NewFlagSet("pingbox", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.DurationVar(&cfg.interval, "i", defaultInterval, "")
	fs.DurationVar(&cfg.timeout, "timeout", defaultTimeout, "")
	fs.DurationVar(&cfg.min, "min", defaultMin, "")
	fs.Usage = func() { writeUsage(stderr) }
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	cfg.hosts = fs.Args()

	problem := ""
	switch {
	case cfg.interval < minInterval:
		problem = fmt.Sprintf("-i must be %v or more", minInterval)
	case cfg.min < minMin:
		problem = fmt.Sprintf("--min must be %v or more", minMin)
	case cfg.timeout <= cfg.min:
		problem = "--timeout must be more than --min"
	case cfg.timeout > maxTimeout:
		problem = fmt.Sprintf("--timeout must be %v or less", maxTimeout)
	}
	if problem != "" {
		_, _ = fmt.Fprintf(stderr, "pingbox: %s\n", problem)
	}
	if problem != "" || len(cfg.hosts) == 0 {
		writeUsage(stderr)
		return config{}, errUsage
	}
	return cfg, nil
}

func writeUsage(w io.Writer) {
	_, _ = fmt.Fprintf(w, `%s

Send ICMP echo requests to each host and show the results.

flags:
  -i duration         interval between ticks, %v or more (default %v)
  --timeout duration  reply deadline and top of the scale, more than --min, %v or less (default %v)
  --min duration      bottom of the scale, %v or more (default %v)

keys:
  Tab          go to the next view: live, hour history, minute history
  Left, Right  history view: move by 1 hour or 1 minute; live view: nothing
               Left and PgUp go to older time, Right and PgDn go to newer time
  PgUp, PgDn   history view: move by %d hours or %d minutes; live view: nothing
  Home, End    history view: go to the oldest or newest time; live view: nothing
  q, Esc       history view: go to the live view; live view: stop the program
  Ctrl-C       stop the program
  Shift        hold it with PgUp, PgDn, Home or End if the terminal scrolls
`, usageLine, minInterval, defaultInterval, maxTimeout, defaultTimeout, minMin, defaultMin, hourPage, minutePage)
}

// resolveHost uses an IP literal as it is, without a DNS query.
func resolveHost(name string) (netip.Addr, error) {
	if addr, err := netip.ParseAddr(name); err == nil {
		if !addr.Is4() {
			return netip.Addr{}, fmt.Errorf("host %s: not an IPv4 address", name)
		}
		return addr, nil
	}
	addrs, err := net.DefaultResolver.LookupNetIP(context.Background(), "ip4", name)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("host %s: %w", name, err)
	}
	if len(addrs) == 0 {
		return netip.Addr{}, fmt.Errorf("host %s: no IPv4 address", name)
	}
	return addrs[0].Unmap(), nil
}

func openErrorText(err error, goos string) string {
	text := fmt.Sprintf("pingbox: open ICMP socket: %v", err)
	if goos == "linux" {
		text += "\npingbox: allow ping for all groups: " +
			`sudo sysctl -w net.ipv4.ping_group_range="0 2147483647"`
	}
	return text
}
