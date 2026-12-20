"""The exact reference of SM-2 (ADR-0003 point 5, evaluation-plan.md §1.2): the
k nearest texts by cosine over the full 1,024-dimension vectors that
`radar embed --dump-full` writes, computed block by block on the CPU.

This is the only measurement that does not go through the service API
(ADR-0007 point 4): the service keeps no full vectors. The query vectors come
from the same embedding server, one query per call and with the instruction
the service applies to queries (internal/embed/embedder.go), so both sides
rank the same vector.
"""

from collections.abc import Sequence
from dataclasses import dataclass
from pathlib import Path

import numpy as np
import numpy.typing as npt

from radar_eval.client import Tei

# The embedding model of ADR-0003, as the embedding server names it.
MODEL = "Qwen/Qwen3-Embedding-0.6B"
HEADER = b"radarf16"
ID_BYTES = 32
DIMS = 1024
RECORD = np.dtype([("id", "u1", (ID_BYTES,)), ("v", "<f2", (DIMS,))])
# queryInstruction of internal/embed/embedder.go; a test keeps them equal.
QUERY_INSTRUCTION = (
    "Instruct: Given a web search query, retrieve relevant passages that answer the query\nQuery:"
)

Matrix = npt.NDArray[np.float32]


class DumpError(Exception):
    """A file that is not a full-vector dump."""


@dataclass(frozen=True)
class VectorDump:
    """The records of a dump. A resumed `radar embed` may repeat a text; only
    its last record counts, so rows lists the record kept for each text, in
    text_id order: a lower row is a lower text_id. ids[i] is the text_id of
    rows[i] in hexadecimal."""

    records: npt.NDArray[np.void]
    rows: npt.NDArray[np.intp]
    ids: list[str]

    def __len__(self) -> int:
        return len(self.rows)

    def vectors(self, start: int, stop: int) -> Matrix:
        return self.records["v"][self.rows[start:stop]].astype(np.float32)


def open_dump(path: Path) -> VectorDump:
    try:
        with path.open("rb") as f:
            head = f.read(len(HEADER))
        body = path.stat().st_size - len(HEADER)
    except OSError as e:
        raise DumpError(f"{path}: {e}") from e
    if head != HEADER:
        raise DumpError(f"{path}: no empieza con la cabecera {HEADER.decode()}")
    if body % RECORD.itemsize:
        raise DumpError(f"{path}: termina en un registro incompleto")
    if body == 0:
        raise DumpError(f"{path}: no tiene registros")
    records = np.memmap(path, dtype=RECORD, mode="r", offset=len(HEADER))
    keys = np.ascontiguousarray(records["id"]).view(f"V{ID_BYTES}").ravel()
    # np.unique sorts the keys bytewise, which is hex order, and keeps the
    # first occurrence: over the reversed keys, the last record of each text.
    _, first_from_end = np.unique(keys[::-1], return_index=True)
    rows = (len(keys) - 1 - first_from_end).astype(np.intp)
    ids = [bytes(r).hex() for r in records["id"][rows]]
    return VectorDump(records, rows, ids)


def embed_queries(tei: Tei, texts: Sequence[str]) -> Matrix:
    """The query vectors of texts, with the service's query instruction."""
    return np.asarray([tei.embed(QUERY_INSTRUCTION + t) for t in texts], dtype=np.float32)


def exact_neighbors(
    dump: VectorDump, queries: Matrix, k: int = 10, block: int = 1 << 16
) -> list[list[str]]:
    """The k texts of dump closest to each query by cosine, best first, ties
    by text_id as the service orders them. A zero vector never ranks."""
    q = queries / _norms(queries)[:, None]
    if not np.isfinite(q).all():
        raise ValueError("una consulta tiene un vector nulo")
    best_score = np.empty((len(q), 0), dtype=np.float32)
    best_row = np.empty((len(q), 0), dtype=np.intp)
    for start in range(0, len(dump), block):
        v = dump.vectors(start, start + block)
        norms = _norms(v)
        with np.errstate(divide="ignore", invalid="ignore"):
            scores = (q @ v.T) / norms
        scores[:, norms == 0] = -np.inf
        rows = np.broadcast_to(np.arange(start, start + len(v)), scores.shape)
        best_score, best_row = _top(np.hstack([best_score, scores]), np.hstack([best_row, rows]), k)
    return [_ranked(dump.ids, s, r) for s, r in zip(best_score, best_row, strict=True)]


def _norms(m: Matrix) -> Matrix:
    norms: Matrix = np.linalg.norm(m, axis=1)
    return norms


def _top(scores: Matrix, rows: npt.NDArray[np.intp], k: int) -> tuple[Matrix, npt.NDArray[np.intp]]:
    """The k best columns of each row; among equal scores, the lowest row,
    which is the lowest text_id."""
    if scores.shape[1] <= k:
        return scores, rows
    order = np.lexsort((rows, -scores), axis=1)[:, :k]
    return np.take_along_axis(scores, order, 1), np.take_along_axis(rows, order, 1)


def _ranked(ids: list[str], scores: Matrix, rows: npt.NDArray[np.intp]) -> list[str]:
    kept = [(float(s), ids[int(r)]) for s, r in zip(scores, rows, strict=True) if np.isfinite(s)]
    kept.sort(key=lambda p: (-p[0], p[1]))
    return [tid for _, tid in kept]
