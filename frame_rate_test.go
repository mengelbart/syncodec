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
	cases := map[string]func(w FrameWriter) Codec{
		"statistical": func(w FrameWriter) Codec {
			c, err := NewStatisticalCodec(w, WithFramesPerSecond(fps))
			if err != nil {
				t.Fatal(err)
			}
			c.frameDurationNoiser = zeroNoise{}
			return c
		},
		"perfect": func(w FrameWriter) Codec {
			return newTestPerfectCodec(t, w, WithPerfectFramesPerSecond(fps))
		},
	}
	for name, newCodec := range cases {
		t.Run(name, func(t *testing.T) {
			w := &stallingWriter{delay: 25 * time.Millisecond}
			c := newCodec(w)
			go c.Start()
			time.Sleep(period)
			got := atomic.LoadInt64(&w.frames)
			c.Close()

			want := int64(period.Seconds() * fps)
			if got < want-5 || got > want+2 {
				t.Errorf("got %d frames in %v, want %d", got, period, want)
			}
		})
	}
}
