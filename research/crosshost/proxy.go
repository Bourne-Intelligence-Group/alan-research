package crosshost

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"sync"
	"time"
)

// Fault is what the proxy does to one connection.
type Fault int

const (
	// Pass forwards the request and the reply.
	Pass Fault = iota
	// DropRequest closes the client's connection without forwarding: B never
	// sees the request, and the client sees the connection end.
	DropRequest
	// DropReply forwards the request, lets B process it, and closes the
	// client's connection without the reply.
	DropReply
	// Hold keeps the request and leaves the client waiting until it gives up.
	// Heal forwards every held request later, as a partition that heals
	// delivers delayed packets.
	Hold
)

func (f Fault) String() string {
	return [...]string{"pass", "drop-request", "drop-reply", "hold"}[f]
}

// Proxy sits between A (and the settlement driver) and B. Plan picks the fault
// for each connection from its request's op and key; a nil Plan passes all.
type Proxy struct {
	Target string
	Plan   func(op, key string) Fault

	ln   net.Listener
	mu   sync.Mutex
	held []string
	log  []Event
	wg   sync.WaitGroup
}

// Event records one connection the proxy handled.
type Event struct {
	Op, Key string
	Fault   Fault
}

// Start listens on a loopback port.
func (p *Proxy) Start() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	p.ln = ln
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			p.wg.Add(1)
			go func() {
				defer p.wg.Done()
				defer c.Close()
				p.handle(c)
			}()
		}
	}()
	return ln.Addr().String(), nil
}

// Close stops accepting and waits for open connections.
func (p *Proxy) Close() {
	_ = p.ln.Close()
	p.wg.Wait()
}

func (p *Proxy) handle(c net.Conn) {
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	line, err := bufio.NewReaderSize(io.LimitReader(c, maxLine), maxLine).ReadBytes('\n')
	if err != nil {
		return
	}
	var q request
	_ = json.Unmarshal(line, &q)
	f := Pass
	if p.Plan != nil {
		f = p.Plan(q.Op, q.TransportID)
	}
	p.mu.Lock()
	p.log = append(p.log, Event{q.Op, q.TransportID, f})
	if f == Hold {
		p.held = append(p.held, string(line))
	}
	p.mu.Unlock()
	switch f {
	case DropRequest:
		return
	case Hold:
		// Wait for the client to give up, as a sender behind a partition does.
		_, _ = io.Copy(io.Discard, c)
		return
	}
	resp, err := forward(p.Target, line)
	if err != nil || f == DropReply {
		return
	}
	_, _ = c.Write(resp)
}

func forward(target string, line []byte) ([]byte, error) {
	b, err := net.DialTimeout("tcp", target, 2*time.Second)
	if err != nil {
		return nil, err
	}
	defer b.Close()
	_ = b.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err = b.Write(line); err != nil {
		return nil, err
	}
	return bufio.NewReaderSize(io.LimitReader(b, maxLine), maxLine).ReadBytes('\n')
}

// Heal forwards every held request to B, in the order held, and discards the
// replies: their senders gave up long ago. It returns how many it delivered.
func (p *Proxy) Heal(ctx context.Context) int {
	p.mu.Lock()
	held := p.held
	p.held = nil
	p.mu.Unlock()
	n := 0
	for _, line := range held {
		if ctx.Err() != nil {
			break
		}
		if _, err := forward(p.Target, []byte(line)); err == nil {
			n++
		}
	}
	return n
}

// Held reports how many requests are held.
func (p *Proxy) Held() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.held)
}

// Log returns a copy of the events so far.
func (p *Proxy) Log() []Event {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Event(nil), p.log...)
}
