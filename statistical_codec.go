package syncodec

import (
	"fmt"
	"math"
	"math/rand"
	"sync"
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

func newLaplaceNoise(seed int64, scale float64) *laplaceNoise {
	return &laplaceNoise{
		rnd:   rand.New(rand.NewSource(seed)),
		scale: scale,
	}
}

func (l *laplaceNoise) noise() float64 {
	return l.scale * (l.rnd.ExpFloat64() - l.rnd.ExpFloat64())
}

var _ Codec = (*StatisticalCodec)(nil)

// StatisticalCodec implements the statistical video codec model of RFC 8593
// Section 5.
//
// The target rate R_v is clamped to [R_min, R_max], which bounds the mean
// output rate R_o. Individual frames may exceed R_max/8/FPS because of frame
// size noise and transient bursts. Every frame size is clamped to
// [fs_min, fs_max] and every frame interval is clamped at zero.
type StatisticalCodec struct {
	// applied target bitrate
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

	// output writer
	writer FrameWriter

	// scaling parameter of zero-mean laplacian distribution describing
	// deviations in normalized frame size
	scaleB float64

	// scaling parameter of zero-mean laplacian distribution describing
	// deviations in normalized frame interval
	scaleT float64

	// relative rate change above which a rate update triggers a burst
	burstThreshold float64

	// seed of the frame size noise, the frame interval noise uses seed+1
	seed int64

	// internal types

	targetBitrateLock       sync.Mutex
	targetBitrateChan       chan struct{}
	pendingBitrateBps       int // latest requested target bitrate
	hasPendingBitrate       bool
	lastTargetBitrateUpdate time.Time
	keyFrameRequested       bool

	remainingBurstFrames int

	// sequence number of the next frame
	seq uint64

	frameSizeNoiser     noiser
	frameDurationNoiser noiser

	startOnce sync.Once
	done      chan struct{}
	closeOnce sync.Once
}

// StatisticalCodecOption configures a StatisticalCodec.
type StatisticalCodecOption func(*StatisticalCodec) error

// WithInitialTargetBitrate sets the initial target rate R_v in bit per second.
// It is clamped to the rate range. Default: 1 Mbps.
func WithInitialTargetBitrate(targetBitrateBps int) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
		if targetBitrateBps <= 0 {
			return fmt.Errorf("initial target bitrate must be positive, got %d", targetBitrateBps)
		}
		sc.targetBitrateBps = targetBitrateBps
		return nil
	}
}

// WithFramesPerSecond sets the frame rate FPS. Default: 30.
func WithFramesPerSecond(fps int) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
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

// WithScaleB sets the scale of the Laplacian frame size noise. Default: 0.15.
func WithScaleB(scale float64) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
		if err := validScale("frame size noise scale", scale); err != nil {
			return err
		}
		sc.scaleB = scale
		return nil
	}
}

// WithScaleT sets the scale of the Laplacian frame interval noise. Default:
// 0.15.
func WithScaleT(scale float64) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
		if err := validScale("frame interval noise scale", scale); err != nil {
			return err
		}
		sc.scaleT = scale
		return nil
	}
}

// WithBurstThreshold sets the relative rate change above which a rate update
// enters the transient state. Default: 0.1.
func WithBurstThreshold(threshold float64) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
		if math.IsNaN(threshold) || threshold < 0 {
			return fmt.Errorf("burst threshold must not be negative, got %v", threshold)
		}
		sc.burstThreshold = threshold
		return nil
	}
}

// WithReactionLatency sets the encoder reaction latency tau_v, the minimum
// interval between two applied rate changes. Default: 200 ms.
func WithReactionLatency(tau time.Duration) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
		if tau < 0 {
			return fmt.Errorf("reaction latency must not be negative, got %v", tau)
		}
		sc.tau = tau
		return nil
	}
}

// WithBurstFrames sets the transient burst duration K_d in frames. Default: 8.
func WithBurstFrames(frames int) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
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
	return func(sc *StatisticalCodec) error {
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
// replaces a fixed size set by WithBurstFrameSize.
func WithBurstFrameSizeFactor(factor float64) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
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
	return func(sc *StatisticalCodec) error {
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
	return func(sc *StatisticalCodec) error {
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
func WithSeed(seed int64) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
		sc.seed = seed
		return nil
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// NewStatisticalCodec returns a StatisticalCodec that writes frames to w. It
// returns an error if an option is invalid.
func NewStatisticalCodec(w FrameWriter, opts ...StatisticalCodecOption) (*StatisticalCodec, error) {
	sc := &StatisticalCodec{
		targetBitrateBps:        defaultTargetBitrateBps,
		fps:                     defaultFPS,
		tau:                     defaultTau,
		burstFrameCount:         defaultBurstFrameCount,
		burstFrameSize:          defaultBurstFrameSize,
		rMin:                    defaultRMin,
		rMax:                    defaultRMax,
		frameSizeMin:            defaultFrameSizeMin,
		frameSizeMax:            defaultFrameSizeMax,
		writer:                  w,
		scaleB:                  defaultScaleB,
		scaleT:                  defaultScaleT,
		burstThreshold:          defaultBurstThreshold,
		seed:                    time.Now().UnixNano(),
		targetBitrateLock:       sync.Mutex{},
		targetBitrateChan:       make(chan struct{}, 1),
		lastTargetBitrateUpdate: time.Time{},
		remainingBurstFrames:    0,
		frameSizeNoiser:         nil,
		frameDurationNoiser:     nil,
		done:                    make(chan struct{}),
	}

	for _, opt := range opts {
		if err := opt(sc); err != nil {
			return nil, err
		}
	}

	if sc.burstFrameSizeFactor == 0 && (sc.burstFrameSize < sc.frameSizeMin || sc.burstFrameSize > sc.frameSizeMax) {
		return nil, fmt.Errorf("burst frame size %d outside frame size bounds [%d, %d]", sc.burstFrameSize, sc.frameSizeMin, sc.frameSizeMax)
	}

	sc.frameSizeNoiser = newLaplaceNoise(sc.seed, sc.scaleB)
	sc.frameDurationNoiser = newLaplaceNoise(sc.seed+1, sc.scaleT)
	sc.targetBitrateBps = sc.clampBitrate(sc.targetBitrateBps)
	sc.pendingBitrateBps = sc.targetBitrateBps

	return sc, nil
}

// GetTargetBitrate returns the currently applied target bitrate in bit per
// second. A rate requested by SetTargetBitrate is applied at most once per tau,
// see GetRequestedTargetBitrate for the latest request.
func (c *StatisticalCodec) GetTargetBitrate() int {
	c.targetBitrateLock.Lock()
	defer c.targetBitrateLock.Unlock()

	return c.targetBitrateBps
}

// GetRequestedTargetBitrate returns the most recently requested target bitrate
// in bit per second, clamped to RateRange.
func (c *StatisticalCodec) GetRequestedTargetBitrate() int {
	c.targetBitrateLock.Lock()
	defer c.targetBitrateLock.Unlock()

	return c.pendingBitrateBps
}

// RateRange returns the range [R_min, R_max] of supported target bitrates in
// bit per second.
func (c *StatisticalCodec) RateRange() (min, max int) {
	return c.rMin, c.rMax
}

// RequestKeyFrame makes the next frame start a transient period with a K_B
// sized frame, regardless of tau and the burst threshold. It does not count as
// a rate transition for tau.
func (c *StatisticalCodec) RequestKeyFrame() {
	c.targetBitrateLock.Lock()
	defer c.targetBitrateLock.Unlock()

	c.keyFrameRequested = true
}

func (c *StatisticalCodec) clampBitrate(r int) int {
	return max(c.rMin, min(r, c.rMax))
}

// SetTargetBitrate requests a target bitrate of r bits per second, clamped to
// [R_min, R_max]. The encoder loop applies the latest request at most once
// per tau.
func (c *StatisticalCodec) SetTargetBitrate(r int) {
	c.targetBitrateLock.Lock()
	c.pendingBitrateBps = c.clampBitrate(r)
	c.hasPendingBitrate = true
	c.targetBitrateLock.Unlock()

	select {
	case c.targetBitrateChan <- struct{}{}:
	default:
	}
}

// applyPendingBitrate applies the pending bitrate if tau has elapsed since the
// last transition and otherwise returns the remaining wait time. Every applied
// change counts as a transition for tau damping, but only a relative change
// above c.burstThreshold enters the transient state.
func (c *StatisticalCodec) applyPendingBitrate(now time.Time) time.Duration {
	c.targetBitrateLock.Lock()
	defer c.targetBitrateLock.Unlock()

	if !c.hasPendingBitrate {
		return 0
	}
	if wait := c.lastTargetBitrateUpdate.Add(c.tau).Sub(now); wait > 0 {
		return wait
	}
	c.hasPendingBitrate = false
	old := c.targetBitrateBps
	rate := c.pendingBitrateBps
	if rate == old {
		return 0
	}
	c.targetBitrateBps = rate
	c.lastTargetBitrateUpdate = now
	if old <= 0 || math.Abs(float64(rate-old))/float64(old) > c.burstThreshold {
		c.remainingBurstFrames = c.burstFrameCount
	}
	return 0
}

// frameInterval returns the reference frame interval t0 = 1/fps.
func (c *StatisticalCodec) frameInterval() time.Duration {
	return time.Second / time.Duration(c.fps)
}

// referenceFrameSize returns the reference frame size B0 = R_v/8/fps in bytes.
func (c *StatisticalCodec) referenceFrameSize() float64 {
	return float64(c.targetBitrateBps) / 8.0 / float64(c.fps)
}

// clampFrameSize rounds size to bytes and clamps it to [fs_min, fs_max].
func (c *StatisticalCodec) clampFrameSize(size float64) int {
	return max(c.frameSizeMin, min(int(math.Round(size)), c.frameSizeMax))
}

// noisedInterval returns t0 with frame interval noise, clamped at zero.
func (c *StatisticalCodec) noisedInterval() time.Duration {
	d := float64(c.frameInterval()) * (1 - c.frameDurationNoiser.noise())
	return time.Duration(math.Max(0, d))
}

// nextFrame returns the next synthetic video frame. The caller sets
// Timestamp.
func (c *StatisticalCodec) nextFrame() Frame {
	f := Frame{
		Seq:           c.seq,
		TargetBitrate: c.targetBitrateBps,
	}
	c.seq++

	c.targetBitrateLock.Lock()
	if c.keyFrameRequested {
		c.keyFrameRequested = false
		c.remainingBurstFrames = c.burstFrameCount
	}
	c.targetBitrateLock.Unlock()

	if c.remainingBurstFrames > 0 {
		f.Size = c.transientFrameSize()
		f.KeyFrame = c.remainingBurstFrames == c.burstFrameCount
		c.remainingBurstFrames--
		// Transient frames get interval noise but no size noise.
		f.Duration = c.noisedInterval()
		return f
	}

	f.Size = c.clampFrameSize(c.referenceFrameSize() * (1 - c.frameSizeNoiser.noise()))
	f.Duration = c.noisedInterval()
	return f
}

// burstFrameSizeBytes returns K_B in bytes.
func (c *StatisticalCodec) burstFrameSizeBytes() float64 {
	if c.burstFrameSizeFactor > 0 {
		return c.burstFrameSizeFactor * c.referenceFrameSize()
	}
	return float64(c.burstFrameSize)
}

// transientFrameSize returns the size in bytes of the current transient frame:
// K_B for the first frame, then (K_d*B0 - K_B)/(K_d-1), both clamped to
// [fs_min, fs_max].
func (c *StatisticalCodec) transientFrameSize() int {
	kb := c.burstFrameSizeBytes()
	if c.remainingBurstFrames == c.burstFrameCount || c.burstFrameCount <= 1 {
		return c.clampFrameSize(kb)
	}
	rest := (float64(c.burstFrameCount)*c.referenceFrameSize() - kb) / float64(c.burstFrameCount-1)
	return c.clampFrameSize(rest)
}

// Start runs the encoder loop and blocks until Close is called. See
// Codec.Start.
func (c *StatisticalCodec) Start() error {
	first := false
	c.startOnce.Do(func() { first = true })
	if !first {
		return ErrAlreadyStarted
	}
	nextDeadline := time.Now().Add(c.frameInterval())
	timer := time.NewTimer(time.Until(nextDeadline))
	defer timer.Stop()
	var tauTimer <-chan time.Time
	for {
		select {
		case <-timer.C:
			nextFrame := c.nextFrame()
			nextFrame.Timestamp = nextDeadline
			nextDeadline = nextDeadline.Add(nextFrame.Duration)
			timer.Reset(time.Until(nextDeadline))
			c.writer.WriteFrame(nextFrame)

		case <-c.targetBitrateChan:
			if tauTimer != nil {
				continue
			}
			if wait := c.applyPendingBitrate(time.Now()); wait > 0 {
				tauTimer = time.After(wait)
			}

		case <-tauTimer:
			tauTimer = nil
			if wait := c.applyPendingBitrate(time.Now()); wait > 0 {
				tauTimer = time.After(wait)
			}

		case <-c.done:
			return nil
		}
	}
}

// Close stops the encoder loop. It is safe to call multiple times.
func (c *StatisticalCodec) Close() error {
	c.closeOnce.Do(func() { close(c.done) })
	return nil
}
