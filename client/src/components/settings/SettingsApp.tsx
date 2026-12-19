import { useEffect, useId, useState, type FormEvent } from 'react';
import { useAuth } from '@/hooks/useAuth';
import { isApiError, toUserMessage } from '@/lib/api';
import { deleteAccount, logout, logoutAll, updateProfile } from '@/lib/auth';
import { formatDate } from '@/lib/format';
import { fieldErrors, passwordFormSchema, profileFormSchema } from '@/lib/schemas';
import { RequireAuth } from '../auth/RequireAuth';
import { Button } from '../ui/Button';
import { Dialog } from '../ui/Dialog';
import { Field, TextInput } from '../ui/Field';

function serverMessages(error: unknown): string[] {
  return isApiError(error) ? error.errors : [toUserMessage(error)];
}

function ProfileSection() {
  const uid = useId();
  const auth = useAuth();
  const [values, setValues] = useState({ username: '', email: '' });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [server, setServer] = useState<string[]>([]);
  const [saved, setSaved] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    setValues({ username: auth.user?.username ?? '', email: auth.user?.email ?? '' });
  }, [auth.user?.username, auth.user?.email]);

  const onSubmit = async (event: FormEvent<HTMLFormElement>): Promise<void> => {
    event.preventDefault();
    setSaved(false);
    setServer([]);
    const parsed = profileFormSchema.safeParse(values);
    if (!parsed.success) {
      setErrors(fieldErrors(parsed.error));
      return;
    }
    setErrors({});
    setSaving(true);
    try {
      await updateProfile(parsed.data);
      setSaved(true);
    } catch (error) {
      setServer(serverMessages(error));
    } finally {
      setSaving(false);
    }
  };

  return (
    <section className="section" id="profile" aria-labelledby={`${uid}-title`}>
      <div className="section__head">
        <h2 className="section__title" id={`${uid}-title`}>
          Profile
        </h2>
        {auth.user?.created_at ? (
          <span className="section__note subtle">Member since {formatDate(auth.user.created_at)}</span>
        ) : null}
      </div>
      <form className="form-grid" onSubmit={onSubmit} noValidate>
        <Field id={`${uid}-username`} label="Username" error={errors.username}>
          <TextInput
            id={`${uid}-username`}
            autoComplete="username"
            value={values.username}
            invalid={Boolean(errors.username)}
            onChange={(event) => setValues((v) => ({ ...v, username: event.target.value }))}
          />
        </Field>
        <Field id={`${uid}-email`} label="Email" error={errors.email}>
          <TextInput
            id={`${uid}-email`}
            type="email"
            autoComplete="email"
            value={values.email}
            invalid={Boolean(errors.email)}
            onChange={(event) => setValues((v) => ({ ...v, email: event.target.value }))}
          />
        </Field>
        {server.length > 0 ? (
          <ul className="error-list" role="alert">
            {server.map((message) => (
              <li key={message}>{message}</li>
            ))}
          </ul>
        ) : null}
        {saved ? (
          <p className="notice notice--success" role="status">
            Profile saved.
          </p>
        ) : null}
        <div className="form-actions">
          <Button type="submit" variant="primary" loading={saving}>
            Save profile
          </Button>
        </div>
      </form>
      {auth.user?.id ? (
        <p className="subtle" style={{ marginTop: 16 }}>
          Account ID <code className="account-id mono">{auth.user.id}</code>
        </p>
      ) : null}
    </section>
  );
}

function PasswordSection() {
  const uid = useId();
  const empty = { oldPassword: '', newPassword: '', confirmPassword: '' };
  const [values, setValues] = useState(empty);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [server, setServer] = useState<string[]>([]);
  const [saved, setSaved] = useState(false);
  const [saving, setSaving] = useState(false);

  const onSubmit = async (event: FormEvent<HTMLFormElement>): Promise<void> => {
    event.preventDefault();
    setSaved(false);
    setServer([]);
    const parsed = passwordFormSchema.safeParse(values);
    if (!parsed.success) {
      setErrors(fieldErrors(parsed.error));
      return;
    }
    setErrors({});
    setSaving(true);
    try {
      await updateProfile({
        old_password: parsed.data.oldPassword,
        new_password: parsed.data.newPassword,
      });
      setValues(empty);
      setSaved(true);
    } catch (error) {
      setServer(serverMessages(error));
    } finally {
      setSaving(false);
    }
  };

  const field = (key: keyof typeof empty, label: string, autoComplete: string) => (
    <Field id={`${uid}-${key}`} label={label} error={errors[key]}>
      <TextInput
        id={`${uid}-${key}`}
        type="password"
        autoComplete={autoComplete}
        value={values[key]}
        invalid={Boolean(errors[key])}
        onChange={(event) => setValues((v) => ({ ...v, [key]: event.target.value }))}
      />
    </Field>
  );

  return (
    <section className="section" id="password" aria-labelledby={`${uid}-title`}>
      <div className="section__head">
        <h2 className="section__title" id={`${uid}-title`}>
          Password
        </h2>
        <span className="section__note subtle">
          8+ characters, upper and lower case, a number, a symbol
        </span>
      </div>
      <form className="form-grid" onSubmit={onSubmit} noValidate>
        {field('oldPassword', 'Current password', 'current-password')}
        {field('newPassword', 'New password', 'new-password')}
        {field('confirmPassword', 'Repeat new password', 'new-password')}
        {server.length > 0 ? (
          <ul className="error-list" role="alert">
            {server.map((message) => (
              <li key={message}>{message}</li>
            ))}
          </ul>
        ) : null}
        {saved ? (
          <p className="notice notice--success" role="status">
            Password changed.
          </p>
        ) : null}
        <div className="form-actions">
          <Button type="submit" variant="primary" loading={saving}>
            Change password
          </Button>
        </div>
      </form>
    </section>
  );
}

function SessionsSection() {
  const [confirmAll, setConfirmAll] = useState(false);
  const [busy, setBusy] = useState<'one' | 'all' | null>(null);

  return (
    <section className="section" id="sign-out" aria-labelledby="signout-title">
      <div className="section__head">
        <h2 className="section__title" id="signout-title">
          Sign out
        </h2>
      </div>
      <div className="danger-zone">
        <Button
          onClick={() => {
            setBusy('one');
            void logout();
          }}
          loading={busy === 'one'}
          data-testid="logout"
        >
          Sign out
        </Button>
        <Button variant="danger" onClick={() => setConfirmAll(true)} data-testid="logout-all">
          Sign out of all devices
        </Button>
      </div>
      <Dialog
        open={confirmAll}
        onClose={() => setConfirmAll(false)}
        title="Sign out everywhere?"
        footer={
          <>
            <Button onClick={() => setConfirmAll(false)}>Keep me signed in</Button>
            <Button
              variant="danger"
              loading={busy === 'all'}
              onClick={() => {
                setBusy('all');
                void logoutAll();
              }}
            >
              Sign out everywhere
            </Button>
          </>
        }
      >
        <p>Every browser signed in to this account will need to sign in again.</p>
      </Dialog>
    </section>
  );
}

function DeleteAccountSection() {
  const uid = useId();
  const [open, setOpen] = useState(false);
  const [password, setPassword] = useState('');
  const [errors, setErrors] = useState<string[]>([]);
  const [deleting, setDeleting] = useState(false);

  const close = (): void => {
    setOpen(false);
    setPassword('');
    setErrors([]);
  };

  const submit = async (event: FormEvent<HTMLFormElement>): Promise<void> => {
    event.preventDefault();
    if (!password) {
      setErrors(['Enter your current password to continue.']);
      return;
    }
    setDeleting(true);
    setErrors([]);
    try {
      await deleteAccount(password);
    } catch (error) {
      setErrors(serverMessages(error));
      setDeleting(false);
    }
  };

  return (
    <section className="section" id="delete-account" aria-labelledby={`${uid}-title`}>
      <div className="section__head">
        <h2 className="section__title" id={`${uid}-title`}>
          Delete account
        </h2>
      </div>
      <p className="muted" style={{ maxWidth: '60ch', marginBottom: 12 }}>
        Removes your account, every session and conversation, and every ingested document from
        search. This cannot be undone.
      </p>
      <Button variant="danger" onClick={() => setOpen(true)} data-testid="delete-account">
        Delete account
      </Button>
      <Dialog open={open} onClose={close} title="Delete your account?" testId="delete-account-dialog">
        <form className="stack gap-4" onSubmit={submit} noValidate>
          <p>Everything in Chimera that belongs to you is deleted for good.</p>
          <Field id={`${uid}-password`} label="Current password">
            <TextInput
              id={`${uid}-password`}
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              data-testid="delete-account-password"
            />
          </Field>
          {errors.length > 0 ? (
            <ul className="error-list" role="alert">
              {errors.map((message) => (
                <li key={message}>{message}</li>
              ))}
            </ul>
          ) : null}
          <div className="form-actions">
            <Button
              type="submit"
              variant="danger"
              loading={deleting}
              data-testid="confirm-delete-account"
            >
              Delete everything
            </Button>
            <Button onClick={close}>Keep my account</Button>
          </div>
        </form>
      </Dialog>
    </section>
  );
}

function Settings() {
  const auth = useAuth();
  return (
    <div className="page page--narrow reveal">
      <header className="page-head">
        <div className="page-head__text">
          <h1 className="page-title">Settings</h1>
          {auth.warning ? (
            <p className="notice notice--warning" role="status">
              {auth.warning}
            </p>
          ) : null}
        </div>
      </header>
      <div className="settings-layout">
        <div>
          <ProfileSection />
          <PasswordSection />
          <SessionsSection />
          <DeleteAccountSection />
        </div>
        <nav className="settings-nav" aria-label="Settings sections">
          <a href="#profile">Profile</a>
          <a href="#password">Password</a>
          <a href="#sign-out">Sign out</a>
          <a href="#delete-account">Delete account</a>
        </nav>
      </div>
    </div>
  );
}

export function SettingsApp() {
  return (
    <RequireAuth>
      <Settings />
    </RequireAuth>
  );
}

export default SettingsApp;
