package syncodec

import (
	"fmt"
	"time"
)

var _ Generator = (*PerfectGenerator)(nil)

// PerfectGenerator is a clock-agnostic Generator of frames at a constant frame
// rate whose sizes add up to exactly the target rate. The target rate is
// clamped to [R_min, R_max] and takes effect immediately.
type PerfectGenerator struct {
	targetBitrateBps int
	fps              int
	rMin             int
	rMax             int

	// fractional bytes carried to the next frame, in units of 1/(8*fps) bytes
	remainder int

	// sequence number of the next frame
	seq uint64
}

// PerfectCodecOption configures a PerfectGenerator.
type PerfectCodecOption func(*PerfectGenerator) error

// WithPerfectInitialTargetBitrate sets the initial target rate R_v in bit per
// second. It is clamped to the rate range. Default: 1 Mbps.
func WithPerfectInitialTargetBitrate(targetBitrateBps int) PerfectCodecOption {
	return func(g *PerfectGenerator) error {
		if targetBitrateBps <= 0 {
			return fmt.Errorf("initial target bitrate must be positive, got %d", targetBitrateBps)
		}
		g.targetBitrateBps = targetBitrateBps
		return nil
	}
}

// WithPerfectFramesPerSecond sets the frame rate FPS. Default: 30.
func WithPerfectFramesPerSecond(fps int) PerfectCodecOption {
	return func(g *PerfectGenerator) error {
		if fps <= 0 {
			return fmt.Errorf("frames per second must be positive, got %d", fps)
		}
		g.fps = fps
		return nil
	}
}

// WithPerfectRateRange sets the rate range [R_min, R_max] in bit per second
// that target rates are clamped to. Default: [150 kbps, 1.5 Mbps].
func WithPerfectRateRange(minBps, maxBps int) PerfectCodecOption {
	return func(g *PerfectGenerator) error {
		if minBps <= 0 {
			return fmt.Errorf("minimum rate must be positive, got %d", minBps)
		}
		if minBps > maxBps {
			return fmt.Errorf("minimum rate %d exceeds maximum rate %d", minBps, maxBps)
		}
		g.rMin = minBps
		g.rMax = maxBps
		return nil
	}
}

// NewPerfectGenerator returns a PerfectGenerator. It returns an error if an
// option is invalid.
func NewPerfectGenerator(opts ...PerfectCodecOption) (*PerfectGenerator, error) {
	g := &PerfectGenerator{
		targetBitrateBps: defaultTargetBitrateBps,
		fps:              defaultFPS,
		rMin:             defaultRMin,
		rMax:             defaultRMax,
	}
	for _, opt := range opts {
		if err := opt(g); err != nil {
			return nil, err
		}
	}
	g.targetBitrateBps = g.clampBitrate(g.targetBitrateBps)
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
	return g.rMin, g.rMax
}

// FrameInterval returns the frame interval 1/FPS.
func (g *PerfectGenerator) FrameInterval() time.Duration {
	return time.Second / time.Duration(g.fps)
}

func (g *PerfectGenerator) clampBitrate(r int) int {
	return max(g.rMin, min(r, g.rMax))
}

// SetTargetBitrate sets the target bitrate to r bits per second, clamped to
// [R_min, R_max].
func (g *PerfectGenerator) SetTargetBitrate(_ time.Duration, r int) {
	g.targetBitrateBps = g.clampBitrate(r)
}

// frameSize returns the size in bytes of the next frame at rate bits per
// second and carries the fractional remainder to the following frame.
func (g *PerfectGenerator) frameSize(rate int) int {
	div := 8 * g.fps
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
	}
	g.seq++
	return f
}
