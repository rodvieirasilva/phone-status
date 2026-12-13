// Package services probes TCP ports.
package services

import (
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/stats"
)

// Target is one service to probe.
type Target struct {
	Name string
	Host string
	Port int
}

// Checker probes TCP ports with a configurable timeout and dialer.
type Checker struct {
	Timeout time.Duration
	Dial    func(network, address string, timeout time.Duration) (net.Conn, error)
}

// New returns a Checker using net.DialTimeout.
func New(timeout time.Duration) Checker {
	return Checker{Timeout: timeout, Dial: net.DialTimeout}
}

// Check probes every target in parallel and reports up/down in the input
// order. A dozen probes therefore cost one timeout, not a dozen, which keeps
// the /stats endpoint fast when services are down.
func (c Checker) Check(targets []Target) []stats.Service {
	dial := c.Dial
	if dial == nil {
		dial = net.DialTimeout
	}
	out := make([]stats.Service, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func(i int, t Target) {
			defer wg.Done()
			host := t.Host
			if host == "" {
				host = "127.0.0.1"
			}
			conn, err := dial("tcp", net.JoinHostPort(host, strconv.Itoa(t.Port)), c.Timeout)
			up := err == nil
			if conn != nil {
				conn.Close()
			}
			out[i] = stats.Service{Name: t.Name, Port: t.Port, Up: up}
		}(i, t)
	}
	wg.Wait()
	return out
}
