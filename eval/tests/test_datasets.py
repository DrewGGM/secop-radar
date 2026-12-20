"""Validation of evaluation datasets (FR-25), on synthetic datasets in tmp_path."""

import json
from pathlib import Path
from typing import Any

import pytest
from hypothesis import given
from hypothesis import strategies as st

from radar_eval import datasets

# The synthetic queries below are made up for these tests: they never enter a
# real dataset under eval/datasets.
SYNTHETIC = "sintetico"


def _queries(sampled: int, short: int) -> list[dict[str, Any]]:
    qs: list[dict[str, Any]] = [
        {
            "id": f"s{i:03d}",
            "source": "sampled",
            "text": f"{SYNTHETIC} objeto de contrato numero {i} para pruebas del arnes",
            "source_text_id": f"{i:064x}",
        }
        for i in range(sampled)
    ]
    qs += [
        {"id": f"c{i:03d}", "source": "short", "text": f"{SYNTHETIC} corta {i}"}
        for i in range(short)
    ]
    return qs


def _write(
    root: Path,
    queries: list[dict[str, Any]],
    *,
    protocol: bool = True,
    assign: bool = True,
    **overrides: Any,
) -> Path:
    d = root / "recall"
    d.mkdir(parents=True, exist_ok=True)
    if protocol:
        (d / "protocol.md").write_text("# Protocolo sintético\n", encoding="utf-8")
    meta: dict[str, Any] = {
        "name": "recall",
        "version": 1,
        "snapshot": "recall-100k",
        "seed": "prueba",
        "sources": {
            "sampled": {"quota": 15},
            "short": {"quota": 5, "min_words": 2, "max_words": 6},
        },
        "split_sizes": {"dev": 4, "test": 16},
        "splits": {"dev": [], "test": []},
    }
    meta.update(overrides)
    (d / "dataset.json").write_text(json.dumps(meta), encoding="utf-8")
    lines = "".join(json.dumps(q, ensure_ascii=False) + "\n" for q in queries)
    (d / "queries.jsonl").write_text(lines, encoding="utf-8")
    if assign and "splits" not in overrides:
        ds = datasets.load("recall", root)
        meta["splits"] = datasets.assign_splits(ds)
        (d / "dataset.json").write_text(json.dumps(meta), encoding="utf-8")
    return d


def _problems(root: Path, *, require_complete: bool = False) -> list[str]:
    return datasets.problems(datasets.load("recall", root), require_complete=require_complete)


def test_a_valid_dataset_has_no_problems(tmp_path: Path) -> None:
    _write(tmp_path, _queries(15, 5))
    assert _problems(tmp_path, require_complete=True) == []


def test_missing_protocol_fails(tmp_path: Path) -> None:
    _write(tmp_path, _queries(15, 5), protocol=False, assign=False)
    with pytest.raises(datasets.DatasetError, match=r"protocol\.md"):
        datasets.load("recall", tmp_path)


@pytest.mark.parametrize("field", ["snapshot", "splits"])
def test_dataset_json_must_declare_snapshot_and_splits(tmp_path: Path, field: str) -> None:
    _write(tmp_path, _queries(15, 5), assign=False, **{field: None})
    with pytest.raises(datasets.DatasetError, match=field):
        datasets.load("recall", tmp_path)


def test_splits_need_dev_and_test(tmp_path: Path) -> None:
    _write(tmp_path, _queries(15, 5), splits={"dev": []})
    with pytest.raises(datasets.DatasetError, match="test"):
        datasets.load("recall", tmp_path)


def test_a_query_in_two_splits_fails(tmp_path: Path) -> None:
    _write(tmp_path, _queries(15, 5), splits={"dev": ["s000"], "test": ["s000"]})
    assert any("s000" in p and "dev" in p and "test" in p for p in _problems(tmp_path))


def test_splits_must_follow_the_seed(tmp_path: Path) -> None:
    d = _write(tmp_path, _queries(15, 5))
    meta = json.loads((d / "dataset.json").read_text(encoding="utf-8"))
    moved = meta["splits"]["dev"].pop()
    meta["splits"]["test"].append(moved)
    (d / "dataset.json").write_text(json.dumps(meta), encoding="utf-8")
    assert any("semilla" in p for p in _problems(tmp_path))


def test_an_incomplete_source_is_left_unassigned(tmp_path: Path) -> None:
    _write(tmp_path, _queries(15, 0))
    ds = datasets.load("recall", tmp_path)
    splits = datasets.assign_splits(ds)
    assert (len(splits["dev"]), len(splits["test"])) == (3, 12)
    assert datasets.problems(ds) == []
    complete = datasets.problems(ds, require_complete=True)
    assert any("short" in p for p in complete)


def test_adding_a_source_keeps_the_assignment_of_the_others(tmp_path: Path) -> None:
    _write(tmp_path, _queries(15, 0))
    before = datasets.assign_splits(datasets.load("recall", tmp_path))
    _write(tmp_path / "b", _queries(15, 5))
    after = datasets.assign_splits(datasets.load("recall", tmp_path / "b"))
    assert set(before["dev"]) <= set(after["dev"])
    assert set(before["test"]) <= set(after["test"])


@pytest.mark.parametrize(
    ("query", "fragment"),
    [
        ({"id": "s000", "source": "sampled", "text": "x", "source_text_id": "0" * 64}, "repetido"),
        ({"id": "z1", "source": "otro", "text": "x"}, "fuente"),
        ({"id": "z2", "source": "sampled", "text": ""}, "vacío"),
        ({"id": "z3", "source": "sampled", "text": "a" * 501}, "500"),
        ({"id": "z4", "source": "sampled", "text": "Mayúscula"}, "normalizado"),
        ({"id": "z5", "source": "short", "text": "una"}, "palabras"),
        (
            {"id": "z6", "source": "short", "text": "uno dos tres cuatro cinco seis siete"},
            "palabras",
        ),
        ({"id": "z7", "source": "sampled", "text": "x", "source_text_id": "nohex"}, "text_id"),
    ],
)
def test_bad_queries_are_reported(tmp_path: Path, query: dict[str, Any], fragment: str) -> None:
    _write(tmp_path, [*_queries(15, 5), query], assign=False)
    assert any(fragment in p for p in _problems(tmp_path))


def test_a_source_over_its_quota_fails(tmp_path: Path) -> None:
    _write(tmp_path, _queries(16, 5), assign=False)
    assert any("sampled" in p and "cuota" in p for p in _problems(tmp_path))


def test_split_sizes_must_divide_every_source(tmp_path: Path) -> None:
    _write(tmp_path, _queries(15, 5), split_sizes={"dev": 3, "test": 17})
    assert any("proporción" in p for p in _problems(tmp_path))


def test_check_command_exit_codes(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    _write(tmp_path, _queries(15, 0))
    assert datasets.main(["check", "recall", "--root", str(tmp_path)]) == 0
    assert datasets.main(["check", "recall", "--require-complete", "--root", str(tmp_path)]) == 1
    assert "short" in capsys.readouterr().err


def test_split_command_writes_the_seeded_assignment(tmp_path: Path) -> None:
    _write(tmp_path, _queries(15, 5), splits={"dev": [], "test": []})
    assert datasets.main(["split", "recall", "--root", str(tmp_path)]) == 0
    assert _problems(tmp_path, require_complete=True) == []


@pytest.mark.parametrize(
    ("text", "normalized"),
    [
        ("prestacion de servicios", True),
        ("", True),
        (" lado", False),
        ("lado ", False),
        ("dos  espacios", False),
        ("tab\there", False),
        ("linea\u2028nueva", False),
        ("Mayúscula", False),
        ("İ", False),
        ("puntos..", False),
        ("puntos. .", True),
        ("simbolos $$", False),
        ("letras aa", True),
    ],
)
def test_is_normalized(text: str, normalized: bool) -> None:
    assert datasets.is_normalized(text) is normalized


@given(st.text())
def test_normalized_text_keeps_no_whitespace_but_single_spaces(text: str) -> None:
    if datasets.is_normalized(text):
        assert text == text.strip()
        assert "  " not in text
        assert all(c == " " or not c.isspace() for c in text)


@pytest.mark.parametrize("name", ["recall/", "./recall", "RECALL", "../datasets/recall"])
def test_a_dataset_has_one_spelling(tmp_path: Path, name: str) -> None:
    _write(tmp_path, _queries(15, 5))
    with pytest.raises(datasets.DatasetError, match="nombre"):
        datasets.load(name, tmp_path)


def test_dataset_json_names_its_directory(tmp_path: Path) -> None:
    _write(tmp_path, _queries(15, 5), assign=False, name="otro")
    with pytest.raises(datasets.DatasetError, match="otro"):
        datasets.load("recall", tmp_path)


def test_an_unreadable_source_is_a_dataset_error(tmp_path: Path) -> None:
    _write(tmp_path, _queries(15, 5), assign=False, sources={"sampled": {"cuota": 15}})
    with pytest.raises(datasets.DatasetError, match="fuente"):
        datasets.load("recall", tmp_path)


def test_the_fingerprint_follows_the_queries(tmp_path: Path) -> None:
    d = _write(tmp_path, _queries(15, 5))
    before = datasets.load("recall", tmp_path).fingerprint()
    with (d / "queries.jsonl").open("a", encoding="utf-8") as f:
        f.write("\n")
    assert datasets.load("recall", tmp_path).fingerprint() != before
