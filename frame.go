package syncodec

import (
	"errors"
	"fmt"
	"time"
)

// ErrAlreadyStarted is returned by Driver.Run if the driver was run before.
var ErrAlreadyStarted = errors.New("driver already started")

// Frame describes an encoded video frame. It carries only the frame size, so
// consumers allocate or reuse payload buffers as needed.
type Frame struct {
	// Seq is the frame sequence number, starting at 0 for the first frame.
	Seq uint64

	// Timestamp is the frame's scheduled deadline on the generator's
	// timeline. For frames emitted by a Driver it is relative to the
	// driver's creation.
	Timestamp time.Duration

	// Size is the frame size in bytes.
	Size int

	// KeyFrame reports whether the frame is a key frame. For
	// StatisticalGenerator it is the first frame of a transient burst, which
	// has size K_B.
	KeyFrame bool

	// TargetBitrate is the target bitrate in bit per second that the encoder
	// applied when producing the frame.
	TargetBitrate int

	// Duration is the interval from this frame to the next one. The next
	// frame is due at Timestamp plus Duration. For StatisticalGenerator it
	// includes the frame interval noise.
	Duration time.Duration

	// Resolution is the frame resolution XY.
	Resolution Resolution
}

// String returns a human-readable description of the frame.
func (f Frame) String() string {
	return fmt.Sprintf("frame seq=%d ts=%v size=%d key=%t target=%dbps duration=%v res=%v",
		f.Seq, f.Timestamp, f.Size, f.KeyFrame, f.TargetBitrate, f.Duration, f.Resolution)
}

// FrameWriter receives the frames emitted by a Driver.
type FrameWriter interface {
	// WriteFrame is called once per emitted frame, in sequence order.
	WriteFrame(Frame)
}
