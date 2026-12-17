import { describe, expect, it, vi } from 'vitest';
import { dispatchFrame, SSEParser, TokenBatcher } from '@/lib/stream';

describe('SSEParser', () => {
  it('parses frames split across chunks', () => {
    const parser = new SSEParser();
    expect(parser.push('data: {"token":"he')).toEqual([]);
    const frames = parser.push('llo"}\n\nevent: done\ndata: {}\n\n');
    expect(frames).toEqual([
      { event: 'message', data: '{"token":"hello"}' },
      { event: 'done', data: '{}' },
    ]);
  });

  it('accepts CRLF boundaries and ignores comments', () => {
    const parser = new SSEParser();
    const frames = parser.push(': keepalive\r\n\r\nevent: meta\r\ndata: {"sources":[]}\r\n\r\n');
    expect(frames).toEqual([{ event: 'meta', data: '{"sources":[]}' }]);
  });

  it('flushes a trailing frame without a blank line', () => {
    const parser = new SSEParser();
    parser.push('data: tail');
    expect(parser.flush()).toEqual([{ event: 'message', data: 'tail' }]);
  });
});

describe('dispatchFrame', () => {
  it('routes token, meta, done and error events', () => {
    const handlers = {
      onToken: vi.fn(),
      onMeta: vi.fn(),
      onDone: vi.fn(),
      onError: vi.fn(),
    };
    const flush = vi.fn();
    expect(dispatchFrame({ event: 'message', data: '{"token":"a"}' }, handlers, flush)).toBeNull();
    expect(handlers.onToken).toHaveBeenCalledWith(expect.objectContaining({ token: 'a' }));

    dispatchFrame(
      { event: 'meta', data: '{"sources":[{"content":"x","metadata":{"source":"a.txt"},"score":0.9}]}' },
      handlers,
      flush,
    );
    expect(handlers.onMeta.mock.calls[0]?.[0].sources[0].content).toBe('x');

    expect(dispatchFrame({ event: 'done', data: '{}' }, handlers, flush)).toBe('done');
    expect(dispatchFrame({ event: 'error', data: '{"error":"boom"}' }, handlers, flush)).toBe('error');
    expect(handlers.onError).toHaveBeenCalledWith('boom');
    expect(flush).toHaveBeenCalled();
  });

  it('treats a done flag in a token frame as terminal', () => {
    const onDone = vi.fn();
    const result = dispatchFrame({ event: 'message', data: '{"done":true}' }, { onDone }, () => {});
    expect(result).toBe('done');
    expect(onDone).toHaveBeenCalled();
  });

  it('ignores unknown events', () => {
    const onToken = vi.fn();
    expect(dispatchFrame({ event: 'mystery', data: '{"token":"x"}' }, { onToken }, () => {})).toBeNull();
    expect(onToken).not.toHaveBeenCalled();
  });
});

describe('TokenBatcher', () => {
  it('coalesces pushes into one flush', () => {
    vi.useFakeTimers();
    const out = vi.fn();
    const batcher = new TokenBatcher(out, 30);
    batcher.push('a');
    batcher.push('b');
    expect(out).not.toHaveBeenCalled();
    vi.advanceTimersByTime(31);
    expect(out).toHaveBeenCalledWith('ab');
    batcher.dispose();
    vi.useRealTimers();
  });
});
