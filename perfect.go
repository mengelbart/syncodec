package syncodec

import (
	"math"
	"time"
)

var _ Generator = (*PerfectGenerator)(nil)

// PerfectGenerator is a clock-agnostic Generator of frames at a constant frame
// rate whose sizes add up to exactly the target rate. The target rate is
// clamped to [R_min, R_max] and takes effect immediately. A frame rate change
// takes effect at the next frame. A skipped frame drops its byte budget.
//
// It uses Config.TargetBitrate, FPS, RMin, RMax, Observer, Resolution and
// ResolutionLadder and ignores the other fields. It stays in StateSteady.
type PerfectGenerator struct {
	cfg Config

	targetBitrateBps int

	// current frame rate in frames per second
	fps float64

	// frames and bytes emitted since the last rate or frame rate change
	segFrames float64
	segBytes  float64
	// fractional bytes carried into the current segment
	segCarry float64

	// sequence number of the next frame
	seq uint64

	// number of frames to skip
	skipFrames int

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
	g := &PerfectGenerator{cfg: cfg, fps: cfg.FPS, obs: observerOrNop(cfg.Observer)}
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

// SetFrameRate sets the frame rate to fps frames per second from the next
// frame on. It ignores an fps that is not in (0, 1e9].
func (g *PerfectGenerator) SetFrameRate(_ time.Duration, fps float64) {
	if validFPS(fps) && fps != g.fps {
		g.startSegment()
		g.fps = fps
	}
}

// RateRange returns the range [R_min, R_max] of supported target bitrates in
// bit per second.
func (g *PerfectGenerator) RateRange() (min, max int) {
	return g.cfg.RMin, g.cfg.RMax
}

// FrameInterval returns the frame interval 1/FPS at the current frame rate.
func (g *PerfectGenerator) FrameInterval() time.Duration {
	return frameInterval(g.fps)
}

// SkipFrames skips the next n frames. It ignores a non-positive n.
func (g *PerfectGenerator) SkipFrames(_ time.Duration, n int) {
	g.skipFrames = addSkips(g.skipFrames, n)
}

func (g *PerfectGenerator) clampBitrate(r int) int {
	return max(g.cfg.RMin, min(r, g.cfg.RMax))
}

// SetTargetBitrate sets the target bitrate to r bits per second, clamped to
// [R_min, R_max].
func (g *PerfectGenerator) SetTargetBitrate(now time.Duration, r int) {
	old := g.targetBitrateBps
	rate := g.clampBitrate(r)
	if rate != old {
		g.startSegment()
		g.targetBitrateBps = rate
		g.obs.OnRateApplied(now, old, rate)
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

// segmentBytes returns the exact number of bytes owed for n frames of the
// current segment.
func (g *PerfectGenerator) segmentBytes(n float64) float64 {
	return g.segCarry + n*float64(g.targetBitrateBps)/(8*g.fps)
}

// startSegment starts a new segment and carries the fractional bytes owed by
// the current one.
func (g *PerfectGenerator) startSegment() {
	g.segCarry = max(0, g.segmentBytes(g.segFrames)-g.segBytes)
	g.segFrames = 0
	g.segBytes = 0
}

// frameSize returns the size in bytes of the next frame, the whole bytes owed
// by the segment so far minus the bytes already emitted.
func (g *PerfectGenerator) frameSize() int {
	g.segFrames++
	total := math.Floor(g.segmentBytes(g.segFrames))
	size := total - g.segBytes
	g.segBytes = total
	return int(size)
}

// Next returns the frame due at now.
func (g *PerfectGenerator) Next(now time.Duration) Frame {
	if g.skipFrames > 0 {
		g.skipFrames--
		f := skippedFrame(g.seq, now, g.targetBitrateBps, g.FrameInterval(), resolutionAt(&g.cfg, g.targetBitrateBps))
		g.seq++
		g.obs.OnFrame(f)
		return f
	}
	f := Frame{
		Seq:           g.seq,
		Timestamp:     now,
		Size:          g.frameSize(),
		TargetBitrate: g.targetBitrateBps,
		Duration:      g.FrameInterval(),
		Resolution:    resolutionAt(&g.cfg, g.targetBitrateBps),
	}
	g.seq++
	g.obs.OnFrame(f)
	return f
}
