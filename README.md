# Synthetic Codecs

Package `syncodec` implements synthetic video traffic models for the evaluation of RTP congestion control algorithms.
It emits frame sizes and timings, no media payload.

Two models are implemented:

- **Statistical model** (`StatisticalGenerator`): the statistical codec model of [RFC 8593 Section 5](https://www.rfc-editor.org/rfc/rfc8593.html#section-5).
  Frame sizes and frame intervals deviate from their reference values by zero-mean Laplacian noise.
  Rate changes take effect after the encoder reaction latency tau_v, and a large rate change or a key frame request starts a transient period of K_d frames that begins with a K_B sized frame.
  Target rates are clamped to [R_min, R_max] and frame sizes to [fs_min, fs_max].
- **Perfect model** (`PerfectGenerator`): frames at a constant frame rate whose sizes add up to exactly the target rate.
  Rate changes take effect immediately and key frame requests are ignored.

## Generator and Driver

- A `Generator` is a clock-agnostic model. The caller passes the current time as a `time.Duration` offset from an arbitrary origin to every call and schedules the next frame at the returned frame's `Timestamp` plus `Duration`.
  Use it directly in discrete event simulations. A `Generator` is not safe for concurrent use.
- A `Driver` runs a `Generator` against the wall clock. `Run` blocks and writes every frame to a `FrameWriter` when it is due, until its context is done.
  Its methods are safe for concurrent use. Frame timestamps are relative to the driver's creation.

`SetFrameRate` is part of both APIs but not supported by the models yet.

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

`NewPerfectGenerator` is used the same way with `PerfectCodecOption`s.

## Parameters

Statistical model options (`StatisticalCodecOption`):

| RFC 8593 name | Description | Option | Default |
| --- | --- | --- | --- |
| R_v | Initial target rate | `WithInitialTargetBitrate` | 1 Mbps |
| FPS | Frame rate | `WithFramesPerSecond` | 30 |
| tau_v | Encoder reaction latency | `WithReactionLatency` | 200 ms |
| K_d | Transient burst duration in frames | `WithBurstFrames` | 8 |
| K_B | Size of the first transient frame, fixed | `WithBurstFrameSize` | 13.5 KB |
| K_B | Size of the first transient frame, as a multiple of B0 = R_v/8/FPS | `WithBurstFrameSizeFactor` | unset |
| SCALE_t | Scale of the Laplacian frame interval noise | `WithScaleT` | 0.15 |
| SCALE_B | Scale of the Laplacian frame size noise | `WithScaleB` | 0.15 |
| R_min, R_max | Rate range | `WithRateRange` | 150 kbps, 1.5 Mbps |
| fs_min, fs_max | Frame size bounds | `WithFrameSizeBounds` | 10 bytes, 1 MB |
| | Relative rate change that starts a transient period | `WithBurstThreshold` | 0.1 |
| | Seed of the noise sources | `WithSeed` | current time |

Perfect model options (`PerfectCodecOption`):

| RFC 8593 name | Description | Option | Default |
| --- | --- | --- | --- |
| R_v | Initial target rate | `WithPerfectInitialTargetBitrate` | 1 Mbps |
| FPS | Frame rate | `WithPerfectFramesPerSecond` | 30 |
| R_min, R_max | Rate range | `WithPerfectRateRange` | 150 kbps, 1.5 Mbps |

Rates are in bit per second and sizes in bytes.
