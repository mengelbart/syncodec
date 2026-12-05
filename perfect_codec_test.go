package syncodec

import (
	"math"
	"testing"
)

func newTestPerfectCodec(t *testing.T, w FrameWriter, opts ...PerfectCodecOption) *PerfectCodec {
	t.Helper()
	c, err := NewPerfectCodec(w, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPerfectCodecInvalidOptions(t *testing.T) {
	cases := []struct {
		name string
		opts []PerfectCodecOption
	}{
		{"zero initial rate", []PerfectCodecOption{WithPerfectInitialTargetBitrate(0)}},
		{"negative initial rate", []PerfectCodecOption{WithPerfectInitialTargetBitrate(-1)}},
		{"zero fps", []PerfectCodecOption{WithPerfectFramesPerSecond(0)}},
		{"negative fps", []PerfectCodecOption{WithPerfectFramesPerSecond(-30)}},
		{"zero min rate", []PerfectCodecOption{WithPerfectRateRange(0, 1_000_000)}},
		{"min rate above max rate", []PerfectCodecOption{WithPerfectRateRange(2_000_000, 1_000_000)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewPerfectCodec(nopWriter{}, tc.opts...); err == nil {
				t.Error("expected error")
			}
		})
	}
}

func TestPerfectCodecExactLongTermRate(t *testing.T) {
	const (
		fps    = 30
		rate   = 1_000_000
		frames = 30 * 3600
	)
	c := newTestPerfectCodec(t, nopWriter{}, WithPerfectFramesPerSecond(fps), WithPerfectInitialTargetBitrate(rate))
	total := 0
	for i := 0; i < frames; i++ {
		n := c.frameSize(rate)
		if n != 4166 && n != 4167 {
			t.Fatalf("frame %d: size %d, want 4166 or 4167", i, n)
		}
		total += n
	}
	if want := rate / 8 * (frames / fps); total != want {
		t.Errorf("total = %d bytes, want %d", total, want)
	}
}

func TestPerfectCodecFrameSizeLargeRate(t *testing.T) {
	c := newTestPerfectCodec(t, nopWriter{}, WithPerfectRateRange(1, math.MaxInt))
	for i := 0; i < 10; i++ {
		if n := c.frameSize(math.MaxInt); n <= 0 {
			t.Fatalf("frame %d: size %d overflowed", i, n)
		}
	}
}

func TestPerfectCodecClamping(t *testing.T) {
	c := newTestPerfectCodec(t, nopWriter{},
		WithPerfectRateRange(500_000, 2_000_000),
		WithPerfectInitialTargetBitrate(5_000_000),
	)
	if lo, hi := c.RateRange(); lo != 500_000 || hi != 2_000_000 {
		t.Errorf("RateRange = [%v, %v], want [500000, 2000000]", lo, hi)
	}
	if got := c.GetTargetBitrate(); got != 2_000_000 {
		t.Errorf("initial rate = %v, want clamped 2000000", got)
	}
	c.SetTargetBitrate(1)
	if got := c.GetTargetBitrate(); got != 500_000 {
		t.Errorf("rate = %v, want clamped 500000", got)
	}
	c.SetTargetBitrate(1_000_000)
	if got := c.GetTargetBitrate(); got != 1_000_000 {
		t.Errorf("rate = %v, want 1000000", got)
	}
	c.SetTargetBitrate(10_000_000)
	if got := c.GetRequestedTargetBitrate(); got != 2_000_000 {
		t.Errorf("requested = %v, want clamped 2000000", got)
	}
}

func TestPerfectCodecDefaults(t *testing.T) {
	c := newTestPerfectCodec(t, nopWriter{})
	if c.fps != defaultFPS || c.GetTargetBitrate() != defaultTargetBitrateBps {
		t.Errorf("defaults not applied: fps=%d rate=%d", c.fps, c.GetTargetBitrate())
	}
}
