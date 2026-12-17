import type { ChatMessage } from '@/lib/schemas';
import { Button } from '../ui/Button';
import { Markdown } from './Markdown';
import { StreamingCaret } from './StreamingCaret';

export interface MessageProps {
  message: ChatMessage;
  streaming?: boolean;
  warning?: string;
  error?: string;
  stopped?: boolean;
  activeCitation?: number | null;
  onCitation?: (index: number) => void;
  onRetry?: () => void;
}

const AUTHOR: Record<string, string> = {
  user: 'You',
  assistant: 'Chimera',
  system: 'System',
};

export function Message({
  message,
  streaming = false,
  warning,
  error,
  stopped = false,
  activeCitation,
  onCitation,
  onRetry,
}: MessageProps) {
  const role = message.role === 'user' || message.role === 'system' ? message.role : 'assistant';
  const author = AUTHOR[role] ?? 'Chimera';
  const testId = role === 'assistant' ? 'message-assistant' : `message-${role}`;

  return (
    <article className={`message message--${role}`} data-testid={testId}>
      <div className="message__role">
        <span className="message__author">{author}</span>
        {role === 'assistant' && streaming ? (
          <span className="muted" style={{ fontSize: '0.75rem' }}>
            streaming
          </span>
        ) : null}
      </div>

      {role === 'assistant' ? (
        <>
          {message.content ? (
            <Markdown
              onCitation={onCitation}
              activeCitation={activeCitation}
            >
              {message.content}
            </Markdown>
          ) : streaming ? (
            <p className="muted" style={{ fontFamily: 'var(--font-reading)', fontSize: '1rem' }}>
              Retrieving evidence
            </p>
          ) : null}
          {streaming ? <StreamingCaret /> : null}
        </>
      ) : (
        <div className="message__body">{message.content}</div>
      )}

      {warning ? (
        <p className="message__warning" role="status">
          {warning}
        </p>
      ) : null}

      {stopped ? (
        <p className="message__warning">Stopped before the answer finished.</p>
      ) : null}

      {error ? (
        <div className="message-error" role="alert">
          <span className="message-error__text">{error}</span>
          {onRetry ? (
            <Button size="sm" variant="secondary" onClick={onRetry}>
              Try again
            </Button>
          ) : null}
        </div>
      ) : null}
    </article>
  );
}

export default Message;
