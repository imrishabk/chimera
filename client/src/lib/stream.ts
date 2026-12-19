import { apiUrl, ApiError, defaultMessage, errorFromResponse, isAbortError } from './api';
import { endpoints } from './endpoints';
import { type Source, sourceSchema } from './schemas';
import { getToken, notifyUnauthorized } from './token';

/* -------------------------------------------------------------------------- */
/* SSE framing                                                                */
/* -------------------------------------------------------------------------- */

export interface SSEFrame {
  event: string;
  data: string;
  id?: string;
  retry?: number;
}

const FRAME_BOUNDARY = /\r?\n\r?\n/;

function parseFrame(raw: string): SSEFrame | null {
  const lines = raw.split(/\r\n|\n|\r/);
  let event = 'message';
  let id: string | undefined;
  let retry: number | undefined;
  const data: string[] = [];

  for (const line of lines) {
    if (!line || line.startsWith(':')) continue;
    const colon = line.indexOf(':');
    const field = colon === -1 ? line : line.slice(0, colon);
    let value = colon === -1 ? '' : line.slice(colon + 1);
    if (value.startsWith(' ')) value = value.slice(1);

    switch (field) {
      case 'event':
        event = value || 'message';
        break;
      case 'data':
        data.push(value);
        break;
      case 'id':
        id = value;
        break;
      case 'retry': {
        const parsed = Number.parseInt(value, 10);
        if (Number.isFinite(parsed)) retry = parsed;
        break;
      }
      default:
        // Unknown fields are ignored per the SSE spec.
        break;
    }
  }

  if (data.length === 0 && event === 'message') return null;
  return {
    event,
    data: data.join('\n'),
    ...(id !== undefined ? { id } : {}),
    ...(retry !== undefined ? { retry } : {}),
  };
}

/**
 * Incremental `text/event-stream` parser. Frames may be split across chunks
 * and may use CRLF; unknown fields/events are ignored by callers.
 */
export class SSEParser {
  private buffer = '';

  push(chunk: string): SSEFrame[] {
    this.buffer += chunk;
    const frames: SSEFrame[] = [];
    let match = FRAME_BOUNDARY.exec(this.buffer);
    while (match && match.index !== undefined) {
      const raw = this.buffer.slice(0, match.index);
      this.buffer = this.buffer.slice(match.index + match[0].length);
      const frame = parseFrame(raw);
      if (frame) frames.push(frame);
      match = FRAME_BOUNDARY.exec(this.buffer);
    }
    return frames;
  }

  /** Parse a trailing frame that did not end with a blank line. */
  flush(): SSEFrame[] {
    if (!this.buffer.trim()) {
      this.buffer = '';
      return [];
    }
    const frame = parseFrame(this.buffer);
    this.buffer = '';
    return frame ? [frame] : [];
  }

  get pending(): string {
    return this.buffer;
  }
}

/* -------------------------------------------------------------------------- */
/* Token batching                                                             */
/* -------------------------------------------------------------------------- */

/**
 * Coalesces token chunks so React re-renders at most every `interval` ms
 * instead of once per character. Callers must `flush()` before a terminal
 * event and `dispose()` when the stream ends.
 */
export class TokenBatcher {
  private buffer = '';
  private timer: ReturnType<typeof setTimeout> | null = null;
  private disposed = false;

  constructor(
    private readonly flushFn: (text: string) => void,
    private readonly interval = 30,
  ) {}

  push(text: string): void {
    if (!text || this.disposed) return;
    this.buffer += text;
    if (this.timer === null) {
      this.timer = setTimeout(() => {
        this.timer = null;
        this.flush();
      }, this.interval);
    }
  }

  flush(): void {
    if (this.timer !== null) {
      clearTimeout(this.timer);
      this.timer = null;
    }
    if (this.disposed || this.buffer.length === 0) return;
    const text = this.buffer;
    this.buffer = '';
    this.flushFn(text);
  }

  dispose(): void {
    if (this.timer !== null) {
      clearTimeout(this.timer);
      this.timer = null;
    }
    this.buffer = '';
    this.disposed = true;
  }
}

/* -------------------------------------------------------------------------- */
/* Chat stream                                                                */
/* -------------------------------------------------------------------------- */

export interface ChatStreamBody {
  session_id: string;
  input: string;
  rag?: boolean;
}

export interface MetaPayload {
  session_id?: string;
  sources: Source[];
}

export interface TokenPayload {
  token: string;
  content?: string;
  role?: string;
  done?: boolean;
  session_id?: string;
}

export interface DonePayload {
  done?: boolean;
  session_id?: string;
}

export interface StreamHandlers {
  onMeta?: (payload: MetaPayload) => void;
  onToken?: (payload: TokenPayload) => void;
  onDone?: (payload: DonePayload) => void;
  onError?: (message: string) => void;
  onWarning?: (message: string) => void;
}

function parseData(data: string): Record<string, unknown> | null {
  if (!data.trim()) return null;
  try {
    const parsed = JSON.parse(data) as unknown;
    return typeof parsed === 'object' && parsed !== null
      ? (parsed as Record<string, unknown>)
      : null;
  } catch {
    return null;
  }
}

function stringValue(value: unknown): string | undefined {
  return typeof value === 'string' ? value : undefined;
}

type DispatchResult = 'done' | 'error' | null;

/**
 * Dispatch one frame. Terminal frames flush pending text first so the UI never
 * loses the tail of an answer. Unknown events are ignored.
 */
export function dispatchFrame(
  frame: SSEFrame,
  handlers: StreamHandlers,
  flushTokens: () => void,
): DispatchResult {
  const payload = parseData(frame.data);

  switch (frame.event) {
    case 'meta': {
      if (!payload) return null;
      const parsedSources = Array.isArray(payload.sources)
        ? payload.sources
            .map((value) => sourceSchema.safeParse(value))
            .filter((result) => result.success)
            .map((result) => result.data)
        : [];
      handlers.onMeta?.({
        session_id: stringValue(payload.session_id),
        sources: parsedSources,
      });
      return null;
    }
    case 'warning': {
      const warning = payload ? stringValue(payload.warning) : undefined;
      if (warning) handlers.onWarning?.(warning);
      return null;
    }
    case 'error': {
      flushTokens();
      const message =
        (payload ? stringValue(payload.error) : undefined) ??
        'The answer stream failed. Try sending the question again.';
      handlers.onError?.(message);
      return 'error';
    }
    case 'done': {
      flushTokens();
      handlers.onDone?.({
        done: true,
        session_id: payload ? stringValue(payload.session_id) : undefined,
      });
      return 'done';
    }
    case 'token':
    case 'message':
    default: {
      if (!payload) return null;
      if (frame.event !== 'token' && frame.event !== 'message') {
        // Unknown event: ignore, as required by the contract.
        return null;
      }
      if (typeof payload.error === 'string') {
        flushTokens();
        handlers.onError?.(payload.error);
        return 'error';
      }
      const content = stringValue(payload.token) ?? stringValue(payload.content) ?? '';
      const done = payload.done === true;
      if (content) {
        handlers.onToken?.({
          token: content,
          content,
          role: stringValue(payload.role),
          done,
          session_id: stringValue(payload.session_id),
        });
      }
      if (done) {
        flushTokens();
        handlers.onDone?.({
          done: true,
          session_id: stringValue(payload.session_id),
        });
        return 'done';
      }
      return null;
    }
  }
}

/**
 * Chat over fetch + ReadableStream so the Authorization header can be sent
 * (EventSource cannot). Aborting is not an error: the caller keeps the partial
 * answer. There is deliberately no reconnect.
 */
export async function streamChat(
  body: ChatStreamBody,
  handlers: StreamHandlers,
  signal?: AbortSignal,
): Promise<void> {
  const token = getToken();
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    Accept: 'text/event-stream',
  };
  if (token) headers.Authorization = `Bearer ${token}`;

  let response: Response;
  try {
    response = await fetch(apiUrl(endpoints.chatStream), {
      method: 'POST',
      headers,
      body: JSON.stringify(body),
      signal,
    });
  } catch (error) {
    if (isAbortError(error)) throw error;
    throw new ApiError(defaultMessage(0), { status: 0, retryable: true, cause: error });
  }

  if (response.status === 401) {
    notifyUnauthorized();
  }

  if (!response.ok) {
    throw errorFromResponse(await response.text(), response.status);
  }

  const contentType = response.headers.get('content-type') ?? '';
  if (!contentType.includes('text/event-stream')) {
    // A non-streaming error envelope or a proxy page.
    const text = await response.text();
    throw errorFromResponse(text, response.status);
  }

  if (!response.body) {
    throw new ApiError('The server did not send an answer stream. Try again.', {
      status: 502,
      retryable: true,
    });
  }

  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  const parser = new SSEParser();
  const batcher = new TokenBatcher((text) => {
    handlers.onToken?.({ token: text, content: text });
  }, 30);
  const flush = (): void => batcher.flush();
  let settled: DispatchResult = null;

  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      const chunk = decoder.decode(value, { stream: true });
      for (const frame of parser.push(chunk)) {
        const result = dispatchFrame(frame, handlers, flush);
        if (result) settled = result;
      }
      batcher.flush();
    }

    const tail = decoder.decode();
    for (const frame of parser.push(tail)) {
      const result = dispatchFrame(frame, handlers, flush);
      if (result) settled = result;
    }
    for (const frame of parser.flush()) {
      const result = dispatchFrame(frame, handlers, flush);
      if (result) settled = result;
    }
    batcher.flush();

    if (!settled) {
      handlers.onDone?.({ done: true });
    }
  } catch (error) {
    batcher.flush();
    if (isAbortError(error)) throw error;
    throw new ApiError('The answer stream was interrupted. Try again.', {
      status: 0,
      retryable: true,
      cause: error,
    });
  } finally {
    batcher.dispose();
    reader.releaseLock();
  }
}
