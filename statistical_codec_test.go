package syncodec

import (
	"math"
	"reflect"
	"testing"
)

func TestLaplaceNoiseDistribution(t *testing.T) {
	const (
		n     = 1_000_000
		scale = 0.15
	)
	l := newLaplaceNoise(1, scale)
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

func frameSequence(t *testing.T, n int, opts ...StatisticalCodecOption) []Frame {
	t.Helper()
	c, err := NewStatisticalEncoder(nopWriter{}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	frames := make([]Frame, n)
	for i := range frames {
		frames[i] = c.nextFrame()
	}
	return frames
}

func TestStatisticalCodecSameSeedReproducible(t *testing.T) {
	a := frameSequence(t, 100, WithSeed(42))
	b := frameSequence(t, 100, WithSeed(42))
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same seed produced different frame sequences")
	}
}

func TestStatisticalCodecDifferentSeedsDiffer(t *testing.T) {
	a := frameSequence(t, 100, WithSeed(1))
	b := frameSequence(t, 100, WithSeed(2))
	if reflect.DeepEqual(a, b) {
		t.Fatal("different seeds produced identical frame sequences")
	}
}

func TestStatisticalCodecIndependentNoiseSources(t *testing.T) {
	c, err := NewStatisticalEncoder(nopWriter{})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		if c.frameSizeNoiser.noise() != c.frameDurationNoiser.noise() {
			return
		}
	}
	t.Fatal("frame size and frame interval noise are identical")
}
