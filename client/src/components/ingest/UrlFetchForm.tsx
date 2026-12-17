import { useId, useState, type FormEvent } from 'react';
import { api, isApiError, toUserMessage } from '@/lib/api';
import { endpoints } from '@/lib/endpoints';
import { parseUrlList } from '@/lib/upload-rules';
import { Button } from '../ui/Button';
import { Field, TextArea, TextInput } from '../ui/Field';

export interface UrlFetchFormProps {
  sessionId?: string;
  onQueued: () => void;
}

export function UrlFetchForm({ sessionId, onQueued }: UrlFetchFormProps) {
  const uid = useId();
  const [text, setText] = useState('');
  const [title, setTitle] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [disabledByServer, setDisabledByServer] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const onSubmit = async (event: FormEvent<HTMLFormElement>): Promise<void> => {
    event.preventDefault();
    if (!sessionId) return;
    setError(null);
    setNotice(null);
    const { urls, invalid } = parseUrlList(text);
    if (invalid.length > 0) {
      setError(`These lines are not http(s) URLs: ${invalid.join(', ')}`);
      return;
    }
    if (urls.length === 0) {
      setError('Enter at least one URL, one per line.');
      return;
    }
    setSubmitting(true);
    try {
      await api.post(endpoints.fetchUrls, {
        session_id: sessionId,
        urls,
        ...(title.trim() ? { page_title: title.trim() } : {}),
      });
      setNotice(`${urls.length === 1 ? 'Page' : `${urls.length} pages`} queued for fetching.`);
      setText('');
      setTitle('');
      onQueued();
    } catch (submitError) {
      const message = toUserMessage(submitError);
      if (/disabled/i.test(message) || (isApiError(submitError) && submitError.status === 403)) {
        setDisabledByServer(true);
      }
      setError(message);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <section className="panel" aria-labelledby={`${uid}-title`}>
      <div className="panel__head">
        <h2 className="panel__title" id={`${uid}-title`}>
          Fetch web pages
        </h2>
        <span className="panel__note subtle">One URL per line</span>
      </div>

      {disabledByServer ? (
        <p className="notice notice--warning" role="status">
          URL fetching is turned off on this server. Ask an operator to set ALLOW_URL_FETCH=true,
          or save the page and upload it as a file.
        </p>
      ) : null}

      <form className="url-form" onSubmit={onSubmit} noValidate>
        <Field id={`${uid}-urls`} label="URLs" error={error ?? undefined}>
          <TextArea
            id={`${uid}-urls`}
            rows={4}
            placeholder="https://example.com/article"
            value={text}
            onChange={(event) => setText(event.target.value)}
            disabled={!sessionId || submitting}
            invalid={Boolean(error)}
            data-testid="url-input"
          />
        </Field>
        <Field id={`${uid}-title-input`} label="Page title" hint="Optional">
          <TextInput
            id={`${uid}-title-input`}
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            disabled={!sessionId || submitting}
          />
        </Field>
        {notice ? (
          <p className="notice notice--success" role="status">
            {notice}
          </p>
        ) : null}
        <div className="form-actions">
          <Button
            type="submit"
            variant="primary"
            loading={submitting}
            disabled={!sessionId || !text.trim()}
            data-testid="url-submit"
          >
            Fetch
          </Button>
        </div>
      </form>
    </section>
  );
}

export default UrlFetchForm;
