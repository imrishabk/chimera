import { z } from 'zod';

/* API payload schemas. The boundary is deliberately tolerant: fields that the
 * worker adds (title, updated_at, request_id, meta) must not break older
 * deployments, while malformed payloads still fail loudly in development. */

export const userSchema = z.object({
  id: z.string().default(''),
  username: z.string().default(''),
  email: z.string().default(''),
  created_at: z.string().nullish(),
  updated_at: z.string().nullish(),
});
export type User = z.infer<typeof userSchema>;

export const sessionSchema = z.object({
  id: z.string(),
  user_id: z.string().nullish(),
  created_at: z.string().nullish(),
  updated_at: z.string().nullish(),
  title: z.string().nullish(),
  archived: z.boolean().nullish(),
});
export type Session = z.infer<typeof sessionSchema>;
export const sessionsSchema = z.array(sessionSchema);

export const chatMessageSchema = z.object({
  role: z.string().default('assistant'),
  content: z.string().default(''),
});
export type ChatMessage = z.infer<typeof chatMessageSchema>;

export type ChatRole = 'user' | 'assistant' | 'system';

export function normalizeRole(role: string | null | undefined): ChatRole {
  const value = (role ?? '').toLowerCase();
  if (value === 'user' || value === 'human') return 'user';
  if (value === 'system') return 'system';
  return 'assistant';
}

export function parseChatHistory(raw: unknown): ChatMessage[] {
  if (Array.isArray(raw)) {
    return raw.map((message) => {
      const parsed = chatMessageSchema.safeParse(message);
      return parsed.success
        ? { role: normalizeRole(parsed.data.role), content: parsed.data.content }
        : { role: 'assistant' as const, content: '' };
    });
  }
  if (raw && typeof raw === 'object' && Array.isArray((raw as { messages?: unknown }).messages)) {
    return parseChatHistory((raw as { messages: unknown[] }).messages);
  }
  return [];
}

export const sourceSchema = z.object({
  content: z.string().default(''),
  metadata: z.record(z.string(), z.unknown()).optional().default({}),
  score: z.coerce.number().nullish(),
});
export type Source = z.infer<typeof sourceSchema>;
export const sourcesSchema = z.array(sourceSchema).default([]);

export function sourceMeta(source: Source, key: string): string | undefined {
  const value = source.metadata?.[key];
  if (value === undefined || value === null) return undefined;
  return String(value);
}

export function sourceName(source: Source): string {
  return (
    sourceMeta(source, 'page_title') ||
    sourceMeta(source, 'source') ||
    sourceMeta(source, 'doc_id') ||
    'Untitled source'
  );
}

export const ingestJobSchema = z.object({
  id: z.string(),
  session_id: z.string().nullish(),
  user_id: z.string().nullish(),
  status: z.string().default('pending'),
  source: z.string().nullish(),
  source_type: z.string().nullish(),
  doc_count: z.coerce.number().default(0),
  error: z.string().nullish(),
  file_name: z.string().nullish(),
  mime_type: z.string().nullish(),
  file_size: z.coerce.number().nullish(),
  checksum: z.string().nullish(),
  created_at: z.string().nullish(),
  updated_at: z.string().nullish(),
});
export type IngestJob = z.infer<typeof ingestJobSchema>;
export const ingestJobsSchema = z.array(ingestJobSchema);

export const documentSummarySchema = z.object({
  id: z.string().nullish(),
  doc_id: z.string().nullish(),
  source: z.string().nullish(),
  page_title: z.string().nullish(),
  chapter: z.string().nullish(),
  source_type: z.string().nullish(),
  chunk_index: z.coerce.number().nullish(),
  chunk_count: z.coerce.number().nullish(),
  created_at: z.string().nullish(),
});
export type DocumentSummary = z.infer<typeof documentSummarySchema>;
export const documentSummariesSchema = z.array(documentSummarySchema);

export function documentLabel(document: DocumentSummary): string {
  return (
    document.page_title ||
    document.source ||
    document.doc_id ||
    document.id ||
    'Untitled document'
  );
}

export const queryResultSchema = z.object({
  answer: z.string().default(''),
  sources: z.array(sourceSchema).default([]),
  session_id: z.string().nullish(),
});
export type QueryResult = z.infer<typeof queryResultSchema>;

/* Forms. These mirror the worker validator rules in
 * server/worker/internal/validator/rules.go. */

export const loginFormSchema = z.object({
  username: z.string().trim().min(1, 'Enter your username.'),
  password: z.string().min(1, 'Enter your password.'),
});
export type LoginFormValues = z.infer<typeof loginFormSchema>;

export const registerFormSchema = z
  .object({
    username: z
      .string()
      .trim()
      .min(3, 'Use 3–20 characters.')
      .max(20, 'Use 3–20 characters.')
      .regex(/^[a-zA-Z0-9_]+$/, 'Use letters, numbers, or underscores.'),
    email: z.email('Enter a valid email address.'),
    password: z
      .string()
      .min(8, 'Use at least 8 characters.')
      .regex(/[A-Z]/, 'Add an uppercase letter.')
      .regex(/[a-z]/, 'Add a lowercase letter.')
      .regex(/\d/, 'Add a number.')
      .regex(/[^A-Za-z0-9]/, 'Add a symbol.'),
    confirm: z.string().min(1, 'Repeat your password.'),
  })
  .refine((values) => values.password === values.confirm, {
    path: ['confirm'],
    message: 'Passwords do not match.',
  });
export type RegisterFormValues = z.infer<typeof registerFormSchema>;

export const profileFormSchema = z.object({
  username: z
    .string()
    .trim()
    .min(3, 'Use 3–20 characters.')
    .max(20, 'Use 3–20 characters.')
    .regex(/^[a-zA-Z0-9_]+$/, 'Use letters, numbers, or underscores.'),
  email: z.email('Enter a valid email address.'),
});
export type ProfileFormValues = z.infer<typeof profileFormSchema>;

export const passwordFormSchema = z
  .object({
    oldPassword: z.string().min(1, 'Enter your current password.'),
    newPassword: z
      .string()
      .min(8, 'Use at least 8 characters.')
      .regex(/[A-Z]/, 'Add an uppercase letter.')
      .regex(/[a-z]/, 'Add a lowercase letter.')
      .regex(/\d/, 'Add a number.')
      .regex(/[^A-Za-z0-9]/, 'Add a symbol.'),
    confirmPassword: z.string().min(1, 'Repeat the new password.'),
  })
  .refine((values) => values.newPassword === values.confirmPassword, {
    path: ['confirmPassword'],
    message: 'Passwords do not match.',
  });
export type PasswordFormValues = z.infer<typeof passwordFormSchema>;

/** Map a Zod error to `{ field: firstMessage }` for inline form errors. */
export function fieldErrors(error: z.ZodError): Record<string, string> {
  const result: Record<string, string> = {};
  for (const issue of error.issues) {
    const key = issue.path[0];
    if (typeof key === 'string' && !result[key]) result[key] = issue.message;
  }
  return result;
}
