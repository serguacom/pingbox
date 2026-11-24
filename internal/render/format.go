package render

import (
	"fmt"
	"net/netip"
	"strconv"
	"time"
)

// FormatDuration rounds d to three significant digits, half away from zero, and keeps
// trailing zeros: 350µs, 1.00ms, 14.2ms, 212ms, 1.02s.
func FormatDuration(d time.Duration) string {
	r := roundSignificant(d)
	unit, suffix := time.Microsecond, "µs"
	switch {
	case r >= time.Second:
		unit, suffix = time.Second, "s"
	case r >= time.Millisecond:
		unit, suffix = time.Millisecond, "ms"
	}
	decimals := 0
	for scaled := r; scaled > 0 && scaled < 100*unit; scaled *= 10 {
		decimals++
	}
	return strconv.FormatFloat(float64(r)/float64(unit), 'f', decimals, 64) + suffix
}

func roundSignificant(d time.Duration) time.Duration {
	scale := time.Duration(1)
	for d/scale >= 1000 {
		scale *= 10
	}
	return (d + scale/2) / scale * scale
}

// FormatPercent gives part/whole as a percentage with one decimal, rounded half away from
// zero, or "-" when whole is 0.
func FormatPercent(part, whole int) string {
	if whole == 0 {
		return "-"
	}
	tenths := (2000*part + whole) / (2 * whole)
	return fmt.Sprintf("%d.%d%%", tenths/10, tenths%10)
}

// HostTitle gives "name (address)", or only the address when the name is the address text
// (the host argument is an IP literal).
func HostTitle(name string, addr netip.Addr) string {
	if name == addr.String() {
		return name
	}
	return name + " (" + addr.String() + ")"
}
