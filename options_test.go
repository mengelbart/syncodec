package syncodec

import (
	"math"
	"testing"
	"time"
)

func TestInvalidOptions(t *testing.T) {
	cases := []struct {
		name string
		opts []StatisticalCodecOption
	}{
		{"zero initial rate", []StatisticalCodecOption{WithInitialTargetBitrate(0)}},
		{"negative initial rate", []StatisticalCodecOption{WithInitialTargetBitrate(-1)}},
		{"zero fps", []StatisticalCodecOption{WithFramesPerSecond(0)}},
		{"negative fps", []StatisticalCodecOption{WithFramesPerSecond(-30)}},
		{"negative scaleB", []StatisticalCodecOption{WithScaleB(-0.1)}},
		{"NaN scaleB", []StatisticalCodecOption{WithScaleB(math.NaN())}},
		{"infinite scaleB", []StatisticalCodecOption{WithScaleB(math.Inf(1))}},
		{"negative scaleT", []StatisticalCodecOption{WithScaleT(-0.1)}},
		{"NaN scaleT", []StatisticalCodecOption{WithScaleT(math.NaN())}},
		{"negative burst threshold", []StatisticalCodecOption{WithBurstThreshold(-1)}},
		{"NaN burst threshold", []StatisticalCodecOption{WithBurstThreshold(math.NaN())}},
		{"negative reaction latency", []StatisticalCodecOption{WithReactionLatency(-time.Millisecond)}},
		{"zero burst frames", []StatisticalCodecOption{WithBurstFrames(0)}},
		{"zero burst frame size", []StatisticalCodecOption{WithBurstFrameSize(0)}},
		{"zero burst frame size factor", []StatisticalCodecOption{WithBurstFrameSizeFactor(0)}},
		{"NaN burst frame size factor", []StatisticalCodecOption{WithBurstFrameSizeFactor(math.NaN())}},
		{"zero min rate", []StatisticalCodecOption{WithRateRange(0, 1_000_000)}},
		{"min rate above max rate", []StatisticalCodecOption{WithRateRange(2_000_000, 1_000_000)}},
		{"zero min frame size", []StatisticalCodecOption{WithFrameSizeBounds(0, 1000)}},
		{"min frame size above max", []StatisticalCodecOption{WithFrameSizeBounds(1000, 10)}},
		{"burst frame size above fs_max", []StatisticalCodecOption{
			WithBurstFrameSize(2_000_000),
		}},
		{"burst frame size below fs_min", []StatisticalCodecOption{
			WithFrameSizeBounds(100, 1000), WithBurstFrameSize(50),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewStatisticalGenerator(tc.opts...); err == nil {
				t.Error("generator: expected error")
			}
			if _, err := NewStatisticalCodec(nopWriter{}, tc.opts...); err == nil {
				t.Error("codec: expected error")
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
	if g.rMin != 500_000 || g.rMax != 5_000_000 || g.TargetBitrate(epoch) != 5_000_000 ||
		g.fps != 60 || g.tau != 0 || g.burstFrameCount != 1 || g.burstFrameSize != 20_000 ||
		g.frameSizeMin != 1 || g.frameSizeMax != 50_000 || g.burstThreshold != 0.5 || g.seed != 7 {
		t.Errorf("options not applied: %+v", g)
	}
}

func TestStatisticalGeneratorDefaults(t *testing.T) {
	g, err := NewStatisticalGenerator()
	if err != nil {
		t.Fatal(err)
	}
	if g.TargetBitrate(epoch) != defaultTargetBitrateBps || g.fps != defaultFPS || g.tau != defaultTau ||
		g.burstFrameCount != defaultBurstFrameCount || g.burstFrameSize != defaultBurstFrameSize ||
		g.rMin != defaultRMin || g.rMax != defaultRMax || g.scaleB != defaultScaleB || g.scaleT != defaultScaleT {
		t.Errorf("defaults not applied: %+v", g)
	}
}

func TestBurstFrameSizeFactor(t *testing.T) {
	g := newTestGenerator(t, WithInitialTargetBitrate(2_400_000), WithBurstFrames(4), WithBurstFrameSizeFactor(3), WithScaleB(0))
	g.RequestKeyFrame()

	b0 := 2_400_000 / 8.0 / float64(g.fps)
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
			g.RequestKeyFrame()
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
