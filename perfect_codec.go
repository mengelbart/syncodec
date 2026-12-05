package syncodec

import (
	"fmt"
	"math"
	"sync"
	"time"
)

var _ Codec = (*PerfectCodec)(nil)

// PerfectCodec emits frames of exactly the target rate at a constant frame
// rate.
type PerfectCodec struct {
	writer FrameWriter

	targetBitrateLock sync.Mutex
	targetBitrateBps  int
	fps               int

	startOnce sync.Once
	done      chan struct{}
	closeOnce sync.Once
}

// PerfectCodecOption configures a PerfectCodec.
type PerfectCodecOption func(*PerfectCodec) error

// WithPerfectInitialTargetBitrate sets the initial target rate in bit per
// second. Default: 1 Mbps.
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

// NewPerfectCodec returns a PerfectCodec that writes frames to w. It returns
// an error if an option is invalid.
func NewPerfectCodec(w FrameWriter, opts ...PerfectCodecOption) (*PerfectCodec, error) {
	c := &PerfectCodec{
		writer:           w,
		targetBitrateBps: defaultTargetBitrateBps,
		fps:              defaultFPS,
		done:             make(chan struct{}),
	}
	for _, opt := range opts {
		if err := opt(c); err != nil {
			return nil, err
		}
	}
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

// RateRange returns [0, math.MaxInt]. PerfectCodec does not limit the target
// bitrate.
func (c *PerfectCodec) RateRange() (min, max int) {
	return 0, math.MaxInt
}

// SetTargetBitrate sets the target bitrate to r bits per second.
func (c *PerfectCodec) SetTargetBitrate(r int) {
	c.targetBitrateLock.Lock()
	defer c.targetBitrateLock.Unlock()
	c.targetBitrateBps = r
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
				Size:          rate / (8 * c.fps),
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
