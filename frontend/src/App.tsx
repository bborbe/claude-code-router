import { useEffect, useState } from "react";
import type { SlotLoadSnapshot } from "./types";
import { fetchSlots } from "./api";

// The page refreshes every 1.5 s: fast enough to watch slot load change,
// while staying far below Prometheus's 15-60 s scrape/push lag.
const POLL_MS = 1500;

function fmtLimit(limit: number | null | undefined): string {
  return limit === null || limit === undefined ? "∞" : String(limit);
}

function fmtPct(v: number): string {
  return (v * 100).toFixed(2) + "%";
}

function fmtWait(s: number): string {
  return s.toFixed(2) + " s";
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

  return (
    <main>
      <h1>Router Slot Load</h1>
      <div id="meta">
        {error !== null
          ? `error: ${error}`
          : snapshot !== null
            ? `updated ${snapshot.generated_at} · ${snapshot.window_seconds}s window`
            : "loading…"}
      </div>
      <table>
        <thead>
          <tr>
            <th>Provider</th>
            <th>Dispatched / Limit</th>
            <th>Queued</th>
            <th>Queue wait p95</th>
            <th>429s (5m)</th>
            <th>tok/s</th>
            <th>Verdict</th>
          </tr>
        </thead>
        <tbody>
          {(snapshot?.providers ?? []).flatMap((p) => {
            const rows = [
              <tr key={p.provider}>
                <td>{p.provider}</td>
                <td>
                  {p.dispatched} / {fmtLimit(p.limit)}
                </td>
                <td>{p.queued}</td>
                <td>{fmtWait(p.queue_wait_p95_seconds)}</td>
                <td>
                  {p.rejected_5m} ({fmtPct(p.rejection_rate)})
                </td>
                <td>{p.output_tokens_per_second.toFixed(0)}</td>
                <td className={`verdict ${p.verdict}`}>{p.verdict}</td>
              </tr>,
            ];
            if (p.targets !== undefined && p.targets.length > 1) {
              for (const t of p.targets) {
                rows.push(
                  <tr key={`${p.provider}-target-${t.index}`} className="target">
                    <td>
                      #{t.index}
                      {t.label ? ` ${t.label}` : ""}
                    </td>
                    <td>
                      {t.dispatched} / {fmtLimit(t.limit)}
                    </td>
                    <td>{t.queued}</td>
                    <td>—</td>
                    <td>—</td>
                    <td>{t.output_tokens_per_second.toFixed(0)}</td>
                    <td>—</td>
                  </tr>,
                );
              }
            }
            return rows;
          })}
        </tbody>
      </table>
    </main>
  );
}
