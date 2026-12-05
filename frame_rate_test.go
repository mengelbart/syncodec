package syncodec

import (
	"sync/atomic"
	"testing"
	"time"
)

// stallingWriter counts frames and stalls for delay on every fifth frame.
type stallingWriter struct {
	frames int64
	delay  time.Duration
}

func (w *stallingWriter) WriteFrame(Frame) {
	if atomic.AddInt64(&w.frames, 1)%5 == 0 {
		time.Sleep(w.delay)
	}
}

func TestFrameRateWithStallingWriter(t *testing.T) {
	const (
		fps    = 100
		period = 500 * time.Millisecond
	)
	cases := map[string]func(w FrameWriter) *Driver{
		"statistical": func(w FrameWriter) *Driver {
			return newTestDriver(t, w, WithFramesPerSecond(fps), WithScaleT(0))
		},
		"perfect": func(w FrameWriter) *Driver {
			return newTestPerfectDriver(t, w, WithPerfectFramesPerSecond(fps))
		},
	}
	for name, newDriver := range cases {
		t.Run(name, func(t *testing.T) {
			w := &stallingWriter{delay: 25 * time.Millisecond}
			stop := runDriver(t, newDriver(w))
			time.Sleep(period)
			got := atomic.LoadInt64(&w.frames)
			stop()

			want := int64(period.Seconds() * fps)
			if got < want-5 || got > want+2 {
				t.Errorf("got %d frames in %v, want %d", got, period, want)
			}
		})
	}
}
