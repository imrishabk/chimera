import { useEffect, type ReactNode } from 'react';
import { isSigningOut } from '@/lib/auth';
import { loginUrl } from '@/lib/navigation';
import { useAuth } from '@/hooks/useAuth';
import { LoadingLine } from '../ui/LoadingLine';

/**
 * Client-side guard for statically rendered pages. The token is validated by
 * ensureAuthBoot(); absent/invalid tokens go to /login?next=<current>.
 */
export function RequireAuth({ children }: { children: ReactNode }) {
  const auth = useAuth();

  useEffect(() => {
    if (auth.status !== 'anonymous' || typeof window === 'undefined') return;
    if (isSigningOut()) return;
    const next = `${window.location.pathname}${window.location.search}`;
    window.location.assign(loginUrl(next));
  }, [auth.status]);

  if (auth.status === 'loading') {
    return (
      <div className="page">
        <LoadingLine label="Opening your desk" />
      </div>
    );
  }

  if (auth.status === 'anonymous') {
    return (
      <div className="page">
        <LoadingLine label="Redirecting to sign in" />
      </div>
    );
  }

  return <>{children}</>;
}

export default RequireAuth;
