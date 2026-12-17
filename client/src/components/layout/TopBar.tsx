import { useAuth } from '@/hooks/useAuth';
import ThemeToggle from './ThemeToggle';

const NAV = [
  { key: 'chat', label: 'Chat', href: '/chat' },
  { key: 'dashboard', label: 'Ingestion', href: '/dashboard' },
  { key: 'query', label: 'Query', href: '/query' },
] as const;

export interface TopBarProps {
  current?: 'chat' | 'dashboard' | 'query' | 'settings';
}

export function TopBar({ current }: TopBarProps) {
  const auth = useAuth();
  const accountName =
    auth.user?.username ||
    (auth.status === 'loading' ? 'Loading…' : auth.status === 'anonymous' ? 'Sign in' : 'Account');

  return (
    <header className="topbar">
      <a className="wordmark" href="/chat" aria-label="Chimera — go to chat">
        <span className="wordmark__mark" aria-hidden="true">
          C
        </span>
        <span className="wordmark__text">Chimera</span>
      </a>

      <nav className="topbar__nav" aria-label="Main">
        {NAV.map((item) => (
          <a
            key={item.key}
            className="nav-link"
            href={item.href}
            aria-current={current === item.key ? 'page' : undefined}
          >
            {item.label}
          </a>
        ))}
      </nav>

      <div className="topbar__right">
        <span className="topbar__divider" aria-hidden="true" />
        <a
          className="topbar__account"
          href="/settings"
          title={accountName}
          data-testid="account-name"
        >
          <span>{accountName}</span>
        </a>
        <ThemeToggle />
      </div>
    </header>
  );
}

export default TopBar;
