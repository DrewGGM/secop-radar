"""The run log and the limit of three test runs per dataset (SM-C3)."""

import json
from pathlib import Path

import pytest

from radar_eval import runs


@pytest.fixture(autouse=True)
def _log(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(runs, "RUNS_LOG", tmp_path / "runs.jsonl")


def test_the_fourth_test_run_of_a_dataset_is_refused() -> None:
    for n in range(1, 4):
        runs.register("recall", "test", ["dense"], f"ejecución {n}")
    with pytest.raises(runs.RunLimitError, match="recall"):
        runs.register("recall", "test", ["dense"], "una cuarta")
    assert len(runs.RUNS_LOG.read_text(encoding="utf-8").splitlines()) == 3


def test_dev_runs_and_other_datasets_do_not_count() -> None:
    for _ in range(3):
        runs.register("recall", "test", ["dense"], "prueba")
    for _ in range(5):
        runs.register("recall", "dev", ["dense"], "")
    runs.register("match", "test", ["fts"], "otra")
    assert runs.count_test_runs("recall") == 3
    assert runs.count_test_runs("match") == 1


def test_a_run_records_what_and_why() -> None:
    runs.register("recall", "dev", ["dense", "dense_bin_only"], "barrido", fingerprint="abc")
    row = json.loads(runs.RUNS_LOG.read_text(encoding="utf-8"))
    assert row["dataset"] == "recall"
    assert row["split"] == "dev"
    assert row["variants"] == ["dense", "dense_bin_only"]
    assert row["reason"] == "barrido"
    assert row["dataset_fingerprint"] == "abc"
    assert {"date", "commit", "dirty"} <= row.keys()


def test_a_test_run_needs_a_reason() -> None:
    with pytest.raises(ValueError, match="motivo"):
        runs.register("recall", "test", ["dense"], " ")


def test_an_unknown_split_is_refused() -> None:
    with pytest.raises(ValueError, match="partición"):
        runs.register("recall", "train", ["dense"], "x")
