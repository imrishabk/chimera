import { useCallback, useEffect, useRef, useState } from 'react';
import { isAbortError, toUserMessage } from '@/lib/api';
import { type ChatMessage, type Source } from '@/lib/schemas';
import { streamChat } from '@/lib/stream';

export interface UseChatStreamResult {
  messages: ChatMessage[];
  streaming: boolean;
  sources: Source[];
  warning?: string;
  error?: string;
  stopped: boolean;
  send: (text: string) => void;
  stop: () => void;
  retry: () => void;
}

function appendToLastAssistant(messages: ChatMessage[], chunk: string): ChatMessage[] {
  if (messages.length === 0) return messages;
  const last = messages[messages.length - 1];
  if (!last || last.role !== 'assistant') return messages;
  const next = messages.slice();
  next[next.length - 1] = { ...last, content: last.content + chunk };
  return next;
}

export function useChatStream(
  sessionId: string | undefined,
  history: ChatMessage[],
): UseChatStreamResult {
  const [messages, setMessages] = useState<ChatMessage[]>(history);
  const [streaming, setStreaming] = useState(false);
  const [sources, setSources] = useState<Source[]>([]);
  const [warning, setWarning] = useState<string | undefined>(undefined);
  const [error, setError] = useState<string | undefined>(undefined);
  const [stopped, setStopped] = useState(false);

  const sessionRef = useRef(sessionId);
  const streamingRef = useRef(false);
  const abortRef = useRef<AbortController | null>(null);
  const runRef = useRef(0);

  useEffect(() => {
    sessionRef.current = sessionId;
    return () => {
      runRef.current += 1;
      abortRef.current?.abort();
      abortRef.current = null;
      streamingRef.current = false;
    };
  }, [sessionId]);

  useEffect(() => {
    // Hydrate from persisted history whenever the session changes or history is
    // reloaded. In-flight streams are discarded, not reconnected.
    runRef.current += 1;
    abortRef.current?.abort();
    abortRef.current = null;
    streamingRef.current = false;
    setMessages(history);
    setSources([]);
    setWarning(undefined);
    setError(undefined);
    setStopped(false);
    setStreaming(false);
  }, [sessionId, history]);

  const send = useCallback(
    (raw: string) => {
      const text = raw.trim();
      const sid = sessionId;
      if (!sid || !text || streamingRef.current) return;

      const run = runRef.current + 1;
      runRef.current = run;
      const controller = new AbortController();
      abortRef.current = controller;
      streamingRef.current = true;

      setStreaming(true);
      setStopped(false);
      setError(undefined);
      setWarning(undefined);
      setSources([]);
      setMessages((previous) => [
        ...previous,
        { role: 'user', content: text },
        { role: 'assistant', content: '' },
      ]);

      const isCurrent = (): boolean =>
        runRef.current === run && sessionRef.current === sid;

      void streamChat(
        { session_id: sid, input: text, rag: true },
        {
          onMeta: (payload) => {
            if (isCurrent()) setSources(payload.sources);
          },
          onToken: (payload) => {
            if (!isCurrent() || !payload.token) return;
            setMessages((previous) => appendToLastAssistant(previous, payload.token));
          },
          onWarning: (message) => {
            if (isCurrent()) setWarning(message);
          },
          onError: (message) => {
            if (!isCurrent()) return;
            setError(message);
            streamingRef.current = false;
            setStreaming(false);
          },
          onDone: () => {
            if (!isCurrent()) return;
            streamingRef.current = false;
            setStreaming(false);
          },
        },
        controller.signal,
      )
        .catch((streamError: unknown) => {
          if (!isCurrent()) return;
          if (isAbortError(streamError)) {
            setStopped(true);
            setMessages((previous) => {
              const last = previous[previous.length - 1];
              if (last && last.role === 'assistant' && last.content.trim() === '') {
                const next = previous.slice();
                next[next.length - 1] = { ...last, content: 'Stopped.' };
                return next;
              }
              return previous;
            });
            return;
          }
          setError(toUserMessage(streamError));
        })
        .finally(() => {
          if (isCurrent()) {
            streamingRef.current = false;
            setStreaming(false);
          }
          if (abortRef.current === controller) abortRef.current = null;
        });
    },
    [sessionId],
  );

  const stop = useCallback(() => {
    abortRef.current?.abort();
  }, []);

  const retry = useCallback(() => {
    if (streamingRef.current) return;
    let lastUserIndex = -1;
    for (let index = messages.length - 1; index >= 0; index -= 1) {
      if (messages[index]?.role === 'user') {
        lastUserIndex = index;
        break;
      }
    }
    if (lastUserIndex === -1) return;
    const text = messages[lastUserIndex]?.content ?? '';
    if (!text.trim()) return;

    setMessages((previous) => {
      let index = -1;
      for (let cursor = previous.length - 1; cursor >= 0; cursor -= 1) {
        if (previous[cursor]?.role === 'user') {
          index = cursor;
          break;
        }
      }
      return index === -1 ? previous : previous.slice(0, index);
    });
    setError(undefined);
    setWarning(undefined);
    setSources([]);
    send(text);
  }, [messages, send]);

  return {
    messages,
    streaming,
    sources,
    warning,
    error,
    stopped,
    send,
    stop,
    retry,
  };
}
