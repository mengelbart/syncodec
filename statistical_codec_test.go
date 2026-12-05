package syncodec

import (
	"reflect"
	"testing"
)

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
