package syncodec

import (
	"errors"
	"fmt"
	"math"
	"time"
)

const (
	defaultTargetBitrateBps = 1_000_000 // 1 Mbps
	defaultFPS              = 30
	defaultTau              = 200 * time.Millisecond
	defaultBurstFrameCount  = 8

	// default K_B, the RFC 8593 example for 720p H.264 at about 1 Mbps
	defaultBurstFrameSize = 13_500 // 13.5 KB

	// scaling parameter of zero-mean laplacian distribution describing
	// deviations in normalized frame interval
	defaultScaleT = 0.15

	// scaling parameter of zero-mean laplacian distribution describing
	// deviations in normalized frame size
	defaultScaleB = 0.15

	// default rate range, the RFC 8593 Section 5.4 example
	defaultRMin = 150_000   // 150 kbps
	defaultRMax = 1_500_000 // 1.5 Mbps

	defaultBurstThreshold = 0.1

	// default frame size bounds, the RFC 8593 Section 6.2.1 example
	defaultFrameSizeMin = 10        // 10 bytes
	defaultFrameSizeMax = 1_000_000 // 1 MB
)

// Config holds the RFC 8593 parameters of the synthetic codec models. Rates
// are in bit per second and sizes in bytes. A model ignores the fields it does
// not use, but Validate checks all of them.
type Config struct {
	// TargetBitrate is the initial target rate R_v, clamped to
	// [RMin, RMax]. Default: 1 Mbps.
	TargetBitrate int

	// FPS is the initial frame rate in frames per second, at most 1e9.
	// Default: 30.
	FPS float64

	// ReactionLatency is the encoder reaction latency tau_v, the minimum
	// interval between two applied rate changes. Zero applies every
	// request immediately. Default: 200 ms.
	ReactionLatency time.Duration

	// BurstFrames is the transient burst duration K_d in frames. Default: 8.
	BurstFrames int

	// BurstFrameSize is a fixed transient burst frame size K_B, used if
	// BurstFrameSizeFactor is zero. Default: 13.5 KB.
	BurstFrameSize int

	// BurstFrameSizeFactor sets K_B to this multiple of the reference frame
	// size B0 = R_v/8/FPS at the current target rate and frame rate. Zero
	// means unset. Default: 0.
	BurstFrameSizeFactor float64

	// ScaleT is SCALE_t, the scale of the zero-mean Laplacian distribution
	// of normalized frame interval deviations. Zero disables frame interval
	// noise. Ignored if FrameIntervalNoise is set. Default: 0.15.
	ScaleT float64

	// ScaleB is SCALE_B, the scale of the zero-mean Laplacian distribution
	// of normalized frame size deviations. Zero disables frame size noise.
	// Ignored if FrameSizeNoise is set. Default: 0.15.
	ScaleB float64

	// RMin is the minimum target rate R_min. Default: 150 kbps.
	RMin int

	// RMax is the maximum target rate R_max. Default: 1.5 Mbps.
	RMax int

	// BurstThreshold is the relative rate change above which a rate update
	// enters the transient state. RFC 8593 does not name this parameter.
	// Default: 0.1.
	BurstThreshold float64

	// FrameSizeMin is the minimum frame size fs_min. Default: 10 bytes.
	FrameSizeMin int

	// FrameSizeMax is the maximum frame size fs_max. Default: 1 MB.
	FrameSizeMax int

	// Seed seeds the noise sources. Models with equal configs and inputs
	// produce equal frame sequences. Default: the current time.
	Seed int64

	// Observer receives model events. It is not an RFC 8593 parameter and
	// Validate ignores it. Default: nil, no events.
	Observer Observer

	// FrameSizeNoise is the distribution of normalized frame size
	// deviations. It replaces the Laplacian with scale ScaleB if not nil.
	// Default: nil.
	FrameSizeNoise Distribution

	// FrameIntervalNoise is the distribution of normalized frame interval
	// deviations. It replaces the Laplacian with scale ScaleT if not nil.
	// Default: nil.
	FrameIntervalNoise Distribution

	// Resolution is the frame resolution XY if ResolutionLadder is nil, and
	// the reference resolution of BurstFrameSize. Default: 1280x720.
	Resolution Resolution

	// ResolutionLadder maps the target rate R_v to the frame resolution XY.
	// In the statistical model a resolution change starts a transient
	// period. Nil keeps the resolution fixed at Resolution. Validate
	// ignores it. Default: nil.
	ResolutionLadder ResolutionLadder

	// ScaleBurstFrameSize scales a fixed BurstFrameSize by the pixel count
	// of the current resolution relative to Resolution. Default: false.
	ScaleBurstFrameSize bool

	// KeyFrameInterval is the GOP length in frames. If positive, the first
	// frame and every frame KeyFrameInterval frames after the previous key
	// frame start a transient period with a K_B sized key frame. Skipped
	// frames do not count. RFC 8593 models only on-demand key frames.
	// Default: 0, no periodic key frames.
	KeyFrameInterval int
}

// DefaultConfig returns the RFC 8593 example parameters with a seed from the
// current time.
func DefaultConfig() Config {
	return Config{
		TargetBitrate:   defaultTargetBitrateBps,
		FPS:             defaultFPS,
		ReactionLatency: defaultTau,
		BurstFrames:     defaultBurstFrameCount,
		BurstFrameSize:  defaultBurstFrameSize,
		ScaleT:          defaultScaleT,
		ScaleB:          defaultScaleB,
		RMin:            defaultRMin,
		RMax:            defaultRMax,
		BurstThreshold:  defaultBurstThreshold,
		FrameSizeMin:    defaultFrameSizeMin,
		FrameSizeMax:    defaultFrameSizeMax,
		Seed:            time.Now().UnixNano(),
		Resolution:      Resolution720p,
	}
}

func validScale(name string, scale float64) error {
	if math.IsNaN(scale) || math.IsInf(scale, 0) || scale < 0 {
		return fmt.Errorf("%s must be a finite non-negative number, got %v", name, scale)
	}
	return nil
}

// frameSizeNoise returns FrameSizeNoise, or a Laplacian with scale ScaleB if
// it is nil.
func (c Config) frameSizeNoise() Distribution {
	if c.FrameSizeNoise != nil {
		return c.FrameSizeNoise
	}
	return Laplacian{Scale: c.ScaleB}
}

// frameIntervalNoise returns FrameIntervalNoise, or a Laplacian with scale
// ScaleT if it is nil.
func (c Config) frameIntervalNoise() Distribution {
	if c.FrameIntervalNoise != nil {
		return c.FrameIntervalNoise
	}
	return Laplacian{Scale: c.ScaleT}
}

// Validate returns an error describing every invalid parameter, or nil.
func (c Config) Validate() error {
	var errs []error
	add := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	if c.TargetBitrate <= 0 {
		add(fmt.Errorf("initial target bitrate must be positive, got %d", c.TargetBitrate))
	}
	if !validFPS(c.FPS) {
		add(fmt.Errorf("frames per second must be in (0, 1e9], got %v", c.FPS))
	}
	if c.ReactionLatency < 0 {
		add(fmt.Errorf("reaction latency must not be negative, got %v", c.ReactionLatency))
	}
	if c.BurstFrames < 1 {
		add(fmt.Errorf("burst frames must be at least 1, got %d", c.BurstFrames))
	}
	f := c.BurstFrameSizeFactor
	if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		add(fmt.Errorf("burst frame size factor must be a finite non-negative number, got %v", f))
	}
	add(validScale("frame interval noise scale", c.ScaleT))
	add(validScale("frame size noise scale", c.ScaleB))
	if c.RMin <= 0 {
		add(fmt.Errorf("minimum rate must be positive, got %d", c.RMin))
	}
	if c.RMin > c.RMax {
		add(fmt.Errorf("minimum rate %d exceeds maximum rate %d", c.RMin, c.RMax))
	}
	if math.IsNaN(c.BurstThreshold) || c.BurstThreshold < 0 {
		add(fmt.Errorf("burst threshold must not be negative, got %v", c.BurstThreshold))
	}
	if c.FrameSizeMin <= 0 {
		add(fmt.Errorf("minimum frame size must be positive, got %d", c.FrameSizeMin))
	}
	if c.FrameSizeMin > c.FrameSizeMax {
		add(fmt.Errorf("minimum frame size %d exceeds maximum frame size %d", c.FrameSizeMin, c.FrameSizeMax))
	}
	if f == 0 && (c.BurstFrameSize < c.FrameSizeMin || c.BurstFrameSize > c.FrameSizeMax) {
		add(fmt.Errorf("burst frame size %d outside frame size bounds [%d, %d]", c.BurstFrameSize, c.FrameSizeMin, c.FrameSizeMax))
	}
	if c.FrameSizeNoise != nil {
		add(validDistribution("frame size noise", c.FrameSizeNoise))
	}
	if c.FrameIntervalNoise != nil {
		add(validDistribution("frame interval noise", c.FrameIntervalNoise))
	}
	if c.Resolution.Width <= 0 || c.Resolution.Height <= 0 {
		add(fmt.Errorf("resolution must be positive, got %v", c.Resolution))
	}
	if c.KeyFrameInterval < 0 {
		add(fmt.Errorf("key frame interval must not be negative, got %d", c.KeyFrameInterval))
	}
	return errors.Join(errs...)
}

// Option modifies a Config.
type Option func(*Config)

// WithInitialTargetBitrate sets Config.TargetBitrate, the initial target rate
// R_v.
func WithInitialTargetBitrate(bps int) Option {
	return func(c *Config) { c.TargetBitrate = bps }
}

// WithFramesPerSecond sets Config.FPS.
func WithFramesPerSecond(fps float64) Option {
	return func(c *Config) { c.FPS = fps }
}

// WithScaleB sets Config.ScaleB, SCALE_B.
func WithScaleB(scale float64) Option {
	return func(c *Config) { c.ScaleB = scale }
}

// WithScaleT sets Config.ScaleT, SCALE_t.
func WithScaleT(scale float64) Option {
	return func(c *Config) { c.ScaleT = scale }
}

// WithBurstThreshold sets Config.BurstThreshold.
func WithBurstThreshold(threshold float64) Option {
	return func(c *Config) { c.BurstThreshold = threshold }
}

// WithReactionLatency sets Config.ReactionLatency, tau_v.
func WithReactionLatency(tau time.Duration) Option {
	return func(c *Config) { c.ReactionLatency = tau }
}

// WithBurstFrames sets Config.BurstFrames, K_d.
func WithBurstFrames(frames int) Option {
	return func(c *Config) { c.BurstFrames = frames }
}

// WithBurstFrameSize sets a fixed K_B in Config.BurstFrameSize and clears
// Config.BurstFrameSizeFactor.
func WithBurstFrameSize(bytes int) Option {
	return func(c *Config) {
		c.BurstFrameSize = bytes
		c.BurstFrameSizeFactor = 0
	}
}

// WithBurstFrameSizeFactor sets Config.BurstFrameSizeFactor, K_B as a multiple
// of B0.
func WithBurstFrameSizeFactor(factor float64) Option {
	return func(c *Config) { c.BurstFrameSizeFactor = factor }
}

// WithRateRange sets Config.RMin and Config.RMax, the rate range
// [R_min, R_max].
func WithRateRange(minBps, maxBps int) Option {
	return func(c *Config) {
		c.RMin = minBps
		c.RMax = maxBps
	}
}

// WithFrameSizeBounds sets Config.FrameSizeMin and Config.FrameSizeMax, the
// frame size bounds [fs_min, fs_max].
func WithFrameSizeBounds(minBytes, maxBytes int) Option {
	return func(c *Config) {
		c.FrameSizeMin = minBytes
		c.FrameSizeMax = maxBytes
	}
}

// WithObserver sets Config.Observer.
func WithObserver(o Observer) Option {
	return func(c *Config) { c.Observer = o }
}

// WithResolution sets Config.Resolution.
func WithResolution(r Resolution) Option {
	return func(c *Config) { c.Resolution = r }
}

// WithResolutionLadder sets Config.ResolutionLadder.
func WithResolutionLadder(l ResolutionLadder) Option {
	return func(c *Config) { c.ResolutionLadder = l }
}

// WithScaleBurstFrameSize sets Config.ScaleBurstFrameSize.
func WithScaleBurstFrameSize(enabled bool) Option {
	return func(c *Config) { c.ScaleBurstFrameSize = enabled }
}

// WithSeed sets Config.Seed.
func WithSeed(seed int64) Option {
	return func(c *Config) { c.Seed = seed }
}

// WithFrameSizeNoise sets Config.FrameSizeNoise.
func WithFrameSizeNoise(d Distribution) Option {
	return func(c *Config) { c.FrameSizeNoise = d }
}

// WithFrameIntervalNoise sets Config.FrameIntervalNoise.
func WithFrameIntervalNoise(d Distribution) Option {
	return func(c *Config) { c.FrameIntervalNoise = d }
}

// WithKeyFrameInterval sets Config.KeyFrameInterval, the GOP length in
// frames.
func WithKeyFrameInterval(frames int) Option {
	return func(c *Config) { c.KeyFrameInterval = frames }
}
