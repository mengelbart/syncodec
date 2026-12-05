package syncodec

import (
	"math"
	"slices"
	"testing"
	"time"
)

// keyFrameIndices returns the indices of key frames among n frames of g,
// calling hook before every frame.
func keyFrameIndices(g *StatisticalGenerator, n int, hook func(i int, now time.Duration)) []int {
	var keys []int
	now := epoch
	for i := 0; i < n; i++ {
		if hook != nil {
			hook(i, now)
		}
		f := g.Next(now)
		if f.KeyFrame {
			keys = append(keys, i)
		}
		now += f.Duration
	}
	return keys
}

func TestKeyFrameIntervalDisabledByDefault(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 4, 13_500)
	if keys := keyFrameIndices(g, 1000, nil); len(keys) != 0 {
		t.Errorf("key frames at %v, want none", keys)
	}
}

func TestKeyFrameInterval(t *testing.T) {
	g := newDeterministicGenerator(t, 1_200_000, 4, 13_500, WithKeyFrameInterval(10))
	b0 := 1_200_000 / 8 / 30
	rest := int(math.Round((4*float64(b0) - 13_500) / 3))
	for i := 0; i < 30; i++ {
		f := g.Next(epoch)
		var want int
		switch i % 10 {
		case 0:
			want = 13_500
		case 1, 2, 3:
			want = rest
		default:
			want = b0
		}
		if f.KeyFrame != (i%10 == 0) || f.Size != want {
			t.Errorf("frame %d: got %v, want %d bytes key=%t", i, f, want, i%10 == 0)
		}
	}
}

func TestKeyFrameIntervalIgnoresSkippedFrames(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 2, 13_500, WithKeyFrameInterval(5))
	keys := keyFrameIndices(g, 12, func(i int, now time.Duration) {
		if i == 2 {
			g.SkipFrames(now, 2)
		}
	})
	if want := []int{0, 7}; !slices.Equal(keys, want) {
		t.Errorf("key frames at %v, want %v", keys, want)
	}
}

func TestKeyFrameIntervalRestartedByKeyFrames(t *testing.T) {
	g := newDeterministicGenerator(t, 1_000_000, 2, 13_500, WithKeyFrameInterval(10), WithReactionLatency(0))
	keys := keyFrameIndices(g, 35, func(i int, now time.Duration) {
		switch i {
		case 3:
			g.RequestKeyFrame(now)
		case 18:
			g.SetTargetBitrate(now, 2_000_000)
		}
	})
	if want := []int{0, 3, 13, 18, 28}; !slices.Equal(keys, want) {
		t.Errorf("key frames at %v, want %v", keys, want)
	}
}

func TestKeyFrameIntervalMeanRate(t *testing.T) {
	const rate = 1_000_000
	g := newTestGenerator(t, WithInitialTargetBitrate(rate), WithKeyFrameInterval(60))
	now := epoch
	bytes, keys := 0, 0
	for now < at(10*time.Minute) {
		f := g.Next(now)
		bytes += f.Size
		if f.KeyFrame {
			keys++
		}
		now += f.Duration
	}
	got := float64(bytes) * 8 / (now - epoch).Seconds()
	if math.Abs(got-rate)/rate > 0.01 {
		t.Errorf("mean rate = %.0f bps, want %d bps", got, rate)
	}
	if want := 10 * 60 * 30 / 60; math.Abs(float64(keys-want)) > float64(want)/50 {
		t.Errorf("got %d key frames, want about %d", keys, want)
	}
}

func TestKeyFrameIntervalOption(t *testing.T) {
	g := newTestGenerator(t, WithKeyFrameInterval(25))
	if g.cfg.KeyFrameInterval != 25 {
		t.Errorf("KeyFrameInterval = %d, want 25", g.cfg.KeyFrameInterval)
	}
	if _, err := NewStatisticalGenerator(WithKeyFrameInterval(-1)); err == nil {
		t.Error("expected error for negative key frame interval")
	}
}
