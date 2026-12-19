import { describe, expect, it } from 'vitest';
import { citationIndices, splitCitations } from '@/lib/citations';
import { safeNext } from '@/lib/navigation';
import { normalizeRole, parseChatHistory, registerFormSchema } from '@/lib/schemas';
import { checkFiles, parseUrlList, MAX_FILE_BYTES } from '@/lib/upload-rules';

function fakeFile(name: string, size: number): File {
  const file = new File(['x'], name);
  Object.defineProperty(file, 'size', { value: size });
  return file;
}

describe('citations', () => {
  it('splits both [n] and [Source n] markers', () => {
    const parts = splitCitations('Fact [1] and more [Source 2].');
    expect(parts.filter((part) => part.type === 'citation').map((part) => part.type === 'citation' && part.index)).toEqual([1, 2]);
    expect(citationIndices('a [2] b [1] c [2]')).toEqual([1, 2]);
  });

  it('leaves plain text alone', () => {
    expect(splitCitations('no markers')).toEqual([{ type: 'text', value: 'no markers' }]);
  });
});

describe('safeNext', () => {
  it('rejects off-site targets', () => {
    expect(safeNext('//evil.example')).toBe('/chat');
    expect(safeNext('https://evil.example')).toBe('/chat');
    expect(safeNext('/query')).toBe('/query');
  });
});

describe('chat history', () => {
  it('normalises roles', () => {
    expect(normalizeRole('human')).toBe('user');
    expect(normalizeRole('AI')).toBe('assistant');
    expect(parseChatHistory([{ role: 'user', content: 'hi' }, { role: 'AI', content: 'yo' }])).toEqual([
      { role: 'user', content: 'hi' },
      { role: 'assistant', content: 'yo' },
    ]);
  });
});

describe('register form', () => {
  it('enforces the worker password policy', () => {
    const result = registerFormSchema.safeParse({
      username: 'ada',
      email: 'ada@example.com',
      password: 'password',
      confirm: 'password',
    });
    expect(result.success).toBe(false);
    expect(
      registerFormSchema.safeParse({
        username: 'ada',
        email: 'ada@example.com',
        password: 'Passw0rd!',
        confirm: 'Passw0rd!',
      }).success,
    ).toBe(true);
  });
});

describe('upload rules', () => {
  it('accepts supported files and explains rejects', () => {
    const check = checkFiles([
      fakeFile('notes.md', 10),
      fakeFile('photo.png', 10),
      fakeFile('huge.pdf', MAX_FILE_BYTES + 1),
      fakeFile('empty.txt', 0),
    ]);
    expect(check.accepted.map((file) => file.name)).toEqual(['notes.md']);
    expect(check.errors).toHaveLength(3);
  });

  it('parses and validates URL lists', () => {
    expect(parseUrlList('https://a.example/x\n\nftp://b.example\nnot a url')).toEqual({
      urls: ['https://a.example/x'],
      invalid: ['ftp://b.example', 'not a url'],
    });
  });
});

describe('snippetText', () => {
  it('strips markdown noise', async () => {
    const { snippetText } = await import('@/lib/format');
    expect(
      snippetText('# Field notes\n\nThe **mascot** is a [heron](http://x).\n\n| Year | Event |\n|---|---|\n| 2024 | Adopted |'),
    ).toBe('Field notes The mascot is a heron. Year Event 2024 Adopted');
  });
});
