import { useId, useState, type FormEvent } from 'react';
import { api, toUserMessage } from '@/lib/api';
import { endpoints } from '@/lib/endpoints';
import { formatScore, snippetText } from '@/lib/format';
import { queryResultSchema, sourceMeta, sourceName, type QueryResult } from '@/lib/schemas';
import { withSession } from '@/lib/session-param';
import { RequireAuth } from '../auth/RequireAuth';
import { Markdown } from '../chat/Markdown';
import { SessionPicker, useSelectedSession } from '../ingest/SessionPicker';
import { Button } from '../ui/Button';
import { Field, TextArea } from '../ui/Field';

function QueryPanel() {
  const uid = useId();
  const state = useSelectedSession();
  const { selectedId } = state;
  const [question, setQuestion] = useState('');
  const [k, setK] = useState(4);
  const [asked, setAsked] = useState('');
  const [result, setResult] = useState<QueryResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [activeSource, setActiveSource] = useState<number | null>(null);

  const onSubmit = async (event: FormEvent<HTMLFormElement>): Promise<void> => {
    event.preventDefault();
    const text = question.trim();
    if (!selectedId || !text) return;
    setLoading(true);
    setError(null);
    setResult(null);
    setActiveSource(null);
    try {
      const raw = await api.post<unknown>(endpoints.query, {
        session_id: selectedId,
        query: text,
        k,
      });
      setResult(queryResultSchema.parse(raw));
      setAsked(text);
    } catch (submitError) {
      setError(toUserMessage(submitError));
    } finally {
      setLoading(false);
    }
  };

  const continueHref = asked
    ? `${withSession('/chat', selectedId)}&q=${encodeURIComponent(asked)}`
    : withSession('/chat', selectedId);

  return (
    <div className="page page--narrow reveal">
      <header className="page-head">
        <div className="page-head__text">
          <h1 className="page-title">Query</h1>
          <p className="page-lede muted">
            A one-off question against a session’s documents. Nothing here is saved to the
            conversation.
          </p>
        </div>
      </header>

      <SessionPicker state={state} />

      <div className="query-layout">
        <form className="query-form" onSubmit={onSubmit} aria-busy={loading}>
          <Field id={`${uid}-question`} label="Question">
            <TextArea
              id={`${uid}-question`}
              rows={3}
              value={question}
              onChange={(event) => setQuestion(event.target.value)}
              placeholder="What does the report conclude about…"
              disabled={!selectedId}
              onKeyDown={(event) => {
                if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
                  event.currentTarget.form?.requestSubmit();
                }
              }}
              data-testid="query-input"
            />
          </Field>
          <div className="query-form__row">
            <Field id={`${uid}-k`} label="Passages" hint="1–20">
              <input
                id={`${uid}-k`}
                className="input mono"
                type="number"
                min={1}
                max={20}
                value={k}
                onChange={(event) =>
                  setK(Math.min(20, Math.max(1, Number.parseInt(event.target.value, 10) || 1)))
                }
              />
            </Field>
            <Button
              type="submit"
              variant="primary"
              loading={loading}
              disabled={!selectedId || !question.trim()}
              data-testid="query-submit"
            >
              Ask
            </Button>
          </div>
        </form>

        {error ? (
          <p className="notice notice--error" role="alert" data-testid="query-error">
            {error}
          </p>
        ) : null}

        {result ? (
          <section className="answer-panel" aria-labelledby={`${uid}-answer`} data-testid="query-answer">
            <div className="answer-panel__head">
              <h2 className="answer-panel__title" id={`${uid}-answer`}>
                Answer
              </h2>
              <a className="answer-panel__meta" href={continueHref}>
                Continue in chat →
              </a>
            </div>
            <Markdown
              onCitation={result.sources.length > 0 ? setActiveSource : undefined}
              activeCitation={activeSource}
            >
              {result.answer || 'No answer was returned.'}
            </Markdown>

            {result.sources.length > 0 ? (
              <ol className="source-list" aria-label="Sources">
                {result.sources.map((source, index) => (
                  <li
                    key={`${sourceName(source)}-${index}`}
                    className={`source-list__item${activeSource === index + 1 ? ' source-card--active' : ''}`}
                    id={`query-source-${index + 1}`}
                  >
                    <div className="source-list__head">
                      <span className="source-list__name">
                        <span className="mono subtle">[{index + 1}]</span> {sourceName(source)}
                        {sourceMeta(source, 'chapter') ? (
                          <span className="subtle"> · {sourceMeta(source, 'chapter')}</span>
                        ) : null}
                      </span>
                      {source.score !== undefined && source.score !== null ? (
                        <span className="mono subtle">{formatScore(source.score)}</span>
                      ) : null}
                    </div>
                    <p className="source-list__snippet muted">{snippetText(source.content)}</p>
                  </li>
                ))}
              </ol>
            ) : (
              <p className="muted" style={{ marginTop: 14 }}>
                No passages matched. Upload documents to this session first.
              </p>
            )}
          </section>
        ) : null}
      </div>
    </div>
  );
}

export function QueryApp() {
  return (
    <RequireAuth>
      <QueryPanel />
    </RequireAuth>
  );
}

export default QueryApp;
