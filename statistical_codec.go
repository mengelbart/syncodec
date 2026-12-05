package syncodec

import (
	"errors"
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
	defaultBurstFrameSize   = 13_500 // 13.5 KB
	defaultB0               = 4_170  // 4.17 KB

	// scaling parameter of zero-mean laplacian distribution describing
	// deviations in normalized frame interval
	defaultScaleT = 0.15

	// scaling parameter of zero-mean laplacian distribution describing
	// deviations in normalized frame size
	defaultScaleB = 0.15

	defaultRMin = 150_000     // 150 kbps
	defaultRMax = 150_000_000 // 150 Mbps

	defaultBurstThreshold = 0.1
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

type StatisticalCodec struct {
	// applied target bitrate
	targetBitrateBps int

	// Frames per second
	fps int

	// encoder reaction latency
	tau time.Duration

	// burst duration of transient period in frames
	burstFrameCount int

	// burst frame size during transient period
	burstFrameSize int

	// reference frame size targetBitrateBps / fps
	b0 int

	// max rate supported by video encoder
	rMin int

	// min rate supported by video encoder
	rMax int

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

type StatisticalCodecOption func(*StatisticalCodec) error

func WithInitialTargetBitrate(targetBitrateBps int) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
		sc.targetBitrateBps = targetBitrateBps
		return nil
	}
}

func WithFramesPerSecond(fps int) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
		sc.fps = fps
		return nil
	}
}

func WithScaleB(scale float64) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
		sc.scaleB = scale
		return nil
	}
}

func WithScaleT(scale float64) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
		sc.scaleT = scale
		return nil
	}
}

// WithBurstThreshold sets the relative rate change above which a rate update
// enters the transient state.
func WithBurstThreshold(threshold float64) StatisticalCodecOption {
	return func(sc *StatisticalCodec) error {
		if threshold < 0 {
			return errors.New("burst threshold must not be negative")
		}
		sc.burstThreshold = threshold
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

func NewStatisticalEncoder(w FrameWriter, opts ...StatisticalCodecOption) (*StatisticalCodec, error) {
	sc := &StatisticalCodec{
		targetBitrateBps:        defaultTargetBitrateBps,
		fps:                     defaultFPS,
		tau:                     defaultTau,
		burstFrameCount:         defaultBurstFrameCount,
		burstFrameSize:          defaultBurstFrameSize,
		b0:                      defaultB0,
		rMin:                    defaultRMin,
		rMax:                    defaultRMax,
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
// [c.rMin, c.rMax]. The encoder loop applies the latest request at most once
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

// nextFrame returns the next synthetic video frame. The caller sets
// Timestamp.
func (c *StatisticalCodec) nextFrame() Frame {
	duration := c.frameInterval()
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
		f.Duration = time.Duration(math.Max(0, float64(duration)*(1-c.frameDurationNoiser.noise())))
		return f
	}

	bytesPerFrame := c.targetBitrateBps / (8.0 * c.fps)

	f.Size = int(math.Max(1, float64(bytesPerFrame)*(1-c.frameSizeNoiser.noise())))
	f.Duration = time.Duration(math.Max(0, float64(duration)*(1-c.frameDurationNoiser.noise())))
	return f
}

// transientFrameSize returns the size in bytes of the current transient frame:
// K_B for the first frame, then max(1, (K_d*B0 - K_B)/(K_d-1)).
func (c *StatisticalCodec) transientFrameSize() int {
	if c.remainingBurstFrames == c.burstFrameCount || c.burstFrameCount <= 1 {
		return c.burstFrameSize
	}
	b0 := float64(c.targetBitrateBps) / 8.0 / float64(c.fps)
	rest := (float64(c.burstFrameCount)*b0 - float64(c.burstFrameSize)) / float64(c.burstFrameCount-1)
	return max(1, int(math.Round(rest)))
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
