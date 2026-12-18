import { useIngestionJobs } from '@/hooks/useIngestionJobs';
import { formatRelative } from '@/lib/format';
import { withSession } from '@/lib/session-param';
import { RequireAuth } from '../auth/RequireAuth';
import { Button } from '../ui/Button';
import { EmptyState } from '../ui/EmptyState';
import { JobLedger } from './JobLedger';
import { SessionPicker, useSelectedSession } from './SessionPicker';
import { UploadDropzone } from './UploadDropzone';
import { UrlFetchForm } from './UrlFetchForm';

function Dashboard() {
  const state = useSelectedSession();
  const { selectedId, sessions } = state;
  const jobs = useIngestionJobs(selectedId);

  return (
    <div className="page page--dashboard reveal">
      <header className="page-head">
        <div className="page-head__text">
          <h1 className="page-title">Ingestion</h1>
          <p className="page-lede muted">
            Add files and web pages to a session. Chat and Query answer from what you ingest here.
          </p>
        </div>
        {selectedId ? (
          <a className="btn" href={withSession('/chat', selectedId)}>
            Ask in chat →
          </a>
        ) : null}
      </header>

      <SessionPicker state={state} />

      {!sessions.loading && sessions.sessions.length === 0 ? (
        <EmptyState
          title="No sessions yet"
          actions={
            <Button variant="primary" onClick={() => void state.create()} loading={state.creating}>
              New session
            </Button>
          }
        >
          Start a session to keep sources and answers together.
        </EmptyState>
      ) : (
        <>
          <div className="ingest-grid">
            <UploadDropzone sessionId={selectedId} onUploaded={jobs.refresh} />
            <UrlFetchForm sessionId={selectedId} onQueued={jobs.refresh} />
          </div>

          <section className="section" aria-labelledby="jobs-title">
            <div className="section__head">
              <h2 className="section__title" id="jobs-title">
                Jobs
              </h2>
              <div className="poll-note subtle mono" aria-live="polite">
                {jobs.polling ? <span className="spinner" aria-hidden="true" /> : null}
                {jobs.polling
                  ? 'Watching active jobs'
                  : jobs.lastUpdated
                    ? `Updated ${formatRelative(new Date(jobs.lastUpdated).toISOString())}`
                    : null}
                <Button size="sm" variant="ghost" onClick={jobs.refresh}>
                  Refresh
                </Button>
              </div>
            </div>
            {jobs.error ? (
              <p className="notice notice--error" role="alert">
                {jobs.error}
              </p>
            ) : null}
            <JobLedger jobs={jobs.jobs} loading={jobs.loading} onChanged={jobs.refresh} />
          </section>
        </>
      )}
    </div>
  );
}

export function DashboardApp() {
  return (
    <RequireAuth>
      <Dashboard />
    </RequireAuth>
  );
}

export default DashboardApp;
