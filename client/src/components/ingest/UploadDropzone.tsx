import { useId, useRef, useState, type DragEvent } from 'react';
import { isAbortError, isApiError, toUserMessage, uploadFiles } from '@/lib/api';
import { formatBytes } from '@/lib/format';
import { ACCEPTED_EXTENSIONS, checkFiles, MAX_FILE_BYTES, MAX_FILES } from '@/lib/upload-rules';
import { Button } from '../ui/Button';

export interface UploadDropzoneProps {
  sessionId?: string;
  onUploaded: () => void;
}

export function UploadDropzone({ sessionId, onUploaded }: UploadDropzoneProps) {
  const inputId = useId();
  const inputRef = useRef<HTMLInputElement>(null);
  const abortRef = useRef<AbortController | null>(null);
  const [files, setFiles] = useState<File[]>([]);
  const [errors, setErrors] = useState<string[]>([]);
  const [dragging, setDragging] = useState(false);
  const [progress, setProgress] = useState<number | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const uploading = progress !== null;
  const disabled = !sessionId || uploading;

  const choose = (list: FileList | null): void => {
    if (!list) return;
    const check = checkFiles(Array.from(list));
    setFiles(check.accepted);
    setErrors(check.errors);
    setNotice(null);
  };

  const onDrop = (event: DragEvent<HTMLLabelElement>): void => {
    event.preventDefault();
    setDragging(false);
    if (disabled) return;
    choose(event.dataTransfer.files);
  };

  const upload = async (): Promise<void> => {
    if (!sessionId || files.length === 0) return;
    const controller = new AbortController();
    abortRef.current = controller;
    setErrors([]);
    setNotice(null);
    setProgress(0);
    try {
      const job = await uploadFiles<{ status?: string } | null>(sessionId, files, {
        signal: controller.signal,
        onProgress: ({ percent }) => setProgress(percent),
      });
      const name = files.length === 1 ? (files[0]?.name ?? 'File') : `${files.length} files`;
      // The worker deduplicates by content hash and returns the existing job.
      setNotice(
        job?.status === 'completed'
          ? `Already ingested: ${name} is in this session.`
          : `${name} queued for ingestion.`,
      );
      setFiles([]);
      if (inputRef.current) inputRef.current.value = '';
      onUploaded();
    } catch (error) {
      if (isAbortError(error)) {
        setNotice('Upload cancelled.');
      } else if (isApiError(error) && error.status === 409) {
        setNotice('Already ingested: this session already has a file with identical content.');
        setFiles([]);
      } else {
        setErrors([`Upload failed: ${toUserMessage(error)}`]);
      }
    } finally {
      abortRef.current = null;
      setProgress(null);
    }
  };

  return (
    <section className="panel" aria-labelledby={`${inputId}-title`}>
      <div className="panel__head">
        <h2 className="panel__title" id={`${inputId}-title`}>
          Upload files
        </h2>
        <span className="panel__note subtle mono">
          ≤ {MAX_FILES} files · {formatBytes(MAX_FILE_BYTES)} each
        </span>
      </div>

      <label
        className={`dropzone${dragging ? ' dropzone--active' : ''}`}
        htmlFor={inputId}
        onDragOver={(event) => {
          event.preventDefault();
          if (!disabled) setDragging(true);
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={onDrop}
        aria-disabled={disabled || undefined}
        data-testid="dropzone"
      >
        <span className="dropzone__title">
          {sessionId ? 'Drop files here or choose files' : 'Choose a session first'}
        </span>
        <span className="dropzone__hint subtle">{ACCEPTED_EXTENSIONS.join(' ')}</span>
        <input
          ref={inputRef}
          id={inputId}
          className="dropzone__input"
          type="file"
          multiple
          accept={ACCEPTED_EXTENSIONS.join(',')}
          disabled={disabled}
          onChange={(event) => choose(event.target.files)}
          data-testid="file-input"
        />
      </label>

      {files.length > 0 ? (
        <ul className="file-queue" aria-label="Files to upload">
          {files.map((file) => (
            <li key={`${file.name}-${file.size}`}>
              <span className="file-queue__name">{file.name}</span>
              <span className="file-queue__size mono subtle">{formatBytes(file.size)}</span>
            </li>
          ))}
        </ul>
      ) : null}

      {uploading ? (
        <div className="upload-status" role="status" aria-live="polite">
          <div className="upload-status__line">
            <span>Uploading</span>
            <span className="upload-status__pct mono">{progress}%</span>
          </div>
          <div className="progress" aria-hidden="true">
            <div className="progress__bar" style={{ width: `${progress}%` }} />
          </div>
        </div>
      ) : null}

      {errors.length > 0 ? (
        <ul className="error-list" role="alert" style={{ marginTop: 12 }} data-testid="upload-errors">
          {errors.map((message) => (
            <li key={message}>{message}</li>
          ))}
        </ul>
      ) : null}

      {notice ? (
        <p className="notice notice--success" role="status" style={{ marginTop: 12 }}>
          {notice}
        </p>
      ) : null}

      <div className="form-actions" style={{ marginTop: 12 }}>
        {uploading ? (
          <Button onClick={() => abortRef.current?.abort()}>Cancel</Button>
        ) : (
          <Button
            variant="primary"
            onClick={() => void upload()}
            disabled={!sessionId || files.length === 0}
            data-testid="upload-submit"
          >
            Upload {files.length > 0 ? `${files.length} ${files.length === 1 ? 'file' : 'files'}` : ''}
          </Button>
        )}
      </div>
    </section>
  );
}

export default UploadDropzone;
