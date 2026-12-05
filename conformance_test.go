package syncodec

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
	"time"
)

// Statistical conformance tests check long runs of the models against the
// definitions of RFC 8593. Tolerances are confAlpha standard errors of the
// estimated quantity, so a conforming model fails a test with negligible
// probability while the fixed seeds keep the outcome deterministic.

// confAlpha is the number of standard errors a statistic may deviate from its
// expected value.
const confAlpha = 5

// confFrames is the number of frames of a steady-state run, about 55 minutes
// at 30 fps.
const confFrames = 100_000

// runFrames drives g in virtual time from epoch for n frames and calls hook,
// if not nil, before each frame.
func runFrames(g Generator, n int, hook func(i int, now time.Duration)) []Frame {
	frames := make([]Frame, n)
	now := epoch
	for i := range frames {
		if hook != nil {
			hook(i, now)
		}
		frames[i] = g.Next(now)
		now += frames[i].Duration
	}
	return frames
}

// deviations returns the normalized frame size deviations x_B = 1 - size/B0
// and frame interval deviations x_t = 1 - duration/t0 of frames produced at
// frame rate fps.
func deviations(frames []Frame, fps float64) (xb, xt []float64) {
	t0 := float64(frameInterval(fps))
	xb = make([]float64, len(frames))
	xt = make([]float64, len(frames))
	for i, f := range frames {
		b0 := float64(f.TargetBitrate) / 8 / fps
		xb[i] = 1 - float64(f.Size)/b0
		xt[i] = 1 - float64(f.Duration)/t0
	}
	return xb, xt
}

func mean(xs []float64) float64 {
	var s float64
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

func meanAbs(xs []float64) float64 {
	var s float64
	for _, x := range xs {
		s += math.Abs(x)
	}
	return s / float64(len(xs))
}

// tailFraction returns the fraction of xs with |x| > c.
func tailFraction(xs []float64, c float64) float64 {
	n := 0
	for _, x := range xs {
		if math.Abs(x) > c {
			n++
		}
	}
	return float64(n) / float64(len(xs))
}

// correlation returns the Pearson correlation of a[i] and b[i+lag].
func correlation(a, b []float64, lag int) float64 {
	a, b = a[:len(a)-lag], b[lag:]
	ma, mb := mean(a), mean(b)
	var sab, saa, sbb float64
	for i := range a {
		da, db := a[i]-ma, b[i]-mb
		sab += da * db
		saa += da * da
		sbb += db * db
	}
	return sab / math.Sqrt(saa*sbb)
}

// meanRate returns the rate in bit per second of frames over their total
// duration.
func meanRate(frames []Frame) float64 {
	var bytes int
	var d time.Duration
	for _, f := range frames {
		bytes += f.Size
		d += f.Duration
	}
	return float64(bytes) * 8 / d.Seconds()
}

func newConformanceGenerator(t *testing.T, opts ...Option) *StatisticalGenerator {
	t.Helper()
	g, err := NewStatisticalGenerator(opts...)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// TestConformanceStatisticalSteadyRate checks that the mean output rate in
// steady state equals R_v. With Laplacian size and interval deviations of
// scale b, the relative standard error of the rate is about 2b/sqrt(n).
func TestConformanceStatisticalSteadyRate(t *testing.T) {
	cases := []struct {
		rate     int
		fps      float64
		scaleB   float64
		scaleT   float64
		seed     int64
		clampMax bool
	}{
		{rate: 1_000_000, fps: 30, scaleB: 0.15, scaleT: 0.15, seed: 1},
		{rate: 150_000, fps: 30, scaleB: 0.15, scaleT: 0.15, seed: 2},
		{rate: 1_500_000, fps: 60, scaleB: 0.1, scaleT: 0.05, seed: 3},
		{rate: 600_000, fps: 29.97, scaleB: 0.05, scaleT: 0.15, seed: 4},
		{rate: 400_000, fps: 15, scaleB: 0.15, scaleT: 0, seed: 5},
		{rate: 5_000_000, fps: 30, scaleB: 0.15, scaleT: 0.15, seed: 6, clampMax: true},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%dbps_%gfps", tc.rate, tc.fps), func(t *testing.T) {
			g := newConformanceGenerator(t,
				WithSeed(tc.seed),
				WithInitialTargetBitrate(tc.rate),
				WithFramesPerSecond(tc.fps),
				WithScaleB(tc.scaleB),
				WithScaleT(tc.scaleT),
			)
			want := float64(tc.rate)
			if tc.clampMax {
				want = defaultRMax
			}
			frames := runFrames(g, confFrames, nil)
			for _, f := range frames {
				if f.KeyFrame || float64(f.TargetBitrate) != want {
					t.Fatalf("unexpected frame in steady state: %v", f)
				}
			}
			n := float64(len(frames))
			se := math.Sqrt(2*tc.scaleB*tc.scaleB+2*tc.scaleT*tc.scaleT) / math.Sqrt(n)
			got := meanRate(frames)
			if rel := math.Abs(got-want) / want; rel > confAlpha*se {
				t.Errorf("mean rate = %.0f bps, want %.0f bps (relative error %.5f > %.5f)", got, want, rel, confAlpha*se)
			}
		})
	}
}

// TestConformanceStatisticalNoiseScale checks that the empirical scale of the
// normalized deviations DELTA_B and DELTA_t matches SCALE_B and SCALE_t. For a
// zero-mean Laplacian of scale b, |x| is exponential with mean b and standard
// deviation b, and P(|x| > b) = 1/e.
func TestConformanceStatisticalNoiseScale(t *testing.T) {
	cases := []struct {
		scaleB, scaleT float64
		seed           int64
	}{
		{0.15, 0.15, 11},
		{0.05, 0.1, 12},
		{0.1, 0.02, 13},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("B%g_t%g", tc.scaleB, tc.scaleT), func(t *testing.T) {
			const fps = 30
			g := newConformanceGenerator(t,
				WithSeed(tc.seed),
				WithInitialTargetBitrate(1_000_000),
				WithFramesPerSecond(fps),
				WithScaleB(tc.scaleB),
				WithScaleT(tc.scaleT),
			)
			xb, xt := deviations(runFrames(g, confFrames, nil), fps)
			checkLaplacian(t, "DELTA_B", xb, tc.scaleB)
			checkLaplacian(t, "DELTA_t", xt, tc.scaleT)
		})
	}
}

// checkLaplacian checks that xs are samples of a zero-mean Laplacian with
// scale b.
func checkLaplacian(t *testing.T, name string, xs []float64, b float64) {
	t.Helper()
	n := float64(len(xs))
	if m, se := mean(xs), math.Sqrt2*b/math.Sqrt(n); math.Abs(m) > confAlpha*se {
		t.Errorf("%s: mean = %.5f, want 0 +- %.5f", name, m, confAlpha*se)
	}
	if got, se := meanAbs(xs), b/math.Sqrt(n); math.Abs(got-b) > confAlpha*se {
		t.Errorf("%s: scale = %.5f, want %.5f +- %.5f", name, got, b, confAlpha*se)
	}
	p := math.Exp(-1)
	if got, se := tailFraction(xs, b), math.Sqrt(p*(1-p)/n); math.Abs(got-p) > confAlpha*se {
		t.Errorf("%s: P(|x| > scale) = %.4f, want %.4f +- %.4f", name, got, p, confAlpha*se)
	}
}

// TestConformanceStatisticalNoiseDistributions checks the empirical scale of
// frame size and interval deviations drawn from a Gaussian. For a zero-mean
// Gaussian of standard deviation s, E|x| = s*sqrt(2/pi) and
// Var|x| = s^2*(1-2/pi).
func TestConformanceStatisticalNoiseDistributions(t *testing.T) {
	const fps, sb, st = 30, 0.1, 0.05
	g := newConformanceGenerator(t,
		WithSeed(21),
		WithInitialTargetBitrate(1_000_000),
		WithFramesPerSecond(fps),
		WithFrameSizeNoise(Gaussian{StdDev: sb}),
		WithFrameIntervalNoise(Gaussian{StdDev: st}),
	)
	xb, xt := deviations(runFrames(g, confFrames, nil), fps)
	n := float64(len(xb))
	for _, c := range []struct {
		name string
		xs   []float64
		s    float64
	}{{"DELTA_B", xb, sb}, {"DELTA_t", xt, st}} {
		want := c.s * math.Sqrt(2/math.Pi)
		se := c.s * math.Sqrt((1-2/math.Pi)/n)
		if got := meanAbs(c.xs); math.Abs(got-want) > confAlpha*se {
			t.Errorf("%s: E|x| = %.5f, want %.5f +- %.5f", c.name, got, want, confAlpha*se)
		}
	}
}

// TestConformanceStatisticalIndependence checks that frame size and frame
// interval deviations are uncorrelated with each other and over time. Under
// independence the sample correlation has standard error 1/sqrt(n).
func TestConformanceStatisticalIndependence(t *testing.T) {
	for _, seed := range []int64{0, 1, 31, -7} {
		t.Run(fmt.Sprintf("seed%d", seed), func(t *testing.T) {
			const fps = 30
			g := newConformanceGenerator(t,
				WithSeed(seed),
				WithInitialTargetBitrate(1_000_000),
				WithFramesPerSecond(fps),
			)
			xb, xt := deviations(runFrames(g, confFrames, nil), fps)
			tol := confAlpha / math.Sqrt(float64(len(xb)))
			checks := []struct {
				name string
				a, b []float64
				lag  int
			}{
				{"size vs interval", xb, xt, 0},
				{"size vs next interval", xb, xt, 1},
				{"interval vs next size", xt, xb, 1},
				{"size lag 1", xb, xb, 1},
				{"size lag 2", xb, xb, 2},
				{"interval lag 1", xt, xt, 1},
				{"interval lag 2", xt, xt, 2},
			}
			for _, c := range checks {
				if r := correlation(c.a, c.b, c.lag); math.Abs(r) > tol {
					t.Errorf("%s: correlation = %.4f, want |r| <= %.4f", c.name, r, tol)
				}
			}
		})
	}
}

// TestConformanceStatisticalBurstStructure drives the statistical model with
// random rate changes and key frame requests and checks every transient
// period: a K_B sized key frame followed by K_d-1 frames of
// (K_d*B0-K_B)/(K_d-1) bytes without size noise, then steady frames. Rate
// changes at or below the burst threshold do not enter the transient state.
// Events are spaced so that transient periods do not overlap.
func TestConformanceStatisticalBurstStructure(t *testing.T) {
	cases := []struct {
		name string
		opt  Option
		kb   func(b0 float64) float64
	}{
		{"fixed K_B", WithBurstFrameSize(13_500), func(float64) float64 { return 13_500 }},
		{"K_B factor", WithBurstFrameSizeFactor(4), func(b0 float64) float64 { return 4 * b0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testBurstStructure(t, tc.opt, tc.kb)
		})
	}
}

func testBurstStructure(t *testing.T, opt Option, kbOf func(b0 float64) float64) {
	const (
		fps   = 30
		kd    = 8
		rmin  = 500_000
		rmax  = 1_500_000
		tau   = 200 * time.Millisecond
		thres = 0.1
	)
	// K_B = 13.5 KB does not exceed K_d*B0 for rates of at least rmin.
	g := newConformanceGenerator(t,
		WithSeed(41),
		WithInitialTargetBitrate(1_000_000),
		WithFramesPerSecond(fps),
		WithBurstFrames(kd),
		WithReactionLatency(tau),
		WithBurstThreshold(thres),
		WithRateRange(rmin, rmax),
		opt,
	)
	rng := rand.New(rand.NewPCG(41, 0))
	const n = 30 * 60 * fps
	largeChange := make([]bool, n)
	var next time.Duration
	nextEvent := func(now time.Duration) {
		next = now + 400*time.Millisecond + time.Duration(rng.Int64N(int64(time.Second)))
	}
	nextEvent(epoch)
	frames := runFrames(g, n, func(i int, now time.Duration) {
		if now < next {
			return
		}
		nextEvent(now)
		switch rng.IntN(4) {
		case 0:
			g.RequestKeyFrame(now)
		case 1:
			// Change by at most half the burst threshold.
			r := g.TargetBitrate(now)
			step := 1 + (rng.Float64()-0.5)*thres
			g.SetTargetBitrate(now, int(float64(r)*step))
		default:
			g.SetTargetBitrate(now, rmin+rng.IntN(rmax-rmin+1))
		}
	})
	for i := 1; i < n; i++ {
		old, cur := frames[i-1].TargetBitrate, frames[i].TargetBitrate
		largeChange[i] = math.Abs(float64(cur-old))/float64(old) > thres
	}
	// Key frame requests are not visible in the frames, so any key frame
	// that does not follow a large rate change counts as one.
	bursts, keyBursts := 0, 0
	var transientBytes, transientWant float64
	for i := 0; i < n; i++ {
		f := frames[i]
		if !f.KeyFrame {
			if largeChange[i] {
				t.Fatalf("frame %d: rate change %d -> %d bps without transient: %v", i, frames[i-1].TargetBitrate, f.TargetBitrate, f)
			}
			continue
		}
		if !largeChange[i] {
			keyBursts++
		}
		if i+kd >= n {
			break
		}
		bursts++
		b0 := float64(f.TargetBitrate) / 8 / fps
		kb := kbOf(b0)
		rest := int(math.Round((kd*b0 - kb) / (kd - 1)))
		sum := 0
		for j := 0; j < kd; j++ {
			fj := frames[i+j]
			want := rest
			if j == 0 {
				want = int(math.Round(kb))
			}
			if fj.Size != want || fj.KeyFrame != (j == 0) || fj.TargetBitrate != f.TargetBitrate {
				t.Fatalf("frame %d, transient frame %d: %v, want size %d key=%t", i+j, j, fj, want, j == 0)
			}
			sum += fj.Size
			transientBytes += float64(fj.Size)
			transientWant += float64(fj.TargetBitrate) / 8 * fj.Duration.Seconds()
		}
		// The byte budget of a transient period is K_d*B0 up to rounding of
		// each frame.
		if d := math.Abs(float64(sum) - kd*b0); d > kd*0.5 {
			t.Errorf("frame %d: transient period has %d bytes, want %.1f", i, sum, kd*b0)
		}
		if after := frames[i+kd]; after.KeyFrame {
			t.Fatalf("frame %d: transient period longer than K_d=%d frames", i, kd)
		}
		i += kd - 1
	}
	if bursts < 500 || keyBursts < 100 {
		t.Fatalf("got %d transient periods, %d by key frame request, want more", bursts, keyBursts)
	}
	// The average rate over the transient periods equals R_v. The byte
	// count is fixed, so the error stems from the interval noise of
	// 8*bursts frames with relative standard deviation sqrt(2)*SCALE_t each.
	se := math.Sqrt2 * defaultScaleT / math.Sqrt(float64(kd*bursts))
	if rel := math.Abs(transientBytes-transientWant) / transientWant; rel > confAlpha*se {
		t.Errorf("transient bytes = %.0f, want %.0f (relative error %.5f > %.5f)", transientBytes, transientWant, rel, confAlpha*se)
	}
	// The long-run rate including transients equals the time-weighted R_v.
	var bytes, want float64
	for _, f := range frames {
		bytes += float64(f.Size)
		want += float64(f.TargetBitrate) / 8 * f.Duration.Seconds()
	}
	se = 2 * defaultScaleB / math.Sqrt(float64(n))
	if rel := math.Abs(bytes-want) / want; rel > confAlpha*se {
		t.Errorf("total bytes = %.0f, want %.0f (relative error %.5f > %.5f)", bytes, want, rel, confAlpha*se)
	}
}

// TestConformancePerfect checks the perfect model under random rate and
// frame rate changes: frame intervals are exactly 1/FPS, frame sizes deviate
// from B0 by less than one byte, there are no transient bursts and the total
// byte count equals the integral of R_v over time up to rounding.
func TestConformancePerfect(t *testing.T) {
	g := newTestPerfectGenerator(t,
		WithRateRange(100_000, testRMax),
		WithInitialTargetBitrate(1_000_000),
	)
	rng := rand.New(rand.NewPCG(51, 0))
	fpsChoices := []float64{15, 24, 25, 29.97, 30, 50, 60}
	fps := g.cfg.FPS
	var owed float64
	next := epoch
	const n = confFrames
	fpsOf := make([]float64, n)
	frames := runFrames(g, n, func(i int, now time.Duration) {
		if now >= next {
			next = now + time.Duration(rng.Int64N(int64(2*time.Second)))
			if rng.IntN(3) == 0 {
				fps = fpsChoices[rng.IntN(len(fpsChoices))]
				g.SetFrameRate(now, fps)
			} else {
				g.SetTargetBitrate(now, 100_000+rng.IntN(5_000_000))
			}
		}
		fpsOf[i] = fps
		owed += float64(g.TargetBitrate(now)) / 8 / fps
	})
	var bytes int
	var dev []float64
	for i, f := range frames {
		if f.KeyFrame || f.Skipped {
			t.Fatalf("frame %d: %v", i, f)
		}
		if fi := frameInterval(fpsOf[i]); f.Duration != fi {
			t.Fatalf("frame %d: duration %v, want %v", i, f.Duration, fi)
		}
		b0 := float64(f.TargetBitrate) / 8 / fpsOf[i]
		if d := float64(f.Size) - b0; math.Abs(d) >= 1+1e-3 {
			t.Fatalf("frame %d: size %d, want %.3f +- 1", i, f.Size, b0)
		}
		dev = append(dev, 1-float64(f.Size)/b0)
		bytes += f.Size
	}
	if math.Abs(float64(bytes)-owed) > 1 {
		t.Errorf("total = %d bytes, want %.1f", bytes, owed)
	}
	// Sizes deviate by at most one byte from B0 of at least 100 kbps / 60
	// fps, about 208 bytes.
	if s := meanAbs(dev); s > 1.0/200 {
		t.Errorf("frame size deviation scale = %.5f, want ~0", s)
	}
}
