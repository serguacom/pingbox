// Package probe sends ICMP echo requests to many hosts through one socket
// and reports the replies.
package probe

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

const (
	tokenLen    = 8
	payloadLen  = tokenLen + 2 + 8
	readBufLen  = 1500
	icmpProtoV4 = 1
)

// Reply is an accepted echo reply. At is taken right after the read returns.
type Reply struct {
	Host int
	N    int64
	At   time.Time
}

// Prober owns one ICMP socket for all hosts.
type Prober struct {
	conn     *icmp.PacketConn
	addrs    []*net.UDPAddr
	interval time.Duration
	id       int
	token    [tokenLen]byte

	deadlineErr error // set by StartTick, used by the Send calls of that tick

	replies   chan Reply
	errs      chan error
	done      chan struct{}
	closeOnce sync.Once
}

// Open opens the socket and starts the reader goroutine. The channel for
// replies holds one timeout of replies from all hosts.
func Open(hosts []netip.Addr, timeout, interval time.Duration) (*Prober, error) {
	var rnd [tokenLen + 2]byte
	rand.Read(rnd[:])
	conn, err := icmp.ListenPacket("udp4", "0.0.0.0")
	if err != nil {
		return nil, err
	}
	p := &Prober{
		conn:     conn,
		interval: interval,
		id:       int(binary.BigEndian.Uint16(rnd[tokenLen:])),
		replies:  make(chan Reply, replyCapacity(len(hosts), timeout, interval)),
		errs:     make(chan error, 1),
		done:     make(chan struct{}),
	}
	copy(p.token[:], rnd[:tokenLen])
	for _, a := range hosts {
		p.addrs = append(p.addrs, &net.UDPAddr{IP: a.AsSlice()})
	}
	go p.readLoop()
	return p, nil
}

// StartTick sets the write deadline for the sends of one tick. A failure is
// returned by every Send call until the next StartTick.
func (p *Prober) StartTick() {
	p.deadlineErr = p.conn.SetWriteDeadline(time.Now().Add(p.interval))
}

func (p *Prober) Send(host int, n int64) error {
	if p.deadlineErr != nil {
		return fmt.Errorf("set write deadline: %w", p.deadlineErr)
	}
	msg := icmp.Message{
		Type: ipv4.ICMPTypeEcho,
		Body: &icmp.Echo{
			ID:   p.id,
			Seq:  int(uint16(n)),
			Data: encodePayload(p.token, host, n),
		},
	}
	b, err := msg.Marshal(nil)
	if err != nil {
		return err
	}
	_, err = p.conn.WriteTo(b, p.addrs[host])
	return err
}

func (p *Prober) Replies() <-chan Reply { return p.replies }

// Err returns the channel of the fatal read error. It gets at most one value
// and none after Close.
func (p *Prober) Err() <-chan error { return p.errs }

func (p *Prober) Close() error {
	var err error
	p.closeOnce.Do(func() {
		close(p.done)
		err = p.conn.Close()
	})
	return err
}

func (p *Prober) readLoop() {
	buf := make([]byte, readBufLen)
	for {
		size, _, err := p.conn.ReadFrom(buf)
		at := time.Now()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				p.errs <- err
			}
			return
		}
		msg, err := icmp.ParseMessage(icmpProtoV4, buf[:size])
		if err != nil {
			continue
		}
		host, n, ok := decodeReply(p.token, len(p.addrs), msg)
		if !ok {
			continue
		}
		select {
		case p.replies <- Reply{Host: host, N: n, At: at}:
		case <-p.done:
			return
		}
	}
}

func replyCapacity(hosts int, timeout, interval time.Duration) int {
	ticks := int((timeout + interval - 1) / interval)
	return hosts * ticks
}

func encodePayload(token [tokenLen]byte, host int, n int64) []byte {
	b := make([]byte, payloadLen)
	copy(b, token[:])
	binary.BigEndian.PutUint16(b[tokenLen:], uint16(host))
	binary.BigEndian.PutUint64(b[tokenLen+2:], uint64(n))
	return b
}

// decodeReply returns the host index and sample number of an echo reply that
// carries the session token. The source address is not checked.
func decodeReply(token [tokenLen]byte, hosts int, msg *icmp.Message) (host int, n int64, ok bool) {
	if msg.Type != ipv4.ICMPTypeEchoReply {
		return 0, 0, false
	}
	echo, isEcho := msg.Body.(*icmp.Echo)
	if !isEcho || len(echo.Data) < payloadLen {
		return 0, 0, false
	}
	data := echo.Data
	if string(data[:tokenLen]) != string(token[:]) {
		return 0, 0, false
	}
	host = int(binary.BigEndian.Uint16(data[tokenLen:]))
	if host >= hosts {
		return 0, 0, false
	}
	return host, int64(binary.BigEndian.Uint64(data[tokenLen+2:])), true
}
