package probe

import (
	"bytes"
	"net/netip"
	"testing"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

var testToken = [tokenLen]byte{1, 2, 3, 4, 5, 6, 7, 8}

func echoReply(payload []byte) *icmp.Message {
	return &icmp.Message{
		Type: ipv4.ICMPTypeEchoReply,
		Body: &icmp.Echo{ID: 1, Seq: 1, Data: payload},
	}
}

func TestPayloadLayout(t *testing.T) {
	got := encodePayload(testToken, 0x0102, 0x0A0B0C0D0E0F1011)
	want := []byte{
		1, 2, 3, 4, 5, 6, 7, 8,
		0x01, 0x02,
		0x0A, 0x0B, 0x0C, 0x0D, 0x0E, 0x0F, 0x10, 0x11,
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("payload = %x, want %x", got, want)
	}
}

func TestPayloadRoundTrip(t *testing.T) {
	payload := encodePayload(testToken, 3, 123456789012)
	host, n, ok := decodeReply(testToken, 4, echoReply(payload))
	if !ok || host != 3 || n != 123456789012 {
		t.Fatalf("decode = %d, %d, %v", host, n, ok)
	}
}

func TestDecodeAcceptsLongPayload(t *testing.T) {
	payload := append(encodePayload(testToken, 1, 5), 0xFF, 0xFF)
	host, n, ok := decodeReply(testToken, 2, echoReply(payload))
	if !ok || host != 1 || n != 5 {
		t.Fatalf("decode = %d, %d, %v", host, n, ok)
	}
}

func TestDecodeRejects(t *testing.T) {
	otherToken := [tokenLen]byte{9, 9, 9, 9, 9, 9, 9, 9}
	good := encodePayload(testToken, 1, 5)
	tests := []struct {
		name string
		msg  *icmp.Message
	}{
		{"different token", echoReply(encodePayload(otherToken, 1, 5))},
		{"short payload", echoReply(good[:payloadLen-1])},
		{"host index too large", echoReply(encodePayload(testToken, 2, 5))},
		{"echo request", &icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{Data: good}}},
		{"time exceeded", &icmp.Message{Type: ipv4.ICMPTypeTimeExceeded, Body: &icmp.TimeExceeded{Data: good}}},
		{"echo reply without echo body", &icmp.Message{Type: ipv4.ICMPTypeEchoReply, Body: &icmp.RawBody{Data: good}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, ok := decodeReply(testToken, 2, tc.msg); ok {
				t.Fatal("message accepted")
			}
		})
	}
}

func TestLoopbackReply(t *testing.T) {
	const interval = 100 * time.Millisecond
	p, err := Open([]netip.Addr{netip.MustParseAddr("127.0.0.1")}, time.Second, interval)
	if err != nil {
		t.Skipf("ICMP socket does not open: %v", err)
	}
	defer func() {
		if err := p.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	}()

	p.StartTick()
	if err := p.Send(0, 42); err != nil {
		t.Fatalf("send: %v", err)
	}
	select {
	case r := <-p.Replies():
		if r.Host != 0 || r.N != 42 || r.At.IsZero() {
			t.Fatalf("reply = %+v", r)
		}
	case err := <-p.Err():
		t.Fatalf("read error: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("no reply before the deadline")
	}
}

func TestCloseIsNotFatal(t *testing.T) {
	p, err := Open([]netip.Addr{netip.MustParseAddr("127.0.0.1")}, time.Second, time.Second)
	if err != nil {
		t.Skipf("ICMP socket does not open: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	select {
	case err := <-p.Err():
		t.Fatalf("fatal error after Close: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestReplyCapacity(t *testing.T) {
	tests := []struct {
		hosts             int
		timeout, interval time.Duration
		want              int
	}{
		{1, time.Second, 200 * time.Millisecond, 5},
		{3, time.Second, 300 * time.Millisecond, 12},
		{2, 10 * time.Second, 10 * time.Millisecond, 2000},
	}
	for _, tc := range tests {
		if got := replyCapacity(tc.hosts, tc.timeout, tc.interval); got != tc.want {
			t.Errorf("replyCapacity(%d, %v, %v) = %d, want %d", tc.hosts, tc.timeout, tc.interval, got, tc.want)
		}
	}
}
