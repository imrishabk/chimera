import { useEffect, useId, useState, type FormEvent } from 'react';
import { isApiError, toUserMessage } from '@/lib/api';
import { login, postLoginTarget, register } from '@/lib/auth';
import { navigateTo } from '@/lib/navigation';
import { fieldErrors, registerFormSchema } from '@/lib/schemas';
import { useAuth } from '@/hooks/useAuth';
import { Button } from '../ui/Button';
import { Field, TextInput } from '../ui/Field';
import { LoadingLine } from '../ui/LoadingLine';

export function RegisterForm() {
  const auth = useAuth();
  const [next] = useState(() => {
    if (typeof window === 'undefined') return undefined;
    return new URLSearchParams(window.location.search).get('next') ?? undefined;
  });
  const [values, setValues] = useState({
    username: '',
    email: '',
    password: '',
    confirm: '',
  });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [serverErrors, setServerErrors] = useState<string[]>([]);
  const [notice, setNotice] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const uid = useId();

  const redirectTarget = postLoginTarget(next);

  useEffect(() => {
    if (auth.status === 'authenticated' || auth.status === 'degraded') {
      navigateTo(redirectTarget);
    }
  }, [auth.status, redirectTarget]);

  const update = (field: keyof typeof values, value: string): void => {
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
    setNotice(null);
    const parsed = registerFormSchema.safeParse(values);
    if (!parsed.success) {
      setErrors(fieldErrors(parsed.error));
      return;
    }
    setErrors({});
    setSubmitting(true);
    try {
      await register({
        username: parsed.data.username,
        email: parsed.data.email,
        password: parsed.data.password,
      });
      try {
        await login({ username: parsed.data.username, password: parsed.data.password });
      } catch (error) {
        setNotice('Account created. Sign in with your new credentials.');
        setServerErrors(isApiError(error) ? error.errors : [toUserMessage(error)]);
        return;
      }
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
        <h2 className="auth-panel__title">Create account</h2>
        <p className="auth-panel__sub">Start a session and keep its sources and answers together.</p>
      </div>

      {notice ? (
        <p className="notice notice--success" role="status">
          {notice}
        </p>
      ) : null}

      {serverErrors.length > 0 ? (
        <ul className="error-list" role="alert" data-testid="register-error">
          {serverErrors.map((message) => (
            <li key={message}>{message}</li>
          ))}
        </ul>
      ) : null}

      <form className="stack gap-4" onSubmit={onSubmit} noValidate>
        <Field
          id={`${uid}-username`}
          label="Username"
          hint="3–20 characters"
          error={errors.username}
        >
          <TextInput
            id={`${uid}-username`}
            name="username"
            autoComplete="username"
            value={values.username}
            onChange={(event) => update('username', event.target.value)}
            invalid={Boolean(errors.username)}
            aria-describedby={errors.username ? `${uid}-username-error` : undefined}
            autoFocus
            data-testid="register-username"
          />
        </Field>

        <Field id={`${uid}-email`} label="Email" error={errors.email}>
          <TextInput
            id={`${uid}-email`}
            name="email"
            type="email"
            autoComplete="email"
            value={values.email}
            onChange={(event) => update('email', event.target.value)}
            invalid={Boolean(errors.email)}
            aria-describedby={errors.email ? `${uid}-email-error` : undefined}
            data-testid="register-email"
          />
        </Field>

        <Field
          id={`${uid}-password`}
          label="Password"
          hint="8+ characters, upper and lower case, a number, a symbol"
          error={errors.password}
        >
          <TextInput
            id={`${uid}-password`}
            name="password"
            type="password"
            autoComplete="new-password"
            value={values.password}
            onChange={(event) => update('password', event.target.value)}
            invalid={Boolean(errors.password)}
            aria-describedby={errors.password ? `${uid}-password-error` : undefined}
            data-testid="register-password"
          />
        </Field>

        <Field id={`${uid}-confirm`} label="Confirm password" error={errors.confirm}>
          <TextInput
            id={`${uid}-confirm`}
            name="confirm"
            type="password"
            autoComplete="new-password"
            value={values.confirm}
            onChange={(event) => update('confirm', event.target.value)}
            invalid={Boolean(errors.confirm)}
            aria-describedby={errors.confirm ? `${uid}-confirm-error` : undefined}
            data-testid="register-confirm"
          />
        </Field>

        <Button
          type="submit"
          variant="primary"
          block
          loading={submitting}
          data-testid="register-submit"
        >
          Create account
        </Button>
      </form>

      <p className="auth-panel__foot">
        Already have an account?{' '}
        <a href={next ? `/login?next=${encodeURIComponent(next)}` : '/login'}>Sign in</a>.
      </p>
    </div>
  );
}

export default RegisterForm;
