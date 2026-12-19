import { useEffect, useState } from 'react';
import { api, toUserMessage } from '@/lib/api';
import { endpoints } from '@/lib/endpoints';
import { formatBytes, formatDateTime, formatDuration, shortId } from '@/lib/format';
import { ingestJobSchema, type IngestJob } from '@/lib/schemas';
import { Button } from '../ui/Button';
import { Dialog } from '../ui/Dialog';
import { LoadingLine } from '../ui/LoadingLine';
import { isActiveStatus } from '@/hooks/useIngestionJobs';
import { JobStatus } from './JobStatus';

function jobSource(job: IngestJob): string {
  return job.file_name || job.source || 'Pasted text';
}

function jobEnd(job: IngestJob): string | null | undefined {
  return isActiveStatus(job.status) ? null : job.updated_at;
}

export function JobDetail({
  jobId,
  onClose,
  onDeleted,
}: {
  jobId: string | null;
  onClose: () => void;
  onDeleted?: () => void;
}) {
  const [job, setJob] = useState<IngestJob | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [confirming, setConfirming] = useState(false);
  const [deleting, setDeleting] = useState(false);

  useEffect(() => setConfirming(false), [jobId]);

  const remove = async (): Promise<void> => {
    if (!jobId) return;
    setDeleting(true);
    setError(null);
    try {
      await api.delete(endpoints.deleteJob(jobId));
      onDeleted?.();
      onClose();
    } catch (deleteError) {
      setError(toUserMessage(deleteError));
    } finally {
      setDeleting(false);
    }
  };

  useEffect(() => {
    if (!jobId) return;
    const controller = new AbortController();
    setJob(null);
    setError(null);
    api
      .get<unknown>(endpoints.job(jobId), { signal: controller.signal })
      .then((raw) => setJob(ingestJobSchema.parse(raw)))
      .catch((loadError: unknown) => {
        if (!controller.signal.aborted) setError(toUserMessage(loadError));
      });
    return () => controller.abort();
  }, [jobId]);

  const rows: [string, string][] = job
    ? [
        ['Job', job.id],
        ['Source', jobSource(job)],
        ['Type', job.source_type || job.mime_type || '—'],
        ['Size', formatBytes(job.file_size)],
        ['Documents', String(job.doc_count)],
        ['Started', formatDateTime(job.created_at)],
        ['Updated', formatDateTime(job.updated_at)],
        ['Duration', formatDuration(job.created_at, jobEnd(job))],
        ['Checksum', job.checksum ? shortId(job.checksum, 16) : '—'],
      ]
    : [];

  return (
    <Dialog open={jobId !== null} onClose={onClose} title="Ingestion job" variant="drawer" testId="job-detail">
      {error ? (
        <p className="notice notice--error" role="alert">
          {error}
        </p>
      ) : null}
      {!job && !error ? <LoadingLine label="Loading job" /> : null}
      {job ? (
        <div className="job-detail">
          <JobStatus status={job.status} />
          <dl className="job-detail__grid">
            {rows.map(([key, value]) => (
              <div key={key} style={{ display: 'contents' }}>
                <dt className="job-detail__key subtle">{key}</dt>
                <dd className="job-detail__value mono">{value}</dd>
              </div>
            ))}
          </dl>
          {job.error ? (
            <div className="job-detail__error" role="alert">
              <strong>What went wrong:</strong> {job.error}
              <p className="subtle" style={{ marginTop: 6 }}>
                Fix the file or link and ingest it again.
              </p>
            </div>
          ) : null}
          {isActiveStatus(job.status) ? (
            <p className="subtle">This job is still running. You can delete it once it finishes.</p>
          ) : confirming ? (
            <div className="stack gap-3" role="group" aria-label="Confirm delete">
              <p>
                Delete this job? Its passages are removed from search, so chat and query stop
                citing {jobSource(job)}. This cannot be undone.
              </p>
              <div className="form-actions">
                <Button
                  variant="danger"
                  loading={deleting}
                  onClick={() => void remove()}
                  data-testid="confirm-delete-job"
                >
                  Delete job
                </Button>
                <Button onClick={() => setConfirming(false)}>Keep it</Button>
              </div>
            </div>
          ) : (
            <div className="form-actions">
              <Button variant="danger" onClick={() => setConfirming(true)} data-testid="delete-job">
                Delete job
              </Button>
            </div>
          )}
        </div>
      ) : null}
    </Dialog>
  );
}

export interface JobLedgerProps {
  jobs: IngestJob[];
  loading: boolean;
  onChanged?: () => void;
}

export function JobLedger({ jobs, loading, onChanged }: JobLedgerProps) {
  const [openJob, setOpenJob] = useState<string | null>(null);

  if (loading && jobs.length === 0) return <LoadingLine label="Loading jobs" />;

  if (jobs.length === 0) {
    return (
      <p className="ledger__empty muted" data-testid="jobs-empty">
        Nothing ingested yet. Drop a file to begin.
      </p>
    );
  }

  return (
    <>
      <div className="job-ledger-wrap">
        <table className="ledger ledger--jobs" data-testid="job-ledger">
          <thead>
            <tr>
              <th className="col-status" scope="col">Status</th>
              <th className="col-source" scope="col">Source</th>
              <th className="col-files" scope="col">Size</th>
              <th className="col-docs" scope="col">Docs</th>
              <th className="col-started" scope="col">Started</th>
              <th className="col-duration" scope="col">Duration</th>
              <th scope="col">Error</th>
            </tr>
          </thead>
          <tbody>
            {jobs.map((job) => (
              <tr key={job.id} data-testid="job-row">
                <td className="col-status">
                  <JobStatus status={job.status} />
                </td>
                <td className="col-source">
                  <div className="ledger__source">
                    <button
                      type="button"
                      className="ledger__row-button"
                      onClick={() => setOpenJob(job.id)}
                      title="Show job details"
                    >
                      {jobSource(job)}
                    </button>
                    <span className="ledger__source-sub mono subtle">{shortId(job.id)}</span>
                  </div>
                </td>
                <td className="col-files mono">{formatBytes(job.file_size)}</td>
                <td className="col-docs mono">{job.doc_count}</td>
                <td className="col-started mono">{formatDateTime(job.created_at)}</td>
                <td className="col-duration mono">{formatDuration(job.created_at, jobEnd(job))}</td>
                <td>{job.error ? <span className="ledger__error">{job.error}</span> : null}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <JobDetail jobId={openJob} onClose={() => setOpenJob(null)} onDeleted={onChanged} />
    </>
  );
}

export default JobLedger;
