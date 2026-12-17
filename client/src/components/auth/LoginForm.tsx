import { useEffect, useId, useState, type FormEvent } from 'react';
import { isApiError, toUserMessage } from '@/lib/api';
import { login, postLoginTarget } from '@/lib/auth';
import { navigateTo, safeNext } from '@/lib/navigation';
import { fieldErrors, loginFormSchema } from '@/lib/schemas';
import { useAuth } from '@/hooks/useAuth';
import { Button } from '../ui/Button';
import { Field, TextInput } from '../ui/Field';
import { LoadingLine } from '../ui/LoadingLine';

function readNext(): string | undefined {
  if (typeof window === 'undefined') return undefined;
  const raw = new URLSearchParams(window.location.search).get('next');
  return raw ? safeNext(raw) : undefined;
}

export function LoginForm() {
  const auth = useAuth();
  const [next] = useState(readNext);
  const [values, setValues] = useState({ username: '', password: '' });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [serverErrors, setServerErrors] = useState<string[]>([]);
  const [submitting, setSubmitting] = useState(false);
  const uid = useId();

  const redirectTarget = postLoginTarget(next);

  useEffect(() => {
    if (auth.status === 'authenticated' || auth.status === 'degraded') {
      navigateTo(redirectTarget);
    }
  }, [auth.status, redirectTarget]);

  const update = (field: 'username' | 'password', value: string): void => {
    setValues((previous) => ({ ...previous, [field]: value }));
    setErrors((previous) => {
      if (!previous[field]) return previous;
      const nextErrors = { ...previous };
      delete nextErrors[field];
      return nextErrors;
    });
  };

  const onSubmit = async (event: FormEvent<HTMLFormElement>): Promise<void> => {
    event.preventDefault();
    setServerErrors([]);
    const parsed = loginFormSchema.safeParse(values);
    if (!parsed.success) {
      setErrors(fieldErrors(parsed.error));
      return;
    }
    setErrors({});
    setSubmitting(true);
    try {
      await login(parsed.data);
      navigateTo(redirectTarget);
    } catch (error) {
      setServerErrors(isApiError(error) ? error.errors : [toUserMessage(error)]);
    } finally {
      setSubmitting(false);
    }
  };

  if (auth.status === 'authenticated' || auth.status === 'degraded') {
    return <LoadingLine label="Taking you to your desk" />;
  }

  return (
    <div className="auth-panel reveal reveal--delayed">
      <div className="auth-panel__head">
        <h2 className="auth-panel__title">Sign in</h2>
        <p className="auth-panel__sub">Return to your sessions, sources, and open questions.</p>
      </div>

      {serverErrors.length > 0 ? (
        <ul className="error-list" role="alert" data-testid="login-error">
          {serverErrors.map((message) => (
            <li key={message}>{message}</li>
          ))}
        </ul>
      ) : null}

      <form className="stack gap-4" onSubmit={onSubmit} noValidate>
        <Field id={`${uid}-username`} label="Username" error={errors.username}>
          <TextInput
            id={`${uid}-username`}
            name="username"
            autoComplete="username"
            value={values.username}
            onChange={(event) => update('username', event.target.value)}
            invalid={Boolean(errors.username)}
            aria-describedby={errors.username ? `${uid}-username-error` : undefined}
            autoFocus
            data-testid="login-username"
          />
        </Field>

        <Field id={`${uid}-password`} label="Password" error={errors.password}>
          <TextInput
            id={`${uid}-password`}
            name="password"
            type="password"
            autoComplete="current-password"
            value={values.password}
            onChange={(event) => update('password', event.target.value)}
            invalid={Boolean(errors.password)}
            aria-describedby={errors.password ? `${uid}-password-error` : undefined}
            data-testid="login-password"
          />
        </Field>

        <Button type="submit" variant="primary" block loading={submitting} data-testid="login-submit">
          Sign in
        </Button>
      </form>

      <p className="auth-panel__foot">
        New here?{' '}
        <a href={next ? `/register?next=${encodeURIComponent(next)}` : '/register'}>
          Create an account
        </a>
        .
      </p>
    </div>
  );
}

export default LoginForm;
