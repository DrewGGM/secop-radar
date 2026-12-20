"""Evaluation datasets: their layout, their validation and the seeded split (FR-25).

A dataset lives in eval/datasets/<name>/ with protocol.md, dataset.json and
queries.jsonl. dataset.json declares the snapshot it is measured against, the
seed, how many queries each source must have, the split sizes and the splits.

    python -m radar_eval.datasets check <name> [--require-complete]
    python -m radar_eval.datasets split <name>
"""

import argparse
import hashlib
import json
import re
import sys
import unicodedata
from dataclasses import dataclass
from pathlib import Path
from typing import Any

DATASETS_DIR = Path(__file__).resolve().parents[1] / "datasets"
SPLITS = ("dev", "test")
# The API refuses a query of more characters (maxQueryLength in internal/httpapi).
MAX_QUERY_CHARS = 500
_HEX_ID = re.compile(r"[0-9a-f]{64}")
_NAME = re.compile(r"[a-z0-9_-]+")


class DatasetError(Exception):
    """A dataset that cannot be read: a missing file or a missing declaration."""


@dataclass(frozen=True)
class Source:
    quota: int
    min_words: int | None = None
    max_words: int | None = None


@dataclass(frozen=True)
class Query:
    id: str
    source: str
    text: str
    source_text_id: str | None = None

    @property
    def words(self) -> int:
        return len(self.text.split(" ")) if self.text else 0


@dataclass(frozen=True)
class Dataset:
    name: str
    path: Path
    meta: dict[str, Any]
    snapshot: str
    seed: str
    sources: dict[str, Source]
    split_sizes: dict[str, int]
    splits: dict[str, list[str]]
    queries: list[Query]

    def split(self, name: str) -> list[Query]:
        """The queries of split name, in the order dataset.json lists them."""
        by_id = {q.id: q for q in self.queries}
        return [by_id[i] for i in self.splits[name]]

    def fingerprint(self) -> str:
        """The SHA-256 of dataset.json and queries.jsonl, which ties every run
        to the queries it measured."""
        h = hashlib.sha256()
        for f in ("dataset.json", "queries.jsonl"):
            path = self.path / f
            h.update(path.read_bytes() if path.is_file() else b"")
        return h.hexdigest()

    def is_complete(self) -> bool:
        counts = self._counts()
        return all(counts.get(name, 0) == s.quota for name, s in self.sources.items())

    def _counts(self) -> dict[str, int]:
        counts: dict[str, int] = {}
        for q in self.queries:
            counts[q.source] = counts.get(q.source, 0) + 1
        return counts


def load(name: str, root: Path = DATASETS_DIR) -> Dataset:
    """Reads dataset name; a missing protocol, snapshot or split is an error.
    The name is the directory's, written plainly, so that `recall/` or
    `RECALL` cannot count as another dataset in the run log."""
    if not _NAME.fullmatch(name):
        raise DatasetError(f"{name!r}: el nombre de un conjunto es [a-z0-9_-]+")
    path = root / name
    protocol = path / "protocol.md"
    if not protocol.is_file() or not protocol.read_text(encoding="utf-8").strip():
        raise DatasetError(f"{name}: falta protocol.md")
    meta = _read_meta(name, path / "dataset.json")
    try:
        sources = {k: Source(**v) for k, v in meta.get("sources", {}).items()}
    except TypeError as e:
        raise DatasetError(f"{name}: fuente ilegible en dataset.json: {e}") from e
    return Dataset(
        name=name,
        path=path,
        meta=meta,
        snapshot=meta["snapshot"],
        seed=meta["seed"],
        sources=sources,
        split_sizes={s: int(meta.get("split_sizes", {}).get(s, 0)) for s in SPLITS},
        splits={s: list(meta["splits"][s]) for s in SPLITS},
        queries=_read_queries(path / "queries.jsonl"),
    )


def _read_meta(name: str, path: Path) -> dict[str, Any]:
    try:
        meta: dict[str, Any] = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError) as e:
        raise DatasetError(f"{name}: dataset.json ilegible: {e}") from e
    if meta.get("name") != name:
        raise DatasetError(f"{name}: dataset.json se llama {meta.get('name')!r}")
    for field in ("snapshot", "seed"):
        if not isinstance(meta.get(field), str) or not meta[field]:
            raise DatasetError(f"{name}: dataset.json no declara {field}")
    splits = meta.get("splits")
    if not isinstance(splits, dict):
        raise DatasetError(f"{name}: dataset.json no declara splits")
    for split in SPLITS:
        if not isinstance(splits.get(split), list):
            raise DatasetError(f"{name}: dataset.json no declara la partición {split}")
    return meta


def _read_queries(path: Path) -> list[Query]:
    if not path.is_file():
        return []
    out = []
    for n, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        if not line.strip():
            continue
        try:
            out.append(Query(**json.loads(line)))
        except (ValueError, TypeError) as e:
            raise DatasetError(f"{path.name}:{n}: consulta ilegible: {e}") from e
    return out


def is_normalized(text: str) -> bool:
    """Whether text is a fixed point of search.NormalizeText in the service:
    no whitespace or control character but single inner spaces, lowercase, and
    no punctuation or symbol repeated right after itself."""
    if text != text.strip(" "):
        return False
    prev = ""
    for c in text:
        if c != " " and (c.isspace() or unicodedata.category(c) in ("Cc", "Zl", "Zp")):
            return False
        if c.lower() != c or (c == " " and prev == " "):
            return False
        if c == prev and unicodedata.category(c)[0] in "PS":
            return False
        prev = c
    return True


def problems(ds: Dataset, *, require_complete: bool = False) -> list[str]:
    """Every rule the dataset breaks; an empty list means it can be measured."""
    out = _query_problems(ds) + _split_problems(ds)
    if require_complete:
        counts = ds._counts()
        for name, s in ds.sources.items():
            if counts.get(name, 0) != s.quota:
                out.append(f"fuente {name}: {counts.get(name, 0)} de {s.quota} consultas")
        for split, size in ds.split_sizes.items():
            if len(ds.splits[split]) != size:
                out.append(f"partición {split}: {len(ds.splits[split])} de {size} consultas")
    return out


def _query_problems(ds: Dataset) -> list[str]:
    out = []
    seen: set[str] = set()
    for q in ds.queries:
        if q.id in seen:
            out.append(f"{q.id}: identificador repetido")
        seen.add(q.id)
        out += [f"{q.id}: {p}" for p in _text_problems(ds, q)]
    for name, count in ds._counts().items():
        if name in ds.sources and count > ds.sources[name].quota:
            out.append(
                f"fuente {name}: {count} consultas superan la cuota de {ds.sources[name].quota}"
            )
    return out


def _text_problems(ds: Dataset, q: Query) -> list[str]:
    source = ds.sources.get(q.source)
    if source is None:
        return [f"fuente desconocida {q.source!r}"]
    out = []
    if not q.text:
        out.append("texto vacío")
    if len(q.text) > MAX_QUERY_CHARS:
        out.append(f"más de {MAX_QUERY_CHARS} caracteres")
    if not is_normalized(q.text):
        out.append("texto no normalizado (minúsculas, espacios simples)")
    lo, hi = source.min_words or 0, source.max_words or sys.maxsize
    if not lo <= q.words <= hi:
        out.append(f"{q.words} palabras, fuera de {lo} a {hi}")
    if q.source_text_id is not None and not _HEX_ID.fullmatch(q.source_text_id):
        out.append("source_text_id no es un text_id en hexadecimal")
    return out


def _split_problems(ds: Dataset) -> list[str]:
    out = []
    total = sum(ds.split_sizes.values())
    for name, s in ds.sources.items():
        if total == 0 or s.quota * ds.split_sizes["dev"] % total:
            out.append(f"fuente {name}: su cuota no se parte en la proporción de split_sizes")
    known = {q.id for q in ds.queries}
    dev, test = set(ds.splits["dev"]), set(ds.splits["test"])
    out += [f"{i}: está en dev y en test" for i in sorted(dev & test)]
    for split in SPLITS:
        out += [
            f"{i}: en {split} pero no en queries.jsonl" for i in ds.splits[split] if i not in known
        ]
    if not out and assign_splits(ds) != ds.splits:
        out.append("las particiones no son las que da la semilla: ejecutar `datasets split`")
    return out


def assign_splits(ds: Dataset) -> dict[str, list[str]]:
    """The seeded split. Each source is split only once it has all its
    queries, so writing the queries of one source never moves another's."""
    total = sum(ds.split_sizes.values())
    out: dict[str, list[str]] = {s: [] for s in SPLITS}
    for name, source in ds.sources.items():
        ids = [q.id for q in ds.queries if q.source == name]
        if len(ids) != source.quota or total == 0:
            continue
        ids.sort(key=lambda i: hashlib.sha256(f"{ds.seed}:{i}".encode()).hexdigest())
        n_dev = source.quota * ds.split_sizes["dev"] // total
        out["dev"] += ids[:n_dev]
        out["test"] += ids[n_dev:]
    return out


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="python -m radar_eval.datasets")
    parser.add_argument("command", choices=["check", "split"])
    parser.add_argument("dataset")
    parser.add_argument("--require-complete", action="store_true")
    parser.add_argument("--root", type=Path, default=DATASETS_DIR, help=argparse.SUPPRESS)
    args = parser.parse_args(argv)
    try:
        ds = load(args.dataset, args.root)
    except DatasetError as e:
        print(e, file=sys.stderr)
        return 1
    if args.command == "split":
        ds.meta["splits"] = assign_splits(ds)
        text = json.dumps(ds.meta, ensure_ascii=False, indent=2) + "\n"
        (ds.path / "dataset.json").write_text(text, encoding="utf-8", newline="\n")
        ds = load(args.dataset, args.root)
    found = problems(ds, require_complete=args.require_complete)
    for p in found:
        print(f"{ds.name}: {p}", file=sys.stderr)
    if found:
        return 1
    sizes = ", ".join(f"{s} {len(ds.splits[s])}" for s in SPLITS)
    state = "completo" if ds.is_complete() else "incompleto"
    print(f"{ds.name}: {len(ds.queries)} consultas ({sizes}), {state}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
