import { useEffect, useState } from 'react';
import { api, isNotFound } from '@/lib/api';
import { endpoints } from '@/lib/endpoints';
import { documentSummariesSchema, type DocumentSummary } from '@/lib/schemas';

export interface UseSessionDocumentsResult {
  documents: DocumentSummary[];
  loading: boolean;
  available: boolean;
}

/**
 * Documents are a spec-04 endpoint. A 404 hides the rail section instead of
 * showing an error the user cannot act on.
 */
export function useSessionDocuments(sessionId?: string): UseSessionDocumentsResult {
  const [documents, setDocuments] = useState<DocumentSummary[]>([]);
  const [loading, setLoading] = useState(false);
  const [available, setAvailable] = useState(true);

  useEffect(() => {
    if (!sessionId) {
      setDocuments([]);
      setLoading(false);
      setAvailable(true);
      return;
    }

    let cancelled = false;
    const controller = new AbortController();
    setLoading(true);

    api
      .get<unknown>(endpoints.sessionDocuments(sessionId), { signal: controller.signal })
      .then((raw) => {
        if (cancelled) return;
        const direct = documentSummariesSchema.safeParse(raw);
        if (direct.success) {
          setDocuments(direct.data);
        } else if (raw && typeof raw === 'object' && Array.isArray((raw as { documents?: unknown[] }).documents)) {
          const nested = documentSummariesSchema.safeParse(
            (raw as { documents: unknown[] }).documents,
          );
          setDocuments(nested.success ? nested.data : []);
        } else {
          setDocuments([]);
        }
        setAvailable(true);
      })
      .catch((error: unknown) => {
        if (cancelled) return;
        setDocuments([]);
        setAvailable(!isNotFound(error));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });

    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [sessionId]);

  return { documents, loading, available };
}
