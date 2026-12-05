package syncodec

import (
	"math"
	"testing"
	"time"
)

func TestStatisticalSetFrameRate(t *testing.T) {
	g := newDeterministicGenerator(t, 1_200_000, 8, 13_500)
	g.Next(epoch)
	g.SetFrameRate(at(time.Millisecond), 60)
	if got, want := g.FrameInterval(), time.Second/60; got != want {
		t.Errorf("FrameInterval() = %v, want %v", got, want)
	}
	f := g.Next(at(33 * time.Millisecond))
	if want := 1_200_000 / 8 / 60; f.Size != want || f.KeyFrame || f.Duration != time.Second/60 {
		t.Errorf("got %v, want steady frame of %d bytes and duration %v", f, want, time.Second/60)
	}
	if f.TargetBitrate != 1_200_000 {
		t.Errorf("TargetBitrate = %d, want 1200000", f.TargetBitrate)
	}
	if g.hasTransition || g.remainingBurstFrames != 0 {
		t.Error("frame rate change counted as rate transition or started a burst")
	}
}

func TestStatisticalSetFrameRateIgnoresInvalid(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 8, 13_500)
	want := g.FrameInterval()
	for _, fps := range []float64{0, -30, math.NaN(), math.Inf(1), 2e9} {
		g.SetFrameRate(epoch, fps)
		if got := g.FrameInterval(); got != want {
			t.Errorf("fps=%v: FrameInterval() = %v, want %v", fps, got, want)
		}
	}
}

func TestStatisticalSetFrameRateDuringTransient(t *testing.T) {
	g := newDeterministicGenerator(t, 1_200_000, 4, 13_500)
	g.RequestKeyFrame(epoch)
	g.Next(epoch)
	g.SetFrameRate(epoch, 20)
	b0 := 1_200_000 / 8.0 / 20
	want := int(math.Round((4*b0 - 13_500) / 3))
	for i := 1; i < 4; i++ {
		if f := g.Next(epoch); f.Size != want {
			t.Errorf("frame %d: got %d bytes, want %d", i, f.Size, want)
		}
	}
	if f := g.Next(epoch); f.Size != int(b0) {
		t.Errorf("got %d bytes, want steady %d", f.Size, int(b0))
	}
}

func TestStatisticalFractionalFrameRateMeanRate(t *testing.T) {
	const rate = 1_000_000
	g := newTestGenerator(t, WithInitialTargetBitrate(rate), WithFramesPerSecond(29.97))
	if got, want := g.FrameInterval(), 33_366_700*time.Nanosecond; got != want {
		t.Errorf("FrameInterval() = %v, want %v", got, want)
	}
	now := epoch
	bytes := 0
	for now < at(10*time.Minute) {
		if now >= at(5*time.Minute) {
			g.SetFrameRate(now, 12.5)
		}
		f := g.Next(now)
		bytes += f.Size
		now += f.Duration
	}
	got := float64(bytes) * 8 / (now - epoch).Seconds()
	if math.Abs(got-rate)/rate > 0.01 {
		t.Errorf("mean rate = %.0f bps, want %d bps", got, rate)
	}
}

func TestPerfectSetFrameRateExactRate(t *testing.T) {
	g := newTestPerfectGenerator(t, WithRateRange(1, testRMax), WithInitialTargetBitrate(1_000_000))
	segments := []struct {
		fps    float64
		rate   int
		frames int
	}{
		{30, 1_000_000, 1000},
		{29.97, 1_000_000, 2997},
		{50, 777_777, 1234},
		{7, 150_001, 700},
	}
	var owed float64
	total := 0
	now := epoch
	for _, s := range segments {
		g.SetFrameRate(now, s.fps)
		g.SetTargetBitrate(now, s.rate)
		if got, want := g.FrameInterval(), time.Duration(float64(time.Second)/s.fps); got != want {
			t.Errorf("fps=%v: FrameInterval() = %v, want %v", s.fps, got, want)
		}
		b0 := float64(s.rate) / 8 / s.fps
		for i := 0; i < s.frames; i++ {
			f := g.Next(now)
			if f.Size != int(b0) && f.Size != int(b0)+1 {
				t.Fatalf("fps=%v rate=%d frame %d: size %d, want %d or %d", s.fps, s.rate, i, f.Size, int(b0), int(b0)+1)
			}
			total += f.Size
			now += f.Duration
		}
		owed += float64(s.frames) * b0
	}
	if diff := owed - float64(total); diff < -1e-6 || diff >= 1 {
		t.Errorf("total = %d bytes, want floor of %.3f", total, owed)
	}
}

func TestPerfectSetFrameRateIgnoresInvalid(t *testing.T) {
	g := newTestPerfectGenerator(t)
	want := g.FrameInterval()
	for _, fps := range []float64{0, -30, math.NaN(), math.Inf(1), 2e9} {
		g.SetFrameRate(epoch, fps)
		if got := g.FrameInterval(); got != want {
			t.Errorf("fps=%v: FrameInterval() = %v, want %v", fps, got, want)
		}
	}
}

func TestDriverSetFrameRate(t *testing.T) {
	cases := map[string]func(w FrameWriter) *Driver{
		"statistical": func(w FrameWriter) *Driver {
			return newTestDriver(t, w, WithFramesPerSecond(50), WithScaleT(0))
		},
		"perfect": func(w FrameWriter) *Driver {
			return newTestPerfectDriver(t, w, WithFramesPerSecond(50))
		},
	}
	for name, newDriver := range cases {
		t.Run(name, func(t *testing.T) {
			w := make(chanWriter, 1024)
			d := newDriver(w)
			stop := runDriver(t, d)
			defer stop()
			d.SetFrameRate(200)
			timeout := time.After(time.Second)
			for {
				select {
				case f := <-w:
					if f.Duration == 5*time.Millisecond {
						return
					}
				case <-timeout:
					t.Fatal("no frame with the new frame interval")
				}
			}
		})
	}
}
