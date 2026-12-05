package syncodec

import (
	"testing"
	"time"
)

func TestFrameInterval(t *testing.T) {
	for _, fps := range []float64{30, 60} {
		g := newTestGenerator(t, WithFramesPerSecond(fps), WithScaleT(0))
		want := time.Second / time.Duration(fps)
		if got := g.FrameInterval(); got != want {
			t.Errorf("fps=%v: FrameInterval() = %v, want %v", fps, got, want)
		}
		if got := g.Next(epoch).Duration; got != want {
			t.Errorf("fps=%v: Next().Duration = %v, want %v", fps, got, want)
		}
	}
}

func TestFrameIntervalNoise(t *testing.T) {
	g := newTestGenerator(t, WithScaleT(0.15))
	t0 := g.FrameInterval()
	const n = 100_000
	var sum time.Duration
	varied := false
	for i := 0; i < n; i++ {
		d := g.Next(epoch).Duration
		sum += d
		varied = varied || d != t0
	}
	if !varied {
		t.Fatal("frame interval noise has no effect")
	}
	mean := sum / n
	if diff := mean - t0; diff < -t0/100 || diff > t0/100 {
		t.Errorf("mean interval = %v, want ~%v", mean, t0)
	}
}
