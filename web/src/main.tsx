import { StrictMode, useCallback, useEffect, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { fetchStatus, type ServiceStatus } from './status.mjs';
import './style.css';

function App() {
  const [status, setStatus] = useState<ServiceStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(false);
  const pending = useRef<AbortController | null>(null);
  const refresh = useCallback(async () => {
    pending.current?.abort();
    const controller = new AbortController();
    pending.current = controller;
    setStatus(null);
    setError(false);
    setLoading(true);
    try {
      const result = await fetchStatus('neuron', { signal: controller.signal });
      if (!controller.signal.aborted) setStatus(result);
    } catch {
      if (!controller.signal.aborted) setError(true);
    } finally {
      if (!controller.signal.aborted) setLoading(false);
    }
  }, []);
  useEffect(() => { void refresh(); return () => pending.current?.abort(); }, [refresh]);
  return (
    <main>
      <header><a className="wordmark" href="https://github.com/Aaryan-MK7/Neuron">neuron<span>.</span></a><span className="eyebrow">Local development · v0.2</span></header>
      <section className="intro"><p className="eyebrow">Observe. Route. Optimize.</p><h1>Neuron development</h1><p className="description">The foundation for explainable inference infrastructure. Inspect the real local service—not a simulated model fleet.</p></section>
      <section className="status-panel" aria-labelledby="status-title">
        <div className="section-heading"><h2 id="status-title">Service status</h2><button disabled={loading} onClick={() => void refresh()} aria-label="Refresh status">{loading ? 'Checking…' : 'Refresh status'}</button></div>
        <div className="status-grid" aria-live="polite" aria-busy={loading}>
          <div><p className="eyebrow">Development service</p><strong data-testid="service-connection">{loading ? 'Checking' : status?.live ? 'Live' : 'Unavailable'}</strong></div>
          <div><p className="eyebrow">Inference readiness</p><strong data-testid="product-readiness">Not ready</strong><p className="small">Serving is intentionally disabled.</p></div>
          <div><p className="eyebrow">Backend version</p><strong className="version">{status?.version ?? 'Not connected'}</strong></div>
        </div>
        {error && <p role="alert" className="error">Service unavailable. Start the local development backend and refresh. Invalid responses are rejected.</p>}
        <p className="small">Liveness is not serving readiness. No inference request or configuration write is accepted by this scaffold.</p>
      </section>
      <div className="details-grid">
        <section aria-labelledby="implemented"><p className="eyebrow">Implemented foundation</p><h2 id="implemented">Small, testable boundaries.</h2><ul><li>Loopback-only HTTP status service and graceful shutdown</li><li>Bounded local concurrency with idempotent release</li><li>Copy-safe replica snapshots and pure candidate selection</li><li>Validated configuration and structured process logs</li></ul></section>
        <section aria-labelledby="deferred"><p className="eyebrow">Not implemented</p><h2 id="deferred">The next layers.</h2><ul><li>Runtime adapters and streamed inference</li><li>Authentication and durable SQLite configuration</li><li>Live routing, health polling, metrics, and traces</li><li>GPU telemetry and cache-affinity optimization</li></ul></section>
      </div>
      <footer><span>Development scaffold · no benchmark claims</span><a href="https://github.com/Aaryan-MK7/Neuron#readme">Architecture and milestones ↗</a></footer>
    </main>
  );
}

createRoot(document.getElementById('root')!).render(<StrictMode><App /></StrictMode>);
