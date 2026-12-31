package main

import (
	"testing"

	"github.com/hangtiancheng/netty-go"
)

func TestForEachAllowsRemovalAndEarlyStop(t *testing.T) {
	s := NewManager().(*sessionManager)
	s._sessions[1], s._sessions[2] = nil, nil
	calls := 0
	s.ForEach(func(netty.HandlerContext) bool {
		if !s._mutex.TryLock() {
			t.Fatal("callback cannot remove sessions")
		}
		delete(s._sessions, 1)
		s._mutex.Unlock()
		calls++
		return false
	})
	if calls != 1 || s.Size() != 1 {
		t.Fatalf("calls %d sessions %d", calls, s.Size())
	}
}
