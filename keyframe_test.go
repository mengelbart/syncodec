package syncodec

import (
	"math"
	"testing"
	"time"
)

func TestRequestKeyFrameWithinTau(t *testing.T) {
	c := newDeterministicCodec(t, 1_000_000, 8, 13_500)
	now := time.Now()

	c.SetTargetBitrate(2_000_000)
	c.applyPendingBitrate(now)
	for c.remainingBurstFrames > 0 {
		c.nextFrame()
	}
	last := c.lastTargetBitrateUpdate

	c.RequestKeyFrame()
	if f := c.nextFrame(); f.Size != 13_500 {
		t.Fatalf("got %d bytes, want K_B=13500", f.Size)
	}
	if c.remainingBurstFrames != c.burstFrameCount-1 {
		t.Errorf("remainingBurstFrames = %d, want %d", c.remainingBurstFrames, c.burstFrameCount-1)
	}
	if !c.lastTargetBitrateUpdate.Equal(last) {
		t.Error("RequestKeyFrame changed lastTargetBitrateUpdate")
	}
	if got := c.GetTargetBitrate(); got != 2_000_000 {
		t.Errorf("rate = %v, want 2000000", got)
	}
}

func TestRequestKeyFrameRestartsBurst(t *testing.T) {
	c := newDeterministicCodec(t, 1_000_000, 8, 13_500)
	c.remainingBurstFrames = c.burstFrameCount
	c.nextFrame()
	c.nextFrame()

	c.RequestKeyFrame()
	if f := c.nextFrame(); f.Size != 13_500 {
		t.Fatalf("got %d bytes, want K_B=13500", f.Size)
	}
	steady := int(math.Round(1_000_000 / 8.0 / float64(c.fps)))
	for i := 1; i < c.burstFrameCount; i++ {
		c.nextFrame()
	}
	if f := c.nextFrame(); f.Size != steady {
		t.Errorf("got %d bytes, want steady %d", f.Size, steady)
	}
}

func TestRequestKeyFrameSingleFrame(t *testing.T) {
	c := newDeterministicCodec(t, 1_000_000, 8, 13_500)
	c.RequestKeyFrame()
	c.RequestKeyFrame()
	if f := c.nextFrame(); f.Size != 13_500 {
		t.Fatalf("got %d bytes, want K_B=13500", f.Size)
	}
	for i := 1; i < c.burstFrameCount; i++ {
		if f := c.nextFrame(); f.Size == 13_500 {
			t.Fatalf("frame %d: unexpected second K_B frame", i)
		}
	}
}

func TestRequestKeyFrameByLoop(t *testing.T) {
	w := make(chanWriter, 1024)
	c, err := NewStatisticalCodec(w, WithFramesPerSecond(200), WithInitialTargetBitrate(1_000_000))
	if err != nil {
		t.Fatal(err)
	}
	c.frameSizeNoiser = zeroNoise{}
	c.frameDurationNoiser = zeroNoise{}
	go c.Start()
	defer c.Close()

	c.RequestKeyFrame()
	timeout := time.After(time.Second)
	for {
		select {
		case f := <-w:
			if f.Size == c.burstFrameSize {
				return
			}
		case <-timeout:
			t.Fatal("no K_B frame after RequestKeyFrame")
		}
	}
}

func TestRequestedTargetBitrate(t *testing.T) {
	c := newTestCodec(t, WithInitialTargetBitrate(1_000_000))
	if got := c.GetRequestedTargetBitrate(); got != 1_000_000 {
		t.Fatalf("initial requested = %v, want 1000000", got)
	}
	now := time.Now()
	c.SetTargetBitrate(2_000_000)
	c.applyPendingBitrate(now)

	c.SetTargetBitrate(3_000_000)
	c.applyPendingBitrate(now.Add(time.Millisecond))
	if got := c.GetTargetBitrate(); got != 2_000_000 {
		t.Errorf("applied = %v, want 2000000", got)
	}
	if got := c.GetRequestedTargetBitrate(); got != 3_000_000 {
		t.Errorf("requested = %v, want 3000000", got)
	}

	c.applyPendingBitrate(now.Add(c.tau))
	if got := c.GetTargetBitrate(); got != 3_000_000 {
		t.Errorf("applied = %v, want 3000000", got)
	}

	c.SetTargetBitrate(1)
	if got := c.GetRequestedTargetBitrate(); got != defaultRMin {
		t.Errorf("requested = %v, want clamped %v", got, defaultRMin)
	}
}

func TestStatisticalCodecRateRange(t *testing.T) {
	c, err := NewStatisticalCodec(nopWriter{})
	if err != nil {
		t.Fatal(err)
	}
	lo, hi := c.RateRange()
	if lo != defaultRMin || hi != defaultRMax {
		t.Errorf("RateRange = [%v, %v], want [%v, %v]", lo, hi, defaultRMin, defaultRMax)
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
