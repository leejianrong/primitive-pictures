#!/usr/bin/env python3
"""Render one frame directory under several frame-sequence settings and stitch
the results into slowed-down mp4s for side-by-side review.

    scripts/sweep.py FRAMES_DIR OUT_DIR [--fps 8] [--size 832] \
        dynamic:200:60:0.3 big:800:240:0.3 circles:500:150:0.3:4 \
        fine:500:150:0.3:9:grid=8:jitter=2 guided:500:150:0.3:1:guided

Each variant is NAME:N:ADD:DROP[:MODE][:OPT...] -> `primitive -frames ... -n N
-new-shapes-per-frame ADD -drop-rate DROP [-m MODE]` (MODE is primitive's -m:
1 triangle (default), 2 rect, 3 ellipse, 4 circle, 5 rotated rect, 6 bezier,
7 rotated ellipse, 8 polygon, 9 stipple). Each OPT is grid=PX (-grid), jitter=PX
(-jitter), deform=F (-deform, stipple) or guided (-guided-drops). Playback fps is independent of the
generation fps (24): lower it to slow the clip down. Writes OUT_DIR/<name>.mp4,
source.mp4 and compare.mp4 (source + variants in a 2-3 column grid). Needs
bin/primitive (make build) and ffmpeg. No shell: argv-list subprocesses only.
"""

import argparse
import json
import math
import subprocess
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def run(argv: list[str], **kw) -> None:
    subprocess.run(argv, check=True, **kw)


def variant_flags(spec: str) -> tuple[str, str, list[str]]:
    """Parse NAME:N:ADD:DROP[:MODE][:OPT...] into (name, n, extra primitive flags)."""
    name, n, add, drop, *rest = spec.split(":")
    flags = ["-n", n, "-new-shapes-per-frame", add, "-drop-rate", drop]
    if rest and rest[0].isdigit():
        flags += ["-m", rest.pop(0)]
    for opt in rest:
        key, _, val = opt.partition("=")
        if key == "guided" and not val:
            flags.append("-guided-drops")
        elif key in ("grid", "jitter") and val.isdigit():
            flags += [f"-{key}", val]
        elif key == "deform" and val.replace(".", "", 1).isdigit():
            flags += ["-deform", val]
        else:
            sys.exit(f"bad option {opt!r} in variant {spec!r} (use grid=PX, jitter=PX, deform=F or guided)")
    return name, n, flags


def summarize(frames_json: Path) -> dict:
    """Mean RMSE (frames that recorded one) and mean carried fraction (warm frames)
    from a primitive frames.json. Missing keys are skipped, so older runs still work."""
    rows = json.loads(frames_json.read_text())
    scores = [r["score"] for r in rows if r.get("score")]
    warm = [r["carried_fraction"] for r in rows if r.get("carried", 0) > 0]
    return {
        "frames": len(rows),
        "mean_rmse": sum(scores) / len(scores) if scores else None,
        "mean_carried": sum(warm) / len(warm) if warm else None,
    }


def format_summary(name: str, s: dict) -> str:
    rmse = "n/a" if s["mean_rmse"] is None else f"{s['mean_rmse']:.4f}"
    carried = "n/a" if s["mean_carried"] is None else f"{100 * s['mean_carried']:.0f}%"
    return f"{name:<16} frames={s['frames']:<4} mean RMSE={rmse}  mean carried={carried}"


def encode(frames: Path, out: Path, fps: int, ext: str) -> None:
    # pad: primitive's output height can be odd, which libx264 rejects.
    run(["ffmpeg", "-y", "-loglevel", "error", "-framerate", str(fps), "-i", str(frames / f"%04d.{ext}"),
         "-vf", "pad=ceil(iw/2)*2:ceil(ih/2)*2:0:0:white", "-c:v", "libx264", "-pix_fmt", "yuv420p", str(out)])


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("frames", type=Path)
    ap.add_argument("out", type=Path)
    ap.add_argument("variants", nargs="+", help="NAME:N:ADD:DROP[:MODE]")
    ap.add_argument("--fps", type=int, default=8, help="playback fps (default 8; generation was 24)")
    ap.add_argument("--size", type=int, default=832, help="output width passed to primitive -s")
    args = ap.parse_args()

    binary = REPO / "bin" / "primitive"
    if not binary.exists():
        sys.exit(f"{binary} missing -- run `make build`")
    args.out.mkdir(parents=True, exist_ok=True)

    names = []
    for v in args.variants:
        name, _, flags = variant_flags(v)
        names.append(name)
        if not (args.out / name / "frames.json").exists():
            run([str(binary), "-frames", str(args.frames), "-out", str(args.out / name), "-s", str(args.size),
                 *flags, "-v"],
                stderr=open(args.out / f"{name}.log", "w"))
        encode(args.out / name, args.out / f"{name}.mp4", args.fps, "png")
        print(format_summary(name, summarize(args.out / name / "frames.json")))
    encode(args.frames, args.out / "source.mp4", args.fps, "png")

    # source + variants, 2-3 columns, padded to a full grid with the source.
    clips = ["source"] + names
    cols = 1 if len(clips) == 1 else 2 if len(clips) <= 4 else 3
    rows = math.ceil(len(clips) / cols)
    clips += ["source"] * (rows * cols - len(clips))
    layout = "|".join(f"{'+'.join(['w0'] * c) or '0'}_{'+'.join(['h0'] * r) or '0'}"
                      for r in range(rows) for c in range(cols))
    inputs = [a for c in clips for a in ("-i", str(args.out / f"{c}.mp4"))]
    run(["ffmpeg", "-y", "-loglevel", "error", *inputs, "-filter_complex",
         f"xstack=inputs={len(clips)}:layout={layout}", "-c:v", "libx264", "-pix_fmt", "yuv420p",
         str(args.out / "compare.mp4")])
    print(f"wrote {args.out}/compare.mp4 (order: {', '.join(clips)})")
    return 0


if __name__ == "__main__":
    sys.exit(main())
