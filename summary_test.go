package main

import (
	"bytes"
	"net/netip"
	"testing"
	"time"

	"github.com/serguacom/pingbox/internal/render"
	"github.com/serguacom/pingbox/internal/series"
)

func TestWriteSummary(t *testing.T) {
	withOk := series.New(time.Second)
	for n, rtt := range []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 30 * time.Millisecond} {
		withOk.Send(int64(n), t0, 0)
		withOk.Reply(int64(n), t0.Add(rtt))
	}
	withOk.SendFailure(3, t0, 0, "no route to host")
	withOk.Send(4, t0, 0) // pending, not counted

	onlyLost := series.New(time.Second)
	onlyLost.Send(0, t0, 0)
	onlyLost.Send(1, t0, 0)
	onlyLost.Expire(t0.Add(time.Second))

	var out bytes.Buffer
	writeSummary(&out, []render.Host{
		{Name: "a.example", Addr: netip.MustParseAddr("192.0.2.1"), Series: withOk},
		{Name: "127.0.0.1", Addr: netip.MustParseAddr("127.0.0.1"), Series: onlyLost},
	})

	want := "--- a.example (192.0.2.1) ---\n" +
		"4 sent, 3 received, 25.000% loss\n" +
		"min/avg/max = 10.0ms/20.0ms/30.0ms\n" +
		"--- 127.0.0.1 ---\n" +
		"2 sent, 0 received, 100.000% loss\n"
	if out.String() != want {
		t.Errorf("summary =\n%s\nwant\n%s", out.String(), want)
	}
}
