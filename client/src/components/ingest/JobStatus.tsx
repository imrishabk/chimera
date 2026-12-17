const LABELS: Record<string, string> = {
  pending: 'Pending',
  queued: 'Pending',
  processing: 'Processing',
  running: 'Processing',
  in_progress: 'Processing',
  completed: 'Completed',
  done: 'Completed',
  success: 'Completed',
  failed: 'Failed',
  error: 'Failed',
};

export function statusTone(status: string): 'pending' | 'processing' | 'completed' | 'failed' {
  const label = LABELS[status.toLowerCase()] ?? 'Pending';
  if (label === 'Processing') return 'processing';
  if (label === 'Completed') return 'completed';
  if (label === 'Failed') return 'failed';
  return 'pending';
}

export function statusLabel(status: string): string {
  return LABELS[status.toLowerCase()] ?? status;
}

/** Status is a dot plus a text label, never colour alone. */
export function JobStatus({ status }: { status: string }) {
  return (
    <span className={`status status--${statusTone(status)}`} data-testid="job-status">
      <span className="dot" aria-hidden="true" />
      {statusLabel(status)}
    </span>
  );
}

export default JobStatus;
