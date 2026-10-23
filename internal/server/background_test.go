package server

import (
	"testing"
	"time"
)

func TestStopBackgroundOperationsCancelsAndWaits(t *testing.T) {
	srv, _ := serverFixture(t)

	finished := make(chan struct{})
	srv.goBackground(func() {
		<-srv.bgCtx.Done()
		time.Sleep(20 * time.Millisecond) // the operation's final local write
		close(finished)
	})

	srv.stopBackgroundOperations()
	select {
	case <-finished:
	default:
		t.Fatal("stopBackgroundOperations returned before the operation finished")
	}
}
