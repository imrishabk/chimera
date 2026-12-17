import { useCallback, useEffect, useState } from 'react';
import { api, isAbortError, toUserMessage } from '@/lib/api';
import { endpoints } from '@/lib/endpoints';
import { parseChatHistory, type ChatMessage } from '@/lib/schemas';

export interface UseChatHistoryResult {
  messages: ChatMessage[];
  loading: boolean;
  error: string | null;
  reload: () => void;
}

export function useChatHistory(sessionId?: string): UseChatHistoryResult {
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [version, setVersion] = useState(0);

  useEffect(() => {
    if (!sessionId) {
      setMessages([]);
      setLoading(false);
      setError(null);
      return;
    }

    const controller = new AbortController();
    setMessages([]);
    setError(null);
    setLoading(true);

    api
      .get<unknown>(endpoints.chatHistory(sessionId), { signal: controller.signal })
      .then((raw) => {
        if (!controller.signal.aborted) setMessages(parseChatHistory(raw));
      })
      .catch((error: unknown) => {
        if (isAbortError(error) || controller.signal.aborted) return;
        setError(toUserMessage(error));
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });

    return () => controller.abort();
  }, [sessionId, version]);

  const reload = useCallback(() => setVersion((value) => value + 1), []);

  return { messages, loading, error, reload };
}
