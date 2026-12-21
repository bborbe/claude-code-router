import { useEffect, useState, type ReactElement } from "react";
import type { SlotLoadSnapshot } from "./types";
import { fetchSlots } from "./api";
import { computeTotals } from "./totals";

// The page refreshes every 1.5 s: fast enough to watch slot load change,
// while staying far below Prometheus's 15-60 s scrape/push lag.
const POLL_MS = 1500;

const MONTHS = [
  "Jan",
  "Feb",
  "Mar",
  "Apr",
  "May",
  "Jun",
  "Jul",
  "Aug",
  "Sep",
  "Oct",
  "Nov",
  "Dec",
];

function fmtLimit(limit: number | null | undefined): string {
  return limit === null || limit === undefined ? "∞" : String(limit);
}

function fmtPct(v: number): string {
  return (v * 100).toFixed(2) + "%";
}

function fmtWait(s: number): string {
  return s.toFixed(2) + " s";
}

function fmtUpdated(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) {
    return iso;
  }
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]} ${d.getUTCFullYear()} · ${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}:${pad(d.getUTCSeconds())}`;
}

function capacityFill(
  dispatched: number,
  limit: number | null | undefined,
): number | null {
  if (limit === null || limit === undefined || !Number.isFinite(limit) || limit <= 0) {
    return null;
  }
  const ratio = dispatched / limit;
  if (!Number.isFinite(ratio)) {
    return null;
  }
  return Math.min(1, Math.max(0, ratio)) * 100;
}

function CapacityCell({
  dispatched,
  limit,
}: {
  dispatched: number;
  limit: number | null | undefined;
}) {
  const fill = capacityFill(dispatched, limit);
  return (
    <div className="rs-load-wrap">
      <div className="rs-track">
        {fill !== null && (
          <div className="rs-fill" style={{ width: `${fill}%` }} />
        )}
      </div>
      <div className="rs-count">
        {dispatched} <span className="rs-limit">/ {fmtLimit(limit)}</span>
      </div>
    </div>
  );
}

function mutedIfZero(value: number): string {
  return value === 0 ? "rs-muted-value" : "";
}

function loadClass(dispatched: number): string {
  return dispatched === 0 ? "rs-idle" : "rs-hot";
}

export default function App() {
  const [snapshot, setSnapshot] = useState<SlotLoadSnapshot | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    let timer: number | undefined;

    const load = async () => {
      try {
        const data = await fetchSlots();
        if (!cancelled) {
          setSnapshot(data);
          setError(null);
        }
      } catch (e) {
        if (!cancelled) {
          setError(e instanceof Error ? e.message : String(e));
        }
      }
      if (!cancelled) {
        timer = window.setTimeout(load, POLL_MS);
      }
    };

    load();
    return () => {
      cancelled = true;
      if (timer !== undefined) {
        window.clearTimeout(timer);
      }
    };
  }, []);

  const rows: ReactElement[] = [];
  let prevWasChild = false;
  for (const p of snapshot?.providers ?? []) {
    const hasTargets = p.targets !== undefined && p.targets.length > 1;
    const groupStart = hasTargets || prevWasChild;
    rows.push(
      <tr
        key={p.provider}
        className={[loadClass(p.dispatched), groupStart ? "rs-group-start" : ""]
          .filter(Boolean)
          .join(" ")}
      >
        <td className="rs-name">{p.provider}</td>
        <td className="rs-load-cell" data-label="Dispatched / Limit">
          <CapacityCell dispatched={p.dispatched} limit={p.limit} />
        </td>
        <td
          className={`rs-number ${mutedIfZero(p.queued)}`.trim()}
          data-label="Queued"
        >
          {p.queued}
        </td>
        <td
          className={`rs-number ${mutedIfZero(p.queue_wait_p95_seconds)}`.trim()}
          data-label="Queue wait p95"
        >
          {fmtWait(p.queue_wait_p95_seconds)}
        </td>
        <td
          className={`rs-number ${mutedIfZero(p.rejected_5m)}`.trim()}
          data-label="429s (5m)"
        >
          {p.rejected_5m} ({fmtPct(p.rejection_rate)})
        </td>
        <td
          className={`rs-number ${
            p.output_tokens_per_second === 0 ? "rs-muted-value" : "rs-rate"
          }`}
          data-label="tok/s"
        >
          {p.output_tokens_per_second.toFixed(0)}
        </td>
        <td className="rs-number" data-label="Verdict">
          <span className={`rs-badge ${p.verdict}`}>{p.verdict}</span>
        </td>
      </tr>,
    );
    prevWasChild = false;
    if (hasTargets && p.targets !== undefined) {
      for (const t of p.targets) {
        rows.push(
          <tr
            key={`${p.provider}-target-${t.index}`}
            className={`rs-child ${loadClass(t.dispatched)}`}
          >
            <td className="rs-name">
              #{t.index}
              {t.label ? ` ${t.label}` : ""}
            </td>
            <td className="rs-load-cell" data-label="Dispatched / Limit">
              <CapacityCell dispatched={t.dispatched} limit={t.limit} />
            </td>
            <td
              className={`rs-number ${mutedIfZero(t.queued)}`.trim()}
              data-label="Queued"
            >
              {t.queued}
            </td>
            <td
              className="rs-number rs-muted-value"
              data-label="Queue wait p95"
            >
              —
            </td>
            <td className="rs-number rs-muted-value" data-label="429s (5m)">
              —
            </td>
            <td
              className={`rs-number ${
                t.output_tokens_per_second === 0
                  ? "rs-muted-value"
                  : "rs-rate"
              }`}
              data-label="tok/s"
            >
              {t.output_tokens_per_second.toFixed(0)}
            </td>
            <td className="rs-number rs-muted-value" data-label="Verdict">
              —
            </td>
          </tr>,
        );
      }
      prevWasChild = true;
    }
  }

  const totals =
    snapshot !== null && snapshot.providers.length > 0
      ? computeTotals(snapshot.providers)
      : null;

  return (
    <main>
      <div className="rs-dashboard">
        <div className="rs-header">
          <h1>Router Slot Load</h1>
          <div className="rs-meta">
            {error !== null ? (
              <div className="rs-meta-item rs-error-item">
                <span className="rs-meta-label">Status</span>
                <span className="rs-meta-value rs-error">{`error: ${error}`}</span>
              </div>
            ) : snapshot !== null ? (
              <>
                <div className="rs-meta-item">
                  <span className="rs-meta-label">Updated (UTC)</span>
                  <span className="rs-meta-value" title={snapshot.generated_at}>
                    {fmtUpdated(snapshot.generated_at)}
                  </span>
                </div>
                <span className="rs-meta-sep" aria-hidden="true" />
                <div className="rs-meta-item">
                  <span className="rs-meta-label">Window</span>
                  <span className="rs-meta-value">{`${snapshot.window_seconds}s`}</span>
                </div>
              </>
            ) : (
              <div className="rs-meta-item">
                <span className="rs-meta-value">loading…</span>
              </div>
            )}
          </div>
        </div>
        <div className="rs-content">
          <div className="rs-table-shell">
            <table aria-label="Router slot load by provider">
              <colgroup>
                <col className="rs-provider" />
                <col className="rs-load" />
                <col className="rs-queue" />
                <col className="rs-wait" />
                <col className="rs-errors" />
                <col className="rs-throughput" />
                <col className="rs-verdict" />
              </colgroup>
              <thead>
                <tr>
                  <th>Provider</th>
                  <th>Dispatched / Limit</th>
                  <th className="rs-number">Queued</th>
                  <th className="rs-number">Queue wait p95</th>
                  <th className="rs-number">429s (5m)</th>
                  <th className="rs-number">tok/s</th>
                  <th className="rs-number">Verdict</th>
                </tr>
              </thead>
              <tbody>{rows}</tbody>
              {totals !== null && (
                <tfoot>
                  <tr className="rs-total">
                    <td className="rs-name">Total</td>
                    <td className="rs-load-cell" data-label="Dispatched / Limit">
                      <CapacityCell
                        dispatched={totals.dispatched}
                        limit={totals.limit}
                      />
                    </td>
                    <td
                      className={`rs-number ${mutedIfZero(totals.queued)}`.trim()}
                      data-label="Queued"
                    >
                      {totals.queued}
                    </td>
                    <td
                      className="rs-number rs-muted-value"
                      data-label="Queue wait p95"
                    >
                      —
                    </td>
                    <td
                      className={`rs-number ${mutedIfZero(totals.rejected_5m)}`.trim()}
                      data-label="429s (5m)"
                    >
                      {totals.rejected_5m} ({fmtPct(totals.rejection_rate)} of{" "}
                      {totals.requests_5m})
                    </td>
                    <td
                      className={`rs-number ${
                        totals.output_tokens_per_second === 0
                          ? "rs-muted-value"
                          : "rs-rate"
                      }`}
                      data-label="tok/s"
                    >
                      {totals.output_tokens_per_second.toFixed(0)}
                    </td>
                    <td className="rs-number rs-muted-value" data-label="Verdict">
                      —
                    </td>
                  </tr>
                </tfoot>
              )}
            </table>
          </div>
        </div>
      </div>
    </main>
  );
}
