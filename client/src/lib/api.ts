import { getToken, notifyUnauthorized } from './token';

export const API_BASE = (
  import.meta.env.PUBLIC_API_BASE_URL ?? 'http://localhost:8000/api/v1'
).replace(/\/+$/, '');

export interface RequestOptions extends RequestInit {
  /** Attach the bearer token (default true). */
  auth?: boolean;
  /** Do not clear/redirect on a 401; the caller handles it. */
  skipAuthRedirect?: boolean;
}

export class ApiError extends Error {
  readonly status: number;
  readonly errors: string[];
  readonly requestId?: string;
  readonly retryable: boolean;

  constructor(
    message: string,
    init: {
      status: number;
      errors?: string[];
      requestId?: string;
      retryable?: boolean;
      cause?: unknown;
    },
  ) {
    super(message, { cause: init.cause });
    this.name = 'ApiError';
    this.status = init.status;
    this.errors = init.errors && init.errors.length > 0 ? init.errors : [message];
    this.requestId = init.requestId;
    this.retryable = init.retryable ?? isRetryableStatus(init.status);
  }
}

export function isApiError(error: unknown): error is ApiError {
  return error instanceof ApiError;
}

export function isNotFound(error: unknown): boolean {
  return isApiError(error) && error.status === 404;
}

export function isAbortError(error: unknown): boolean {
  return (
    (typeof DOMException !== 'undefined' &&
      error instanceof DOMException &&
      error.name === 'AbortError') ||
    (error instanceof Error && error.name === 'AbortError')
  );
}

export function isRetryableStatus(status: number): boolean {
  return status === 0 || status === 429 || status === 502 || status === 503 || status === 504;
}

export function apiUrl(path: string): string {
  if (/^https?:\/\//i.test(path)) return path;
  return `${API_BASE}${path.startsWith('/') ? path : `/${path}`}`;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

function readJson(text: string): unknown {
  if (!text.trim()) return null;
  try {
    return JSON.parse(text) as unknown;
  } catch {
    return null;
  }
}

export function errorMessagesFrom(body: unknown): string[] {
  if (!isRecord(body)) return [];
  const error = body.error;
  if (Array.isArray(error)) {
    return error.filter((value): value is string => typeof value === 'string' && value.length > 0);
  }
  if (typeof error === 'string' && error.length > 0) return [error];
  if (isRecord(error) && typeof error.message === 'string') return [error.message];
  return [];
}

function requestIdFrom(body: unknown): string | undefined {
  if (!isRecord(body)) return undefined;
  return typeof body.request_id === 'string' ? body.request_id : undefined;
}

export function defaultMessage(status: number): string {
  switch (status) {
    case 0:
      return 'Could not reach the server. Check your connection and try again.';
    case 400:
      return 'The request was not valid. Check the values and try again.';
    case 401:
      return 'Your session has expired. Sign in again.';
    case 403:
      return 'You do not have access to that.';
    case 404:
      return 'That resource was not found.';
    case 409:
      return 'That conflicts with something that already exists.';
    case 413:
      return 'The file is larger than the allowed limit. Choose a smaller file.';
    case 429:
      return 'Too many requests. Wait a moment and try again.';
    case 500:
      return 'The server hit an unexpected problem. Try again.';
    case 502:
      return 'The ingestion service could not be reached. Try again shortly.';
    case 503:
      return 'The service is temporarily unavailable. Try again shortly.';
    default:
      return 'Something went wrong. Try again.';
  }
}

export function errorFromResponse(text: string, status: number): ApiError {
  const body = readJson(text);
  const messages = errorMessagesFrom(body);
  const message = messages[0] ?? defaultMessage(status);
  return new ApiError(message, {
    status,
    errors: messages.length > 0 ? messages : [message],
    requestId: requestIdFrom(body),
    retryable: isRetryableStatus(status),
  });
}

export function toUserMessage(error: unknown): string {
  if (isApiError(error)) return error.message;
  if (error instanceof Error && error.message) return error.message;
  return 'Something went wrong. Try again.';
}

/**
 * Fetch wrapper: attaches auth, parses the `{success,data}` / `{success,error}`
 * envelope, normalises errors, and centralises 401 handling.
 */
export async function request<T>(
  path: string,
  init: RequestInit = {},
  options: RequestOptions = {},
): Promise<T> {
  const headers = new Headers(init.headers);
  const token = getToken();
  if (options.auth !== false && token) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  if (init.body !== undefined && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }

  let response: Response;
  try {
    response = await fetch(apiUrl(path), { ...init, headers });
  } catch (error) {
    if (isAbortError(error)) throw error;
    throw new ApiError(defaultMessage(0), {
      status: 0,
      retryable: true,
      cause: error,
    });
  }

  const text = await response.text();

  if (response.status === 401 && options.auth !== false && !options.skipAuthRedirect) {
    notifyUnauthorized();
  }

  if (!response.ok) {
    throw errorFromResponse(text, response.status);
  }

  const body = readJson(text);
  if (isRecord(body) && body.success === false) {
    throw errorFromResponse(text, response.status);
  }
  if (isRecord(body) && body.success === true && 'data' in body) {
    return body.data as T;
  }
  if (body === null) {
    return undefined as T;
  }
  return body as T;
}

export const api = {
  get<T>(path: string, options?: RequestOptions): Promise<T> {
    return request<T>(path, { method: 'GET' }, options);
  },
  post<T>(path: string, body?: unknown, options?: RequestOptions): Promise<T> {
    return request<T>(
      path,
      {
        method: 'POST',
        body: body === undefined ? undefined : JSON.stringify(body),
      },
      options,
    );
  },
  put<T>(path: string, body?: unknown, options?: RequestOptions): Promise<T> {
    return request<T>(
      path,
      {
        method: 'PUT',
        body: body === undefined ? undefined : JSON.stringify(body),
      },
      options,
    );
  },
  patch<T>(path: string, body?: unknown, options?: RequestOptions): Promise<T> {
    return request<T>(
      path,
      {
        method: 'PATCH',
        body: body === undefined ? undefined : JSON.stringify(body),
      },
      options,
    );
  },
  delete<T>(path: string, options?: RequestOptions): Promise<T> {
    return request<T>(path, { method: 'DELETE' }, options);
  },
};

export interface UploadProgress {
  loaded: number;
  total: number;
  percent: number;
}

export interface UploadOptions {
  onProgress?: (progress: UploadProgress) => void;
  signal?: AbortSignal;
  /** Override the generated idempotency key (useful in tests). */
  idempotencyKey?: string;
}

function parseUploadResponse(text: string, status: number): unknown {
  const body = readJson(text);
  if (isRecord(body) && body.success === true && 'data' in body) {
    return body.data;
  }
  if (isRecord(body) && body.success === false) {
    throw errorFromResponse(text, status);
  }
  return body;
}

/**
 * Multipart upload over XMLHttpRequest. fetch() cannot report upload progress,
 * which the ingestion screen needs. Returns the API `data` payload.
 */
export function uploadFiles<T>(
  sessionId: string,
  files: File[],
  options: UploadOptions = {},
): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    if (typeof XMLHttpRequest === 'undefined') {
      reject(new ApiError('This browser cannot upload files.', { status: 0 }));
      return;
    }

    const xhr = new XMLHttpRequest();
    xhr.open('POST', apiUrl('/ingestion/upload'));
    xhr.responseType = 'text';
    xhr.timeout = 180_000;

    const token = getToken();
    if (token) xhr.setRequestHeader('Authorization', `Bearer ${token}`);
    xhr.setRequestHeader('Accept', 'application/json');
    xhr.setRequestHeader(
      'Idempotency-Key',
      options.idempotencyKey ??
        (typeof crypto !== 'undefined' && 'randomUUID' in crypto
          ? crypto.randomUUID()
          : `${Date.now()}-${Math.random().toString(16).slice(2)}`),
    );

    const abort = (): void => xhr.abort();
    options.signal?.addEventListener('abort', abort, { once: true });

    const cleanup = (): void => {
      options.signal?.removeEventListener('abort', abort);
    };

    xhr.upload.onprogress = (event: ProgressEvent): void => {
      if (!options.onProgress) return;
      const total = event.lengthComputable ? event.total : 0;
      const percent = total > 0 ? Math.round((event.loaded / total) * 100) : 0;
      options.onProgress({ loaded: event.loaded, total, percent });
    };

    xhr.onload = (): void => {
      cleanup();
      if (xhr.status === 401) {
        notifyUnauthorized();
      }
      if (xhr.status >= 200 && xhr.status < 300) {
        try {
          resolve(parseUploadResponse(xhr.responseText, xhr.status) as T);
        } catch (error) {
          reject(error);
        }
        return;
      }
      reject(errorFromResponse(xhr.responseText, xhr.status));
    };

    xhr.onerror = (): void => {
      cleanup();
      reject(new ApiError(defaultMessage(0), { status: 0, retryable: true }));
    };

    xhr.ontimeout = (): void => {
      cleanup();
      reject(
        new ApiError('The upload took too long. Try a smaller file or a faster connection.', {
          status: 0,
          retryable: true,
        }),
      );
    };

    xhr.onabort = (): void => {
      cleanup();
      reject(new DOMException('Upload stopped', 'AbortError'));
    };

    const form = new FormData();
    form.append('session_id', sessionId);
    for (const file of files) {
      form.append('files', file, file.name);
    }
    xhr.send(form);
  });
}
