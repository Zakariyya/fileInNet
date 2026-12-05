package main

import (
	"net"
	"syscall"
	"testing"
)

func TestBusyPorts(t *testing.T) {
	seen := map[int]bool{}
	updates := 0
	_, _, err := choosePort(8787, func(port int) (net.Listener, error) {
		if seen[port] {
			t.Fatal("duplicate port")
		}
		seen[port] = true
		return nil, syscall.Errno(10048)
	}, func(int, string) { updates++ }, func() {})
	if err == nil || len(seen) != 11 || updates != 11 {
		t.Fatalf("err=%v, attempts=%d, progress updates=%d", err, len(seen), updates)
	}
}
