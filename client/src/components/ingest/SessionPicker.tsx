import { useCallback, useEffect, useRef, useState } from 'react';
import { useSessions } from '@/hooks/useSessions';
import { initialSession, writeSessionParam } from '@/lib/session-param';
import { sessionTitle } from '../chat/SessionRail';
import { Button } from '../ui/Button';

/** Selected-session state shared by the dashboard and query screens. */
export function useSelectedSession() {
  const sessions = useSessions();
  const [selectedId, setSelectedId] = useState<string | undefined>(undefined);
  const [creating, setCreating] = useState(false);
  const initialised = useRef(false);

  useEffect(() => {
    if (initialised.current || sessions.loading) return;
    initialised.current = true;
    const id = initialSession(sessions.sessions);
    setSelectedId(id);
    if (id) writeSessionParam(id);
  }, [sessions.loading, sessions.sessions]);

  const select = useCallback((id: string | undefined) => {
    setSelectedId(id);
    writeSessionParam(id);
  }, []);

  const create = useCallback(async () => {
    setCreating(true);
    const session = await sessions.create();
    setCreating(false);
    if (session) select(session.id);
    return session;
  }, [sessions, select]);

  return { sessions, selectedId, select, create, creating };
}

export type SelectedSession = ReturnType<typeof useSelectedSession>;

export function SessionPicker({ state }: { state: SelectedSession }) {
  const { sessions, selectedId, select, create, creating } = state;
  const hasSelected = sessions.sessions.some((session) => session.id === selectedId);

  return (
    <div className="session-bar">
      <label className="session-bar__label" htmlFor="session-picker">
        Session
      </label>
      <select
        id="session-picker"
        className="select session-bar__select"
        value={selectedId ?? ''}
        onChange={(event) => select(event.target.value || undefined)}
        disabled={sessions.loading || sessions.sessions.length === 0}
        data-testid="session-picker"
      >
        {sessions.sessions.length === 0 ? <option value="">No sessions yet</option> : null}
        {selectedId && !hasSelected && !sessions.loading ? (
          <option value={selectedId}>Unknown session</option>
        ) : null}
        {sessions.sessions.map((session) => (
          <option key={session.id} value={session.id}>
            {sessionTitle(session)}
          </option>
        ))}
      </select>
      <Button size="sm" onClick={() => void create()} loading={creating} data-testid="picker-new-session">
        New session
      </Button>
      {sessions.error ? (
        <span className="inline-error" role="alert">
          {sessions.error}
        </span>
      ) : null}
    </div>
  );
}

export default SessionPicker;
