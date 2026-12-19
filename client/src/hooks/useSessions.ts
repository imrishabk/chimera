import { useCallback, useEffect, useRef, useState } from 'react';
import { api, isNotFound, toUserMessage } from '@/lib/api';
import { endpoints, planned } from '@/lib/endpoints';
import { sessionSchema, sessionsSchema, type Session } from '@/lib/schemas';
import { useAuth } from './useAuth';

export interface UseSessionsResult {
  sessions: Session[];
  loading: boolean;
  error: string | null;
  /** True when the server exposes title/updated_at, i.e. lifecycle is likely. */
  lifecycleAvailable: boolean;
  reload: () => Promise<void>;
  create: () => Promise<Session | null>;
  remove: (sessionId: string) => Promise<boolean>;
  rename: (sessionId: string, title: string) => Promise<boolean>;
  clearError: () => void;
}

function looksLifecycleAware(sessions: Session[]): boolean {
  return sessions.some(
    (session) => session.title !== undefined || session.updated_at !== undefined,
  );
}

export function useSessions(): UseSessionsResult {
  const auth = useAuth();
  const [sessions, setSessions] = useState<Session[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [lifecycleAvailable, setLifecycleAvailable] = useState(false);
  const mounted = useRef(true);
  const userId = auth.user?.id ?? '';
  const canLoad = auth.status === 'authenticated' || auth.status === 'degraded';

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const reload = useCallback(async () => {
    if (!canLoad) {
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      let raw: unknown;
      try {
        raw = await api.get<unknown>(endpoints.listSessions);
      } catch (error) {
        // Older deployments only expose /session/list/{userId}.
        if (isNotFound(error) && userId) {
          raw = await api.get<unknown>(endpoints.legacyListSessions(userId));
        } else {
          throw error;
        }
      }
      const parsed = sessionsSchema.parse(raw);
      if (!mounted.current) return;
      setSessions(parsed);
      if (looksLifecycleAware(parsed)) setLifecycleAvailable(true);
    } catch (error) {
      if (mounted.current) setError(toUserMessage(error));
    } finally {
      if (mounted.current) setLoading(false);
    }
  }, [canLoad, userId]);

  useEffect(() => {
    if (auth.status === 'loading') return;
    if (!canLoad) {
      setLoading(false);
      return;
    }
    void reload();
  }, [auth.status, canLoad, reload]);

  const create = useCallback(async (): Promise<Session | null> => {
    setError(null);
    try {
      const raw = await api.post<unknown>(endpoints.createSession, {});
      const session = sessionSchema.parse(raw);
      setSessions((previous) => [session, ...previous]);
      return session;
    } catch (error) {
      if (mounted.current) setError(toUserMessage(error));
      return null;
    }
  }, []);

  const remove = useCallback(async (sessionId: string): Promise<boolean> => {
    try {
      await api.delete(planned.deleteSession(sessionId));
      setSessions((previous) => previous.filter((session) => session.id !== sessionId));
      return true;
    } catch (error) {
      if (isNotFound(error)) {
        setLifecycleAvailable(false);
        setError('Deleting sessions is not available on this server yet.');
      } else {
        setError(toUserMessage(error));
      }
      return false;
    }
  }, []);

  const rename = useCallback(async (sessionId: string, title: string): Promise<boolean> => {
    try {
      const raw = await api.patch<unknown>(planned.updateSession(sessionId), { title });
      const parsed = sessionSchema.safeParse(raw);
      setSessions((previous) =>
        previous.map((session) =>
          session.id === sessionId
            ? parsed.success
              ? parsed.data
              : { ...session, title }
            : session,
        ),
      );
      setLifecycleAvailable(true);
      return true;
    } catch (error) {
      if (isNotFound(error)) {
        setLifecycleAvailable(false);
        setError('Renaming sessions is not available on this server yet.');
      } else {
        setError(toUserMessage(error));
      }
      return false;
    }
  }, []);

  return {
    sessions,
    loading,
    error,
    lifecycleAvailable,
    reload,
    create,
    remove,
    rename,
    clearError: () => setError(null),
  };
}
