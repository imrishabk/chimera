import { useCallback, useEffect, useRef, useState } from 'react';
import { api, isAbortError, toUserMessage } from '@/lib/api';
import { endpoints } from '@/lib/endpoints';
import { ingestJobsSchema, type IngestJob } from '@/lib/schemas';

const ACTIVE_STATUSES = new Set(['pending', 'processing', 'queued', 'running', 'in_progress']);

export function isActiveStatus(status: string): boolean {
  return ACTIVE_STATUSES.has(status.toLowerCase());
}

export interface UseIngestionJobsResult {
  jobs: IngestJob[];
  loading: boolean;
  error: string | null;
  lastUpdated: number | null;
  polling: boolean;
  refresh: () => void;
  clearError: () => void;
}

/**
 * Ledger polling. 2s while any job is pending/processing, backing off to 10s
 * after 30s. Stops when idle and pauses while the tab is hidden.
 */
export function useIngestionJobs(sessionId?: string): UseIngestionJobsResult {
  const [jobs, setJobs] = useState<IngestJob[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [lastUpdated, setLastUpdated] = useState<number | null>(null);
  const [polling, setPolling] = useState(false);
  const [refreshKey, setRefreshKey] = useState(0);

  const jobsRef = useRef<IngestJob[]>([]);
  const sessionKeyRef = useRef<string | undefined>(undefined);

  useEffect(() => {
    if (!sessionId) {
      jobsRef.current = [];
      setJobs([]);
      setLoading(false);
      setError(null);
      setLastUpdated(null);
      setPolling(false);
      sessionKeyRef.current = undefined;
      return;
    }

    if (sessionKeyRef.current !== sessionId) {
      sessionKeyRef.current = sessionId;
      jobsRef.current = [];
      setJobs([]);
      setError(null);
      setLastUpdated(null);
    }

    const sid = sessionId;
    let cancelled = false;
    let inFlight = false;
    let timer: ReturnType<typeof setTimeout> | null = null;
    const started = Date.now();
    const controller = new AbortController();

    setError(null);
    setLoading(jobsRef.current.length === 0);

    function clearTimer(): void {
      if (timer !== null) {
        clearTimeout(timer);
        timer = null;
      }
    }

    function schedule(): void {
      clearTimer();
      if (cancelled) return;
      const active = jobsRef.current.some((job) => isActiveStatus(job.status));
      setPolling(active);
      if (!active) return;
      if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return;
      const delay = Date.now() - started >= 30_000 ? 10_000 : 2_000;
      timer = setTimeout(() => {
        void load();
      }, delay);
    }

    async function load(): Promise<void> {
      if (cancelled || inFlight) return;
      if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return;
      inFlight = true;
      try {
        const raw = await api.get<unknown>(endpoints.jobs(sid, 20, 0), {
          signal: controller.signal,
        });
        if (cancelled) return;
        const parsed = ingestJobsSchema.parse(raw);
        jobsRef.current = parsed;
        setJobs(parsed);
        setLastUpdated(Date.now());
        setError(null);
      } catch (loadError) {
        if (!cancelled && !isAbortError(loadError)) setError(toUserMessage(loadError));
      } finally {
        inFlight = false;
        if (!cancelled) {
          setLoading(false);
          schedule();
        }
      }
    }

    function onVisibilityChange(): void {
      if (typeof document === 'undefined') return;
      if (document.visibilityState === 'hidden') {
        clearTimer();
      } else {
        void load();
      }
    }

    void load();
    if (typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', onVisibilityChange);
    }

    return () => {
      cancelled = true;
      clearTimer();
      controller.abort();
      if (typeof document !== 'undefined') {
        document.removeEventListener('visibilitychange', onVisibilityChange);
      }
    };
  }, [sessionId, refreshKey]);

  const refresh = useCallback(() => setRefreshKey((value) => value + 1), []);
  const clearError = useCallback(() => setError(null), []);

  return { jobs, loading, error, lastUpdated, polling, refresh, clearError };
}
