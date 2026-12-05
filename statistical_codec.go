package syncodec

import (
	"fmt"
	"math"
	"math/rand/v2"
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

type noiser interface {
	noise() float64
}

type laplaceNoise struct {
	rnd   *rand.Rand
	scale float64
}

// newLaplaceNoise returns Laplacian noise drawn from a PCG source seeded with
// seed and stream.
func newLaplaceNoise(seed int64, stream uint64, scale float64) *laplaceNoise {
	return &laplaceNoise{
		rnd:   rand.New(rand.NewPCG(uint64(seed), stream)),
		scale: scale,
	}
}

func (l *laplaceNoise) noise() float64 {
	return l.scale * (l.rnd.ExpFloat64() - l.rnd.ExpFloat64())
}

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
// burst threshold enters the transient state.
type StatisticalGenerator struct {
	// applied target bitrate R_v
	targetBitrateBps int

	// Frames per second
	fps int

	// encoder reaction latency tau_v
	tau time.Duration

	// burst duration of transient period in frames K_d
	burstFrameCount int

	// burst frame size K_B during transient period in bytes, used if
	// burstFrameSizeFactor is zero
	burstFrameSize int

	// burst frame size K_B as a multiple of the reference frame size B0
	burstFrameSizeFactor float64

	// min rate supported by video encoder R_min
	rMin int

	// max rate supported by video encoder R_max
	rMax int

	// min frame size fs_min in bytes
	frameSizeMin int

	// max frame size fs_max in bytes
	frameSizeMax int

	// scaling parameter of zero-mean laplacian distribution describing
	// deviations in normalized frame size
	scaleB float64

	// scaling parameter of zero-mean laplacian distribution describing
	// deviations in normalized frame interval
	scaleT float64

	// relative rate change above which a rate update triggers a burst
	burstThreshold float64

	// seed of the PCG sources of the frame size noise (stream 0) and the
	// frame interval noise (stream 1)
	seed int64

	// latest requested target bitrate
	pendingBitrateBps int
	hasPendingBitrate bool
	// time of the request that made a bitrate pending
	pendingSince time.Time

	// time of the last rate transition, valid if hasTransition is set
	lastTransition time.Time
	hasTransition  bool

	keyFrameRequested    bool
	remainingBurstFrames int

	// sequence number of the next frame
	seq uint64

	frameSizeNoiser     noiser
	frameDurationNoiser noiser
}

// StatisticalCodecOption configures a StatisticalCodec or StatisticalGenerator.
type StatisticalCodecOption func(*StatisticalGenerator) error

// WithInitialTargetBitrate sets the initial target rate R_v in bit per second.
// It is clamped to the rate range. Default: 1 Mbps.
func WithInitialTargetBitrate(targetBitrateBps int) StatisticalCodecOption {
	return func(sc *StatisticalGenerator) error {
		if targetBitrateBps <= 0 {
			return fmt.Errorf("initial target bitrate must be positive, got %d", targetBitrateBps)
		}
		sc.targetBitrateBps = targetBitrateBps
		return nil
	}
}

// WithFramesPerSecond sets the frame rate FPS. Default: 30.
func WithFramesPerSecond(fps int) StatisticalCodecOption {
	return func(sc *StatisticalGenerator) error {
		if fps <= 0 {
			return fmt.Errorf("frames per second must be positive, got %d", fps)
		}
		sc.fps = fps
		return nil
	}
}

func validScale(name string, scale float64) error {
	if math.IsNaN(scale) || math.IsInf(scale, 0) || scale < 0 {
		return fmt.Errorf("%s must be a finite non-negative number, got %v", name, scale)
	}
	return nil
}

// WithScaleB sets SCALE_B, the scale of the zero-mean Laplacian distribution
// of normalized frame size deviations. Zero disables frame size noise.
// Default: 0.15.
func WithScaleB(scale float64) StatisticalCodecOption {
	return func(sc *StatisticalGenerator) error {
		if err := validScale("frame size noise scale", scale); err != nil {
			return err
		}
		sc.scaleB = scale
		return nil
	}
}

// WithScaleT sets SCALE_t, the scale of the zero-mean Laplacian distribution
// of normalized frame interval deviations. Zero disables frame interval noise.
// Default: 0.15.
func WithScaleT(scale float64) StatisticalCodecOption {
	return func(sc *StatisticalGenerator) error {
		if err := validScale("frame interval noise scale", scale); err != nil {
			return err
		}
		sc.scaleT = scale
		return nil
	}
}

// WithBurstThreshold sets the relative rate change above which a rate update
// enters the transient state. RFC 8593 does not name this parameter.
// Default: 0.1.
func WithBurstThreshold(threshold float64) StatisticalCodecOption {
	return func(sc *StatisticalGenerator) error {
		if math.IsNaN(threshold) || threshold < 0 {
			return fmt.Errorf("burst threshold must not be negative, got %v", threshold)
		}
		sc.burstThreshold = threshold
		return nil
	}
}

// WithReactionLatency sets the encoder reaction latency tau_v, the minimum
// interval between two applied rate changes. Zero applies every request
// immediately. Default: 200 ms.
func WithReactionLatency(tau time.Duration) StatisticalCodecOption {
	return func(sc *StatisticalGenerator) error {
		if tau < 0 {
			return fmt.Errorf("reaction latency must not be negative, got %v", tau)
		}
		sc.tau = tau
		return nil
	}
}

// WithBurstFrames sets the transient burst duration K_d in frames. Default: 8.
func WithBurstFrames(frames int) StatisticalCodecOption {
	return func(sc *StatisticalGenerator) error {
		if frames < 1 {
			return fmt.Errorf("burst frames must be at least 1, got %d", frames)
		}
		sc.burstFrameCount = frames
		return nil
	}
}

// WithBurstFrameSize sets a fixed transient burst frame size K_B in bytes.
// Default: 13.5 KB.
func WithBurstFrameSize(bytes int) StatisticalCodecOption {
	return func(sc *StatisticalGenerator) error {
		if bytes <= 0 {
			return fmt.Errorf("burst frame size must be positive, got %d", bytes)
		}
		sc.burstFrameSize = bytes
		sc.burstFrameSizeFactor = 0
		return nil
	}
}

// WithBurstFrameSizeFactor sets the transient burst frame size K_B to factor
// times the reference frame size B0 = R_v/8/FPS of the new target rate. It
// replaces a fixed size set by WithBurstFrameSize. Default: unset, K_B is the
// fixed size.
func WithBurstFrameSizeFactor(factor float64) StatisticalCodecOption {
	return func(sc *StatisticalGenerator) error {
		if math.IsNaN(factor) || math.IsInf(factor, 0) || factor <= 0 {
			return fmt.Errorf("burst frame size factor must be a finite positive number, got %v", factor)
		}
		sc.burstFrameSizeFactor = factor
		return nil
	}
}

// WithRateRange sets the rate range [R_min, R_max] in bit per second that
// target rates are clamped to. Default: [150 kbps, 1.5 Mbps].
func WithRateRange(minBps, maxBps int) StatisticalCodecOption {
	return func(sc *StatisticalGenerator) error {
		if minBps <= 0 {
			return fmt.Errorf("minimum rate must be positive, got %d", minBps)
		}
		if minBps > maxBps {
			return fmt.Errorf("minimum rate %d exceeds maximum rate %d", minBps, maxBps)
		}
		sc.rMin = minBps
		sc.rMax = maxBps
		return nil
	}
}

// WithFrameSizeBounds sets the frame size bounds [fs_min, fs_max] in bytes
// that every frame is clamped to. Default: [10 bytes, 1 MB].
func WithFrameSizeBounds(minBytes, maxBytes int) StatisticalCodecOption {
	return func(sc *StatisticalGenerator) error {
		if minBytes <= 0 {
			return fmt.Errorf("minimum frame size must be positive, got %d", minBytes)
		}
		if minBytes > maxBytes {
			return fmt.Errorf("minimum frame size %d exceeds maximum frame size %d", minBytes, maxBytes)
		}
		sc.frameSizeMin = minBytes
		sc.frameSizeMax = maxBytes
		return nil
	}
}

// WithSeed sets the seed of the frame size and frame interval noise sources.
// Generators with equal seeds and inputs produce equal frame sequences.
// Default: the current time.
func WithSeed(seed int64) StatisticalCodecOption {
	return func(sc *StatisticalGenerator) error {
		sc.seed = seed
		return nil
	}
}

// NewStatisticalGenerator returns a StatisticalGenerator. It returns an error
// if an option is invalid.
func NewStatisticalGenerator(opts ...StatisticalCodecOption) (*StatisticalGenerator, error) {
	g := &StatisticalGenerator{
		targetBitrateBps: defaultTargetBitrateBps,
		fps:              defaultFPS,
		tau:              defaultTau,
		burstFrameCount:  defaultBurstFrameCount,
		burstFrameSize:   defaultBurstFrameSize,
		rMin:             defaultRMin,
		rMax:             defaultRMax,
		frameSizeMin:     defaultFrameSizeMin,
		frameSizeMax:     defaultFrameSizeMax,
		scaleB:           defaultScaleB,
		scaleT:           defaultScaleT,
		burstThreshold:   defaultBurstThreshold,
		seed:             time.Now().UnixNano(),
	}

	for _, opt := range opts {
		if err := opt(g); err != nil {
			return nil, err
		}
	}

	if g.burstFrameSizeFactor == 0 && (g.burstFrameSize < g.frameSizeMin || g.burstFrameSize > g.frameSizeMax) {
		return nil, fmt.Errorf("burst frame size %d outside frame size bounds [%d, %d]", g.burstFrameSize, g.frameSizeMin, g.frameSizeMax)
	}

	g.frameSizeNoiser = newLaplaceNoise(g.seed, 0, g.scaleB)
	g.frameDurationNoiser = newLaplaceNoise(g.seed, 1, g.scaleT)
	g.targetBitrateBps = g.clampBitrate(g.targetBitrateBps)
	g.pendingBitrateBps = g.targetBitrateBps

	return g, nil
}

// TargetBitrate returns the target bitrate R_v in bit per second that applies
// at now.
func (g *StatisticalGenerator) TargetBitrate(now time.Time) int {
	if at, ok := g.pendingApplyTime(); ok && !at.After(now) {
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
	return g.rMin, g.rMax
}

// FrameInterval returns the reference frame interval t0 = 1/FPS.
func (g *StatisticalGenerator) FrameInterval() time.Duration {
	return time.Second / time.Duration(g.fps)
}

// RequestKeyFrame makes the next frame start a transient period with a K_B
// sized frame, regardless of tau_v and the burst threshold. It does not count
// as a rate transition for tau_v.
func (g *StatisticalGenerator) RequestKeyFrame() {
	g.keyFrameRequested = true
}

func (g *StatisticalGenerator) clampBitrate(r int) int {
	return max(g.rMin, min(r, g.rMax))
}

// SetTargetBitrate requests a target bitrate of r bit per second at now,
// clamped to [R_min, R_max]. It takes effect at now or tau_v after the
// previous rate transition, whichever is later. A request replaces a pending
// one that has not taken effect yet.
func (g *StatisticalGenerator) SetTargetBitrate(now time.Time, r int) {
	g.applyPendingBitrate(now)
	if !g.hasPendingBitrate {
		g.hasPendingBitrate = true
		g.pendingSince = now
	}
	g.pendingBitrateBps = g.clampBitrate(r)
	g.applyPendingBitrate(now)
}

// pendingApplyTime returns the time at which the pending request takes
// effect, the later of the request time and tau_v after the last transition.
func (g *StatisticalGenerator) pendingApplyTime() (time.Time, bool) {
	if !g.hasPendingBitrate {
		return time.Time{}, false
	}
	at := g.pendingSince
	if g.hasTransition {
		if due := g.lastTransition.Add(g.tau); due.After(at) {
			at = due
		}
	}
	return at, true
}

// applyPendingBitrate applies the pending bitrate if it takes effect at or
// before now. Every applied change counts as a transition for tau_v damping,
// but only a relative change above the burst threshold enters the transient
// state.
func (g *StatisticalGenerator) applyPendingBitrate(now time.Time) {
	at, ok := g.pendingApplyTime()
	if !ok || at.After(now) {
		return
	}
	g.hasPendingBitrate = false
	old := g.targetBitrateBps
	rate := g.pendingBitrateBps
	if rate == old {
		return
	}
	g.targetBitrateBps = rate
	g.lastTransition = at
	g.hasTransition = true
	if math.Abs(float64(rate-old))/float64(old) > g.burstThreshold {
		g.remainingBurstFrames = g.burstFrameCount
	}
}

// referenceFrameSize returns the reference frame size B0 = R_v/8/fps in bytes.
func (g *StatisticalGenerator) referenceFrameSize() float64 {
	return float64(g.targetBitrateBps) / 8.0 / float64(g.fps)
}

// clampFrameSize rounds size to bytes and clamps it to [fs_min, fs_max].
func (g *StatisticalGenerator) clampFrameSize(size float64) int {
	return max(g.frameSizeMin, min(int(math.Round(size)), g.frameSizeMax))
}

// noisedInterval returns t0 with frame interval noise, clamped at zero.
func (g *StatisticalGenerator) noisedInterval() time.Duration {
	d := float64(g.FrameInterval()) * (1 - g.frameDurationNoiser.noise())
	return time.Duration(math.Max(0, d))
}

// Next returns the frame due at now, after applying a pending rate request
// that takes effect at or before now.
func (g *StatisticalGenerator) Next(now time.Time) Frame {
	g.applyPendingBitrate(now)
	if g.keyFrameRequested {
		g.keyFrameRequested = false
		g.remainingBurstFrames = g.burstFrameCount
	}

	f := Frame{
		Seq:           g.seq,
		Timestamp:     now,
		TargetBitrate: g.targetBitrateBps,
	}
	g.seq++

	if g.remainingBurstFrames > 0 {
		f.Size = g.transientFrameSize()
		f.KeyFrame = g.remainingBurstFrames == g.burstFrameCount
		g.remainingBurstFrames--
		// Transient frames get interval noise but no size noise.
		f.Duration = g.noisedInterval()
		return f
	}

	f.Size = g.clampFrameSize(g.referenceFrameSize() * (1 - g.frameSizeNoiser.noise()))
	f.Duration = g.noisedInterval()
	return f
}

// burstFrameSizeBytes returns K_B in bytes.
func (g *StatisticalGenerator) burstFrameSizeBytes() float64 {
	if g.burstFrameSizeFactor > 0 {
		return g.burstFrameSizeFactor * g.referenceFrameSize()
	}
	return float64(g.burstFrameSize)
}

// transientFrameSize returns the size in bytes of the current transient frame:
// K_B for the first frame, then (K_d*B0 - K_B)/(K_d-1), both clamped to
// [fs_min, fs_max].
func (g *StatisticalGenerator) transientFrameSize() int {
	kb := g.burstFrameSizeBytes()
	if g.remainingBurstFrames == g.burstFrameCount || g.burstFrameCount <= 1 {
		return g.clampFrameSize(kb)
	}
	rest := (float64(g.burstFrameCount)*g.referenceFrameSize() - kb) / float64(g.burstFrameCount-1)
	return g.clampFrameSize(rest)
}

var _ Codec = (*StatisticalCodec)(nil)

// StatisticalCodec runs a StatisticalGenerator in real time and writes its
// frames to a FrameWriter.
type StatisticalCodec struct {
	driver *realtimeDriver
}

// NewStatisticalCodec returns a StatisticalCodec that writes frames to w. It
// returns an error if an option is invalid.
func NewStatisticalCodec(w FrameWriter, opts ...StatisticalCodecOption) (*StatisticalCodec, error) {
	g, err := NewStatisticalGenerator(opts...)
	if err != nil {
		return nil, err
	}
	return &StatisticalCodec{driver: newRealtimeDriver(g, w)}, nil
}

// GetTargetBitrate returns the currently applied target bitrate in bit per
// second. Requested rates are applied at most once per tau_v, see
// GetRequestedTargetBitrate for the latest request.
func (c *StatisticalCodec) GetTargetBitrate() int {
	return c.driver.targetBitrate()
}

// GetRequestedTargetBitrate returns the most recently requested target bitrate
// in bit per second, clamped to RateRange.
func (c *StatisticalCodec) GetRequestedTargetBitrate() int {
	return c.driver.requestedTargetBitrate()
}

// RateRange returns the range [R_min, R_max] of supported target bitrates in
// bit per second.
func (c *StatisticalCodec) RateRange() (min, max int) {
	return c.driver.rateRange()
}

// RequestKeyFrame makes the next frame start a transient period with a K_B
// sized frame, regardless of tau_v and the burst threshold. It does not count
// as a rate transition for tau_v.
func (c *StatisticalCodec) RequestKeyFrame() {
	c.driver.requestKeyFrame()
}

// SetTargetBitrate requests a target bitrate of r bits per second, clamped to
// [R_min, R_max]. The latest request is applied at most once per tau_v.
func (c *StatisticalCodec) SetTargetBitrate(r int) {
	c.driver.setTargetBitrate(r)
}

// Start runs the encoder loop and blocks until Close is called. See
// Codec.Start.
func (c *StatisticalCodec) Start() error {
	return c.driver.start()
}

// Close stops the encoder loop. It is safe to call multiple times.
func (c *StatisticalCodec) Close() error {
	return c.driver.close()
}
