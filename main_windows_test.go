package main

import (
	"errors"
	"fmt"
	"net"
	"syscall"
	"testing"
)

func TestPortRetryProperties(t *testing.T) {
	for busy := 0; busy <= 11; busy++ {
		t.Run(fmt.Sprint(busy), func(t *testing.T) {
			seen := map[int]bool{}
			progress := 0
			_, _, err := choosePort(8787, func(port int) (net.Listener, error) {
				if seen[port] || len(seen) == 0 && port != 8787 {
					t.Fatal("wrong candidate", port)
				}
				seen[port] = true
				if len(seen) <= busy {
					return nil, syscall.Errno(10048)
				}
				return nil, nil
			}, func(n int, _ string) {
				if n <= progress {
					t.Fatal("non-increasing progress")
				}
				progress = n
			}, func() {})
			if len(seen) != min(busy+1, 11) || errors.Is(err, syscall.Errno(10048)) != (busy == 11) {
				t.Fatal(seen, err)
			}
		})
	}
}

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
