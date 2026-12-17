import { useEffect, useRef, useState, type FormEvent, type KeyboardEvent } from 'react';
import { Button } from '../ui/Button';

export interface ComposerProps {
  disabled?: boolean;
  disabledReason?: string;
  streaming: boolean;
  onSend: (text: string) => void;
  onStop: () => void;
  initialValue?: string;
}

function useOnline(): boolean {
  const [online, setOnline] = useState(
    typeof navigator === 'undefined' ? true : navigator.onLine,
  );
  useEffect(() => {
    const up = (): void => setOnline(true);
    const down = (): void => setOnline(false);
    window.addEventListener('online', up);
    window.addEventListener('offline', down);
    return () => {
      window.removeEventListener('online', up);
      window.removeEventListener('offline', down);
    };
  }, []);
  return online;
}

export function Composer({
  disabled = false,
  disabledReason,
  streaming,
  onSend,
  onStop,
  initialValue = '',
}: ComposerProps) {
  const [value, setValue] = useState(initialValue);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const online = useOnline();

  useEffect(() => {
    const element = textareaRef.current;
    if (!element) return;
    element.style.height = 'auto';
    element.style.height = `${Math.min(element.scrollHeight, 190)}px`;
  }, [value]);

  const blocked = disabled || !online;
  const canSend = !blocked && !streaming && value.trim().length > 0;

  const submit = (): void => {
    if (!canSend) return;
    onSend(value);
    setValue('');
  };

  const onSubmit = (event: FormEvent<HTMLFormElement>): void => {
    event.preventDefault();
    submit();
  };

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>): void => {
    if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
      event.preventDefault();
      submit();
    }
  };

  const reason = !online
    ? 'You are offline. Reconnect to send.'
    : disabled
      ? disabledReason
      : undefined;

  return (
    <form className="composer" onSubmit={onSubmit}>
      <div className="composer__inner">
        <div className="composer__field">
          <label htmlFor="composer-input" className="visually-hidden">
            Ask a question
          </label>
          <textarea
            id="composer-input"
            ref={textareaRef}
            className="composer__textarea"
            rows={1}
            placeholder="Ask about the documents in this session"
            value={value}
            onChange={(event) => setValue(event.target.value)}
            onKeyDown={onKeyDown}
            disabled={blocked}
            data-testid="composer-input"
          />
          {streaming ? (
            <Button variant="secondary" onClick={onStop} data-testid="composer-stop">
              Stop
            </Button>
          ) : (
            <Button
              type="submit"
              variant="primary"
              disabled={!canSend}
              data-testid="composer-send"
            >
              Send
            </Button>
          )}
        </div>
        <div className="composer__bar">
          {reason ? (
            <span className="composer__offline">{reason}</span>
          ) : (
            <span className="composer__hint subtle">Enter sends · Shift+Enter adds a line</span>
          )}
          {streaming ? (
            <span className="composer__status subtle" role="status">
              <span className="spinner" aria-hidden="true" /> Answering
            </span>
          ) : null}
        </div>
      </div>
    </form>
  );
}

export default Composer;
