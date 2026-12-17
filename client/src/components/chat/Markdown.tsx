import { Fragment, isValidElement, type ReactNode } from 'react';
import ReactMarkdown, { type Components } from 'react-markdown';
import rehypeSanitize from 'rehype-sanitize';
import remarkGfm from 'remark-gfm';
import { splitCitations } from '@/lib/citations';
import { CitationChip } from './CitationChip';

export interface MarkdownProps {
  children: string;
  onCitation?: (index: number) => void;
  activeCitation?: number | null;
}

function decorate(
  children: ReactNode,
  onCitation: ((index: number) => void) | undefined,
  active: number | null | undefined,
): ReactNode {
  if (!onCitation) return children;

  if (typeof children === 'string') {
    const parts = splitCitations(children);
    if (parts.length === 1 && parts[0]?.type === 'text') return children;
    return parts.map((part, index) =>
      part.type === 'citation' ? (
        <CitationChip
          key={`citation-${index}`}
          index={part.index}
          active={active === part.index}
          onSelect={onCitation}
        />
      ) : (
        <Fragment key={`text-${index}`}>{part.value}</Fragment>
      ),
    );
  }

  if (Array.isArray(children)) {
    return children.map((child, index) => (
      <Fragment key={index}>
        {typeof child === 'string' ? decorate(child, onCitation, active) : child}
      </Fragment>
    ));
  }

  return children;
}

/**
 * Sanitised GFM markdown. Raw HTML is never enabled: react-markdown treats it
 * as text and rehype-sanitize is the second gate. Images are not fetched;
 * remote content is shown as a link-free placeholder.
 */
export function Markdown({ children, onCitation, activeCitation }: MarkdownProps) {
  const components: Components = {
    p({ children: content }) {
      return <p>{decorate(content, onCitation, activeCitation)}</p>;
    },
    li({ children: content }) {
      return <li>{decorate(content, onCitation, activeCitation)}</li>;
    },
    td({ children: content }) {
      return <td>{decorate(content, onCitation, activeCitation)}</td>;
    },
    th({ children: content }) {
      return <th>{decorate(content, onCitation, activeCitation)}</th>;
    },
    blockquote({ children: content }) {
      return <blockquote>{decorate(content, onCitation, activeCitation)}</blockquote>;
    },
    h1({ children: content }) {
      return <h1>{decorate(content, onCitation, activeCitation)}</h1>;
    },
    h2({ children: content }) {
      return <h2>{decorate(content, onCitation, activeCitation)}</h2>;
    },
    h3({ children: content }) {
      return <h3>{decorate(content, onCitation, activeCitation)}</h3>;
    },
    h4({ children: content }) {
      return <h4>{decorate(content, onCitation, activeCitation)}</h4>;
    },
    a({ href, children: content, ...rest }) {
      const external = typeof href === 'string' && /^https?:\/\//i.test(href);
      return (
        <a
          {...rest}
          href={href}
          {...(external ? { target: '_blank', rel: 'noopener noreferrer' } : {})}
        >
          {content}
        </a>
      );
    },
    img({ src, alt }) {
      return (
        <span className="muted">
          [Image omitted{alt ? `: ${alt}` : src ? `: ${String(src)}` : ''}]
        </span>
      );
    },
    input(props) {
      return <input {...props} disabled readOnly />;
    },
  };

  return (
    <div className="prose">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[rehypeSanitize]}
        components={components}
        skipHtml
      >
        {children}
      </ReactMarkdown>
    </div>
  );
}

export default Markdown;
