package syncodec

import (
	"encoding/csv"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// Scenario tests drive generators in virtual time through the behaviors RFC
// 8593 Section 3 asks of a video codec model. If the environment variable
// scenarioOutEnv names a directory, every scenario writes its frames to
// DIR/<scenario>.csv for plotting with tools/plot_scenarios.py.
const scenarioOutEnv = "SYNCODEC_SCENARIO_OUT"

// scenarioSeed seeds every scenario generator.
const scenarioSeed = 8593

// scenarioRow is a frame with the generator state after Next returned it.
type scenarioRow struct {
	Frame
	state     State
	requested int
	rmin      int
	rmax      int
	fps       float64
}

// action is a call into a generator at virtual time at.
type action struct {
	at time.Duration
	do func(g Generator, now time.Duration)
}

// rateApplied is an OnRateApplied event.
type rateApplied struct {
	at       time.Duration
	from, to int
}

// scenarioObserver tracks the encoder state and records rate changes.
type scenarioObserver struct {
	NopObserver
	state State
	// state at the last OnFrame, transient for every frame of a burst
	frameState  State
	rates       []rateApplied
	transients  int
	rangeEvents int
}

func (o *scenarioObserver) OnFrame(Frame) {
	o.frameState = o.state
}

func (o *scenarioObserver) OnRateApplied(at time.Duration, from, to int) {
	o.rates = append(o.rates, rateApplied{at, from, to})
}

func (o *scenarioObserver) OnStateChange(_ time.Duration, s State) {
	o.state = s
	if s == StateTransient {
		o.transients++
	}
}

func (o *scenarioObserver) OnRateRangeChanged(time.Duration, int, int) {
	o.rangeEvents++
}

// newScenarioGenerator returns a generator of model "statistical" or
// "perfect" with the scenario seed, opts and an observer.
func newScenarioGenerator(t *testing.T, model string, opts ...Option) (Generator, *scenarioObserver) {
	t.Helper()
	obs := &scenarioObserver{}
	opts = append([]Option{WithSeed(scenarioSeed), WithObserver(obs)}, opts...)
	var (
		g   Generator
		err error
	)
	switch model {
	case "statistical":
		g, err = NewStatisticalGenerator(opts...)
	case "perfect":
		g, err = NewPerfectGenerator(opts...)
	default:
		t.Fatalf("unknown model %q", model)
	}
	if err != nil {
		t.Fatal(err)
	}
	return g, obs
}

// simulate runs g from time zero until end. Before each frame it performs the
// actions due at or before the frame time, at their own times. Actions must
// be ordered by time.
func simulate(t *testing.T, name string, g Generator, obs *scenarioObserver, end time.Duration, actions []action) []scenarioRow {
	t.Helper()
	var rows []scenarioRow
	for now := time.Duration(0); now < end; {
		for len(actions) > 0 && actions[0].at <= now {
			actions[0].do(g, actions[0].at)
			actions = actions[1:]
		}
		f := g.Next(now)
		rmin, rmax := g.RateRange()
		rows = append(rows, scenarioRow{
			Frame:     f,
			state:     obs.frameState,
			requested: g.RequestedTargetBitrate(),
			rmin:      rmin,
			rmax:      rmax,
			fps:       float64(time.Second) / float64(g.FrameInterval()),
		})
		now += f.Duration
	}
	writeScenarioCSV(t, name, rows)
	return rows
}

// writeScenarioCSV writes rows to <name>.csv in the directory named by
// scenarioOutEnv, if set.
func writeScenarioCSV(t *testing.T, name string, rows []scenarioRow) {
	t.Helper()
	dir := os.Getenv(scenarioOutEnv)
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	w := csv.NewWriter(file)
	w.Write([]string{
		"time_s", "seq", "size_bytes", "key", "skipped", "state",
		"target_bps", "requested_bps", "rmin_bps", "rmax_bps",
		"fps", "duration_s", "width", "height",
	})
	for _, r := range rows {
		w.Write([]string{
			strconv.FormatFloat(r.Timestamp.Seconds(), 'f', 6, 64),
			strconv.FormatUint(r.Seq, 10),
			strconv.Itoa(r.Size),
			strconv.FormatBool(r.KeyFrame),
			strconv.FormatBool(r.Skipped),
			r.state.String(),
			strconv.Itoa(r.TargetBitrate),
			strconv.Itoa(r.requested),
			strconv.Itoa(r.rmin),
			strconv.Itoa(r.rmax),
			strconv.FormatFloat(r.fps, 'f', 3, 64),
			strconv.FormatFloat(r.Duration.Seconds(), 'f', 6, 64),
			strconv.Itoa(r.Resolution.Width),
			strconv.Itoa(r.Resolution.Height),
		})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		t.Fatal(err)
	}
}

// framesIn returns the rows with timestamps in [from, to).
func framesIn(rows []scenarioRow, from, to time.Duration) []scenarioRow {
	var out []scenarioRow
	for _, r := range rows {
		if r.Timestamp >= from && r.Timestamp < to {
			out = append(out, r)
		}
	}
	return out
}

// windowRate returns the output rate in bit per second of frames over the
// time they span.
func windowRate(frames []scenarioRow) float64 {
	bytes := 0
	var span time.Duration
	for _, r := range frames {
		bytes += r.Size
		span += r.Duration
	}
	return float64(bytes) * 8 / span.Seconds()
}

// Standard deviations of the normalized size and interval of a statistical
// frame with the default Laplacian noise, and of their ratio.
var (
	intervalSD = math.Sqrt2 * defaultScaleT
	rateSD     = math.Hypot(math.Sqrt2*defaultScaleB, intervalSD)
)

// tolerance returns the relative tolerance of a mean over n frames of model
// with per-frame standard deviation sd: three standard errors for the
// statistical model and 1% for the perfect model.
func tolerance(model string, n int, sd float64) float64 {
	if model == "perfect" {
		return 0.01
	}
	return 0.01 + 3*sd/math.Sqrt(float64(n))
}

// firstFrameAt returns the index of the first row at or after now.
func firstFrameAt(t *testing.T, rows []scenarioRow, now time.Duration) int {
	t.Helper()
	for i, r := range rows {
		if r.Timestamp >= now {
			return i
		}
	}
	t.Fatalf("no frame at or after %v", now)
	return -1
}

// checkRate reports an error if the output rate of model in [from, to)
// deviates from want by more than its tolerance. The window starts at the
// first steady frame at or after from, since the K_d frames of a transient
// period only add up to K_d*B0 together.
func checkRate(t *testing.T, what, model string, rows []scenarioRow, from, to time.Duration, want int) {
	t.Helper()
	for _, r := range rows[firstFrameAt(t, rows, from):] {
		if r.state == StateSteady {
			from = r.Timestamp
			break
		}
	}
	frames := framesIn(rows, from, to)
	got := windowRate(frames)
	tol := tolerance(model, len(frames), rateSD)
	if math.Abs(got-float64(want))/float64(want) > tol {
		t.Errorf("%s: output rate %.0f bps over [%v, %v), want %d bps within %.1f%%", what, got, from, to, want, tol*100)
	}
}

func setRate(at time.Duration, r int) action {
	return action{at, func(g Generator, now time.Duration) { g.SetTargetBitrate(now, r) }}
}

// TestScenarioRateStep checks that the output rate follows a step of the
// target rate up or down, and that the statistical model enters a transient
// period starting with a K_B frame and settles at the new target after it.
func TestScenarioRateStep(t *testing.T) {
	const (
		step = 2 * time.Second
		end  = 6 * time.Second
	)
	cases := []struct {
		name     string
		from, to int
	}{
		{"up", 500_000, 1_200_000},
		{"down", 1_200_000, 600_000},
	}
	for _, tc := range cases {
		for _, model := range []string{"statistical", "perfect"} {
			name := "rate_step_" + tc.name + "_" + model
			t.Run(tc.name+"/"+model, func(t *testing.T) {
				g, obs := newScenarioGenerator(t, model, WithInitialTargetBitrate(tc.from))
				rows := simulate(t, name, g, obs, end, []action{setRate(step, tc.to)})

				checkRate(t, "before step", model, rows, 0, step, tc.from)
				checkRate(t, "after step", model, rows, step, end, tc.to)

				i := firstFrameAt(t, rows, step)
				for _, r := range rows[:i] {
					if r.TargetBitrate != tc.from {
						t.Fatalf("frame %d before step has target %d, want %d", r.Seq, r.TargetBitrate, tc.from)
					}
				}
				for _, r := range rows[i:] {
					if r.TargetBitrate != tc.to {
						t.Fatalf("frame %d after step has target %d, want %d", r.Seq, r.TargetBitrate, tc.to)
					}
				}
				if len(obs.rates) != 1 || obs.rates[0] != (rateApplied{step, tc.from, tc.to}) {
					t.Errorf("rate events %v, want one change at %v", obs.rates, step)
				}
				if model == "perfect" {
					return
				}

				first := rows[i]
				if !first.KeyFrame || first.Size != defaultBurstFrameSize {
					t.Errorf("first frame after step: key=%t size=%d, want K_B=%d key frame", first.KeyFrame, first.Size, defaultBurstFrameSize)
				}
				for k, r := range rows[i : i+defaultBurstFrameCount] {
					if r.state != StateTransient {
						t.Errorf("burst frame %d in state %v, want transient", k, r.state)
					}
				}
				if s := rows[i+defaultBurstFrameCount].state; s != StateSteady {
					t.Errorf("frame after burst in state %v, want steady", s)
				}
				if obs.transients != 1 {
					t.Errorf("%d transient periods, want 1", obs.transients)
				}
			})
		}
	}
}

// TestScenarioFluctuatingRequests sends rate requests every 20 ms and checks
// that tau_v damps the reaction to at most one rate change per tau_v, while
// the undamped model follows every request and restarts a transient period
// with a K_B frame on each, which inflates the output rate.
func TestScenarioFluctuatingRequests(t *testing.T) {
	const (
		start    = 2 * time.Second
		stop     = 4 * time.Second
		end      = 6 * time.Second
		interval = 20 * time.Millisecond
		lo, hi   = 400_000, 1_200_000
	)
	rnd := rand.New(rand.NewPCG(scenarioSeed, 0))
	var (
		actions  []action
		requests []int
	)
	for now := start; now < stop; now += interval {
		r := lo + rnd.IntN(hi-lo+1)
		requests = append(requests, r)
		actions = append(actions, setRate(now, r))
	}
	last := requests[len(requests)-1]

	fluctuationRate := map[time.Duration]float64{}
	for _, tau := range []time.Duration{defaultTau, 0} {
		name := "fluctuating_tau_" + strconv.Itoa(int(tau.Milliseconds())) + "ms"
		t.Run(name, func(t *testing.T) {
			g, obs := newScenarioGenerator(t, "statistical",
				WithInitialTargetBitrate(800_000),
				WithReactionLatency(tau),
			)
			rows := simulate(t, name, g, obs, end, actions)
			fluctuationRate[tau] = windowRate(framesIn(rows, start, stop))

			for i := 1; i < len(obs.rates); i++ {
				if gap := obs.rates[i].at - obs.rates[i-1].at; gap < tau {
					t.Errorf("rate changes at %v and %v are %v apart, want at least tau_v=%v",
						obs.rates[i-1].at, obs.rates[i].at, gap, tau)
				}
			}
			if tau > 0 {
				if maxChanges := int((stop-start)/tau) + 1; len(obs.rates) > maxChanges {
					t.Errorf("%d rate changes for %d requests, want at most %d", len(obs.rates), len(requests), maxChanges)
				}
			} else if len(obs.rates) != len(requests) {
				t.Errorf("%d rate changes for %d requests without damping", len(obs.rates), len(requests))
			}
			if obs.transients > len(obs.rates) {
				t.Errorf("%d transient periods for %d rate changes", obs.transients, len(obs.rates))
			}

			for _, r := range rows {
				if r.TargetBitrate < lo || r.TargetBitrate > hi {
					t.Errorf("frame %d target %d outside requested range [%d, %d]", r.Seq, r.TargetBitrate, lo, hi)
				}
			}
			if got := obs.rates[len(obs.rates)-1]; got.to != last || got.at > stop+tau {
				t.Errorf("last rate change %+v, want %d by %v", got, last, stop+tau)
			}
			checkRate(t, "after requests stop", "statistical", rows, stop+tau, end, last)
		})
	}
	if damped, undamped := fluctuationRate[defaultTau], fluctuationRate[0]; damped >= undamped || damped > hi {
		t.Errorf("output rate during fluctuation %.0f bps with tau_v, %.0f bps without, want lower with tau_v and at most %d",
			damped, undamped, hi)
	}
}

// TestScenarioKeyFrame checks that an on-demand key frame request makes the
// next frame a K_B sized key frame, followed by K_d-1 frames that keep the
// mean rate at the unchanged target.
func TestScenarioKeyFrame(t *testing.T) {
	const (
		rate = 1_000_000
		end  = 6 * time.Second
	)
	requests := []time.Duration{2 * time.Second, 4 * time.Second}
	g, obs := newScenarioGenerator(t, "statistical", WithInitialTargetBitrate(rate))
	var actions []action
	for _, at := range requests {
		actions = append(actions, action{at, func(g Generator, now time.Duration) { g.RequestKeyFrame(now) }})
	}
	rows := simulate(t, "key_frame_statistical", g, obs, end, actions)

	b0 := rate / 8.0 / defaultFPS
	wantRest := int(math.Round((defaultBurstFrameCount*b0 - defaultBurstFrameSize) / (defaultBurstFrameCount - 1)))
	keys := 0
	for _, r := range rows {
		if r.KeyFrame {
			keys++
		}
		if r.TargetBitrate != rate {
			t.Fatalf("frame %d target %d, want %d", r.Seq, r.TargetBitrate, rate)
		}
	}
	if keys != len(requests) {
		t.Errorf("%d key frames, want %d", keys, len(requests))
	}
	for _, req := range requests {
		i := firstFrameAt(t, rows, req)
		if f := rows[i]; !f.KeyFrame || f.Size != defaultBurstFrameSize || f.state != StateTransient {
			t.Errorf("frame after request at %v: key=%t size=%d state=%v, want K_B=%d transient key frame",
				req, f.KeyFrame, f.Size, f.state, defaultBurstFrameSize)
		}
		for _, r := range rows[i+1 : i+defaultBurstFrameCount] {
			if r.KeyFrame || r.Size != wantRest {
				t.Errorf("burst frame %d: key=%t size=%d, want %d", r.Seq, r.KeyFrame, r.Size, wantRest)
			}
		}
		if s := rows[i+defaultBurstFrameCount].state; s != StateSteady {
			t.Errorf("frame after burst at %v in state %v, want steady", req, s)
		}
		burst := rows[i : i+defaultBurstFrameCount]
		bytes := 0
		for _, r := range burst {
			bytes += r.Size
		}
		if want := defaultBurstFrameCount * b0; math.Abs(float64(bytes)-want) > defaultBurstFrameCount {
			t.Errorf("burst at %v has %d bytes, want K_d*B0=%.0f", req, bytes, want)
		}
	}
	if len(obs.rates) != 0 {
		t.Errorf("key frame requests changed the rate: %v", obs.rates)
	}
	checkRate(t, "whole run", "statistical", rows, 0, end, rate)
}

// TestScenarioFrameRateChange checks that the frame interval follows frame
// rate changes from the next frame on while the output rate stays at the
// target, without a transient period.
func TestScenarioFrameRateChange(t *testing.T) {
	const (
		rate = 1_000_000
		end  = 6 * time.Second
	)
	phases := []struct {
		from, to time.Duration
		fps      float64
	}{
		{0, 2 * time.Second, 30},
		{2 * time.Second, 4 * time.Second, 15},
		{4 * time.Second, end, 60},
	}
	var actions []action
	for _, p := range phases[1:] {
		actions = append(actions, action{p.from, func(g Generator, now time.Duration) { g.SetFrameRate(now, p.fps) }})
	}
	for _, model := range []string{"statistical", "perfect"} {
		name := "frame_rate_" + model
		t.Run(model, func(t *testing.T) {
			g, obs := newScenarioGenerator(t, model, WithInitialTargetBitrate(rate))
			rows := simulate(t, name, g, obs, end, actions)

			for _, p := range phases {
				i := firstFrameAt(t, rows, p.from)
				if math.Abs(rows[i].fps-p.fps)/p.fps > 1e-6 {
					t.Errorf("frame at %v: fps %v, want %v", rows[i].Timestamp, rows[i].fps, p.fps)
				}
				frames := framesIn(rows, p.from, p.to)
				var total time.Duration
				for _, r := range frames {
					total += r.Duration
				}
				meanInterval := total.Seconds() / float64(len(frames))
				tol := tolerance(model, len(frames), intervalSD)
				if want := 1 / p.fps; math.Abs(meanInterval-want)/want > tol {
					t.Errorf("%v fps phase: mean frame interval %.4fs, want %.4fs", p.fps, meanInterval, want)
				}
				if model == "perfect" {
					for _, r := range frames {
						if r.Duration != frameInterval(p.fps) {
							t.Errorf("frame %d duration %v, want %v", r.Seq, r.Duration, frameInterval(p.fps))
						}
					}
				}
				// Skip the first frame interval of a phase, which has the
				// previous frame rate.
				checkRate(t, "phase", model, rows, p.from+time.Second/10, p.to, rate)
			}
			if obs.transients != 0 || len(obs.rates) != 0 {
				t.Errorf("frame rate change caused %d transients and rate changes %v", obs.transients, obs.rates)
			}
		})
	}
}

// TestScenarioRateRange checks that requested rates outside [R_min, R_max]
// are clamped, that a narrowed range clamps the target immediately regardless
// of tau_v, and that the output rate follows the clamped target.
func TestScenarioRateRange(t *testing.T) {
	const (
		narrow = 3*time.Second + 50*time.Millisecond
		end    = 7 * time.Second
	)
	setRange := func(at time.Duration, lo, hi int) action {
		return action{at, func(g Generator, now time.Duration) { g.SetRateRange(now, lo, hi) }}
	}
	actions := []action{
		setRate(1*time.Second, 5_000_000), // above R_max
		setRate(2*time.Second, 50_000),    // below R_min
		setRate(3*time.Second, 1_000_000),
		setRange(narrow, 200_000, 600_000), // within tau_v of the last change
		setRate(4*time.Second, 2_000_000),
		setRange(5*time.Second, 300_000, defaultRMax),
		setRate(6*time.Second, 50_000),
	}
	phases := []struct {
		from, to time.Duration
		target   int
	}{
		{0, 1 * time.Second, 800_000},
		{1 * time.Second, 2 * time.Second, defaultRMax},
		{2 * time.Second, 3 * time.Second, defaultRMin},
		{3 * time.Second, narrow, 1_000_000},
		{narrow, 4 * time.Second, 600_000},
		{4 * time.Second, 5 * time.Second, 600_000},
		// Widening the range keeps the re-clamped request.
		{5 * time.Second, 6 * time.Second, 600_000},
		{6 * time.Second, end, 300_000},
	}
	for _, model := range []string{"statistical", "perfect"} {
		name := "rate_range_" + model
		t.Run(model, func(t *testing.T) {
			g, obs := newScenarioGenerator(t, model, WithInitialTargetBitrate(800_000))
			rows := simulate(t, name, g, obs, end, actions)

			for _, r := range rows {
				if r.TargetBitrate < r.rmin || r.TargetBitrate > r.rmax {
					t.Errorf("frame %d target %d outside [%d, %d]", r.Seq, r.TargetBitrate, r.rmin, r.rmax)
				}
				if r.requested < r.rmin || r.requested > r.rmax {
					t.Errorf("frame %d requested %d outside [%d, %d]", r.Seq, r.requested, r.rmin, r.rmax)
				}
			}
			for _, p := range phases {
				if got := rows[firstFrameAt(t, rows, p.from)].TargetBitrate; got != p.target {
					t.Errorf("first frame at or after %v: target %d, want %d", p.from, got, p.target)
				}
				if p.to-p.from >= 500*time.Millisecond {
					checkRate(t, "phase", model, rows, p.from+defaultTau, p.to, p.target)
				}
			}
			if obs.rangeEvents != 2 {
				t.Errorf("%d rate range events, want 2", obs.rangeEvents)
			}
			want := rateApplied{narrow, 1_000_000, 600_000}
			found := false
			for _, e := range obs.rates {
				found = found || e == want
			}
			if !found {
				t.Errorf("rate events %v, want %+v", obs.rates, want)
			}
		})
	}
}
