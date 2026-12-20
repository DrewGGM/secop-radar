"""The log of evaluation runs, eval/results/runs.jsonl (ADR-0007, SM-C3).

Every recorded run is appended; the test split of a dataset admits three runs.
A test run is registered before it measures, so a run that fails halfway still
counts and the next one has to say why it repeats.
"""

import json
import subprocess
from datetime import UTC, datetime
from pathlib import Path

from radar_eval.datasets import SPLITS

RUNS_LOG = Path(__file__).resolve().parents[1] / "results" / "runs.jsonl"
MAX_TEST_RUNS = 3


class RunLimitError(Exception):
    """The test split of the dataset already had its three runs."""


def register(
    dataset: str,
    split: str,
    variants: list[str],
    reason: str,
    *,
    fingerprint: str = "",
) -> None:
    """Appends a run to RUNS_LOG; refuses the fourth test run of dataset.
    fingerprint is the dataset's (datasets.Dataset.fingerprint)."""
    if split not in SPLITS:
        raise ValueError(f"partición desconocida {split!r}")
    if split == "test":
        check_test_run(dataset, reason)
    commit, dirty = revision()
    row = {
        "date": datetime.now(UTC).isoformat(timespec="seconds"),
        "commit": commit,
        "dirty": dirty,
        "dataset": dataset,
        "split": split,
        "variants": variants,
        "reason": reason,
        "dataset_fingerprint": fingerprint,
    }
    RUNS_LOG.parent.mkdir(parents=True, exist_ok=True)
    with RUNS_LOG.open("a", encoding="utf-8", newline="\n") as f:
        f.write(json.dumps(row, ensure_ascii=False) + "\n")


def check_test_run(dataset: str, reason: str) -> None:
    """Raises unless dataset may have one more test run with this reason."""
    if not reason.strip():
        raise ValueError("una ejecución de prueba necesita un motivo")
    if count_test_runs(dataset) >= MAX_TEST_RUNS:
        raise RunLimitError(
            f"{dataset}: la partición de prueba ya tuvo {MAX_TEST_RUNS} ejecuciones"
        )


def count_test_runs(dataset: str) -> int:
    """How many test runs of dataset RUNS_LOG holds."""
    if not RUNS_LOG.is_file():
        return 0
    rows = [json.loads(line) for line in RUNS_LOG.read_text(encoding="utf-8").splitlines() if line]
    return sum(1 for r in rows if r["dataset"] == dataset and r["split"] == "test")


def revision() -> tuple[str, bool]:
    """The commit of the working tree and whether it has uncommitted changes."""
    root = Path(__file__).resolve().parents[2]

    def git(*args: str) -> str:
        # Fixed arguments; git comes from the operator's PATH like every other tool here.
        cmd = ["git", *args]
        out = subprocess.run(cmd, cwd=root, capture_output=True, text=True, check=True)  # noqa: S603
        return out.stdout.strip()

    return git("rev-parse", "HEAD"), git("status", "--porcelain") != ""
