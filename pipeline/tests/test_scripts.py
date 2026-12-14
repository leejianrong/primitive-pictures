"""Pure helpers in scripts/ (sweep.py variant parsing, synth_frames.py argv).
No ffmpeg or primitive binary is run."""

import importlib.util
from pathlib import Path

import pytest

SCRIPTS = Path(__file__).resolve().parents[2] / "scripts"


def _load(name):
    spec = importlib.util.spec_from_file_location(name, SCRIPTS / f"{name}.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


sweep = _load("sweep")
synth = _load("synth_frames")


def test_variant_flags_plain_variant():
    name, n, flags = sweep.variant_flags("dyn:500:150:0.3")
    assert (name, n) == ("dyn", "500")
    assert flags == ["-n", "500", "-new-shapes-per-frame", "150", "-drop-rate", "0.3"]


def test_variant_flags_mode_and_options_in_any_order_after_mode():
    _, _, flags = sweep.variant_flags("s:500:150:0.3:9:grid=8:jitter=2:deform=0.4:guided")
    assert flags[6:] == ["-m", "9", "-grid", "8", "-jitter", "2", "-deform", "0.4", "-guided-drops"]


def test_variant_flags_options_without_a_mode():
    _, _, flags = sweep.variant_flags("g:10:3:0.3:guided")
    assert "-m" not in flags and flags[-1] == "-guided-drops"


@pytest.mark.parametrize("spec", ["x:1:1:0.3:grid=abc", "x:1:1:0.3:nope", "x:1:1:0.3:guided=1"])
def test_variant_flags_rejects_bad_options(spec):
    with pytest.raises(SystemExit):
        sweep.variant_flags(spec)


def test_synth_argv_writes_numbered_pngs_and_the_requested_frame_count():
    argv = synth.build_argv(Path("/out"), 12, 416, 240, 24)
    assert argv[0] == "ffmpeg"
    assert argv[argv.index("-frames:v") + 1] == "12"
    assert argv[-1] == "/out/%04d.png"
    assert "gradients=s=416x240:r=24" in " ".join(argv)


def test_summarize_means_rmse_and_warm_carried_fraction(tmp_path):
    f = tmp_path / "frames.json"
    f.write_text(
        '[{"index":0,"score":0.10,"carried":0,"carried_fraction":0},'
        '{"index":1,"score":0.20,"carried":5,"carried_fraction":0.7},'
        '{"index":2,"score":0.30,"carried":5,"carried_fraction":0.5}]'
    )
    s = sweep.summarize(f)
    assert s["frames"] == 3
    assert s["mean_rmse"] == pytest.approx(0.2)
    assert s["mean_carried"] == pytest.approx(0.6)
    assert "mean RMSE=0.2000" in sweep.format_summary("v", s)


def test_summarize_handles_runs_without_scores(tmp_path):
    f = tmp_path / "frames.json"
    f.write_text('[{"index":0,"carried":0}]')
    s = sweep.summarize(f)
    assert s["mean_rmse"] is None and s["mean_carried"] is None
    assert "n/a" in sweep.format_summary("old", s)
