package services

import (
	"errors"
	"net"
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	c := Checker{
		Timeout: time.Millisecond,
		Dial: func(network, address string, timeout time.Duration) (net.Conn, error) {
			if address == "127.0.0.1:22" {
				a, b := net.Pipe()
				_ = b.Close()
				return a, nil
			}
			return nil, errors.New("connection refused")
		},
	}
	res := c.Check([]Target{
		{Name: "ssh", Port: 22},
		{Name: "dns", Host: "127.0.0.1", Port: 53},
	})
	if len(res) != 2 {
		t.Fatalf("got %d results", len(res))
	}
	if !res[0].Up || res[0].Name != "ssh" || res[0].Port != 22 {
		t.Fatalf("ssh: %+v", res[0])
	}
	if res[1].Up || res[1].Name != "dns" {
		t.Fatalf("dns: %+v", res[1])
	}
}

func TestNewDefaults(t *testing.T) {
	c := New(time.Second)
	if c.Timeout != time.Second || c.Dial == nil {
		t.Fatalf("unexpected checker: %+v", c)
	}
	// A nil dialer must fall back to net.DialTimeout instead of panicking.
	c = Checker{Timeout: time.Millisecond}
	res := c.Check([]Target{{Name: "closed", Port: 1}})
	if len(res) != 1 || res[0].Up {
		t.Fatalf("expected a closed port: %+v", res)
	}
}
