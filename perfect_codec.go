package syncodec

import (
	"fmt"
	"sync"
	"time"
)

var _ Codec = (*PerfectCodec)(nil)

// PerfectCodec emits frames at a constant frame rate whose sizes add up to
// exactly the target rate. The target rate is clamped to [R_min, R_max].
type PerfectCodec struct {
	writer FrameWriter

	targetBitrateLock sync.Mutex
	targetBitrateBps  int
	fps               int
	rMin              int
	rMax              int

	// fractional bytes carried to the next frame, in units of 1/(8*fps) bytes
	remainder int

	startOnce sync.Once
	done      chan struct{}
	closeOnce sync.Once
}

// PerfectCodecOption configures a PerfectCodec.
type PerfectCodecOption func(*PerfectCodec) error

// WithPerfectInitialTargetBitrate sets the initial target rate in bit per
// second. It is clamped to the rate range. Default: 1 Mbps.
func WithPerfectInitialTargetBitrate(targetBitrateBps int) PerfectCodecOption {
	return func(c *PerfectCodec) error {
		if targetBitrateBps <= 0 {
			return fmt.Errorf("initial target bitrate must be positive, got %d", targetBitrateBps)
		}
		c.targetBitrateBps = targetBitrateBps
		return nil
	}
}

// WithPerfectFramesPerSecond sets the frame rate. Default: 30.
func WithPerfectFramesPerSecond(fps int) PerfectCodecOption {
	return func(c *PerfectCodec) error {
		if fps <= 0 {
			return fmt.Errorf("frames per second must be positive, got %d", fps)
		}
		c.fps = fps
		return nil
	}
}

// WithPerfectRateRange sets the rate range [R_min, R_max] in bit per second
// that target rates are clamped to. Default: [150 kbps, 1.5 Mbps].
func WithPerfectRateRange(minBps, maxBps int) PerfectCodecOption {
	return func(c *PerfectCodec) error {
		if minBps <= 0 {
			return fmt.Errorf("minimum rate must be positive, got %d", minBps)
		}
		if minBps > maxBps {
			return fmt.Errorf("minimum rate %d exceeds maximum rate %d", minBps, maxBps)
		}
		c.rMin = minBps
		c.rMax = maxBps
		return nil
	}
}

// NewPerfectCodec returns a PerfectCodec that writes frames to w. It returns
// an error if an option is invalid.
func NewPerfectCodec(w FrameWriter, opts ...PerfectCodecOption) (*PerfectCodec, error) {
	c := &PerfectCodec{
		writer:           w,
		targetBitrateBps: defaultTargetBitrateBps,
		fps:              defaultFPS,
		rMin:             defaultRMin,
		rMax:             defaultRMax,
		done:             make(chan struct{}),
	}
	for _, opt := range opts {
		if err := opt(c); err != nil {
			return nil, err
		}
	}
	c.targetBitrateBps = c.clampBitrate(c.targetBitrateBps)
	return c, nil
}

// GetTargetBitrate returns the current target bitrate in bit per second.
func (c *PerfectCodec) GetTargetBitrate() int {
	c.targetBitrateLock.Lock()
	defer c.targetBitrateLock.Unlock()
	return c.targetBitrateBps
}

// GetRequestedTargetBitrate returns the same value as GetTargetBitrate, since
// PerfectCodec applies rate requests immediately.
func (c *PerfectCodec) GetRequestedTargetBitrate() int {
	return c.GetTargetBitrate()
}

// RequestKeyFrame is a no-op. PerfectCodec does not model I-frames.
func (c *PerfectCodec) RequestKeyFrame() {}

// RateRange returns the range [R_min, R_max] of supported target bitrates in
// bit per second.
func (c *PerfectCodec) RateRange() (min, max int) {
	return c.rMin, c.rMax
}

func (c *PerfectCodec) clampBitrate(r int) int {
	return max(c.rMin, min(r, c.rMax))
}

// SetTargetBitrate sets the target bitrate to r bits per second, clamped to
// [R_min, R_max].
func (c *PerfectCodec) SetTargetBitrate(r int) {
	c.targetBitrateLock.Lock()
	defer c.targetBitrateLock.Unlock()
	c.targetBitrateBps = c.clampBitrate(r)
}

// frameSize returns the size in bytes of the next frame at rate bits per
// second and carries the fractional remainder to the following frame.
func (c *PerfectCodec) frameSize(rate int) int {
	div := 8 * c.fps
	rest := rate%div + c.remainder
	c.remainder = rest % div
	return rate/div + rest/div
}

// Start runs the encoder loop and blocks until Close is called. See
// Codec.Start.
func (c *PerfectCodec) Start() error {
	first := false
	c.startOnce.Do(func() { first = true })
	if !first {
		return ErrAlreadyStarted
	}
	frameInterval := time.Second / time.Duration(c.fps)
	nextDeadline := time.Now().Add(frameInterval)
	timer := time.NewTimer(time.Until(nextDeadline))
	defer timer.Stop()
	var seq uint64
	for {
		select {
		case <-timer.C:
			rate := c.GetTargetBitrate()
			f := Frame{
				Seq:           seq,
				Timestamp:     nextDeadline,
				Size:          c.frameSize(rate),
				TargetBitrate: rate,
				Duration:      frameInterval,
			}
			seq++
			nextDeadline = nextDeadline.Add(frameInterval)
			timer.Reset(time.Until(nextDeadline))
			c.writer.WriteFrame(f)
		case <-c.done:
			return nil
		}
	}
}

// Close stops the encoder loop. It is safe to call multiple times.
func (c *PerfectCodec) Close() error {
	c.closeOnce.Do(func() { close(c.done) })
	return nil
}
