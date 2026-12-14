#!/usr/bin/env python3
"""Make a small synthetic frame directory (a bright box crossing a gradient) so
scripts/sweep.py and `primitive -frames` can be tried with no RunPod clips.

    scripts/synth_frames.py OUT_DIR [--frames 48] [--size 416x240] [--fps 24]

Writes OUT_DIR/0001.png ... (the %04d.png layout sweep.py reads). The box
moves, so carried shapes go stale: the case guided drops are meant for. Needs
ffmpeg. No shell: argv-list subprocess only.
"""

import argparse
import subprocess
import sys
from pathlib import Path


def build_argv(out: Path, frames: int, width: int, height: int, fps: int) -> list[str]:
    box = max(height // 4, 8)
    # Box centre sweeps left to right over the whole clip, bouncing in y.
    x = f"(W-w)*n/{max(frames - 1, 1)}"
    y = f"(H-h)/2+(H-h)/3*sin(n/6)"
    graph = f"[0:v][1:v]overlay=x='{x}':y='{y}':eval=frame:shortest=1"
    return [
        "ffmpeg", "-y", "-loglevel", "error",
        "-f", "lavfi", "-i", f"gradients=s={width}x{height}:r={fps}:c0=navy:c1=teal:speed=0.00001",
        "-f", "lavfi", "-i", f"color=c=orange:s={box}x{box}:r={fps}",
        "-filter_complex", graph, "-frames:v", str(frames), "-start_number", "1", str(out / "%04d.png"),
    ]  # fmt: skip


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("out", type=Path)
    ap.add_argument("--frames", type=int, default=48)
    ap.add_argument("--size", default="416x240", help="WxH (default 416x240)")
    ap.add_argument("--fps", type=int, default=24)
    args = ap.parse_args()
    try:
        width, height = (int(v) for v in args.size.lower().split("x"))
    except ValueError:
        sys.exit(f"--size must look like 416x240, got {args.size!r}")
    if args.frames < 2 or width < 16 or height < 16:
        sys.exit("need --frames >= 2 and a size of at least 16x16")
    args.out.mkdir(parents=True, exist_ok=True)
    subprocess.run(build_argv(args.out, args.frames, width, height, args.fps), check=True)
    print(f"wrote {args.frames} frames to {args.out}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
