package syncodec

import (
	"math"
	"testing"
	"time"
)

func TestRequestKeyFrameWithinTau(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 8, 13_500)

	g.SetTargetBitrate(epoch, 2_000_000)
	for i := 0; i < g.cfg.BurstFrames; i++ {
		g.Next(epoch)
	}

	g.RequestKeyFrame(epoch)
	f := g.Next(at(time.Millisecond))
	if f.Size != 13_500 || !f.KeyFrame {
		t.Fatalf("got %d bytes key=%t, want K_B=13500 key frame", f.Size, f.KeyFrame)
	}
	if f.TargetBitrate != 2_000_000 {
		t.Errorf("rate = %v, want 2000000", f.TargetBitrate)
	}
	if g.remainingBurstFrames != g.cfg.BurstFrames-1 {
		t.Errorf("remainingBurstFrames = %d, want %d", g.remainingBurstFrames, g.cfg.BurstFrames-1)
	}

	// The key frame does not count as a transition, so tau runs from epoch.
	g.SetTargetBitrate(at(time.Millisecond), 3_000_000)
	if got := g.TargetBitrate(at(g.cfg.ReactionLatency)); got != 3_000_000 {
		t.Errorf("rate at tau = %v, want 3000000", got)
	}
}

func TestRequestKeyFrameRestartsBurst(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 8, 13_500)
	g.RequestKeyFrame(epoch)
	g.Next(epoch)
	g.Next(epoch)

	g.RequestKeyFrame(epoch)
	if f := g.Next(epoch); f.Size != 13_500 || !f.KeyFrame {
		t.Fatalf("got %d bytes key=%t, want K_B=13500 key frame", f.Size, f.KeyFrame)
	}
	steady := int(math.Round(1_000_000 / 8.0 / float64(g.cfg.FPS)))
	for i := 1; i < g.cfg.BurstFrames; i++ {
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
	g.RequestKeyFrame(epoch)
	g.RequestKeyFrame(epoch)
	if f := g.Next(epoch); f.Size != 13_500 {
		t.Fatalf("got %d bytes, want K_B=13500", f.Size)
	}
	for i := 1; i < g.cfg.BurstFrames; i++ {
		if f := g.Next(epoch); f.Size == 13_500 || f.KeyFrame {
			t.Fatalf("frame %d: unexpected second K_B frame", i)
		}
	}
}

func TestRequestKeyFrameByDriver(t *testing.T) {
	w := make(chanWriter, 1024)
	d := newTestDriver(t, w, WithFramesPerSecond(200), WithInitialTargetBitrate(1_000_000), WithScaleB(0), WithScaleT(0))
	stop := runDriver(t, d)
	defer stop()

	d.RequestKeyFrame()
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
