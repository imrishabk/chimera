import { useMemo, useState } from 'react';
import { formatRelative, shortId } from '@/lib/format';
import { documentLabel, type DocumentSummary, type Session } from '@/lib/schemas';
import { withSession } from '@/lib/session-param';
import { Button } from '../ui/Button';

export function sessionTitle(session: Session): string {
  return session.title?.trim() || `Session ${shortId(session.id)}`;
}

export interface SessionRailProps {
  sessions: Session[];
  selectedId?: string;
  loading: boolean;
  creating: boolean;
  documents: DocumentSummary[];
  documentsAvailable: boolean;
  onSelect: (sessionId: string) => void;
  onCreate: () => void;
  className?: string;
}

export function SessionRail({
  sessions,
  selectedId,
  loading,
  creating,
  documents,
  documentsAvailable,
  onSelect,
  onCreate,
  className = '',
}: SessionRailProps) {
  const [query, setQuery] = useState('');

  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase();
    if (!needle) return sessions;
    return sessions.filter(
      (session) =>
        sessionTitle(session).toLowerCase().includes(needle) ||
        session.id.toLowerCase().startsWith(needle),
    );
  }, [sessions, query]);

  return (
    <aside className={`rail reveal reveal--rail ${className}`} aria-label="Sessions">
      <div className="rail__head">
        <h2 className="rail__title">Sessions</h2>
        <Button
          size="sm"
          variant="primary"
          onClick={onCreate}
          loading={creating}
          data-testid="new-session"
        >
          New
        </Button>
      </div>

      {sessions.length > 4 ? (
        <div className="rail__search">
          <input
            className="input"
            type="search"
            placeholder="Filter sessions"
            aria-label="Filter sessions"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
          />
        </div>
      ) : null}

      <div className="rail__scroll">
        {loading && sessions.length === 0 ? (
          <p className="rail-empty muted">Loading sessions…</p>
        ) : null}

        {!loading && sessions.length === 0 ? (
          <p className="rail-empty muted">
            Start a session to keep sources and answers together.
          </p>
        ) : null}

        {sessions.length > 0 && filtered.length === 0 ? (
          <p className="rail-empty muted">No sessions match “{query}”.</p>
        ) : null}

        <ul className="stack" data-testid="session-list">
          {filtered.map((session) => (
            <li key={session.id}>
              <button
                type="button"
                className="session-item"
                aria-current={session.id === selectedId ? 'true' : undefined}
                onClick={() => onSelect(session.id)}
                data-testid="session-item"
              >
                <span className="session-item__title">{sessionTitle(session)}</span>
                <span className="session-item__meta mono subtle">
                  {formatRelative(session.updated_at ?? session.created_at)}
                </span>
              </button>
            </li>
          ))}
        </ul>

        {selectedId && documentsAvailable && documents.length > 0 ? (
          <>
            <p className="rail__label subtle">Documents in this session</p>
            <ul className="doc-list" data-testid="doc-list">
              {documents.map((document, index) => (
                <li
                  key={document.doc_id ?? document.id ?? index}
                  className="doc-item"
                  title={documentLabel(document)}
                >
                  <span className="dot" aria-hidden="true" />
                  <span className="doc-item__name">{documentLabel(document)}</span>
                  {document.chunk_count ? (
                    <span className="mono subtle" title="Indexed passages">
                      {document.chunk_count}
                    </span>
                  ) : null}
                </li>
              ))}
            </ul>
          </>
        ) : null}
      </div>

      <div className="rail__foot">
        <a className="rail__foot-link" href={withSession('/dashboard', selectedId)}>
          <span>Upload documents</span>
          <span aria-hidden="true">→</span>
        </a>
      </div>
    </aside>
  );
}

export default SessionRail;
