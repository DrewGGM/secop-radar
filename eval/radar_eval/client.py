"""HTTP clients of the harness (ADR-0007): the service API, which every
measurement goes through, and the embedding server, which the exact reference
of SM-2 asks for the query vectors and the run context for the model's name
(exact_knn, recall)."""

import http.client
import json
import time
import urllib.error
import urllib.parse
import urllib.request
from dataclasses import dataclass
from typing import Any

TIMEOUT_S = 60
# Results per page, the most GET /v1/contracts serves.
PAGE = 100
# The cursor of GET /v1/contracts stops at the first 1,000 results
# (api/openapi.yaml): the page that reaches them has no next_cursor.
MAX_RESULTS = 1000


class ApiError(Exception):
    """A request that did not return what a measurement can use."""


def base_url(url: str) -> str:
    """url without its trailing slash, if it is an http or https URL."""
    if urllib.parse.urlsplit(url).scheme not in ("http", "https"):
        raise ApiError(f"{url!r} no es una URL http o https")
    return url.rstrip("/")


def _request(url: str, body: Any = None) -> Any:
    data = None if body is None else json.dumps(body).encode()
    headers = {"Accept": "application/json"}
    if data is not None:
        headers["Content-Type"] = "application/json"
    where = url.partition("?")[0]
    # base_url only admits http and https, so no file: or custom scheme gets here.
    req = urllib.request.Request(url, data=data, headers=headers)  # noqa: S310
    try:
        with urllib.request.urlopen(req, timeout=TIMEOUT_S) as resp:  # noqa: S310
            return json.load(resp)
    except urllib.error.HTTPError as e:
        detail = e.read(500).decode(errors="replace")
        raise ApiError(f"{where}: HTTP {e.code}: {detail}") from e
    except (OSError, http.client.HTTPException, ValueError) as e:
        raise ApiError(f"{where}: {e}") from e


@dataclass(frozen=True)
class TopTexts:
    """The best distinct texts of a search, best first."""

    text_ids: list[str]
    first_page_ms: float
    # The results ran out before k texts.
    exhausted: bool
    # The cursor's limit came before k texts: the search found more texts
    # than the API can show, so the query cannot be scored.
    capped: bool = False


class Api:
    """The contract search of the service, GET /v1/contracts."""

    def __init__(self, url: str) -> None:
        self.base_url = base_url(url)

    def search_contracts(self, q: str, variant: str, cursor: str | None) -> dict[str, Any]:
        params = {"q": q, "variant": variant, "limit": str(PAGE)}
        if cursor is not None:
            params["cursor"] = cursor
        page: dict[str, Any] = _request(
            f"{self.base_url}/v1/contracts?{urllib.parse.urlencode(params)}"
        )
        if page.get("variant") != variant or page.get("degraded"):
            raise ApiError(
                f"la búsqueda respondió con {page.get('variant')!r}"
                f" (degradada: {page.get('degraded')}) en lugar de {variant!r}"
            )
        return page

    def top_texts(self, q: str, variant: str, k: int) -> TopTexts:
        """The first k distinct text_id of the results. Contracts that share a
        text come together, so the pages are read until k texts appear."""
        ids: list[str] = []
        cursor: str | None = None
        first_ms: float | None = None
        read = 0
        while True:
            start = time.perf_counter()
            page = self.search_contracts(q, variant, cursor)
            if first_ms is None:
                first_ms = (time.perf_counter() - start) * 1000
            read += len(page["results"])
            for hit in page["results"]:
                if hit["text_id"] not in ids:
                    ids.append(hit["text_id"])
                if len(ids) == k:
                    return TopTexts(ids, first_ms, exhausted=False)
            cursor = page["next_cursor"]
            if cursor is None:
                capped = read >= MAX_RESULTS
                return TopTexts(ids, first_ms, exhausted=not capped, capped=capped)


class Tei:
    """The OpenAI-compatible embedding route of Text Embeddings Inference."""

    def __init__(self, url: str, dims: int) -> None:
        self.base_url = base_url(url)
        self.dims = dims

    def info(self) -> dict[str, Any]:
        info: dict[str, Any] = _request(f"{self.base_url}/info")
        return info

    def embed(self, text: str) -> list[float]:
        """The vector of one text, sent alone as the service sends a query."""
        out = _request(f"{self.base_url}/v1/embeddings", {"input": [text]})
        data = out.get("data") if isinstance(out, dict) else None
        if not isinstance(data, list) or len(data) != 1:
            raise ApiError("el servidor de embeddings no devolvió un vector")
        vector = data[0].get("embedding")
        if not isinstance(vector, list) or len(vector) != self.dims:
            raise ApiError(f"el servidor de embeddings no devolvió {self.dims} dimensiones")
        return vector
