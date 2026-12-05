package syncodec

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
)

// Distribution is a distribution of normalized deviations of frame sizes or
// frame intervals from their reference values. A sample x scales the
// reference value by 1-x.
type Distribution interface {
	// Sample returns a sample drawn using r. It must draw all randomness
	// from r so that equal seeds produce equal samples.
	Sample(r *rand.Rand) float64
}

// Laplacian is the zero-mean Laplacian distribution of RFC 8593 with scale
// parameter Scale.
type Laplacian struct {
	Scale float64
}

// Sample returns a Laplacian distributed sample.
func (l Laplacian) Sample(r *rand.Rand) float64 {
	return l.Scale * (r.ExpFloat64() - r.ExpFloat64())
}

// Validate returns an error if Scale is not a finite non-negative number.
func (l Laplacian) Validate() error {
	return validScale("laplacian scale", l.Scale)
}

// Gaussian is the zero-mean normal distribution with standard deviation
// StdDev.
type Gaussian struct {
	StdDev float64
}

// Sample returns a normally distributed sample.
func (g Gaussian) Sample(r *rand.Rand) float64 {
	return g.StdDev * r.NormFloat64()
}

// Validate returns an error if StdDev is not a finite non-negative number.
func (g Gaussian) Validate() error {
	return validScale("gaussian standard deviation", g.StdDev)
}

// Empirical is the empirical distribution of a set of samples, for example
// normalized deviations measured from encoder logs. Sample draws one of the
// samples uniformly at random.
type Empirical struct {
	samples []float64
}

// NewEmpirical returns the empirical distribution of samples. It returns an
// error if samples is empty or contains a NaN or infinite value.
func NewEmpirical(samples []float64) (*Empirical, error) {
	if len(samples) == 0 {
		return nil, errors.New("empirical distribution needs at least one sample")
	}
	for i, s := range samples {
		if math.IsNaN(s) || math.IsInf(s, 0) {
			return nil, fmt.Errorf("sample %d is not finite: %v", i, s)
		}
	}
	return &Empirical{samples: slices.Clone(samples)}, nil
}

// LoadEmpirical reads samples from r and returns their empirical
// distribution. Values are separated by newlines, commas or whitespace. Empty
// lines and lines starting with # are skipped.
func LoadEmpirical(r io.Reader) (*Empirical, error) {
	var samples []float64
	sc := bufio.NewScanner(r)
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		fields := strings.FieldsFunc(text, func(c rune) bool {
			return c == ',' || c == ' ' || c == '\t' || c == ';'
		})
		for _, f := range fields {
			v, err := strconv.ParseFloat(f, 64)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			samples = append(samples, v)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return NewEmpirical(samples)
}

// Sample returns one of the samples chosen uniformly at random.
func (e *Empirical) Sample(r *rand.Rand) float64 {
	return e.samples[r.IntN(len(e.samples))]
}

// Len returns the number of samples.
func (e *Empirical) Len() int {
	return len(e.samples)
}

// Validate returns an error if e has no samples.
func (e *Empirical) Validate() error {
	if e == nil || len(e.samples) == 0 {
		return errors.New("empirical distribution has no samples")
	}
	return nil
}

// validDistribution returns an error if d is nil or its Validate method fails.
func validDistribution(name string, d Distribution) error {
	if d == nil {
		return fmt.Errorf("%s must not be nil", name)
	}
	if v, ok := d.(interface{ Validate() error }); ok {
		if err := v.Validate(); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

// noiseSource draws samples of a distribution from its own seeded PCG source.
type noiseSource struct {
	rnd  *rand.Rand
	dist Distribution
}

func newNoiseSource(seed int64, stream uint64, d Distribution) *noiseSource {
	return &noiseSource{
		rnd:  rand.New(rand.NewPCG(uint64(seed), stream)),
		dist: d,
	}
}

func (n *noiseSource) noise() float64 {
	return n.dist.Sample(n.rnd)
}
