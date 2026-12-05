package syncodec

import (
	"testing"
	"time"
)

func lifecycleCodecs(t *testing.T) map[string]func() Codec {
	return map[string]func() Codec{
		"statistical": func() Codec { return newTestCodec(t, nopWriter{}) },
		"perfect":     func() Codec { return newTestPerfectCodec(t, nopWriter{}) },
	}
}

func TestDoubleClose(t *testing.T) {
	for name, newCodec := range lifecycleCodecs(t) {
		t.Run(name, func(t *testing.T) {
			c := newCodec()
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDoubleStart(t *testing.T) {
	for name, newCodec := range lifecycleCodecs(t) {
		t.Run(name, func(t *testing.T) {
			c := newCodec()
			errs := make(chan error, 2)
			for i := 0; i < 2; i++ {
				go func() { errs <- c.Start() }()
			}

			select {
			case err := <-errs:
				if err != ErrAlreadyStarted {
					t.Fatalf("Start returning first: got %v, want ErrAlreadyStarted", err)
				}
			case <-time.After(time.Second):
				t.Fatal("second Start did not return")
			}

			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-errs:
				if err != nil {
					t.Fatalf("running Start returned %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("Start did not return after Close")
			}

			if err := c.Start(); err != ErrAlreadyStarted {
				t.Fatalf("Start after Close: got %v, want ErrAlreadyStarted", err)
			}
		})
	}
}
