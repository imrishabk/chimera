import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { useChatHistory } from '@/hooks/useChatHistory';
import { useChatStream } from '@/hooks/useChatStream';
import { useSessionDocuments } from '@/hooks/useSessionDocuments';
import { useSessions } from '@/hooks/useSessions';
import { formatDateTime, shortId } from '@/lib/format';
import { documentLabel } from '@/lib/schemas';
import { initialSession, withSession, writeSessionParam } from '@/lib/session-param';
import { RequireAuth } from '../auth/RequireAuth';
import { Button } from '../ui/Button';
import { Dialog } from '../ui/Dialog';
import { EmptyState } from '../ui/EmptyState';
import { Field, TextInput } from '../ui/Field';
import { LoadingLine } from '../ui/LoadingLine';
import { Composer } from './Composer';
import { Message } from './Message';
import { SessionRail, sessionTitle } from './SessionRail';
import { SourcesPanel } from './SourcesPanel';

function readPrefill(): string {
  if (typeof window === 'undefined') return '';
  return new URLSearchParams(window.location.search).get('q') ?? '';
}

function RenameDialog({
  open,
  initial,
  onClose,
  onSave,
}: {
  open: boolean;
  initial: string;
  onClose: () => void;
  onSave: (title: string) => Promise<boolean>;
}) {
  const [title, setTitle] = useState(initial);
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    if (open) setTitle(initial);
  }, [open, initial]);

  const submit = async (event: FormEvent<HTMLFormElement>): Promise<void> => {
    event.preventDefault();
    if (!title.trim()) return;
    setSaving(true);
    const ok = await onSave(title.trim());
    setSaving(false);
    if (ok) onClose();
  };

  return (
    <Dialog open={open} onClose={onClose} title="Rename session">
      <form className="stack gap-4" onSubmit={submit}>
        <Field id="rename-session" label="Title" hint="Up to 120 characters">
          <TextInput
            id="rename-session"
            maxLength={120}
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            data-testid="rename-input"
          />
        </Field>
        <div className="form-actions">
          <Button type="submit" variant="primary" loading={saving} disabled={!title.trim()}>
            Save
          </Button>
          <Button onClick={onClose}>Cancel</Button>
        </div>
      </form>
    </Dialog>
  );
}

function ChatDesk() {
  const sessions = useSessions();
  const [selectedId, setSelectedId] = useState<string | undefined>(undefined);
  const [creating, setCreating] = useState(false);
  const [activeCitation, setActiveCitation] = useState<number | null>(null);
  const [railOpen, setRailOpen] = useState(false);
  const [sourcesOpen, setSourcesOpen] = useState(false);
  const [renameOpen, setRenameOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [prefill] = useState(readPrefill);
  const initialised = useRef(false);
  const scrollRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (initialised.current || sessions.loading) return;
    initialised.current = true;
    const id = initialSession(sessions.sessions);
    setSelectedId(id);
    if (id) writeSessionParam(id);
  }, [sessions.loading, sessions.sessions]);

  const history = useChatHistory(selectedId);
  const chat = useChatStream(selectedId, history.messages);
  const documents = useSessionDocuments(selectedId);
  const selected = sessions.sessions.find((session) => session.id === selectedId);

  const select = useCallback((id: string) => {
    setSelectedId(id);
    setActiveCitation(null);
    setRailOpen(false);
    writeSessionParam(id);
  }, []);

  const create = useCallback(async () => {
    setCreating(true);
    const session = await sessions.create();
    setCreating(false);
    if (session) select(session.id);
  }, [sessions, select]);

  // The server titles a session after its first question; refresh the rail
  // when a turn finishes so the new title and ordering show up.
  const wasStreaming = useRef(false);
  const { reload: reloadSessions } = sessions;
  useEffect(() => {
    if (wasStreaming.current && !chat.streaming) void reloadSessions();
    wasStreaming.current = chat.streaming;
  }, [chat.streaming, reloadSessions]);

  const removeSelected = useCallback(async () => {
    if (!selectedId) return;
    setDeleting(true);
    const ok = await sessions.remove(selectedId);
    setDeleting(false);
    setDeleteOpen(false);
    if (!ok) return;
    const next = sessions.sessions.find((session) => session.id !== selectedId);
    setSelectedId(next?.id);
    writeSessionParam(next?.id);
  }, [selectedId, sessions]);

  // Keep the newest text in view while answering.
  const lastContent = chat.messages[chat.messages.length - 1]?.content ?? '';
  useEffect(() => {
    const element = scrollRef.current;
    if (!element) return;
    const nearBottom = element.scrollHeight - element.scrollTop - element.clientHeight < 160;
    if (nearBottom || chat.streaming) element.scrollTop = element.scrollHeight;
  }, [chat.messages.length, lastContent, chat.streaming]);

  const onCitation = useCallback((index: number) => {
    setActiveCitation(index);
    if (typeof window !== 'undefined' && window.matchMedia('(max-width: 1199px)').matches) {
      setSourcesOpen(true);
    }
  }, []);

  const renderRail = (className = '') => (
    <SessionRail
      className={className}
      sessions={sessions.sessions}
      selectedId={selectedId}
      loading={sessions.loading}
      creating={creating}
      documents={documents.documents}
      documentsAvailable={documents.available}
      onSelect={select}
      onCreate={() => void create()}
    />
  );

  const lastIndex = chat.messages.length - 1;
  const suggestions = documents.documents
    .slice(0, 3)
    .map((document) => `Summarise the key points of ${documentLabel(document)}.`);

  return (
    <div className="chat-desk">
      {renderRail('rail--desktop')}

      <section className="chat-main reveal reveal--delayed" aria-label="Conversation">
        <header className="chat-head">
          <Button
            size="sm"
            variant="ghost"
            className="chat-rail-toggle"
            onClick={() => setRailOpen(true)}
            aria-label="Show sessions"
          >
            Sessions
          </Button>
          <div className="chat-head__title">
            <span className="chat-head__name" data-testid="chat-title">
              {selected ? sessionTitle(selected) : selectedId ? `Session ${shortId(selectedId)}` : 'No session'}
            </span>
            {selected ? (
              <span className="chat-head__meta mono subtle">
                started {formatDateTime(selected.created_at)}
              </span>
            ) : null}
          </div>
          <div className="chat-head__actions">
            {selectedId ? (
              <>
                <a
                  className="btn btn--ghost btn--sm chat-head__docs"
                  href={withSession('/dashboard', selectedId)}
                >
                  Documents
                </a>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => setRenameOpen(true)}
                  disabled={chat.streaming}
                  data-testid="rename-session"
                >
                  Rename
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => setDeleteOpen(true)}
                  disabled={chat.streaming}
                  data-testid="delete-session"
                >
                  Delete
                </Button>
              </>
            ) : null}
            <Button
              size="sm"
              variant="ghost"
              className="chat-sources-toggle"
              onClick={() => setSourcesOpen(true)}
            >
              Sources ({chat.sources.length})
            </Button>
          </div>
        </header>

        {sessions.error ? (
          <p className="notice notice--error" role="alert" style={{ margin: '12px 22px 0' }}>
            {sessions.error}
          </p>
        ) : null}

        <div className="messages" ref={scrollRef} aria-live="polite" aria-busy={chat.streaming}>
          <div className="messages__inner" data-testid="messages">
            {!selectedId && !sessions.loading ? (
              <EmptyState
                title="Start a session"
                actions={
                  <Button variant="primary" onClick={() => void create()} loading={creating}>
                    New session
                  </Button>
                }
                testId="chat-empty-sessions"
              >
                Start a session to keep sources and answers together.
              </EmptyState>
            ) : null}

            {selectedId && history.loading ? <LoadingLine label="Loading the conversation" /> : null}

            {selectedId && history.error ? (
              <div className="notice notice--error" role="alert">
                {history.error}{' '}
                <Button size="sm" variant="ghost" onClick={history.reload}>
                  Reload
                </Button>
              </div>
            ) : null}

            {selectedId && !history.loading && !history.error && chat.messages.length === 0 ? (
              <EmptyState
                title="Ask about the documents in this session."
                actions={
                  <a className="btn" href={withSession('/dashboard', selectedId)}>
                    Upload documents
                  </a>
                }
                testId="chat-empty"
              >
                {suggestions.length > 0 ? (
                  <ul className="stack gap-2">
                    {suggestions.map((text) => (
                      <li key={text}>
                        <button
                          type="button"
                          className="btn btn--ghost btn--sm"
                          onClick={() => chat.send(text)}
                        >
                          {text}
                        </button>
                      </li>
                    ))}
                  </ul>
                ) : (
                  <p>Answers cite the passages they used. Upload a file or fetch a page to begin.</p>
                )}
              </EmptyState>
            ) : null}

            {chat.messages.map((message, index) => {
              const isLast = index === lastIndex;
              return (
                <Message
                  key={index}
                  message={message}
                  streaming={isLast && chat.streaming && message.role === 'assistant'}
                  warning={isLast ? chat.warning : undefined}
                  error={isLast ? chat.error : undefined}
                  stopped={isLast && chat.stopped}
                  activeCitation={isLast ? activeCitation : null}
                  onCitation={isLast && chat.sources.length > 0 ? onCitation : undefined}
                  onRetry={isLast ? chat.retry : undefined}
                />
              );
            })}
          </div>
        </div>

        <Composer
          key={selectedId ?? 'none'}
          disabled={!selectedId}
          disabledReason="Create or choose a session first."
          streaming={chat.streaming}
          onSend={chat.send}
          onStop={chat.stop}
          initialValue={prefill}
        />
      </section>

      <SourcesPanel
        className="sources-panel--desktop"
        sources={chat.sources}
        activeIndex={activeCitation}
      />

      <RenameDialog
        open={renameOpen}
        initial={selected?.title ?? ''}
        onClose={() => setRenameOpen(false)}
        onSave={(title) => (selectedId ? sessions.rename(selectedId, title) : Promise.resolve(false))}
      />
      <Dialog
        open={deleteOpen}
        onClose={() => setDeleteOpen(false)}
        title="Delete this session?"
        testId="delete-dialog"
        footer={
          <>
            <Button onClick={() => setDeleteOpen(false)}>Keep it</Button>
            <Button
              variant="danger"
              loading={deleting}
              onClick={() => void removeSelected()}
              data-testid="confirm-delete"
            >
              Delete session
            </Button>
          </>
        }
      >
        <p>
          The conversation, its ingested documents and their search index are removed for good.
          This cannot be undone.
        </p>
      </Dialog>

      <Dialog open={railOpen} onClose={() => setRailOpen(false)} title="Sessions" variant="drawer">
        {renderRail()}
      </Dialog>
      <Dialog
        open={sourcesOpen}
        onClose={() => setSourcesOpen(false)}
        title="Sources"
        variant="drawer"
      >
        <SourcesPanel sources={chat.sources} activeIndex={activeCitation} />
      </Dialog>
    </div>
  );
}

export function ChatApp() {
  return (
    <RequireAuth>
      <ChatDesk />
    </RequireAuth>
  );
}

export default ChatApp;
