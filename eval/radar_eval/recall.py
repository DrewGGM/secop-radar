"""SM-2: recall@10 of the dense variants against the exact search (evaluation-plan.md §1.2).

    python -m radar_eval.recall --dataset recall --split dev --corpus 100k [--record] [--min 0.95]

The service must be up with the corpus of the vector dump (RADAR_EVAL_VECTORS,
written by `radar embed --dump-full`) and the embedding server that vectorized
it (RADAR_TEI_URL). The dump exists only in the lab, so every run is a lab
run. A test run needs the complete dataset, a reason and a clean working tree,
and is registered right before it measures.
"""

import argparse
import contextlib
import ctypes
import json
import os
import platform
import subprocess
import sys
from collections.abc import Sequence
from dataclasses import dataclass
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

import numpy as np

from radar_eval import datasets, exact_knn, runs
from radar_eval.client import Api, ApiError, Tei

K = 10
RESULTS = Path(__file__).resolve().parents[1] / "results" / "results.json"
# The full corpus (T-027) needs a dump of contract texts only: radar embed
# also dumps the texts of tenders, which the contract search never returns.
CORPUS_SIZES = {"100k": 100_000}
DEFAULT_VARIANTS = {"dev": ["dense", "dense_bin_only", "dense_half_hnsw"], "test": ["dense"]}
# The served variant, which --min applies to.
SERVED = "dense"
WARMUP_REQUESTS = 10
BOOTSTRAP_RESAMPLES = 10_000
BOOTSTRAP_SEED = 20261220
LENGTH_BUCKETS = (("<=6", 0, 6), ("7-30", 7, 30), (">30", 31, sys.maxsize))


def recall_at_k(approx: Sequence[str], exact: Sequence[str], k: int = K) -> float:
    """|approx ∩ exact| over the first k of each, divided by k, or by the
    size of the reference when the corpus has fewer than k texts."""
    want = min(k, len(exact))
    if want == 0:
        raise ValueError("la referencia exacta no tiene vecinos")
    return len(set(approx[:k]) & set(exact[:k])) / want


def length_bucket(words: int) -> str:
    return next(name for name, lo, hi in LENGTH_BUCKETS if lo <= words <= hi)


def bootstrap_ci(values: Sequence[float], seed: int = BOOTSTRAP_SEED) -> tuple[float, float]:
    """The 95 % interval of the mean, from resampling the queries (§2)."""
    x = np.asarray(values, dtype=np.float64)
    rng = np.random.default_rng(seed)
    means = x[rng.integers(0, len(x), size=(BOOTSTRAP_RESAMPLES, len(x)))].mean(axis=1)
    lo, hi = np.percentile(means, [2.5, 97.5])
    return float(lo), float(hi)


def percentiles(samples: Sequence[float]) -> dict[str, float]:
    p50, p95, p99 = np.percentile(np.asarray(samples), [50, 95, 99])
    return {"p50": round(float(p50), 1), "p95": round(float(p95), 1), "p99": round(float(p99), 1)}


@dataclass(frozen=True)
class Measured:
    """One variant over one split: the recall and length of each scored
    query, and a latency per repetition of every query."""

    variant: str
    recalls: list[float]
    words: list[int]
    latencies_ms: list[float]
    exhausted: int
    capped: int

    @property
    def recall(self) -> float:
        return float(np.mean(self.recalls))


def summarize(m: Measured) -> dict[str, Any]:
    lo, hi = bootstrap_ci(m.recalls)
    by_length: dict[str, Any] = {}
    for name, _, _ in LENGTH_BUCKETS:
        rs = [r for r, w in zip(m.recalls, m.words, strict=True) if length_bucket(w) == name]
        by_length[name] = {"queries": len(rs), "recall_at_10": _mean(rs)}
    return {
        "variant": m.variant,
        "queries": len(m.recalls),
        "recall_at_10": _mean(m.recalls),
        "ci95": [round(lo, 4), round(hi, 4)],
        "by_length": by_length,
        "exhausted": m.exhausted,
        "capped": m.capped,
        "latency_ms": {**percentiles(m.latencies_ms), "samples": len(m.latencies_ms)},
    }


def _mean(xs: Sequence[float]) -> float | None:
    return round(float(np.mean(xs)), 4) if xs else None


@dataclass(frozen=True)
class Reference:
    """The exact neighbors of each query and the text_id of the corpus."""

    exact: list[list[str]]
    corpus_ids: set[str]


def measure(
    api: Api, variant: str, queries: Sequence[datasets.Query], ref: Reference, repeat: int
) -> Measured:
    """Searches every query repeat times; the first answer is the one scored,
    and every first page is a latency sample. A query whose results run out
    before 10 texts scores the texts it got; one whose texts fill the cursor
    first is left out and counted in capped, since its missing texts are not
    misses of the search."""
    recalls: list[float] = []
    words: list[int] = []
    latencies: list[float] = []
    exhausted = capped = 0
    for q, exact in zip(queries, ref.exact, strict=True):
        answers = [api.top_texts(q.text, variant, K) for _ in range(repeat)]
        latencies += [a.first_page_ms for a in answers]
        first = answers[0]
        if unknown := set(first.text_ids) - ref.corpus_ids:
            raise ApiError(
                f"{q.id}: el servicio devolvió {len(unknown)} textos fuera del archivo de vectores"
            )
        if first.capped:
            capped += 1
            continue
        if first.exhausted:
            exhausted += 1
        recalls.append(recall_at_k(first.text_ids, exact))
        words.append(q.words)
    return Measured(variant, recalls, words, latencies, exhausted, capped)


def machine() -> dict[str, Any]:
    """The measurement context of §5: CPU, GPU and memory."""
    gpu = None
    with contextlib.suppress(OSError, subprocess.SubprocessError):
        query = ["nvidia-smi", "--query-gpu=name,memory.total", "--format=csv,noheader"]
        out = subprocess.run(query, capture_output=True, text=True, timeout=10, check=True)  # noqa: S603
        gpu = out.stdout.strip() or None
    return {
        "os": platform.platform(terse=True),
        "cpu": platform.processor() or platform.machine(),
        "cpus": os.cpu_count(),
        "memory_gib": round(_memory_bytes() / 2**30, 1),
        "gpu": gpu,
    }


def _memory_bytes() -> int:
    if sys.platform == "win32":

        class Status(ctypes.Structure):
            _fields_ = (
                ("length", ctypes.c_ulong),
                ("load", ctypes.c_ulong),
                ("total", ctypes.c_ulonglong),
                ("rest", ctypes.c_ulonglong * 6),
            )

        s = Status(length=ctypes.sizeof(Status))
        ctypes.windll.kernel32.GlobalMemoryStatusEx(ctypes.byref(s))
        return int(s.total)
    return os.sysconf("SC_PAGE_SIZE") * os.sysconf("SC_PHYS_PAGES")


def record(rows: list[dict[str, Any]], path: Path | None = None) -> None:
    """Writes rows into results.json (path, RESULTS by default). A dev row
    replaces the one of the same dataset, variant and corpus; a test row is
    kept next to the earlier runs, told apart by its run number."""
    path = path or RESULTS
    data = json.loads(path.read_text(encoding="utf-8")) if path.is_file() else {"rows": []}
    key = ("dataset", "split", "variant", "corpus", "run")
    new = {tuple(r.get(k) for k in key) for r in rows}
    data["rows"] = [r for r in data["rows"] if tuple(r.get(k) for k in key) not in new] + rows
    path.parent.mkdir(parents=True, exist_ok=True)
    text = json.dumps(data, ensure_ascii=False, indent=2) + "\n"
    path.write_text(text, encoding="utf-8", newline="\n")


def _args(argv: list[str] | None) -> argparse.Namespace:
    p = argparse.ArgumentParser(prog="python -m radar_eval.recall")
    p.add_argument("--dataset", default="recall")
    p.add_argument("--split", choices=datasets.SPLITS, required=True)
    p.add_argument("--corpus", choices=CORPUS_SIZES, default="100k")
    p.add_argument("--variants", help="separadas por comas; por omisión, las de la partición")
    p.add_argument("--record", action="store_true", help="escribe results.json y runs.jsonl")
    p.add_argument("--min", type=float, help=f"falla si el recall@10 de {SERVED} queda debajo")
    p.add_argument("--reason", default="", help="motivo de la ejecución (obligatorio en test)")
    p.add_argument("--repeat", type=int, default=3)
    p.add_argument("--vectors", type=Path, default=os.environ.get("RADAR_EVAL_VECTORS"))
    p.add_argument("--api", default=os.environ.get("RADAR_EVAL_API_URL", "http://localhost:8080"))
    p.add_argument("--tei", default=os.environ.get("RADAR_TEI_URL", "http://localhost:8081"))
    p.add_argument("--root", type=Path, default=datasets.DATASETS_DIR, help=argparse.SUPPRESS)
    args = p.parse_args(argv)
    if args.repeat < 1:
        p.error("--repeat debe ser al menos 1")
    if args.vectors is None:
        p.error("falta el archivo de vectores: --vectors o RADAR_EVAL_VECTORS")
    if args.split == "test" and not args.record:
        p.error("una ejecución de prueba siempre se registra: falta --record")
    return args


def _dataset(args: argparse.Namespace) -> datasets.Dataset:
    """The dataset, checked; for a test run, also everything that would make
    the run unrepeatable or unrecorded, before any work is done."""
    ds = datasets.load(args.dataset, args.root)
    test = args.split == "test"
    if found := datasets.problems(ds, require_complete=test):
        raise datasets.DatasetError("; ".join(found))
    if not ds.splits[args.split]:
        raise datasets.DatasetError(f"la partición {args.split} está vacía")
    if test:
        runs.check_test_run(ds.name, args.reason)
        if runs.revision()[1]:
            raise ValueError("una ejecución de prueba necesita el árbol sin cambios")
    return ds


def _reference(args: argparse.Namespace, queries: Sequence[datasets.Query], tei: Tei) -> Reference:
    dump = exact_knn.open_dump(args.vectors)
    size = CORPUS_SIZES[args.corpus]
    if len(dump) != size:
        raise exact_knn.DumpError(
            f"el corpus {args.corpus} tiene {size} textos y el archivo {len(dump)}"
        )
    vectors = exact_knn.embed_queries(tei, [q.text for q in queries])
    return Reference(exact_knn.exact_neighbors(dump, vectors, K), set(dump.ids))


def _context(ds: datasets.Dataset, tei: Tei) -> dict[str, Any]:
    info = tei.info()
    if info.get("model_id") != exact_knn.MODEL:
        raise ApiError(
            f"el servidor de embeddings sirve {info.get('model_id')!r}, no {exact_knn.MODEL}"
        )
    commit, dirty = runs.revision()
    return {
        "commit": commit,
        "dirty": dirty,
        "snapshot": ds.snapshot,
        "dataset_version": ds.meta.get("version"),
        "dataset_fingerprint": ds.fingerprint(),
        "dataset_complete": ds.is_complete(),
        "embedding_model": f"{info['model_id']}@{info.get('model_sha')}",
        "deployment": "lab",
        "database": "PostgreSQL de compose, en la misma máquina",
        "machine": machine(),
    }


def run(args: argparse.Namespace) -> list[tuple[Measured, dict[str, Any]]]:
    """Checks everything a run needs, registers a test run, then measures."""
    ds = _dataset(args)
    variants = args.variants.split(",") if args.variants else DEFAULT_VARIANTS[args.split]
    queries = ds.split(args.split)
    tei = Tei(args.tei, exact_knn.DIMS)
    context = _context(ds, tei)
    ref = _reference(args, queries, tei)
    api = Api(args.api)
    for q in queries[:WARMUP_REQUESTS]:
        api.top_texts(q.text, variants[0], K)
    base = {"dataset": ds.name, "split": args.split, "corpus": args.corpus}
    base["date"] = datetime.now(UTC).isoformat(timespec="seconds")
    if args.split == "test":
        runs.register(ds.name, "test", variants, args.reason, fingerprint=ds.fingerprint())
        base["run"] = runs.count_test_runs(ds.name)
    out = []
    for v in variants:
        m = measure(api, v, queries, ref, args.repeat)
        row = {**base, **summarize(m), "context": context}
        print(
            f"{v}: recall@10 {row['recall_at_10']} {row['ci95']}, p95 {row['latency_ms']['p95']} ms"
        )
        out.append((m, row))
    if args.record:
        record([row for _, row in out])
        if args.split == "dev":
            runs.register(ds.name, "dev", variants, args.reason, fingerprint=ds.fingerprint())
    return out


def main(argv: list[str] | None = None) -> int:
    args = _args(argv)
    try:
        measured = run(args)
    except (
        datasets.DatasetError,
        exact_knn.DumpError,
        ApiError,
        runs.RunLimitError,
        ValueError,
    ) as e:
        print(e, file=sys.stderr)
        return 1
    served = next((m for m, _ in measured if m.variant == SERVED), None)
    if args.min is not None and (served is None or served.recall < args.min):
        print(f"{SERVED}: recall@10 por debajo de {args.min}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
