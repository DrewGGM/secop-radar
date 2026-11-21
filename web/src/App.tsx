import { useRef, useState, type SubmitEvent } from "react";
import { ApiError, NO_UPDATES, searchTenders, type Source, type Tender, type TenderSearchResponse } from "./api";
import { es } from "./i18n/es";

const money = new Intl.NumberFormat("es-CO", { style: "currency", currency: "COP", maximumFractionDigits: 0 });

// Dates travel in UTC and are shown in Colombian time.
const dateTime = new Intl.DateTimeFormat("es-CO", {
  dateStyle: "long",
  timeStyle: "short",
  timeZone: "America/Bogota",
});

function formatUpdatedAt(value: string): string {
  return value === NO_UPDATES ? es.noData : dateTime.format(new Date(value));
}

// Only web links are rendered: a javascript: or data: URL in the source data
// must not become a clickable link (TH-12).
function officialURL(url: string | null): string | null {
  if (url === null) {
    return null;
  }
  try {
    const parsed = new URL(url);
    return parsed.protocol === "https:" || parsed.protocol === "http:" ? parsed.href : null;
  } catch {
    return null;
  }
}

type State =
  | { kind: "idle" }
  | { kind: "loading" }
  | { kind: "done"; response: TenderSearchResponse }
  | { kind: "failed"; message: string };

function errorMessage(err: unknown): string {
  return err instanceof ApiError && err.code === "INVALID_ARGUMENT" ? err.message : es.unexpectedError;
}

export function App() {
  const [state, setState] = useState<State>({ kind: "idle" });
  const [source, setSource] = useState<Source | null>(null);
  const inFlight = useRef<AbortController | null>(null);

  async function search(q: string, department: string) {
    inFlight.current?.abort();
    const controller = new AbortController();
    inFlight.current = controller;
    setState({ kind: "loading" });
    try {
      const response = await searchTenders({ q, department }, controller.signal);
      setState({ kind: "done", response });
      setSource(response.source);
    } catch (err) {
      if (!controller.signal.aborted) {
        setState({ kind: "failed", message: errorMessage(err) });
      }
    }
  }

  return (
    <>
      <header>
        <h1>{es.appTitle}</h1>
        <p>{es.appTagline}</p>
      </header>
      <main>
        <SearchForm busy={state.kind === "loading"} onSearch={(q, department) => void search(q, department)} />
        <Results state={state} />
      </main>
      <SourceFooter source={source} />
    </>
  );
}

function SearchForm({ busy, onSearch }: { busy: boolean; onSearch: (q: string, department: string) => void }) {
  const [q, setQ] = useState("");
  const [department, setDepartment] = useState("");

  function submit(e: SubmitEvent<HTMLFormElement>) {
    e.preventDefault();
    onSearch(q.trim(), department.trim());
  }

  return (
    <form role="search" onSubmit={submit}>
      <label htmlFor="q">{es.queryLabel}</label>
      <input
        id="q"
        type="search"
        required
        maxLength={500}
        value={q}
        placeholder={es.queryPlaceholder}
        onChange={(e) => { setQ(e.target.value); }}
      />
      <label htmlFor="department">{es.departmentLabel}</label>
      <input
        id="department"
        type="text"
        value={department}
        placeholder={es.departmentPlaceholder}
        onChange={(e) => { setDepartment(e.target.value); }}
      />
      <button type="submit" disabled={busy}>
        {busy ? es.searching : es.submit}
      </button>
    </form>
  );
}

function Results({ state }: { state: State }) {
  switch (state.kind) {
    case "idle":
      return null;
    case "loading":
      return <p role="status">{es.searching}</p>;
    case "failed":
      return <p role="alert">{state.message}</p>;
    case "done":
      return <TenderList response={state.response} />;
  }
}

function TenderList({ response }: { response: TenderSearchResponse }) {
  if (response.results.length === 0) {
    return <p role="status">{es.noResults}</p>;
  }
  return (
    <section aria-label={es.resultsCount(response.results.length)}>
      <p role="status">{es.resultsCount(response.results.length)}</p>
      {response.degraded && <p role="alert">{es.degraded}</p>}
      <ol>
        {response.results.map((t) => (
          <TenderItem key={t.id} tender={t} />
        ))}
      </ol>
    </section>
  );
}

// Every value from SECOP II is rendered as a text node, never as HTML.
function TenderItem({ tender }: { tender: Tender }) {
  const link = officialURL(tender.url);
  return (
    <li>
      <article>
        <h2>{tender.title ?? es.untitled}</h2>
        <dl>
          <dt>{es.buyer}</dt>
          <dd>{tender.buyer ?? es.missing}</dd>
          <dt>{es.department}</dt>
          <dd>{tender.department ?? es.missing}</dd>
          <dt>{es.basePrice}</dt>
          <dd>{tender.base_price === null ? es.missing : money.format(tender.base_price)}</dd>
          <dt>{es.bidsDueAt}</dt>
          <dd>
            <time dateTime={tender.bids_due_at}>{dateTime.format(new Date(tender.bids_due_at))}</time>
          </dd>
          <dt>{es.method}</dt>
          <dd>{tender.method ?? es.missing}</dd>
        </dl>
        {link !== null && (
          <a href={link} target="_blank" rel="noopener noreferrer">
            {es.officialLink}
          </a>
        )}
      </article>
    </li>
  );
}

function SourceFooter({ source }: { source: Source | null }) {
  return (
    <footer>
      <p>
        {source?.attribution ?? es.attribution}
        {source !== null && ` · ${es.license}: ${source.license}`}
      </p>
      {source !== null && (
        <p>
          {es.updatedAt}: {formatUpdatedAt(source.updated_at)}
        </p>
      )}
    </footer>
  );
}
