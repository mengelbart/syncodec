package syncodec

import (
	"errors"
	"fmt"
	"time"
)

// ErrAlreadyStarted is returned by Start if the codec was started before.
var ErrAlreadyStarted = errors.New("codec already started")

// Frame describes an encoded video frame. It carries only the frame size, so
// consumers allocate or reuse payload buffers as needed.
type Frame struct {
	// Seq is the frame sequence number, starting at 0 for the first frame.
	Seq uint64

	// Timestamp is the frame's scheduled deadline on the codec's absolute
	// timeline.
	Timestamp time.Time

	// Size is the frame size in bytes.
	Size int

	// KeyFrame reports whether the frame is a key frame. For StatisticalCodec
	// it is the first frame of a transient burst, which has size K_B.
	KeyFrame bool

	// TargetBitrate is the target bitrate in bit per second that the encoder
	// applied when producing the frame.
	TargetBitrate int

	// Duration is the interval from this frame to the next one. Codecs
	// schedule frames on an absolute timeline, so the next frame is emitted
	// Duration after this frame was due. For StatisticalCodec it includes
	// the frame interval noise.
	Duration time.Duration
}

// String returns a human-readable description of the frame.
func (f Frame) String() string {
	return fmt.Sprintf("frame seq=%d ts=%s size=%d key=%t target=%dbps duration=%v",
		f.Seq, f.Timestamp.Format(time.RFC3339Nano), f.Size, f.KeyFrame, f.TargetBitrate, f.Duration)
}

// Codec is a synthetic video encoder that emits frames to a FrameWriter.
type Codec interface {
	// GetTargetBitrate returns the target bitrate in bit per second that the
	// encoder currently produces frames for.
	GetTargetBitrate() int

	// GetRequestedTargetBitrate returns the most recently requested target
	// bitrate in bit per second, after clamping to RateRange. It differs from
	// GetTargetBitrate while a request waits to be applied.
	GetRequestedTargetBitrate() int

	// SetTargetBitrate requests a new target bitrate in bit per second.
	SetTargetBitrate(int)

	// RequestKeyFrame requests an I-frame for the next frame.
	RequestKeyFrame()

	// RateRange returns the range [min, max] of supported target bitrates in
	// bit per second.
	RateRange() (min, max int)

	// Start runs the encoder loop and blocks until Close is called. Frames
	// are written from the goroutine calling Start, so WriteFrame must not
	// block for long. Close does not interrupt a pending WriteFrame. Start
	// may be called only once and returns ErrAlreadyStarted otherwise.
	Start() error

	// Close stops the encoder loop. It is safe to call Close multiple times.
	Close() error
}

// FrameWriter receives the frames emitted by a Codec.
type FrameWriter interface {
	// WriteFrame is called once per emitted frame, in sequence order.
	WriteFrame(Frame)
}
