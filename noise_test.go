package syncodec

import (
	"fmt"
	"hash/fnv"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func sampleMoments(n int, src *noiseSource) (mean, mad, std float64) {
	var sum, sumAbs, sumSq float64
	for i := 0; i < n; i++ {
		x := src.noise()
		sum += x
		sumAbs += math.Abs(x)
		sumSq += x * x
	}
	mean = sum / float64(n)
	return mean, sumAbs / float64(n), math.Sqrt(sumSq/float64(n) - mean*mean)
}

func TestLaplacianDistribution(t *testing.T) {
	const scale = 0.15
	mean, mad, _ := sampleMoments(1_000_000, newNoiseSource(1, 0, Laplacian{Scale: scale}))
	if math.Abs(mean) > 0.01*scale {
		t.Errorf("mean = %v, want ~0", mean)
	}
	if math.Abs(mad-scale) > 0.01*scale {
		t.Errorf("mean absolute deviation = %v, want ~%v", mad, scale)
	}
}

func TestGaussianDistribution(t *testing.T) {
	const sd = 0.2
	mean, _, std := sampleMoments(1_000_000, newNoiseSource(1, 0, Gaussian{StdDev: sd}))
	if math.Abs(mean) > 0.01*sd {
		t.Errorf("mean = %v, want ~0", mean)
	}
	if math.Abs(std-sd) > 0.01*sd {
		t.Errorf("standard deviation = %v, want ~%v", std, sd)
	}
}

func TestEmpiricalDistribution(t *testing.T) {
	samples := []float64{-0.2, 0, 0.1, 0.3}
	e, err := NewEmpirical(samples)
	if err != nil {
		t.Fatal(err)
	}
	samples[0] = 99
	src := newNoiseSource(1, 0, e)
	const n = 100_000
	counts := map[float64]int{}
	for i := 0; i < n; i++ {
		counts[src.noise()]++
	}
	if len(counts) != 4 {
		t.Fatalf("drew values %v, want the 4 samples", counts)
	}
	for _, v := range []float64{-0.2, 0, 0.1, 0.3} {
		if c := counts[v]; math.Abs(float64(c)/n-0.25) > 0.01 {
			t.Errorf("value %v drawn with frequency %v, want ~0.25", v, float64(c)/n)
		}
	}
}

func TestNewEmpiricalInvalid(t *testing.T) {
	for _, s := range [][]float64{nil, {}, {0, math.NaN()}, {math.Inf(-1)}} {
		if _, err := NewEmpirical(s); err == nil {
			t.Errorf("NewEmpirical(%v): expected error", s)
		}
	}
}

func TestLoadEmpirical(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []float64
	}{
		{"one per line", "0.1\n-0.2\n0.3\n", []float64{0.1, -0.2, 0.3}},
		{"csv", "0.1,-0.2\n0.3, 0.4\n", []float64{0.1, -0.2, 0.3, 0.4}},
		{"comments and blank lines", "# deviations\n\n0.1\n  \n-1e-2\r\n", []float64{0.1, -0.01}},
		{"whitespace separated", "0.1 0.2\t0.3", []float64{0.1, 0.2, 0.3}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, err := LoadEmpirical(strings.NewReader(tc.in))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(e.samples, tc.want) {
				t.Errorf("got %v, want %v", e.samples, tc.want)
			}
			if e.Len() != len(tc.want) {
				t.Errorf("Len() = %d, want %d", e.Len(), len(tc.want))
			}
		})
	}
}

func TestLoadEmpiricalInvalid(t *testing.T) {
	for _, in := range []string{"", "# only a comment\n", "0.1\nabc\n", "0.1,NaN\n", "frame_size\n0.1\n"} {
		if _, err := LoadEmpirical(strings.NewReader(in)); err == nil {
			t.Errorf("LoadEmpirical(%q): expected error", in)
		}
	}
}

func TestInvalidDistributions(t *testing.T) {
	cases := []struct {
		name string
		d    Distribution
	}{
		{"negative laplacian scale", Laplacian{Scale: -1}},
		{"NaN laplacian scale", Laplacian{Scale: math.NaN()}},
		{"infinite gaussian standard deviation", Gaussian{StdDev: math.Inf(1)}},
		{"negative gaussian standard deviation", Gaussian{StdDev: -0.1}},
		{"empty empirical", &Empirical{}},
		{"nil empirical", (*Empirical)(nil)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewStatisticalGenerator(WithFrameSizeNoise(tc.d)); err == nil {
				t.Error("frame size noise: expected error")
			}
			if _, err := NewStatisticalGenerator(WithFrameIntervalNoise(tc.d)); err == nil {
				t.Error("frame interval noise: expected error")
			}
		})
	}
}

// frameHash returns a hash of the sizes and durations of frames.
func frameHash(frames []Frame) uint64 {
	h := fnv.New64a()
	for _, f := range frames {
		fmt.Fprintln(h, f.Size, int64(f.Duration))
	}
	return h.Sum64()
}

func TestDefaultNoiseOutputUnchanged(t *testing.T) {
	const want uint64 = 0xbd215e0aec235534
	if got := frameHash(frameSequence(t, 300, WithSeed(42))); got != want {
		t.Errorf("frame hash = %#x, want %#x", got, want)
	}
}

func TestExplicitLaplacianMatchesDefault(t *testing.T) {
	a := frameSequence(t, 300, WithSeed(7), WithScaleB(0.2), WithScaleT(0.1))
	b := frameSequence(t, 300, WithSeed(7),
		WithFrameSizeNoise(Laplacian{Scale: 0.2}),
		WithFrameIntervalNoise(Laplacian{Scale: 0.1}),
	)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("explicit Laplacian differs from ScaleB and ScaleT")
	}
}

func TestDistributionsReproducible(t *testing.T) {
	e, err := NewEmpirical([]float64{-0.3, -0.1, 0, 0.05, 0.2})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		d    Distribution
	}{
		{"gaussian", Gaussian{StdDev: 0.1}},
		{"empirical", e},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := func(seed int64) []Option {
				return []Option{WithSeed(seed), WithFrameSizeNoise(tc.d), WithFrameIntervalNoise(tc.d)}
			}
			a := frameSequence(t, 300, opts(42)...)
			b := frameSequence(t, 300, opts(42)...)
			if !reflect.DeepEqual(a, b) {
				t.Error("same seed produced different frame sequences")
			}
			c := frameSequence(t, 300, opts(43)...)
			if reflect.DeepEqual(a, c) {
				t.Error("different seeds produced identical frame sequences")
			}
		})
	}
}

func TestEmpiricalNoiseShapesFrames(t *testing.T) {
	size, err := NewEmpirical([]float64{0.5})
	if err != nil {
		t.Fatal(err)
	}
	interval, err := NewEmpirical([]float64{-0.5})
	if err != nil {
		t.Fatal(err)
	}
	g := newTestGenerator(t,
		WithInitialTargetBitrate(1_200_000),
		WithFrameSizeNoise(size),
		WithFrameIntervalNoise(interval),
	)
	now := epoch
	for i := 0; i < 10; i++ {
		f := g.Next(now)
		if f.Size != 2500 {
			t.Errorf("frame %d size = %d, want 2500", i, f.Size)
		}
		if want := time.Second / 30 * 3 / 2; f.Duration != want {
			t.Errorf("frame %d duration = %v, want %v", i, f.Duration, want)
		}
		now += f.Duration
	}
}
