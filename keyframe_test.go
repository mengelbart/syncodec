package syncodec

import (
	"math"
	"testing"
	"time"
)

func TestRequestKeyFrameWithinTau(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 8, 13_500)

	g.SetTargetBitrate(epoch, 2_000_000)
	for i := 0; i < g.burstFrameCount; i++ {
		g.Next(epoch)
	}

	g.RequestKeyFrame()
	f := g.Next(at(time.Millisecond))
	if f.Size != 13_500 || !f.KeyFrame {
		t.Fatalf("got %d bytes key=%t, want K_B=13500 key frame", f.Size, f.KeyFrame)
	}
	if f.TargetBitrate != 2_000_000 {
		t.Errorf("rate = %v, want 2000000", f.TargetBitrate)
	}
	if g.remainingBurstFrames != g.burstFrameCount-1 {
		t.Errorf("remainingBurstFrames = %d, want %d", g.remainingBurstFrames, g.burstFrameCount-1)
	}

	// The key frame does not count as a transition, so tau runs from epoch.
	g.SetTargetBitrate(at(time.Millisecond), 3_000_000)
	if got := g.TargetBitrate(at(g.tau)); got != 3_000_000 {
		t.Errorf("rate at tau = %v, want 3000000", got)
	}
}

func TestRequestKeyFrameRestartsBurst(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 8, 13_500)
	g.RequestKeyFrame()
	g.Next(epoch)
	g.Next(epoch)

	g.RequestKeyFrame()
	if f := g.Next(epoch); f.Size != 13_500 || !f.KeyFrame {
		t.Fatalf("got %d bytes key=%t, want K_B=13500 key frame", f.Size, f.KeyFrame)
	}
	steady := int(math.Round(1_000_000 / 8.0 / float64(g.fps)))
	for i := 1; i < g.burstFrameCount; i++ {
		if f := g.Next(epoch); f.Size == steady || f.KeyFrame {
			t.Fatalf("frame %d: got %d bytes key=%t, want reduced transient frame", i, f.Size, f.KeyFrame)
		}
	}
	if f := g.Next(epoch); f.Size != steady {
		t.Errorf("got %d bytes, want steady %d", f.Size, steady)
	}
}

func TestRequestKeyFrameSingleFrame(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 8, 13_500)
	g.RequestKeyFrame()
	g.RequestKeyFrame()
	if f := g.Next(epoch); f.Size != 13_500 {
		t.Fatalf("got %d bytes, want K_B=13500", f.Size)
	}
	for i := 1; i < g.burstFrameCount; i++ {
		if f := g.Next(epoch); f.Size == 13_500 || f.KeyFrame {
			t.Fatalf("frame %d: unexpected second K_B frame", i)
		}
	}
}

func TestRequestKeyFrameByLoop(t *testing.T) {
	w := make(chanWriter, 1024)
	c, err := NewStatisticalCodec(w, WithFramesPerSecond(200), WithInitialTargetBitrate(1_000_000), WithScaleB(0), WithScaleT(0))
	if err != nil {
		t.Fatal(err)
	}
	go c.Start()
	defer c.Close()

	c.RequestKeyFrame()
	timeout := time.After(time.Second)
	for {
		select {
		case f := <-w:
			if f.KeyFrame && f.Size == defaultBurstFrameSize {
				return
			}
		case <-timeout:
			t.Fatal("no K_B frame after RequestKeyFrame")
		}
	}
}

func TestPerfectCodecInterfaceExtensions(t *testing.T) {
	c := newTestPerfectCodec(t, nopWriter{})
	c.SetTargetBitrate(1_200_000)
	if got := c.GetRequestedTargetBitrate(); got != 1_200_000 {
		t.Errorf("requested = %v, want 1200000", got)
	}
	c.RequestKeyFrame()
	if lo, hi := c.RateRange(); lo != defaultRMin || hi != defaultRMax {
		t.Errorf("RateRange = [%v, %v], want [%v, %v]", lo, hi, defaultRMin, defaultRMax)
	}
}
