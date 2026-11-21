// Types and calls of the API, as api/openapi.yaml describes them.

/** The updated_at of a source when nothing was ever ingested. */
export const NO_UPDATES = "sin datos";

export interface Source {
  attribution: string;
  license: string;
  /** RFC 3339 instant, or NO_UPDATES. */
  updated_at: string;
}

export interface Tender {
  id: string;
  title: string | null;
  buyer: string | null;
  department: string | null;
  base_price: number | null;
  bids_due_at: string;
  method: string | null;
  url: string | null;
  score: number;
  ranks: Record<string, number>;
}

export interface TenderSearchResponse {
  results: Tender[];
  variant: string;
  degraded: boolean;
  next_cursor: string | null;
  source: Source;
}

export interface TenderQuery {
  q: string;
  department: string;
}

/** An error the API answered with its envelope; the message is for the user. */
export class ApiError extends Error {
  readonly code: string;

  constructor(code: string, message: string) {
    super(message);
    this.name = "ApiError";
    this.code = code;
  }
}

interface ErrorEnvelope {
  error: { code: string; message: string };
}

function isErrorEnvelope(body: unknown): body is ErrorEnvelope {
  if (typeof body !== "object" || body === null || !("error" in body)) {
    return false;
  }
  const { error } = body;
  return typeof error === "object" && error !== null && "code" in error && "message" in error;
}

export async function searchTenders(query: TenderQuery, signal: AbortSignal): Promise<TenderSearchResponse> {
  const params = new URLSearchParams({ q: query.q });
  if (query.department !== "") {
    params.set("department", query.department);
  }
  const res = await fetch(`/v1/tenders?${params.toString()}`, {
    headers: { Accept: "application/json" },
    signal,
  });
  const body: unknown = await res.json();
  if (!res.ok) {
    if (isErrorEnvelope(body)) {
      throw new ApiError(body.error.code, body.error.message);
    }
    throw new ApiError("INTERNAL", `HTTP ${String(res.status)}`);
  }
  return body as TenderSearchResponse;
}
