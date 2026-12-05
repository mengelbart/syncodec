package syncodec

import "time"

var _ Generator = (*PerfectGenerator)(nil)

// PerfectGenerator is a clock-agnostic Generator of frames at a constant frame
// rate whose sizes add up to exactly the target rate. The target rate is
// clamped to [R_min, R_max] and takes effect immediately.
//
// It uses Config.TargetBitrate, FPS, RMin, RMax, Observer, Resolution and
// ResolutionLadder and ignores the other fields. It stays in StateSteady.
type PerfectGenerator struct {
	cfg Config

	targetBitrateBps int

	// fractional bytes carried to the next frame, in units of 1/(8*fps) bytes
	remainder int

	// sequence number of the next frame
	seq uint64

	obs Observer
}

// NewPerfectGenerator returns a PerfectGenerator configured by DefaultConfig
// modified by opts. It returns an error if the resulting config is invalid.
func NewPerfectGenerator(opts ...Option) (*PerfectGenerator, error) {
	cfg := DefaultConfig()
	for _, opt := range opts {
		opt(&cfg)
	}
	return NewPerfectGeneratorFromConfig(cfg)
}

// NewPerfectGeneratorFromConfig returns a PerfectGenerator configured by cfg.
// It returns an error if cfg is invalid.
func NewPerfectGeneratorFromConfig(cfg Config) (*PerfectGenerator, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	g := &PerfectGenerator{cfg: cfg, obs: observerOrNop(cfg.Observer)}
	g.targetBitrateBps = g.clampBitrate(cfg.TargetBitrate)
	return g, nil
}

// TargetBitrate returns the current target bitrate in bit per second.
func (g *PerfectGenerator) TargetBitrate(time.Duration) int {
	return g.targetBitrateBps
}

// RequestedTargetBitrate returns the current target bitrate in bit per second,
// since PerfectGenerator applies rate requests immediately.
func (g *PerfectGenerator) RequestedTargetBitrate() int {
	return g.targetBitrateBps
}

// RequestKeyFrame is a no-op. PerfectGenerator does not model I-frames.
func (g *PerfectGenerator) RequestKeyFrame(time.Duration) {}

// SetFrameRate is not supported yet and ignores the request.
func (g *PerfectGenerator) SetFrameRate(time.Duration, float64) {}

// RateRange returns the range [R_min, R_max] of supported target bitrates in
// bit per second.
func (g *PerfectGenerator) RateRange() (min, max int) {
	return g.cfg.RMin, g.cfg.RMax
}

// FrameInterval returns the frame interval 1/FPS.
func (g *PerfectGenerator) FrameInterval() time.Duration {
	return time.Second / time.Duration(g.cfg.FPS)
}

func (g *PerfectGenerator) clampBitrate(r int) int {
	return max(g.cfg.RMin, min(r, g.cfg.RMax))
}

// SetTargetBitrate sets the target bitrate to r bits per second, clamped to
// [R_min, R_max].
func (g *PerfectGenerator) SetTargetBitrate(now time.Duration, r int) {
	old := g.targetBitrateBps
	g.targetBitrateBps = g.clampBitrate(r)
	if g.targetBitrateBps != old {
		g.obs.OnRateApplied(now, old, g.targetBitrateBps)
	}
}

// SetRateRange sets [R_min, R_max] to [min, max] bit per second and
// re-clamps the target bitrate. It ignores ranges with min <= 0 or
// min > max.
func (g *PerfectGenerator) SetRateRange(now time.Duration, min, max int) {
	if min <= 0 || min > max || (min == g.cfg.RMin && max == g.cfg.RMax) {
		return
	}
	g.cfg.RMin, g.cfg.RMax = min, max
	g.obs.OnRateRangeChanged(now, min, max)
	g.SetTargetBitrate(now, g.targetBitrateBps)
}

// frameSize returns the size in bytes of the next frame at rate bits per
// second and carries the fractional remainder to the following frame.
func (g *PerfectGenerator) frameSize(rate int) int {
	div := 8 * g.cfg.FPS
	rest := rate%div + g.remainder
	g.remainder = rest % div
	return rate/div + rest/div
}

// Next returns the frame due at now.
func (g *PerfectGenerator) Next(now time.Duration) Frame {
	f := Frame{
		Seq:           g.seq,
		Timestamp:     now,
		Size:          g.frameSize(g.targetBitrateBps),
		TargetBitrate: g.targetBitrateBps,
		Duration:      g.FrameInterval(),
		Resolution:    resolutionAt(&g.cfg, g.targetBitrateBps),
	}
	g.seq++
	g.obs.OnFrame(f)
	return f
}
