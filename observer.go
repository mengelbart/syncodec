package syncodec

import (
	"fmt"
	"time"
)

// State is the encoder state of a model.
type State int

const (
	// StateSteady is the steady state, in which frame sizes follow the
	// target rate.
	StateSteady State = iota

	// StateTransient is the transient state of RFC 8593 Section 5.2, a burst
	// of K_d frames that begins with a K_B sized frame.
	StateTransient
)

// String returns the name of the state.
func (s State) String() string {
	switch s {
	case StateSteady:
		return "steady"
	case StateTransient:
		return "transient"
	default:
		return fmt.Sprintf("State(%d)", int(s))
	}
}

// Observer receives events about the internals of a Generator. Callbacks run
// synchronously in the goroutine calling the Generator method that caused the
// event, in the order the events occur, with non-decreasing times. With a
// Driver they run while the Driver holds its lock, so they must not call
// methods of that Driver.
//
// Embed NopObserver to implement only some of the methods.
type Observer interface {
	// OnFrame is called for every frame returned by Next, including
	// skipped frames, before Next returns.
	OnFrame(f Frame)

	// OnRateApplied is called when the target bitrate R_v changes from
	// from to to bit per second. at is the time the change takes effect,
	// which may be earlier than the time of the call that applied it.
	OnRateApplied(at time.Duration, from, to int)

	// OnStateChange is called when the model enters state s at time at. A
	// transient period starts when a rate change above the burst threshold
	// or a rate change that switches the resolution takes effect, or when
	// Next serves a key frame request or a periodic key frame, and ends at
	// the time of its last frame. A burst that restarts during a transient
	// period causes no event. A model starts in StateSteady without an
	// event.
	OnStateChange(at time.Duration, s State)

	// OnRateRangeChanged is called when SetRateRange changes the rate range
	// to [min, max] bit per second at time at, before any resulting
	// OnRateApplied.
	OnRateRangeChanged(at time.Duration, min, max int)
}

// NopObserver implements Observer with methods that do nothing.
type NopObserver struct{}

// OnFrame does nothing.
func (NopObserver) OnFrame(Frame) {}

// OnRateApplied does nothing.
func (NopObserver) OnRateApplied(time.Duration, int, int) {}

// OnStateChange does nothing.
func (NopObserver) OnStateChange(time.Duration, State) {}

// OnRateRangeChanged does nothing.
func (NopObserver) OnRateRangeChanged(time.Duration, int, int) {}

// observerOrNop returns o, or a NopObserver if o is nil.
func observerOrNop(o Observer) Observer {
	if o == nil {
		return NopObserver{}
	}
	return o
}
