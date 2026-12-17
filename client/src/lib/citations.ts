export type CitationPart =
  | { type: 'text'; value: string }
  | { type: 'citation'; index: number; value: string };

const CITATION_PATTERN = /\[(?:Source\s+)?(\d{1,2})\]/gi;

/**
 * Split model text into plain runs and citation markers. Supports both the
 * canonical `[1]` form and the prompt-compatible `[Source 1]` form.
 */
export function splitCitations(text: string): CitationPart[] {
  const parts: CitationPart[] = [];
  let lastIndex = 0;
  CITATION_PATTERN.lastIndex = 0;

  let match = CITATION_PATTERN.exec(text);
  while (match) {
    const index = Number.parseInt(match[1] ?? '', 10);
    if (Number.isFinite(index) && index > 0) {
      if (match.index > lastIndex) {
        parts.push({ type: 'text', value: text.slice(lastIndex, match.index) });
      }
      parts.push({ type: 'citation', index, value: match[0] });
      lastIndex = match.index + match[0].length;
    }
    match = CITATION_PATTERN.exec(text);
  }

  if (lastIndex < text.length) {
    parts.push({ type: 'text', value: text.slice(lastIndex) });
  }
  if (parts.length === 0) parts.push({ type: 'text', value: text });
  return parts;
}

/** Citation indices present in an answer, de-duplicated and in order. */
export function citationIndices(text: string): number[] {
  const seen = new Set<number>();
  for (const part of splitCitations(text)) {
    if (part.type === 'citation') seen.add(part.index);
  }
  return [...seen].sort((a, b) => a - b);
}
