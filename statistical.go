package syncodec

import (
	"math"
	"time"
)

var _ Generator = (*StatisticalGenerator)(nil)

// StatisticalGenerator implements the statistical video codec model of RFC
// 8593 Section 5 as a clock-agnostic Generator.
//
// The target rate R_v is clamped to [R_min, R_max], which bounds the mean
// output rate R_o. Individual frames may exceed R_max/8/FPS because of frame
// size noise and transient bursts. Every frame size is clamped to
// [fs_min, fs_max] and every frame interval is clamped at zero.
//
// A requested rate takes effect at the request time, or tau_v after the
// previous rate transition if that is later. A relative rate change above the
// burst threshold enters the transient state, and so does a rate change that
// switches the frame resolution of Config.ResolutionLadder.
//
// A frame rate change takes effect at the next frame, independent of tau_v,
// and does not enter the transient state.
//
// With a positive KeyFrameInterval, periodic key frames start a transient
// period like RequestKeyFrame does. Every key frame restarts the GOP.
//
// A skipped frame drops its byte budget. A pending key frame request, a
// transient period and its K_B frame wait for the next frame that is not
// skipped.
type StatisticalGenerator struct {
	cfg Config

	// current frame rate in frames per second
	fps float64

	// applied target bitrate R_v
	targetBitrateBps int

	// latest requested target bitrate
	pendingBitrateBps int
	hasPendingBitrate bool
	// time of the request that made a bitrate pending
	pendingSince time.Duration

	// time of the last rate transition, valid if hasTransition is set
	lastTransition time.Duration
	hasTransition  bool

	// current frame resolution XY
	resolution Resolution

	keyFrameRequested    bool
	remainingBurstFrames int

	// number of frames to skip
	skipFrames int

	// frames until the next periodic key frame
	untilKeyFrame int

	// sequence number of the next frame
	seq uint64

	frameSizeNoiser     *noiseSource
	frameDurationNoiser *noiseSource

	obs Observer
}

// NewStatisticalGenerator returns a StatisticalGenerator configured by
// DefaultConfig modified by opts. It returns an error if the resulting config
// is invalid.
func NewStatisticalGenerator(opts ...Option) (*StatisticalGenerator, error) {
	cfg := DefaultConfig()
	for _, opt := range opts {
		opt(&cfg)
	}
	return NewStatisticalGeneratorFromConfig(cfg)
}

// NewStatisticalGeneratorFromConfig returns a StatisticalGenerator configured
// by cfg. It returns an error if cfg is invalid.
func NewStatisticalGeneratorFromConfig(cfg Config) (*StatisticalGenerator, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	g := &StatisticalGenerator{
		cfg:                 cfg,
		fps:                 cfg.FPS,
		frameSizeNoiser:     newNoiseSource(cfg.Seed, 0, cfg.frameSizeNoise()),
		frameDurationNoiser: newNoiseSource(cfg.Seed, 1, cfg.frameIntervalNoise()),
		obs:                 observerOrNop(cfg.Observer),
	}
	g.targetBitrateBps = g.clampBitrate(cfg.TargetBitrate)
	g.pendingBitrateBps = g.targetBitrateBps
	g.resolution = resolutionAt(&g.cfg, g.targetBitrateBps)
	return g, nil
}

// TargetBitrate returns the target bitrate R_v in bit per second that applies
// at now.
func (g *StatisticalGenerator) TargetBitrate(now time.Duration) int {
	if at, ok := g.pendingApplyTime(); ok && at <= now {
		return g.pendingBitrateBps
	}
	return g.targetBitrateBps
}

// RequestedTargetBitrate returns the most recently requested target bitrate
// in bit per second, clamped to RateRange.
func (g *StatisticalGenerator) RequestedTargetBitrate() int {
	return g.pendingBitrateBps
}

// RateRange returns the range [R_min, R_max] of supported target bitrates in
// bit per second.
func (g *StatisticalGenerator) RateRange() (min, max int) {
	return g.cfg.RMin, g.cfg.RMax
}

// FrameInterval returns the reference frame interval t0 = 1/FPS at the
// current frame rate.
func (g *StatisticalGenerator) FrameInterval() time.Duration {
	return frameInterval(g.fps)
}

// RequestKeyFrame makes the next frame start a transient period with a K_B
// sized frame, regardless of tau_v and the burst threshold. It does not count
// as a rate transition for tau_v.
func (g *StatisticalGenerator) RequestKeyFrame(time.Duration) {
	g.keyFrameRequested = true
}

// SetFrameRate sets the frame rate to fps frames per second, which changes t0
// and B0 from the next frame on. It is not subject to tau_v, does not count as
// a rate transition and does not enter the transient state. A transient period
// in progress continues with the new B0. It ignores an fps that is not in
// (0, 1e9].
func (g *StatisticalGenerator) SetFrameRate(_ time.Duration, fps float64) {
	if validFPS(fps) {
		g.fps = fps
	}
}

// SkipFrames skips the next n frames. Skipped frames have Size 0 and a
// Duration with frame interval noise. It ignores a non-positive n.
func (g *StatisticalGenerator) SkipFrames(_ time.Duration, n int) {
	g.skipFrames = addSkips(g.skipFrames, n)
}

func (g *StatisticalGenerator) clampBitrate(r int) int {
	return max(g.cfg.RMin, min(r, g.cfg.RMax))
}

// SetTargetBitrate requests a target bitrate of r bit per second at now,
// clamped to [R_min, R_max]. It takes effect at now or tau_v after the
// previous rate transition, whichever is later. A request replaces a pending
// one that has not taken effect yet.
func (g *StatisticalGenerator) SetTargetBitrate(now time.Duration, r int) {
	g.applyPendingBitrate(now)
	if !g.hasPendingBitrate {
		g.hasPendingBitrate = true
		g.pendingSince = now
	}
	g.pendingBitrateBps = g.clampBitrate(r)
	g.applyPendingBitrate(now)
}

// SetRateRange sets [R_min, R_max] to [min, max] bit per second at now. It
// re-clamps the requested target bitrate, and applies the re-clamped current
// target bitrate immediately, regardless of tau_v. It ignores ranges with
// min <= 0 or min > max.
func (g *StatisticalGenerator) SetRateRange(now time.Duration, min, max int) {
	if min <= 0 || min > max || (min == g.cfg.RMin && max == g.cfg.RMax) {
		return
	}
	g.applyPendingBitrate(now)
	g.cfg.RMin, g.cfg.RMax = min, max
	g.obs.OnRateRangeChanged(now, min, max)
	g.pendingBitrateBps = g.clampBitrate(g.pendingBitrateBps)
	g.applyBitrate(now, g.clampBitrate(g.targetBitrateBps))
}

// pendingApplyTime returns the time at which the pending request takes
// effect, the later of the request time and tau_v after the last transition.
func (g *StatisticalGenerator) pendingApplyTime() (time.Duration, bool) {
	if !g.hasPendingBitrate {
		return 0, false
	}
	at := g.pendingSince
	if g.hasTransition {
		if due := g.lastTransition + g.cfg.ReactionLatency; due > at {
			at = due
		}
	}
	return at, true
}

// applyPendingBitrate applies the pending bitrate if it takes effect at or
// before now.
func (g *StatisticalGenerator) applyPendingBitrate(now time.Duration) {
	at, ok := g.pendingApplyTime()
	if !ok || at > now {
		return
	}
	g.hasPendingBitrate = false
	g.applyBitrate(at, g.pendingBitrateBps)
}

// applyBitrate sets the target bitrate to rate at time at. A change counts as
// a transition for tau_v damping and enters the transient state if it exceeds
// the burst threshold or switches the resolution.
func (g *StatisticalGenerator) applyBitrate(at time.Duration, rate int) {
	old := g.targetBitrateBps
	if rate == old {
		return
	}
	g.targetBitrateBps = rate
	g.lastTransition = at
	g.hasTransition = true
	g.obs.OnRateApplied(at, old, rate)
	res := resolutionAt(&g.cfg, rate)
	if res != g.resolution || math.Abs(float64(rate-old))/float64(old) > g.cfg.BurstThreshold {
		g.resolution = res
		g.startBurst(at)
	}
}

// startBurst starts a transient period of K_d frames at time at.
func (g *StatisticalGenerator) startBurst(at time.Duration) {
	steady := g.remainingBurstFrames == 0
	g.remainingBurstFrames = g.cfg.BurstFrames
	if steady {
		g.obs.OnStateChange(at, StateTransient)
	}
}

// referenceFrameSize returns the reference frame size B0 = R_v/8/fps in bytes.
func (g *StatisticalGenerator) referenceFrameSize() float64 {
	return float64(g.targetBitrateBps) / 8.0 / g.fps
}

// clampFrameSize rounds size to bytes and clamps it to [fs_min, fs_max].
func (g *StatisticalGenerator) clampFrameSize(size float64) int {
	return max(g.cfg.FrameSizeMin, min(int(math.Round(size)), g.cfg.FrameSizeMax))
}

// noisedInterval returns t0 with frame interval noise, clamped at zero.
func (g *StatisticalGenerator) noisedInterval() time.Duration {
	d := float64(g.FrameInterval()) * (1 - g.frameDurationNoiser.noise())
	return time.Duration(math.Max(0, d))
}

// Next returns the frame due at now, after applying a pending rate request
// that takes effect at or before now.
func (g *StatisticalGenerator) Next(now time.Duration) Frame {
	g.applyPendingBitrate(now)
	if g.skipFrames > 0 {
		g.skipFrames--
		f := skippedFrame(g.seq, now, g.targetBitrateBps, g.noisedInterval(), g.resolution)
		g.seq++
		g.obs.OnFrame(f)
		return f
	}
	if g.cfg.KeyFrameInterval > 0 && g.untilKeyFrame == 0 {
		g.keyFrameRequested = true
	}
	if g.keyFrameRequested {
		g.keyFrameRequested = false
		g.startBurst(now)
	}

	f := Frame{
		Seq:           g.seq,
		Timestamp:     now,
		TargetBitrate: g.targetBitrateBps,
		Resolution:    g.resolution,
	}
	g.seq++

	if g.remainingBurstFrames > 0 {
		f.Size = g.transientFrameSize()
		f.KeyFrame = g.remainingBurstFrames == g.cfg.BurstFrames
		g.remainingBurstFrames--
		g.advanceGOP(f.KeyFrame)
		// Transient frames get interval noise but no size noise.
		f.Duration = g.noisedInterval()
		g.obs.OnFrame(f)
		if g.remainingBurstFrames == 0 {
			g.obs.OnStateChange(now, StateSteady)
		}
		return f
	}

	f.Size = g.clampFrameSize(g.referenceFrameSize() * (1 - g.frameSizeNoiser.noise()))
	g.advanceGOP(false)
	f.Duration = g.noisedInterval()
	g.obs.OnFrame(f)
	return f
}

// advanceGOP updates the frames until the next periodic key frame after a
// frame that is a key frame if key is set.
func (g *StatisticalGenerator) advanceGOP(key bool) {
	switch {
	case g.cfg.KeyFrameInterval == 0:
	case key:
		g.untilKeyFrame = g.cfg.KeyFrameInterval - 1
	case g.untilKeyFrame > 0:
		g.untilKeyFrame--
	}
}

// burstFrameSizeBytes returns K_B in bytes.
func (g *StatisticalGenerator) burstFrameSizeBytes() float64 {
	if g.cfg.BurstFrameSizeFactor > 0 {
		return g.cfg.BurstFrameSizeFactor * g.referenceFrameSize()
	}
	kb := float64(g.cfg.BurstFrameSize)
	if g.cfg.ScaleBurstFrameSize {
		kb *= float64(g.resolution.Pixels()) / float64(g.cfg.Resolution.Pixels())
	}
	return kb
}

// transientFrameSize returns the size in bytes of the current transient frame:
// K_B for the first frame, then (K_d*B0 - K_B)/(K_d-1), both clamped to
// [fs_min, fs_max].
func (g *StatisticalGenerator) transientFrameSize() int {
	kb := g.burstFrameSizeBytes()
	if g.remainingBurstFrames == g.cfg.BurstFrames || g.cfg.BurstFrames <= 1 {
		return g.clampFrameSize(kb)
	}
	rest := (float64(g.cfg.BurstFrames)*g.referenceFrameSize() - kb) / float64(g.cfg.BurstFrames-1)
	return g.clampFrameSize(rest)
}
