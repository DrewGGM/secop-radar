"""SM-2: the exact reference, the API client and recall@10, against synthetic
dumps and a fake service on localhost. Nothing here reads a real dataset."""

import hashlib
import itertools
import json
import re
import threading
import urllib.parse
from collections.abc import Iterator
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any

import numpy as np
import numpy.typing as npt
import pytest
from hypothesis import given, settings
from hypothesis import strategies as st
from test_datasets import _queries, _write

from radar_eval import client, datasets, exact_knn, recall, runs

REPO = Path(__file__).resolve().parents[2]
Matrix = npt.NDArray[np.float32]


def _tid(i: int) -> str:
    return hashlib.sha256(f"sintetico-{i}".encode()).hexdigest()


def _write_dump(path: Path, ids: list[str], vectors: Matrix, header: bytes = b"radarf16") -> Path:
    with path.open("wb") as f:
        f.write(header)
        for tid, v in zip(ids, vectors, strict=True):
            f.write(bytes.fromhex(tid) + v.astype("<f2").tobytes())
    return path


def _vector(text: str) -> Matrix:
    seed = int.from_bytes(hashlib.sha256(text.encode()).digest()[:8], "little")
    return np.random.default_rng(seed).standard_normal(exact_knn.DIMS).astype(np.float32)


def _brute(ids: list[str], vectors: Matrix, q: Matrix) -> list[tuple[float, str]]:
    v = vectors.astype(np.float16).astype(np.float64)
    norms = np.linalg.norm(v, axis=1)
    q64 = q.astype(np.float64) / np.linalg.norm(q)
    scores = [(float(v[i] @ q64 / norms[i]), ids[i]) for i in range(len(ids)) if norms[i]]
    return sorted(scores, key=lambda p: (-p[0], p[1]))


def test_the_instruction_and_model_are_the_services() -> None:
    go = (REPO / "internal" / "embed" / "embedder.go").read_text(encoding="utf-8")
    m = re.search(r'queryInstruction\s*=\s*("(?:[^"\\]|\\.)*")', go)
    assert m is not None
    assert json.loads(m.group(1)) == exact_knn.QUERY_INSTRUCTION
    assert f'const Model = "{exact_knn.MODEL}"' in go


@pytest.mark.parametrize(
    ("header", "tail", "error"),
    [(b"", b"", "cabecera"), (b"radarf16", b"\0" * 10, "incompleto"), (None, b"", r"v\.f16")],
)
def test_open_dump_refuses_what_is_not_a_dump(
    tmp_path: Path, header: bytes | None, tail: bytes, error: str
) -> None:
    path = tmp_path / "v.f16"
    if header is not None:
        _write_dump(path, [_tid(0)], np.ones((1, 1024), np.float32), header)
        with path.open("ab") as f:
            f.write(tail)
    with pytest.raises(exact_knn.DumpError, match=error):
        exact_knn.open_dump(path)


def test_the_last_record_of_a_repeated_text_counts(tmp_path: Path) -> None:
    first, last = np.zeros((1, 1024), np.float32), np.zeros((1, 1024), np.float32)
    first[0, 0], last[0, 1] = 1, 1
    ids = [_tid(0), _tid(1), _tid(0)]
    other = np.zeros((1, 1024), np.float32)
    other[0, 2] = 1
    dump = exact_knn.open_dump(
        _write_dump(tmp_path / "v.f16", ids, np.vstack([first, other, last]))
    )
    assert len(dump) == 2
    q = np.zeros((1, 1024), np.float32)
    q[0, 1] = 1
    assert exact_knn.exact_neighbors(dump, q, k=1) == [[_tid(0)]]


def test_zero_vectors_never_rank(tmp_path: Path) -> None:
    v = np.eye(3, 1024, dtype=np.float32)
    v[2] = 0
    dump = exact_knn.open_dump(_write_dump(tmp_path / "v.f16", [_tid(i) for i in range(3)], v))
    q = np.ones((1, 1024), np.float32)
    assert exact_knn.exact_neighbors(dump, q, k=5) == [sorted([_tid(0), _tid(1)])]


def test_ties_are_broken_by_text_id_across_blocks(tmp_path: Path) -> None:
    ids = [_tid(i) for i in range(7)]
    dump = exact_knn.open_dump(_write_dump(tmp_path / "v.f16", ids, np.ones((7, 1024), np.float32)))
    q = np.ones((1, 1024), np.float32)
    for block in (1, 2, 3, 100):
        assert exact_knn.exact_neighbors(dump, q, k=3, block=block) == [sorted(ids)[:3]]


@settings(max_examples=25, deadline=None)
@given(n=st.integers(1, 30), k=st.integers(1, 12), block=st.integers(1, 9), seed=st.integers(0))
def test_exact_neighbors_are_the_brute_force_top_k(
    tmp_path_factory: pytest.TempPathFactory, n: int, k: int, block: int, seed: int
) -> None:
    rng = np.random.default_rng(seed)
    ids = [_tid(i) for i in range(n)]
    vectors = rng.standard_normal((n, 1024)).astype(np.float32)
    vectors[rng.random(n) < 0.1] = 0
    path = _write_dump(tmp_path_factory.mktemp("d") / "v.f16", ids, vectors)
    q = rng.standard_normal((2, 1024)).astype(np.float32)
    got = exact_knn.exact_neighbors(exact_knn.open_dump(path), q, k=k, block=block)
    for qi in range(2):
        want = _brute(ids, vectors, q[qi])
        assert len(got[qi]) == min(k, len(want))
        score = {tid: s for s, tid in want}
        kept = [score[t] for t in got[qi]]
        assert all(a >= b - 1e-5 for a, b in itertools.pairwise(kept))
        rest = [s for s, t in want if t not in got[qi]]
        assert not rest or not kept or min(kept) >= max(rest) - 1e-5


@pytest.mark.parametrize(
    ("approx", "exact", "want"),
    [
        (["a", "b"], ["a", "b"], 1.0),
        (["a", "x", "y"], ["a", "b", "c", "d", "e", "f", "g", "h", "i", "j"], 0.1),
        ([], ["a"], 0.0),
        (["b", "a"], ["a", "b"], 1.0),
    ],
)
def test_recall_at_k(approx: list[str], exact: list[str], want: float) -> None:
    assert recall.recall_at_k(approx, exact) == pytest.approx(want)


def test_recall_needs_a_reference() -> None:
    with pytest.raises(ValueError, match="vecinos"):
        recall.recall_at_k(["a"], [])


@pytest.mark.parametrize(
    ("words", "bucket"), [(1, "<=6"), (6, "<=6"), (7, "7-30"), (30, "7-30"), (31, ">30")]
)
def test_length_bucket(words: int, bucket: str) -> None:
    assert recall.length_bucket(words) == bucket


@given(st.lists(st.floats(0, 1), min_size=1, max_size=40))
@settings(deadline=None)
def test_bootstrap_interval_holds_the_mean(values: list[float]) -> None:
    lo, hi = recall.bootstrap_ci(values)
    assert lo - 1e-9 <= float(np.mean(values)) <= hi + 1e-9
    assert recall.bootstrap_ci(values) == (lo, hi)


class FakeService:
    """TEI and GET /v1/contracts over a synthetic corpus. Each text has three
    contracts, so a text fills three results; the cursor stops at
    client.MAX_RESULTS like the service's. dense ranks exactly;
    dense_bin_only swaps the best text for the worst."""

    def __init__(self, ids: list[str], vectors: Matrix) -> None:
        self.ids, self.vectors = ids, vectors
        self.degraded = False
        self.model = exact_knn.MODEL
        self.dims = exact_knn.DIMS
        self.requests = 0

    def ranking(self, q: str, variant: str) -> list[str]:
        order = [t for _, t in _brute(self.ids, self.vectors, _vector(q))]
        if variant == "dense_bin_only":
            order = [order[-1], *order[1:-1], order[0]]
        return order

    def contracts(self, params: dict[str, str]) -> dict[str, Any]:
        self.requests += 1
        rows = [
            {"id": f"{t[:6]}-{c}", "text_id": t, "score": 1.0, "ranks": {params["variant"]: r}}
            for r, t in enumerate(self.ranking(params["q"], params["variant"]), 1)
            for c in range(3)
        ][: client.MAX_RESULTS]
        start = int(params.get("cursor", "0"))
        end = start + int(params["limit"])
        return {
            "results": rows[start:end],
            "variant": params["variant"],
            "degraded": self.degraded,
            "next_cursor": str(end) if end < len(rows) else None,
            "source": {},
        }

    def embeddings(self, body: dict[str, Any]) -> tuple[int, Any]:
        texts = [t.removeprefix(exact_knn.QUERY_INSTRUCTION) for t in body["input"]]
        if any(t == i for t, i in zip(texts, body["input"], strict=True)):
            return 400, {"error": "sin instrucción"}
        data = [
            {"index": i, "embedding": _vector(t)[: self.dims].tolist()} for i, t in enumerate(texts)
        ]
        return 200, {"data": data}


def _handler(svc: FakeService) -> type[BaseHTTPRequestHandler]:
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args: Any) -> None:
            pass

        def _send(self, code: int, body: Any) -> None:
            data = json.dumps(body).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def do_GET(self) -> None:
            url = urllib.parse.urlsplit(self.path)
            params = dict(urllib.parse.parse_qsl(url.query))
            if url.path == "/info":
                self._send(200, {"model_id": svc.model, "model_sha": "0"})
            elif params.get("variant", "").startswith("dense"):
                self._send(200, svc.contracts(params))
            else:
                self._send(400, {"error": {"code": "INVALID_ARGUMENT", "message": "variante"}})

        def do_POST(self) -> None:
            body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            self._send(*svc.embeddings(body))

    return Handler


@pytest.fixture
def corpus(tmp_path: Path) -> tuple[list[str], Matrix, Path]:
    ids = [_tid(i) for i in range(40)]
    vectors = np.vstack([_vector(f"texto {i}") for i in range(40)])
    return ids, vectors, _write_dump(tmp_path / "corpus.f16", ids, vectors)


@pytest.fixture
def service(corpus: tuple[list[str], Matrix, Path]) -> Iterator[tuple[FakeService, str]]:
    svc = FakeService(corpus[0], corpus[1])
    server = ThreadingHTTPServer(("127.0.0.1", 0), _handler(svc))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    yield svc, f"http://127.0.0.1:{server.server_address[1]}"
    server.shutdown()


def test_top_texts_reads_pages_until_k_distinct_texts(service: tuple[FakeService, str]) -> None:
    svc, url = service
    got = client.Api(url).top_texts("una consulta", "dense", 10)
    assert got.text_ids == svc.ranking("una consulta", "dense")[:10]
    assert not got.exhausted
    assert svc.requests == 1
    svc.requests = 0
    got = client.Api(url).top_texts("una consulta", "dense", 40)
    assert got.text_ids == svc.ranking("una consulta", "dense")
    assert not got.exhausted
    assert svc.requests == 2
    got = client.Api(url).top_texts("una consulta", "dense", 41)
    assert got.exhausted
    assert len(got.text_ids) == 40


def test_the_cursor_limit_is_not_a_miss(
    service: tuple[FakeService, str], monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(client, "MAX_RESULTS", 27)
    q = datasets.Query("s1", "sampled", "una consulta")
    ref = recall.Reference([service[0].ids[:10]], set(service[0].ids))
    m = recall.measure(client.Api(service[1]), "dense", [q], ref, 1)
    assert (m.capped, m.exhausted, m.recalls, len(m.latencies_ms)) == (1, 0, [], 1)


def test_a_degraded_or_other_answer_is_refused(service: tuple[FakeService, str]) -> None:
    svc, url = service
    svc.degraded = True
    with pytest.raises(client.ApiError, match="degradada"):
        client.Api(url).top_texts("q", "dense", 10)
    with pytest.raises(client.ApiError, match="400"):
        client.Api(url).top_texts("q", "fts", 10)


def test_a_vector_of_other_dimensions_is_refused(service: tuple[FakeService, str]) -> None:
    service[0].dims = 512
    with pytest.raises(client.ApiError, match="1024"):
        client.Tei(service[1], exact_knn.DIMS).embed(exact_knn.QUERY_INSTRUCTION + "q")


def test_only_http_urls_are_accepted() -> None:
    with pytest.raises(client.ApiError, match="http"):
        client.Api("file:///etc/passwd")


def _dataset(root: Path, short: int) -> None:
    _write(root, _queries(15, short))


@pytest.fixture
def harness(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
    corpus: tuple[list[str], Matrix, Path],
    service: tuple[FakeService, str],
) -> list[str]:
    monkeypatch.setattr(recall, "RESULTS", tmp_path / "results.json")
    monkeypatch.setattr(runs, "RUNS_LOG", tmp_path / "runs.jsonl")
    monkeypatch.setattr(runs, "revision", lambda: ("0" * 40, False))
    monkeypatch.setattr(recall, "CORPUS_SIZES", {"100k": 40})
    url = service[1]
    return ["--root", str(tmp_path / "ds"), "--vectors", str(corpus[2]), "--api", url, "--tei", url]


def _rows(tmp_path: Path) -> list[dict[str, Any]]:
    rows: list[dict[str, Any]] = json.loads((tmp_path / "results.json").read_text())["rows"]
    return rows


def test_a_dev_run_measures_and_records_each_variant(tmp_path: Path, harness: list[str]) -> None:
    _dataset(tmp_path / "ds", short=0)
    args = ["--split", "dev", "--variants", "dense,dense_bin_only", "--record"]
    assert recall.main([*args, *harness, "--min", "0.95"]) == 0
    rows = {r["variant"]: r for r in _rows(tmp_path)}
    assert rows["dense"]["recall_at_10"] == 1.0
    assert rows["dense_bin_only"]["recall_at_10"] == pytest.approx(0.9)
    assert rows["dense"]["queries"] == 3
    assert rows["dense"]["by_length"]["7-30"] == {"queries": 3, "recall_at_10": 1.0}
    assert rows["dense"]["latency_ms"]["samples"] == 9
    assert rows["dense"]["context"]["dataset_complete"] is False
    assert runs.count_test_runs("recall") == 0
    assert len((tmp_path / "runs.jsonl").read_text().splitlines()) == 1


def test_min_fails_when_the_served_variant_falls_short(tmp_path: Path, harness: list[str]) -> None:
    _dataset(tmp_path / "ds", short=0)
    assert recall.main(["--split", "dev", "--variants", "dense_bin_only", *harness]) == 0
    assert (
        recall.main(["--split", "dev", "--variants", "dense_bin_only", "--min", "0.5", *harness])
        == 1
    )


def test_a_test_run_needs_the_complete_dataset(tmp_path: Path, harness: list[str]) -> None:
    _dataset(tmp_path / "ds", short=0)
    args = ["--split", "test", "--record", "--reason", "prueba"]
    assert recall.main([*args, *harness]) == 1
    assert runs.count_test_runs("recall") == 0


def test_test_runs_are_registered_kept_and_limited(tmp_path: Path, harness: list[str]) -> None:
    _dataset(tmp_path / "ds", short=5)
    args = ["--split", "test", "--reason", "prueba", "--repeat", "1", *harness]
    with pytest.raises(SystemExit):
        recall.main(args)
    for _ in range(3):
        assert recall.main([*args, "--record"]) == 0
    assert recall.main([*args, "--record"]) == 1
    assert runs.count_test_runs("recall") == 3
    assert [r["run"] for r in _rows(tmp_path)] == [1, 2, 3]


def test_a_test_run_needs_a_reason_and_a_clean_tree(
    tmp_path: Path, harness: list[str], monkeypatch: pytest.MonkeyPatch
) -> None:
    _dataset(tmp_path / "ds", short=5)
    args = ["--split", "test", "--record", "--repeat", "1", *harness]
    assert recall.main(args) == 1
    monkeypatch.setattr(runs, "revision", lambda: ("0" * 40, True))
    assert recall.main([*args, "--reason", "prueba"]) == 1
    assert runs.count_test_runs("recall") == 0


def test_the_service_must_serve_the_dumps_corpus(
    tmp_path: Path, harness: list[str], monkeypatch: pytest.MonkeyPatch
) -> None:
    _dataset(tmp_path / "ds", short=0)
    monkeypatch.setattr(recall, "CORPUS_SIZES", {"100k": 100_000})
    assert recall.main(["--split", "dev", *harness]) == 1


def test_another_embedding_model_is_refused(
    tmp_path: Path, harness: list[str], service: tuple[FakeService, str]
) -> None:
    _dataset(tmp_path / "ds", short=0)
    service[0].model = "otro-modelo"
    assert recall.main(["--split", "dev", *harness]) == 1


def test_the_full_corpus_is_not_measured_yet(harness: list[str]) -> None:
    with pytest.raises(SystemExit):
        recall.main(["--split", "dev", "--corpus", "full", *harness])
