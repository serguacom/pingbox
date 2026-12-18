package main

import (
	"bytes"
	"errors"
	"flag"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRunExitCodes(t *testing.T) {
	cases := []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"-h"}, 0},
		{"no host", nil, 2},
		{"unknown flag", []string{"-x", "127.0.0.1"}, 2},
		{"rule violation", []string{"-i", "5ms", "127.0.0.1"}, 2},
		{"bad duration", []string{"--timeout", "soon", "127.0.0.1"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := run(tc.args, &stdout, &stderr); got != tc.code {
				t.Errorf("exit code = %d, want %d", got, tc.code)
			}
			if !strings.Contains(stderr.String(), usageLine) {
				t.Errorf("stderr = %q, want the usage text", stderr.String())
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
		})
	}
}

func TestParseArgsDefaults(t *testing.T) {
	cfg, err := parseArgs([]string{"a.example", "127.0.0.1"}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.interval != 200*time.Millisecond || cfg.timeout != time.Second || cfg.min != time.Millisecond {
		t.Errorf("config = %+v, want 200ms, 1s, 1ms", cfg)
	}
	if !slices.Equal(cfg.hosts, []string{"a.example", "127.0.0.1"}) {
		t.Errorf("hosts = %q", cfg.hosts)
	}
}

func TestParseArgsRules(t *testing.T) {
	cases := []struct {
		args  []string
		valid bool
	}{
		{[]string{"-i", "10ms"}, true},
		{[]string{"-i", "9999us"}, false},
		{[]string{"--min", "1us"}, true},
		{[]string{"--min", "999ns"}, false},
		{[]string{"--min", "1s", "--timeout", "1s"}, false},
		{[]string{"--min", "999ms", "--timeout", "1s"}, true},
		{[]string{"--timeout", "10s"}, true},
		{[]string{"--timeout", "10001ms"}, false},
		{[]string{"-timeout", "500ms", "-min", "100us", "-i", "1s"}, true},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var stderr bytes.Buffer
			_, err := parseArgs(append(tc.args, "127.0.0.1"), &stderr)
			if tc.valid && err != nil {
				t.Errorf("err = %v, stderr = %q, want valid", err, stderr.String())
			}
			if !tc.valid && (err == nil || errors.Is(err, flag.ErrHelp)) {
				t.Errorf("err = %v, want a usage error", err)
			}
			if !tc.valid && !strings.Contains(stderr.String(), usageLine) {
				t.Errorf("stderr = %q, want the usage text", stderr.String())
			}
		})
	}
}

func TestResolveHostIPLiteral(t *testing.T) {
	got, err := resolveHost("192.0.2.7")
	if err != nil || got != netip.MustParseAddr("192.0.2.7") {
		t.Errorf("resolveHost = %v, %v, want 192.0.2.7", got, err)
	}
	if _, err := resolveHost("2001:db8::1"); err == nil {
		t.Error("IPv6 literal gives no error")
	}
}

func TestOpenErrorText(t *testing.T) {
	err := errors.New("socket: permission denied")
	if got := openErrorText(err, "darwin"); strings.Contains(got, "ping_group_range") {
		t.Errorf("darwin text = %q, want no Linux hint", got)
	}
	got := openErrorText(err, "linux")
	if !strings.Contains(got, "permission denied") || !strings.Contains(got, `net.ipv4.ping_group_range="0 2147483647"`) {
		t.Errorf("linux text = %q, want the error and the hint", got)
	}
}

func TestUsageNamesKeys(t *testing.T) {
	var b bytes.Buffer
	writeUsage(&b)
	lines := strings.Split(b.String(), "\n")
	groups := [][]string{
		{"Tab"},
		{"Left, Right"},
		{"Left and PgUp go to older", "Right and PgDn go to newer"},
		{"PgUp, PgDn", "168 hours", "60 minutes"},
		{"Home, End", "oldest or newest time"},
		{"q, Esc"},
		{"Ctrl-C"},
		{"Shift", "PgUp, PgDn, Home or End", "terminal scrolls"},
	}
	for _, group := range groups {
		found := slices.ContainsFunc(lines, func(line string) bool {
			if !strings.HasPrefix(strings.TrimSpace(line), group[0]) {
				return false
			}
			return !slices.ContainsFunc(group[1:], func(s string) bool { return !strings.Contains(line, s) })
		})
		if !found {
			t.Errorf("usage text has no line for %q:\n%s", group, b.String())
		}
	}
}
