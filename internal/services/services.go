// Package services probes TCP ports.
package services

import (
	"net"
	"strconv"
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

// Check probes every target and reports up/down.
func (c Checker) Check(targets []Target) []stats.Service {
	dial := c.Dial
	if dial == nil {
		dial = net.DialTimeout
	}
	out := make([]stats.Service, 0, len(targets))
	for _, t := range targets {
		host := t.Host
		if host == "" {
			host = "127.0.0.1"
		}
		conn, err := dial("tcp", net.JoinHostPort(host, strconv.Itoa(t.Port)), c.Timeout)
		up := err == nil
		if conn != nil {
			conn.Close()
		}
		out = append(out, stats.Service{Name: t.Name, Port: t.Port, Up: up})
	}
	return out
}
