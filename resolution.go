package syncodec

import (
	"errors"
	"fmt"
	"slices"
)

// Resolution is a frame resolution XY in pixels.
type Resolution struct {
	Width  int
	Height int
}

// Common resolutions.
var (
	Resolution180p  = Resolution{320, 180}
	Resolution360p  = Resolution{640, 360}
	Resolution540p  = Resolution{960, 540}
	Resolution720p  = Resolution{1280, 720}
	Resolution1080p = Resolution{1920, 1080}
)

// Pixels returns the number of pixels per frame.
func (r Resolution) Pixels() int {
	return r.Width * r.Height
}

// String returns the resolution as WIDTHxHEIGHT.
func (r Resolution) String() string {
	return fmt.Sprintf("%dx%d", r.Width, r.Height)
}

// ResolutionLadder maps a target bitrate to the frame resolution an encoder
// uses at that rate.
type ResolutionLadder interface {
	// Resolution returns the frame resolution at a target bitrate of bps
	// bit per second.
	Resolution(bps int) Resolution
}

// Rung is a step of a Ladder.
type Rung struct {
	// MinBitrate is the lowest target bitrate in bit per second that uses
	// Resolution.
	MinBitrate int

	// Resolution is the frame resolution of the rung.
	Resolution Resolution
}

// Ladder is a ResolutionLadder of rungs ordered by MinBitrate.
type Ladder struct {
	rungs []Rung
}

// NewLadder returns a Ladder of rungs. A target bitrate maps to the rung with
// the highest MinBitrate not above it, or to the lowest rung. It returns an
// error if rungs is empty, contains a non-positive resolution or repeats a
// MinBitrate.
func NewLadder(rungs ...Rung) (*Ladder, error) {
	if len(rungs) == 0 {
		return nil, errors.New("ladder needs at least one rung")
	}
	rs := slices.Clone(rungs)
	slices.SortFunc(rs, func(a, b Rung) int { return a.MinBitrate - b.MinBitrate })
	for i, r := range rs {
		if r.Resolution.Width <= 0 || r.Resolution.Height <= 0 {
			return nil, fmt.Errorf("rung resolution must be positive, got %v", r.Resolution)
		}
		if i > 0 && r.MinBitrate == rs[i-1].MinBitrate {
			return nil, fmt.Errorf("duplicate rung minimum bitrate %d", r.MinBitrate)
		}
	}
	return &Ladder{rungs: rs}, nil
}

// DefaultLadder returns a Ladder of 16:9 resolutions from 180p below
// 250 kbps to 1080p from 2.5 Mbps, with 720p at 1 Mbps.
func DefaultLadder() *Ladder {
	l, err := NewLadder(
		Rung{0, Resolution180p},
		Rung{250_000, Resolution360p},
		Rung{600_000, Resolution540p},
		Rung{1_000_000, Resolution720p},
		Rung{2_500_000, Resolution1080p},
	)
	if err != nil {
		panic(err)
	}
	return l
}

// Rungs returns a copy of the rungs ordered by MinBitrate.
func (l *Ladder) Rungs() []Rung {
	return slices.Clone(l.rungs)
}

// Resolution returns the resolution of the rung with the highest MinBitrate
// not above bps, or of the lowest rung.
func (l *Ladder) Resolution(bps int) Resolution {
	res := l.rungs[0].Resolution
	for _, r := range l.rungs[1:] {
		if r.MinBitrate > bps {
			break
		}
		res = r.Resolution
	}
	return res
}

// resolutionAt returns the resolution of cfg at a target bitrate of bps bit per
// second.
func resolutionAt(cfg *Config, bps int) Resolution {
	if cfg.ResolutionLadder == nil {
		return cfg.Resolution
	}
	return cfg.ResolutionLadder.Resolution(bps)
}
