package render

import (
	"net/netip"
	"testing"
	"time"
)

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{350 * time.Microsecond, "350µs"},
		{time.Millisecond, "1.00ms"},
		{14200 * time.Microsecond, "14.2ms"},
		{212 * time.Millisecond, "212ms"},
		{1020 * time.Millisecond, "1.02s"},
		{999600 * time.Nanosecond, "1.00ms"},
		{14250 * time.Microsecond, "14.3ms"},
		{14249 * time.Microsecond, "14.2ms"},
		{9995 * time.Microsecond, "10.0ms"},
		{99950 * time.Microsecond, "100ms"},
		{1500 * time.Nanosecond, "1.50µs"},
		{350 * time.Nanosecond, "0.350µs"},
		{10 * time.Second, "10.0s"},
	}
	for _, tc := range tests {
		if got := FormatDuration(tc.d); got != tc.want {
			t.Errorf("FormatDuration(%d ns) = %q, want %q", tc.d.Nanoseconds(), got, tc.want)
		}
	}
}

func TestFormatPercent(t *testing.T) {
	tests := []struct {
		part, whole int
		want        string
	}{
		{0, 0, "-"},
		{0, 5, "0.000%"},
		{1, 300, "0.333%"},
		{1, 3, "33.333%"},
		{1, 16, "6.250%"},
		{1, 200000, "0.001%"},
		{1, 200001, "0.001%"},
		{1, 10000000, "0.001%"},
		{199999, 200000, "99.999%"},
		{3, 3, "100.000%"},
	}
	for _, tc := range tests {
		if got := FormatPercent(tc.part, tc.whole); got != tc.want {
			t.Errorf("FormatPercent(%d, %d) = %q, want %q", tc.part, tc.whole, got, tc.want)
		}
	}
}

func TestHostTitle(t *testing.T) {
	addr := netip.MustParseAddr("10.0.0.1")
	if got := HostTitle("example.com", addr); got != "example.com (10.0.0.1)" {
		t.Errorf("host name: got %q", got)
	}
	if got := HostTitle("10.0.0.1", addr); got != "10.0.0.1" {
		t.Errorf("IP literal: got %q", got)
	}
}
