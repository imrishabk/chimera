import { useEffect, useRef, useState } from 'react';
import { formatScore, snippetText } from '@/lib/format';
import { sourceMeta, sourceName, type Source } from '@/lib/schemas';

export interface SourcesPanelProps {
  sources: Source[];
  activeIndex?: number | null;
  className?: string;
  emptyMessage?: string;
}

export function SourceCard({
  source,
  index,
  active,
}: {
  source: Source;
  index: number;
  active: boolean;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLElement>(null);
  const chapter = sourceMeta(source, 'chapter');
  const page = sourceMeta(source, 'page');
  const type = sourceMeta(source, 'source_type');

  useEffect(() => {
    if (!active) return;
    setOpen(true);
    ref.current?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
  }, [active]);

  return (
    <article
      ref={ref}
      id={`source-${index}`}
      className={`source-card${active ? ' source-card--active' : ''}`}
      data-testid="source-card"
    >
      <div className="source-card__head">
        <span className="source-card__name">{sourceName(source)}</span>
        <span className="source-card__index mono subtle">[{index}]</span>
      </div>
      <div className="source-card__meta mono subtle">
        {type ? <span>{type}</span> : null}
        {chapter ? <span>{chapter}</span> : null}
        {page ? <span>p. {page}</span> : null}
        {source.score !== undefined && source.score !== null ? (
          <span title="Similarity score">score {formatScore(source.score)}</span>
        ) : null}
      </div>
      {source.content ? (
        <p
          className={`source-card__snippet${open ? ' source-card__snippet--open' : ''}`}
          onClick={() => setOpen((value) => !value)}
        >
          {snippetText(source.content)}
        </p>
      ) : null}
    </article>
  );
}

export function SourcesPanel({
  sources,
  activeIndex,
  className = '',
  emptyMessage = 'Sources for the latest answer appear here.',
}: SourcesPanelProps) {
  return (
    <aside className={`sources-panel ${className}`} aria-label="Sources" data-testid="sources-panel">
      <div className="sources-panel__head">
        <h2 className="sources-panel__title">Sources</h2>
        <span className="sources-panel__count mono subtle">{sources.length}</span>
      </div>
      {sources.length === 0 ? (
        <p className="sources-empty muted">{emptyMessage}</p>
      ) : (
        sources.map((source, index) => (
          <SourceCard
            key={`${sourceName(source)}-${index}`}
            source={source}
            index={index + 1}
            active={activeIndex === index + 1}
          />
        ))
      )}
    </aside>
  );
}

export default SourcesPanel;
