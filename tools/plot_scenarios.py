#!/usr/bin/env python3
"""Plot the per-frame CSVs written by the syncodec scenario tests.

Each CSV produces one figure with three panels sharing the time axis:
frame sizes (key frames and transient frames marked), output rate
(per-frame instantaneous and sliding-window) against the applied and
requested target rate and the rate range, and the frame rate.

Usage:
    SYNCODEC_SCENARIO_OUT=out go test -run Scenario ./...
    uv run --project tools tools/plot_scenarios.py out
    uv run --project tools tools/plot_scenarios.py out -o plots --window 0.5 --format pdf

Dependencies are declared in tools/pyproject.toml.
"""

import argparse
import csv
import pathlib
import sys

import matplotlib

matplotlib.use("Agg")
import matplotlib.pyplot as plt  # noqa: E402

BLUE = "#257de0"
ORANGE = "#f47230"
AQUA = "#00b894"
VIOLET = "#6a4ce2"
GRAY = "#9c9c9c"
TEXT = "#191919"


def read_frames(path):
    """Return the rows of a scenario CSV as a list of dicts with typed values."""
    rows = []
    with open(path, newline="") as f:
        for r in csv.DictReader(f):
            rows.append(
                {
                    "time": float(r["time_s"]),
                    "size": int(r["size_bytes"]),
                    "key": r["key"] == "true",
                    "skipped": r["skipped"] == "true",
                    "transient": r["state"] == "transient",
                    "target": int(r["target_bps"]),
                    "requested": int(r["requested_bps"]),
                    "rmin": int(r["rmin_bps"]),
                    "rmax": int(r["rmax_bps"]),
                    "fps": float(r["fps"]),
                    "duration": float(r["duration_s"]),
                }
            )
    return rows


def window_rate(rows, window):
    """Return the output rate in bit/s over the trailing window seconds at each frame."""
    rates = []
    start = 0
    total = 0
    for i, r in enumerate(rows):
        total += r["size"]
        while rows[start]["time"] <= r["time"] - window:
            total -= rows[start]["size"]
            start += 1
        rates.append(total * 8 / window)
    return rates


def instant_rate(rows):
    """Return each frame's size over its duration in bit/s, None for zero durations."""
    return [r["size"] * 8 / r["duration"] if r["duration"] > 0 else None for r in rows]


def style(ax, ylabel):
    ax.set_ylabel(ylabel, color=TEXT)
    ax.grid(True, color="#e6e6e6", linewidth=0.8)
    ax.set_axisbelow(True)
    for side in ("top", "right"):
        ax.spines[side].set_visible(False)
    for side in ("left", "bottom"):
        ax.spines[side].set_color(GRAY)
    ax.tick_params(colors=TEXT)


def plot(path, outdir, window, fmt):
    rows = read_frames(path)
    if not rows:
        print(f"{path}: no frames", file=sys.stderr)
        return None
    t = [r["time"] for r in rows]
    end = rows[-1]["time"] + rows[-1]["duration"]
    # Step plots hold each value until the next frame and the end of the run.
    t_step = t + [end]

    def step(key, scale=1.0):
        v = [r[key] * scale for r in rows]
        return v + [v[-1]]

    fig, (ax_size, ax_rate, ax_fps) = plt.subplots(
        3, 1, sharex=True, figsize=(10, 7.5), height_ratios=[3, 3, 1.2]
    )
    fig.suptitle(path.stem, color=TEXT)

    normal = [r for r in rows if not r["key"] and not r["transient"]]
    transient = [r for r in rows if not r["key"] and r["transient"]]
    keys = [r for r in rows if r["key"]]
    ax_size.vlines(
        [r["time"] for r in normal], 0, [r["size"] for r in normal],
        color=BLUE, linewidth=1.2, label="steady frame",
    )
    if transient:
        ax_size.vlines(
            [r["time"] for r in transient], 0, [r["size"] for r in transient],
            color=AQUA, linewidth=1.2, label="transient frame",
        )
    if keys:
        ax_size.plot(
            [r["time"] for r in keys], [r["size"] for r in keys], "o",
            color=ORANGE, markersize=8, markeredgecolor="white", label="key frame",
        )
    skipped = [r["time"] for r in rows if r["skipped"]]
    if skipped:
        ax_size.plot(skipped, [0] * len(skipped), "x", color=GRAY, label="skipped")
    ax_size.set_ylim(bottom=0)
    style(ax_size, "frame size (bytes)")
    ax_size.legend(loc="upper right", frameon=False)

    inst = instant_rate(rows)
    ax_rate.plot(t, [v / 1e6 if v is not None else None for v in inst],
                 color=BLUE, alpha=0.25, linewidth=0.8, label="per-frame rate")
    ax_rate.plot(t, [v / 1e6 for v in window_rate(rows, window)],
                 color=BLUE, linewidth=2, label=f"output rate ({window:g} s window)")
    ax_rate.step(t_step, step("target", 1e-6), where="post",
                 color=ORANGE, linewidth=2, label="applied target")
    if any(r["requested"] != r["target"] for r in rows):
        ax_rate.step(t_step, step("requested", 1e-6), where="post",
                     color=VIOLET, linewidth=1.2, linestyle="--", label="requested target")
    ax_rate.step(t_step, step("rmin", 1e-6), where="post",
                 color=GRAY, linewidth=1, linestyle=":", label="rate range")
    ax_rate.step(t_step, step("rmax", 1e-6), where="post",
                 color=GRAY, linewidth=1, linestyle=":")
    peak = max(max(r["target"] for r in rows), max(r["rmax"] for r in rows)) / 1e6
    ax_rate.set_ylim(0, peak * 1.6)
    style(ax_rate, "rate (Mbit/s)")
    ax_rate.legend(loc="upper right", frameon=False, ncol=2)

    ax_fps.step(t_step, step("fps"), where="post", color=BLUE, linewidth=2)
    ax_fps.set_ylim(0, max(r["fps"] for r in rows) * 1.25)
    style(ax_fps, "fps")
    ax_fps.set_xlabel("time (s)", color=TEXT)
    ax_fps.set_xlim(0, end)

    fig.tight_layout()
    out = outdir / f"{path.stem}.{fmt}"
    fig.savefig(out, dpi=120)
    plt.close(fig)
    return out


def main():
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("dir", type=pathlib.Path, help="directory with scenario CSVs")
    p.add_argument("-o", "--out", type=pathlib.Path,
                   help="output directory (default: the CSV directory)")
    p.add_argument("--window", type=float, default=0.5,
                   help="sliding rate window in seconds (default: 0.5)")
    p.add_argument("--format", default="png", help="image format (default: png)")
    args = p.parse_args()

    outdir = args.out or args.dir
    outdir.mkdir(parents=True, exist_ok=True)
    csvs = sorted(args.dir.glob("*.csv"))
    if not csvs:
        sys.exit(f"no CSV files in {args.dir}")
    for path in csvs:
        out = plot(path, outdir, args.window, args.format)
        if out:
            print(out)


if __name__ == "__main__":
    main()
