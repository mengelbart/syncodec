package syncodec

import (
	"math"
	"testing"
	"time"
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
			if _, err := NewPerfectGenerator(tc.opts...); err == nil {
				t.Error("generator: expected error")
			}
			if _, err := NewPerfectCodec(nopWriter{}, tc.opts...); err == nil {
				t.Error("codec: expected error")
			}
		})
	}
}

func newTestPerfectGenerator(t *testing.T, opts ...PerfectCodecOption) *PerfectGenerator {
	t.Helper()
	g, err := NewPerfectGenerator(opts...)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestPerfectGeneratorExactLongTermRate(t *testing.T) {
	cases := []struct {
		fps  int
		rate int
	}{
		{30, 1_000_000},
		{25, 1_000_000},
		{60, 1_234_567},
		{7, 150_001},
	}
	for _, tc := range cases {
		g := newTestPerfectGenerator(t,
			WithPerfectRateRange(1, testRMax),
			WithPerfectFramesPerSecond(tc.fps),
			WithPerfectInitialTargetBitrate(tc.rate),
		)
		const seconds = 3600
		b0 := tc.rate / (8 * tc.fps)
		total := 0
		now := epoch
		for i := 0; i < tc.fps*seconds; i++ {
			f := g.Next(now)
			if f.Size != b0 && f.Size != b0+1 {
				t.Fatalf("fps=%d rate=%d frame %d: size %d, want %d or %d", tc.fps, tc.rate, i, f.Size, b0, b0+1)
			}
			total += f.Size
			now = now.Add(f.Duration)
		}
		if want := tc.rate * seconds / 8; total != want {
			t.Errorf("fps=%d rate=%d: total = %d bytes, want %d", tc.fps, tc.rate, total, want)
		}
	}
}

func TestPerfectGeneratorFrameMetadata(t *testing.T) {
	g := newTestPerfectGenerator(t, WithPerfectFramesPerSecond(50))
	for i := uint64(0); i < 5; i++ {
		now := at(time.Duration(i) * 20 * time.Millisecond)
		f := g.Next(now)
		if f.Seq != i || !f.Timestamp.Equal(now) || f.Duration != 20*time.Millisecond || f.KeyFrame {
			t.Errorf("frame %d: unexpected %v", i, f)
		}
	}
}

func TestPerfectGeneratorRateChangeAppliesImmediately(t *testing.T) {
	g := newTestPerfectGenerator(t, WithPerfectFramesPerSecond(25))
	g.Next(epoch)
	g.SetTargetBitrate(at(time.Millisecond), 600_000)
	if got := g.TargetBitrate(at(time.Millisecond)); got != 600_000 {
		t.Errorf("rate = %v, want 600000", got)
	}
	f := g.Next(at(40 * time.Millisecond))
	if f.TargetBitrate != 600_000 || f.Size != 600_000/8/25 {
		t.Errorf("got rate %d size %d, want 600000 and %d", f.TargetBitrate, f.Size, 600_000/8/25)
	}
}

func TestPerfectGeneratorKeyFrameIgnored(t *testing.T) {
	g := newTestPerfectGenerator(t)
	g.RequestKeyFrame()
	if f := g.Next(epoch); f.KeyFrame || f.Size != 1_000_000/8/30 {
		t.Errorf("unexpected frame after RequestKeyFrame: %v", f)
	}
}

func TestPerfectGeneratorFrameSizeLargeRate(t *testing.T) {
	g := newTestPerfectGenerator(t, WithPerfectRateRange(1, math.MaxInt), WithPerfectInitialTargetBitrate(math.MaxInt))
	for i := 0; i < 10; i++ {
		if n := g.Next(epoch).Size; n <= 0 {
			t.Fatalf("frame %d: size %d overflowed", i, n)
		}
	}
}

func TestPerfectGeneratorClamping(t *testing.T) {
	g := newTestPerfectGenerator(t,
		WithPerfectRateRange(500_000, 2_000_000),
		WithPerfectInitialTargetBitrate(5_000_000),
	)
	if lo, hi := g.RateRange(); lo != 500_000 || hi != 2_000_000 {
		t.Errorf("RateRange = [%v, %v], want [500000, 2000000]", lo, hi)
	}
	if got := g.TargetBitrate(epoch); got != 2_000_000 {
		t.Errorf("initial rate = %v, want clamped 2000000", got)
	}
	g.SetTargetBitrate(epoch, 1)
	if got := g.TargetBitrate(epoch); got != 500_000 {
		t.Errorf("rate = %v, want clamped 500000", got)
	}
	g.SetTargetBitrate(epoch, 1_000_000)
	if got := g.TargetBitrate(epoch); got != 1_000_000 {
		t.Errorf("rate = %v, want 1000000", got)
	}
	g.SetTargetBitrate(epoch, 10_000_000)
	if got := g.RequestedTargetBitrate(); got != 2_000_000 {
		t.Errorf("requested = %v, want clamped 2000000", got)
	}
}

func TestPerfectGeneratorDefaults(t *testing.T) {
	g := newTestPerfectGenerator(t)
	if g.fps != defaultFPS || g.TargetBitrate(epoch) != defaultTargetBitrateBps || g.rMin != defaultRMin || g.rMax != defaultRMax {
		t.Errorf("defaults not applied: %+v", g)
	}
}

func TestPerfectCodecBitrate(t *testing.T) {
	c := newTestPerfectCodec(t, nopWriter{}, WithPerfectRateRange(500_000, 2_000_000))
	c.SetTargetBitrate(10_000_000)
	if got := c.GetTargetBitrate(); got != 2_000_000 {
		t.Errorf("rate = %v, want clamped 2000000", got)
	}
	if got := c.GetRequestedTargetBitrate(); got != 2_000_000 {
		t.Errorf("requested = %v, want 2000000", got)
	}
}
