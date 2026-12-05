package syncodec

import (
	"context"
	"testing"
	"time"
)

func lifecycleDrivers(t *testing.T) map[string]func() *Driver {
	return map[string]func() *Driver{
		"statistical": func() *Driver { return newTestDriver(t, nopWriter{}) },
		"perfect":     func() *Driver { return newTestPerfectDriver(t, nopWriter{}) },
	}
}

func TestRunCanceledContext(t *testing.T) {
	for name, newDriver := range lifecycleDrivers(t) {
		t.Run(name, func(t *testing.T) {
			d := newDriver()
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			errs := make(chan error, 1)
			go func() { errs <- d.Run(ctx) }()
			select {
			case err := <-errs:
				if err != nil {
					t.Fatalf("Run returned %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("Run did not return with canceled context")
			}
		})
	}
}

func TestDoubleRun(t *testing.T) {
	for name, newDriver := range lifecycleDrivers(t) {
		t.Run(name, func(t *testing.T) {
			d := newDriver()
			ctx, cancel := context.WithCancel(context.Background())
			errs := make(chan error, 2)
			for i := 0; i < 2; i++ {
				go func() { errs <- d.Run(ctx) }()
			}

			select {
			case err := <-errs:
				if err != ErrAlreadyStarted {
					t.Fatalf("Run returning first: got %v, want ErrAlreadyStarted", err)
				}
			case <-time.After(time.Second):
				t.Fatal("second Run did not return")
			}

			cancel()
			select {
			case err := <-errs:
				if err != nil {
					t.Fatalf("running Run returned %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("Run did not return after cancel")
			}

			if err := d.Run(context.Background()); err != ErrAlreadyStarted {
				t.Fatalf("Run after cancel: got %v, want ErrAlreadyStarted", err)
			}
		})
	}
}
