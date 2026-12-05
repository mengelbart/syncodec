package syncodec

import (
	"math"
	"reflect"
	"testing"
	"time"
)

type nopWriter struct{}

func (nopWriter) WriteFrame(Frame) {}

const testRMax = 10_000_000

// epoch is the start of simulated time in generator tests.
var epoch = time.Unix(1_000, 0)

// at returns the simulated time d after epoch.
func at(d time.Duration) time.Time {
	return epoch.Add(d)
}

// newTestGenerator returns a generator with rate range [defaultRMin, testRMax].
func newTestGenerator(t *testing.T, opts ...StatisticalCodecOption) *StatisticalGenerator {
	t.Helper()
	opts = append([]StatisticalCodecOption{WithRateRange(defaultRMin, testRMax), WithSeed(1)}, opts...)
	g, err := NewStatisticalGenerator(opts...)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// newTestCodec returns a codec with rate range [defaultRMin, testRMax].
func newTestCodec(t *testing.T, w FrameWriter, opts ...StatisticalCodecOption) *StatisticalCodec {
	t.Helper()
	opts = append([]StatisticalCodecOption{WithRateRange(defaultRMin, testRMax)}, opts...)
	c, err := NewStatisticalCodec(w, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// newDeterministicGenerator returns a generator without frame size and frame
// interval noise.
func newDeterministicGenerator(t *testing.T, rate, burstCount, burstSize int, opts ...StatisticalCodecOption) *StatisticalGenerator {
	t.Helper()
	opts = append([]StatisticalCodecOption{
		WithInitialTargetBitrate(rate),
		WithBurstFrames(burstCount),
		WithBurstFrameSize(burstSize),
		WithScaleB(0),
		WithScaleT(0),
	}, opts...)
	return newTestGenerator(t, opts...)
}

func TestLaplaceNoiseDistribution(t *testing.T) {
	const (
		n     = 1_000_000
		scale = 0.15
	)
	l := newLaplaceNoise(1, 0, scale)
	var sum, sumAbs float64
	for i := 0; i < n; i++ {
		x := l.noise()
		if math.IsInf(x, 0) || math.IsNaN(x) {
			t.Fatalf("sample %d is %v", i, x)
		}
		sum += x
		sumAbs += math.Abs(x)
	}
	mean := sum / n
	mad := sumAbs / n
	if math.Abs(mean) > 0.01*scale {
		t.Errorf("mean = %v, want ~0", mean)
	}
	if math.Abs(mad-scale) > 0.01*scale {
		t.Errorf("mean absolute deviation = %v, want ~%v", mad, scale)
	}
}

// frameSequence returns n frames of a generator scheduled on its own
// timeline, with a rate change and a key frame request in between.
func frameSequence(t *testing.T, n int, opts ...StatisticalCodecOption) []Frame {
	t.Helper()
	g, err := NewStatisticalGenerator(opts...)
	if err != nil {
		t.Fatal(err)
	}
	frames := make([]Frame, n)
	now := epoch
	for i := range frames {
		if i == n/3 {
			g.SetTargetBitrate(now, 500_000)
		}
		if i == 2*n/3 {
			g.RequestKeyFrame()
		}
		frames[i] = g.Next(now)
		now = now.Add(frames[i].Duration)
	}
	return frames
}

func TestStatisticalGeneratorSameSeedReproducible(t *testing.T) {
	a := frameSequence(t, 300, WithSeed(42))
	b := frameSequence(t, 300, WithSeed(42))
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same seed produced different frame sequences")
	}
}

func TestStatisticalGeneratorDifferentSeedsDiffer(t *testing.T) {
	a := frameSequence(t, 100, WithSeed(1))
	b := frameSequence(t, 100, WithSeed(2))
	if reflect.DeepEqual(a, b) {
		t.Fatal("different seeds produced identical frame sequences")
	}
}

func TestStatisticalGeneratorIndependentNoiseSources(t *testing.T) {
	g := newTestGenerator(t)
	for i := 0; i < 100; i++ {
		if g.frameSizeNoiser.noise() != g.frameDurationNoiser.noise() {
			return
		}
	}
	t.Fatal("frame size and frame interval noise are identical")
}

func TestStatisticalGeneratorLongTermMeanRate(t *testing.T) {
	const rate = 1_000_000
	g := newTestGenerator(t, WithInitialTargetBitrate(rate))
	now := epoch
	bytes := 0
	for now.Before(at(10 * time.Minute)) {
		f := g.Next(now)
		bytes += f.Size
		now = now.Add(f.Duration)
	}
	got := float64(bytes) * 8 / now.Sub(epoch).Seconds()
	if math.Abs(got-rate)/rate > 0.01 {
		t.Errorf("mean rate = %.0f bps, want %d bps", got, rate)
	}
}
