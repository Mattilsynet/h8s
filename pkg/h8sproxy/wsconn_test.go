package h8sproxy

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWSConnEnqueueAfterClose(t *testing.T) {
	conn := &WSConn{Send: make(chan []byte, 1)}

	require.True(t, conn.Enqueue([]byte("first")))
	conn.CloseSend()
	conn.CloseSend()

	require.False(t, conn.Enqueue([]byte("late")))
	require.Len(t, conn.Send, 1)
}

func TestWSConnConcurrentCloseAndEnqueue(t *testing.T) {
	conn := &WSConn{Send: make(chan []byte, 16)}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 1000; j++ {
				conn.Enqueue([]byte("frame"))
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		conn.CloseSend()
	}()
	wg.Wait()

	// A late close must remain safe and idempotent.
	conn.CloseSend()
}
