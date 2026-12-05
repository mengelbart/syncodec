package syncodec

import (
	"math"
	"slices"
	"testing"
	"time"
)

func TestDefaultConfig(t *testing.T) {
	c := DefaultConfig()
	if err := c.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	want := Config{
		TargetBitrate:   1_000_000,
		FPS:             30,
		ReactionLatency: 200 * time.Millisecond,
		BurstFrames:     8,
		BurstFrameSize:  13_500,
		ScaleT:          0.15,
		ScaleB:          0.15,
		RMin:            150_000,
		RMax:            1_500_000,
		BurstThreshold:  0.1,
		FrameSizeMin:    10,
		FrameSizeMax:    1_000_000,
		Seed:            c.Seed,
		Resolution:      Resolution{1280, 720},
	}
	if c != want {
		t.Errorf("got %+v, want %+v", c, want)
	}
}

func TestConfigValidate(t *testing.T) {
	cases := []struct {
		name string
		mod  func(*Config)
	}{
		{"zero initial rate", func(c *Config) { c.TargetBitrate = 0 }},
		{"zero fps", func(c *Config) { c.FPS = 0 }},
		{"NaN fps", func(c *Config) { c.FPS = math.NaN() }},
		{"infinite fps", func(c *Config) { c.FPS = math.Inf(1) }},
		{"fps above 1e9", func(c *Config) { c.FPS = 2e9 }},
		{"negative reaction latency", func(c *Config) { c.ReactionLatency = -1 }},
		{"zero burst frames", func(c *Config) { c.BurstFrames = 0 }},
		{"negative burst frame size factor", func(c *Config) { c.BurstFrameSizeFactor = -1 }},
		{"infinite burst frame size factor", func(c *Config) { c.BurstFrameSizeFactor = math.Inf(1) }},
		{"NaN scaleT", func(c *Config) { c.ScaleT = math.NaN() }},
		{"negative scaleB", func(c *Config) { c.ScaleB = -0.1 }},
		{"zero min rate", func(c *Config) { c.RMin = 0 }},
		{"min rate above max rate", func(c *Config) { c.RMin, c.RMax = 2_000_000, 1_000_000 }},
		{"negative burst threshold", func(c *Config) { c.BurstThreshold = -1 }},
		{"zero min frame size", func(c *Config) { c.FrameSizeMin = 0 }},
		{"min frame size above max", func(c *Config) { c.FrameSizeMin, c.FrameSizeMax = 1000, 10 }},
		{"burst frame size above fs_max", func(c *Config) { c.BurstFrameSize = 2_000_000 }},
		{"zero resolution width", func(c *Config) { c.Resolution.Width = 0 }},
		{"negative resolution height", func(c *Config) { c.Resolution.Height = -1 }},
		{"negative key frame interval", func(c *Config) { c.KeyFrameInterval = -1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := DefaultConfig()
			tc.mod(&c)
			if c.Validate() == nil {
				t.Error("expected error")
			}
			if _, err := NewStatisticalGeneratorFromConfig(c); err == nil {
				t.Error("statistical: expected error")
			}
			if _, err := NewPerfectGeneratorFromConfig(c); err == nil {
				t.Error("perfect: expected error")
			}
		})
	}
}

func TestBurstFrameSizeIgnoredWithFactor(t *testing.T) {
	c := DefaultConfig()
	c.BurstFrameSize = 0
	c.BurstFrameSizeFactor = 2
	if err := c.Validate(); err != nil {
		t.Error(err)
	}
}

func TestConfigMatchesOptions(t *testing.T) {
	c := DefaultConfig()
	c.Seed = 3
	c.ScaleB = 0.3
	c.BurstFrames = 4
	fromConfig, err := NewStatisticalGeneratorFromConfig(c)
	if err != nil {
		t.Fatal(err)
	}
	fromOptions, err := NewStatisticalGenerator(WithSeed(3), WithScaleB(0.3), WithBurstFrames(4))
	if err != nil {
		t.Fatal(err)
	}
	var a, b []Frame
	var now time.Duration
	for i := 0; i < 100; i++ {
		if i == 50 {
			fromConfig.SetTargetBitrate(now, 500_000)
			fromOptions.SetTargetBitrate(now, 500_000)
		}
		a = append(a, fromConfig.Next(now))
		b = append(b, fromOptions.Next(now))
		now += a[i].Duration
	}
	if !slices.Equal(a, b) {
		t.Error("frame sequences differ")
	}
}
