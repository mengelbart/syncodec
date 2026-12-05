# Synthetic Codecs

Package `syncodec` implements synthetic video traffic models for the evaluation of RTP congestion control algorithms.
It emits frame sizes and timings, no media payload.

Two models are implemented:

- **Statistical model** (`StatisticalGenerator`): the statistical codec model of [RFC 8593 Section 5](https://www.rfc-editor.org/rfc/rfc8593.html#section-5).
  Frame sizes and frame intervals deviate from their reference values by noise, zero-mean Laplacian by default.
  Rate changes take effect after the encoder reaction latency tau_v, and a large rate change or a key frame request starts a transient period of K_d frames that begins with a K_B sized frame.
  Target rates are clamped to [R_min, R_max] and frame sizes to [fs_min, fs_max].
  Optional periodic key frames (`KeyFrameInterval`, off by default) start the same transient period every GOP.
- **Perfect model** (`PerfectGenerator`): frames at a constant frame rate whose sizes add up to exactly the target rate.
  Rate changes take effect immediately and key frame requests are ignored.

## Generator and Driver

- A `Generator` is a clock-agnostic model. The caller passes the current time as a `time.Duration` offset from an arbitrary origin to every call and schedules the next frame at the returned frame's `Timestamp` plus `Duration`.
  Use it directly in discrete event simulations. A `Generator` is not safe for concurrent use.
- A `Driver` runs a `Generator` against the wall clock. `Run` blocks and writes every frame that is not skipped to a `FrameWriter` when it is due, until its context is done.
  Its methods are safe for concurrent use. Frame timestamps are relative to the driver's creation.

`SetFrameRate` changes the frame rate from the next frame on, which changes the frame interval t0 = 1/FPS and the reference frame size B0 = R_v/8/FPS.
Frame rates may be fractional, such as 29.97.
RFC 8593 leaves frame rate changes as future work. Here a frame rate change takes effect immediately, is not subject to tau_v and does not start a transient period.

Every `Frame` carries its resolution XY. By default it is fixed at `Config.Resolution` (720p).
A `ResolutionLadder` set with `WithResolutionLadder` maps the target rate to a resolution, for example `DefaultLadder()` (180p below 250 kbps, 360p, 540p, 720p from 1 Mbps and 1080p from 2.5 Mbps) or a custom `NewLadder`.
In the statistical model a resolution change starts a transient period with a key frame, even below the burst threshold.
With `WithScaleBurstFrameSize(true)` a fixed K_B scales with the pixel count of the current resolution relative to `Config.Resolution`.

`SetRateRange` changes [R_min, R_max] at runtime, for example to model content dependent rate limits (RFC 8593 Section 4).
It re-clamps the requested target rate and applies a re-clamped current target rate immediately, regardless of tau_v.

`SkipFrames(n)` skips the next n frames, as in instant frame skipping of RFC 8593 Section 4.
`Next` returns a skipped frame with `Skipped` set and `Size` 0. It consumes a sequence number and advances time by one frame interval, and a `Driver` does not write it.
The byte budget of a skipped frame is dropped, so skipping lowers the output rate.
A pending key frame request or transient period waits for the next frame that is not skipped.

### Discrete event simulation

```go
g, err := syncodec.NewStatisticalGenerator(
	syncodec.WithInitialTargetBitrate(1_000_000),
	syncodec.WithSeed(1),
)
if err != nil {
	log.Fatal(err)
}
var now time.Duration
for i := 0; i < 100; i++ {
	if i == 50 {
		g.SetTargetBitrate(now, 500_000)
	}
	f := g.Next(now)
	fmt.Println(f)
	now += f.Duration
}
```

### Real time

```go
type printer struct{}

func (printer) WriteFrame(f syncodec.Frame) { fmt.Println(f) }

func main() {
	g, err := syncodec.NewStatisticalGenerator(syncodec.WithInitialTargetBitrate(1_000_000))
	if err != nil {
		log.Fatal(err)
	}
	d := syncodec.NewDriver(g, printer{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() {
		time.Sleep(time.Second)
		d.SetTargetBitrate(500_000)
	}()
	if err := d.Run(ctx); err != nil {
		log.Fatal(err)
	}
}
```

`NewPerfectGenerator` is used the same way.

### Observing model internals

An `Observer` set with `WithObserver` or `Config.Observer` receives every frame (`OnFrame`), every applied target rate change with the time it takes effect (`OnRateApplied`), and every switch between `StateSteady` and `StateTransient` (`OnStateChange`), and every rate range change by `SetRateRange` (`OnRateRangeChanged`).
Callbacks run synchronously inside the `Generator` call that caused the event, in order and with non-decreasing times.
With a `Driver` they run under the driver's lock and must not call the driver.
Embed `NopObserver` to implement only some of the methods.

## Parameters

All models share one `Config` struct. `DefaultConfig()` returns the RFC 8593 example values and `Validate()` reports invalid parameters.
`NewStatisticalGenerator(opts ...Option)` and `NewPerfectGenerator(opts ...Option)` start from `DefaultConfig()` and apply the options, which set `Config` fields.
`NewStatisticalGeneratorFromConfig(cfg)` and `NewPerfectGeneratorFromConfig(cfg)` take a `Config` directly.
Both return an error if the config is invalid. A model ignores the fields it does not use.

```go
cfg := syncodec.DefaultConfig()
cfg.Seed = 1
cfg.ReactionLatency = 100 * time.Millisecond
g, err := syncodec.NewStatisticalGeneratorFromConfig(cfg)
```

| RFC 8593 name | Description | `Config` field | Option | Default | Models |
| --- | --- | --- | --- | --- | --- |
| R_v | Initial target rate | `TargetBitrate` | `WithInitialTargetBitrate` | 1 Mbps | statistical, perfect |
| FPS | Initial frame rate | `FPS` | `WithFramesPerSecond` | 30 | statistical, perfect |
| R_min, R_max | Initial rate range, changed at runtime by `SetRateRange` | `RMin`, `RMax` | `WithRateRange` | 150 kbps, 1.5 Mbps | statistical, perfect |
| tau_v | Encoder reaction latency | `ReactionLatency` | `WithReactionLatency` | 200 ms | statistical |
| K_d | Transient burst duration in frames | `BurstFrames` | `WithBurstFrames` | 8 | statistical |
| K_B | Size of the first transient frame, fixed | `BurstFrameSize` | `WithBurstFrameSize` | 13.5 KB | statistical |
| K_B | Size of the first transient frame, as a multiple of B0 = R_v/8/FPS, overrides the fixed size | `BurstFrameSizeFactor` | `WithBurstFrameSizeFactor` | unset (0) | statistical |
| SCALE_t | Scale of the Laplacian frame interval noise | `ScaleT` | `WithScaleT` | 0.15 | statistical |
| SCALE_B | Scale of the Laplacian frame size noise | `ScaleB` | `WithScaleB` | 0.15 | statistical |
| fs_min, fs_max | Frame size bounds | `FrameSizeMin`, `FrameSizeMax` | `WithFrameSizeBounds` | 10 bytes, 1 MB | statistical |
| | Relative rate change that starts a transient period | `BurstThreshold` | `WithBurstThreshold` | 0.1 | statistical |
| XY | Frame resolution without a ladder, and reference resolution of a fixed K_B | `Resolution` | `WithResolution` | 1280x720 | statistical, perfect |
| | Mapping from R_v to XY, a resolution change starts a transient period | `ResolutionLadder` | `WithResolutionLadder` | nil, fixed resolution | statistical, perfect |
| | Scale a fixed K_B with the pixel count of XY relative to `Resolution` | `ScaleBurstFrameSize` | `WithScaleBurstFrameSize` | false | statistical |
| | Seed of the noise sources | `Seed` | `WithSeed` | current time | statistical |
| | Receiver of model events | `Observer` | `WithObserver` | nil | statistical, perfect |
| | Distribution of the frame size noise, overrides SCALE_B | `FrameSizeNoise` | `WithFrameSizeNoise` | nil, Laplacian with SCALE_B | statistical |
| | Distribution of the frame interval noise, overrides SCALE_t | `FrameIntervalNoise` | `WithFrameIntervalNoise` | nil, Laplacian with SCALE_t | statistical |
| | GOP length in frames. If positive, the first frame and every frame this many frames after the previous key frame is a key frame. Skipped frames do not count | `KeyFrameInterval` | `WithKeyFrameInterval` | 0, off | statistical |

Rates are in bit per second and sizes in bytes.

### Noise distributions

A noise sample x scales the reference frame size B0 or the reference frame interval t0 by 1-x.
By default both noise sources are zero-mean Laplacian with scale `ScaleB` and `ScaleT`.
Set `FrameSizeNoise` or `FrameIntervalNoise` to any `Distribution` to replace them:

- `Laplacian{Scale: s}`: zero-mean Laplacian, the RFC 8593 model.
- `Gaussian{StdDev: s}`: zero-mean normal distribution.
- `Empirical`: draws uniformly from measured samples, for example normalized deviations from real encoder logs as suggested by [RFC 8593 Section 5.3](https://www.rfc-editor.org/rfc/rfc8593.html#section-5.3).
  Create it with `NewEmpirical(samples)` or `LoadEmpirical(r)`, which reads values separated by newlines, commas or whitespace and skips empty lines and lines starting with `#`.

A `Distribution` draws all randomness from the `*rand.Rand` passed to `Sample`.
Each noise source has its own PCG source seeded from `Seed`, so equal configs produce equal frame sequences with any distribution.

```go
e, err := syncodec.LoadEmpirical(file)
if err != nil {
	log.Fatal(err)
}
g, err := syncodec.NewStatisticalGenerator(
	syncodec.WithFrameSizeNoise(e),
	syncodec.WithFrameIntervalNoise(syncodec.Gaussian{StdDev: 0.05}),
	syncodec.WithSeed(1),
)
```
