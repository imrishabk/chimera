import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { LoginForm } from '@/components/auth/LoginForm';
import { Composer } from '@/components/chat/Composer';
import { Message } from '@/components/chat/Message';
import { SourcesPanel } from '@/components/chat/SourcesPanel';
import { JobLedger } from '@/components/ingest/JobLedger';
import { statusTone } from '@/components/ingest/JobStatus';

describe('LoginForm', () => {
  it('shows inline errors instead of submitting empty fields', async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    render(<LoginForm />);
    await userEvent.click(screen.getByTestId('login-submit'));
    expect(await screen.findByText('Enter your username.')).toBeInTheDocument();
    expect(screen.getByText('Enter your password.')).toBeInTheDocument();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('shows the server message verbatim on failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response('{"success":false,"error":["invalid username or password"]}', { status: 401 }),
      ),
    );
    render(<LoginForm />);
    await userEvent.type(screen.getByTestId('login-username'), 'ada');
    await userEvent.type(screen.getByTestId('login-password'), 'wrong');
    await userEvent.click(screen.getByTestId('login-submit'));
    expect(await screen.findByTestId('login-error')).toHaveTextContent('invalid username or password');
  });
});

describe('Composer', () => {
  it('sends on Enter and keeps Shift+Enter for new lines', async () => {
    const onSend = vi.fn();
    render(<Composer streaming={false} onSend={onSend} onStop={() => {}} />);
    const input = screen.getByTestId('composer-input');
    await userEvent.type(input, 'line one{Shift>}{Enter}{/Shift}line two');
    expect(onSend).not.toHaveBeenCalled();
    await userEvent.type(input, '{Enter}');
    expect(onSend).toHaveBeenCalledWith('line one\nline two');
    expect(input).toHaveValue('');
  });

  it('offers Stop while streaming', async () => {
    const onStop = vi.fn();
    render(<Composer streaming onSend={() => {}} onStop={onStop} />);
    await userEvent.click(screen.getByTestId('composer-stop'));
    expect(onStop).toHaveBeenCalled();
  });

  it('explains why it is disabled', () => {
    render(
      <Composer streaming={false} disabled disabledReason="Create or choose a session first." onSend={() => {}} onStop={() => {}} />,
    );
    expect(screen.getByText('Create or choose a session first.')).toBeInTheDocument();
    expect(screen.getByTestId('composer-input')).toBeDisabled();
  });
});

describe('Message', () => {
  it('renders citations as buttons and never renders raw HTML', async () => {
    const onCitation = vi.fn();
    const { container } = render(
      <Message
        message={{ role: 'assistant', content: 'The sky is blue [1]. <script>alert(1)</script>' }}
        onCitation={onCitation}
      />,
    );
    await userEvent.click(screen.getByTestId('citation-1'));
    expect(onCitation).toHaveBeenCalledWith(1);
    expect(container.querySelector('script')).toBeNull();
  });
});

describe('SourcesPanel', () => {
  it('lists sources with names and scores', () => {
    render(
      <SourcesPanel
        sources={[{ content: 'Passage text', metadata: { source: 'report.pdf' }, score: 0.82 }]}
      />,
    );
    expect(screen.getByText('report.pdf')).toBeInTheDocument();
    expect(screen.getByText('Passage text')).toBeInTheDocument();
  });

  it('has an empty state', () => {
    render(<SourcesPanel sources={[]} />);
    expect(screen.getByText(/appear here/)).toBeInTheDocument();
  });
});

describe('JobLedger', () => {
  it('shows the empty copy', () => {
    render(<JobLedger jobs={[]} loading={false} />);
    expect(screen.getByTestId('jobs-empty')).toHaveTextContent('Nothing ingested yet');
  });

  it('renders a row per job with status label and error', () => {
    render(
      <JobLedger
        loading={false}
        jobs={[
          { id: 'a1', status: 'completed', doc_count: 3, file_name: 'notes.md', created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:05Z' },
          { id: 'b2', status: 'failed', doc_count: 0, source: 'https://x.example', error: 'fetch blocked' },
        ]}
      />,
    );
    expect(screen.getAllByTestId('job-row')).toHaveLength(2);
    expect(screen.getByText('Completed')).toBeInTheDocument();
    expect(screen.getByText('fetch blocked')).toBeInTheDocument();
    expect(statusTone('PROCESSING')).toBe('processing');
  });
});
