package main

import (
	"fmt"
	"io"

	"github.com/serguacom/pingbox/internal/render"
)

// writeSummary does not count the samples that are pending.
func writeSummary(w io.Writer, hosts []render.Host) {
	for _, h := range hosts {
		s := h.Series.Session()
		sent := s.Ok + s.Lost
		_, _ = fmt.Fprintf(w, "--- %s ---\n", render.HostTitle(h.Name, h.Addr))
		_, _ = fmt.Fprintf(w, "%d sent, %d received, %s loss\n", sent, s.Ok, render.FormatPercent(s.Lost, sent))
		if s.Ok > 0 {
			_, _ = fmt.Fprintf(w, "min/avg/max = %s/%s/%s\n",
				render.FormatDuration(s.Min), render.FormatDuration(s.Avg), render.FormatDuration(s.Max))
		}
	}
}
