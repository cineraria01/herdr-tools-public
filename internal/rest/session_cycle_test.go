package rest

import (
	"testing"
	"time"
)

func TestSessionOfCycleTerminates(t *testing.T) {
	old := SessDir
	SessDir = t.TempDir()
	t.Cleanup(func() { SessDir = old })

	ps := func() (string, bool) {
		return "100 100\n200 100\n100 200\n", true
	}
	done := make(chan struct{})
	var got map[string]any
	var err error
	go func() {
		got, err = sessionOf(100, ps)
		close(done)
	}()
	select {
	case <-done:
		if err != nil || got != nil {
			t.Fatalf("sessionOf = (%v, %v), want (nil, nil)", got, err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("sessionOf hung on pid-parent cycle")
	}
}
