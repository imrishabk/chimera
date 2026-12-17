import { formatBytes } from './format';

/* Mirrors the worker's upload limits (MAX_UPLOAD_* in .env.example). */
export const MAX_FILE_BYTES = 25 * 1024 * 1024;
export const MAX_TOTAL_BYTES = 100 * 1024 * 1024;
export const MAX_FILES = 10;

export const ACCEPTED_EXTENSIONS = [
  '.pdf',
  '.txt',
  '.md',
  '.markdown',
  '.html',
  '.htm',
  '.docx',
  '.pptx',
  '.csv',
] as const;

export function extensionOf(name: string): string {
  const dot = name.lastIndexOf('.');
  return dot === -1 ? '' : name.slice(dot).toLowerCase();
}

export interface FileCheck {
  accepted: File[];
  errors: string[];
}

/** Validate a batch before upload so people get a specific next action. */
export function checkFiles(files: File[]): FileCheck {
  const errors: string[] = [];
  const accepted: File[] = [];

  if (files.length > MAX_FILES) {
    errors.push(`Choose at most ${MAX_FILES} files at a time. You chose ${files.length}.`);
    return { accepted, errors };
  }

  let total = 0;
  for (const file of files) {
    const extension = extensionOf(file.name);
    if (!ACCEPTED_EXTENSIONS.includes(extension as (typeof ACCEPTED_EXTENSIONS)[number])) {
      errors.push(
        `${file.name}: ${extension || 'files without an extension'} is not supported. Use ${ACCEPTED_EXTENSIONS.join(', ')}.`,
      );
      continue;
    }
    if (file.size === 0) {
      errors.push(`${file.name}: the file is empty.`);
      continue;
    }
    if (file.size > MAX_FILE_BYTES) {
      errors.push(
        `${file.name}: file is larger than ${formatBytes(MAX_FILE_BYTES)}. Choose a smaller file.`,
      );
      continue;
    }
    total += file.size;
    accepted.push(file);
  }

  if (total > MAX_TOTAL_BYTES) {
    errors.push(
      `The files add up to ${formatBytes(total)}, over the ${formatBytes(MAX_TOTAL_BYTES)} limit. Upload them in smaller batches.`,
    );
    return { accepted: [], errors };
  }

  return { accepted, errors };
}

export function parseUrlList(text: string): { urls: string[]; invalid: string[] } {
  const urls: string[] = [];
  const invalid: string[] = [];
  for (const line of text.split(/\r?\n/)) {
    const value = line.trim();
    if (!value) continue;
    try {
      const url = new URL(value);
      if (url.protocol !== 'http:' && url.protocol !== 'https:') throw new Error('scheme');
      if (!urls.includes(url.toString())) urls.push(url.toString());
    } catch {
      invalid.push(value);
    }
  }
  return { urls, invalid };
}
