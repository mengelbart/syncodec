package syncodec

import (
	"math"
	"testing"
	"time"
)

func TestInvalidOptions(t *testing.T) {
	cases := []struct {
		name string
		opts []Option
	}{
		{"zero initial rate", []Option{WithInitialTargetBitrate(0)}},
		{"negative initial rate", []Option{WithInitialTargetBitrate(-1)}},
		{"zero fps", []Option{WithFramesPerSecond(0)}},
		{"negative fps", []Option{WithFramesPerSecond(-30)}},
		{"negative scaleB", []Option{WithScaleB(-0.1)}},
		{"NaN scaleB", []Option{WithScaleB(math.NaN())}},
		{"infinite scaleB", []Option{WithScaleB(math.Inf(1))}},
		{"negative scaleT", []Option{WithScaleT(-0.1)}},
		{"NaN scaleT", []Option{WithScaleT(math.NaN())}},
		{"negative burst threshold", []Option{WithBurstThreshold(-1)}},
		{"NaN burst threshold", []Option{WithBurstThreshold(math.NaN())}},
		{"negative reaction latency", []Option{WithReactionLatency(-time.Millisecond)}},
		{"zero burst frames", []Option{WithBurstFrames(0)}},
		{"zero burst frame size", []Option{WithBurstFrameSize(0)}},
		{"negative burst frame size factor", []Option{WithBurstFrameSizeFactor(-1)}},
		{"NaN burst frame size factor", []Option{WithBurstFrameSizeFactor(math.NaN())}},
		{"zero min rate", []Option{WithRateRange(0, 1_000_000)}},
		{"min rate above max rate", []Option{WithRateRange(2_000_000, 1_000_000)}},
		{"zero min frame size", []Option{WithFrameSizeBounds(0, 1000)}},
		{"min frame size above max", []Option{WithFrameSizeBounds(1000, 10)}},
		{"burst frame size above fs_max", []Option{
			WithBurstFrameSize(2_000_000),
		}},
		{"burst frame size below fs_min", []Option{
			WithFrameSizeBounds(100, 1000), WithBurstFrameSize(50),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewStatisticalGenerator(tc.opts...); err == nil {
				t.Error("expected error")
			}
		})
	}
}

func TestValidOptions(t *testing.T) {
	g, err := NewStatisticalGenerator(
		WithRateRange(500_000, 5_000_000),
		WithInitialTargetBitrate(5_000_000),
		WithFramesPerSecond(60),
		WithReactionLatency(0),
		WithBurstFrames(1),
		WithBurstFrameSize(20_000),
		WithFrameSizeBounds(1, 50_000),
		WithScaleB(0),
		WithScaleT(0),
		WithBurstThreshold(0.5),
		WithSeed(7),
	)
	if err != nil {
		t.Fatal(err)
	}
	if g.cfg.RMin != 500_000 || g.cfg.RMax != 5_000_000 || g.TargetBitrate(epoch) != 5_000_000 ||
		g.cfg.FPS != 60 || g.cfg.ReactionLatency != 0 || g.cfg.BurstFrames != 1 || g.cfg.BurstFrameSize != 20_000 ||
		g.cfg.FrameSizeMin != 1 || g.cfg.FrameSizeMax != 50_000 || g.cfg.BurstThreshold != 0.5 || g.cfg.Seed != 7 {
		t.Errorf("options not applied: %+v", g)
	}
}

func TestStatisticalGeneratorDefaults(t *testing.T) {
	g, err := NewStatisticalGenerator()
	if err != nil {
		t.Fatal(err)
	}
	if g.TargetBitrate(epoch) != defaultTargetBitrateBps || g.cfg.FPS != defaultFPS || g.cfg.ReactionLatency != defaultTau ||
		g.cfg.BurstFrames != defaultBurstFrameCount || g.cfg.BurstFrameSize != defaultBurstFrameSize ||
		g.cfg.RMin != defaultRMin || g.cfg.RMax != defaultRMax || g.cfg.ScaleB != defaultScaleB || g.cfg.ScaleT != defaultScaleT {
		t.Errorf("defaults not applied: %+v", g)
	}
}

func TestBurstFrameSizeFactor(t *testing.T) {
	g := newTestGenerator(t, WithInitialTargetBitrate(2_400_000), WithBurstFrames(4), WithBurstFrameSizeFactor(3), WithScaleB(0))
	g.RequestKeyFrame(epoch)

	b0 := 2_400_000 / 8.0 / float64(g.cfg.FPS)
	if got, want := g.Next(epoch).Size, int(math.Round(3*b0)); got != want {
		t.Errorf("first transient frame: got %d bytes, want %d", got, want)
	}
	for i := 1; i < 4; i++ {
		if got, want := g.Next(epoch).Size, int(math.Round(b0/3)); got != want {
			t.Errorf("frame %d: got %d bytes, want %d", i, got, want)
		}
	}
}

func TestFrameSizeBounds(t *testing.T) {
	g, err := NewStatisticalGenerator(
		WithFrameSizeBounds(4_000, 4_300),
		WithBurstFrameSize(4_100),
		WithScaleB(2),
		WithSeed(1),
	)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1000; i++ {
		if i%50 == 0 {
			g.RequestKeyFrame(epoch)
		}
		if n := g.Next(epoch).Size; n < 4_000 || n > 4_300 {
			t.Fatalf("frame %d: size %d outside [4000, 4300]", i, n)
		}
	}
}

func TestFrameIntervalNonNegative(t *testing.T) {
	g, err := NewStatisticalGenerator(WithScaleT(5), WithSeed(1))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1000; i++ {
		if d := g.Next(epoch).Duration; d < 0 {
			t.Fatalf("frame %d: negative interval %v", i, d)
		}
	}
}
