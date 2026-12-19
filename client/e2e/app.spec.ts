import { expect, test, type Page } from '@playwright/test';
import { mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

/**
 * Full product walk-through (spec 03 acceptance criteria). Needs the worker,
 * AI Core and Postgres running. With the deterministic provider stub
 * (server/ai-core/tools/fake_openai.py) the answer quotes the uploaded fact.
 */

const password = 'Passw0rd!e2e';

function sampleFile(): string {
  const dir = mkdtempSync(join(tmpdir(), 'chimera-e2e-'));
  const path = join(dir, 'heron.md');
  writeFileSync(
    path,
    '# Field notes\n\nThe Chimera project mascot is a purple heron named Ottoline.\n',
  );
  return path;
}

async function register(page: Page, username: string): Promise<void> {
  await page.goto('/register');
  await page.getByTestId('register-username').fill(username);
  await page.getByTestId('register-email').fill(`${username}@example.com`);
  await page.getByTestId('register-password').fill(password);
  await page.getByTestId('register-confirm').fill(password);
  await page.getByTestId('register-submit').click();
  await page.waitForURL('**/chat**');
}

test('register, ingest, ask a grounded question, manage the session', async ({ page }) => {
  test.setTimeout(180_000);
  const username = `e2e_${Date.now().toString(36)}`;

  // Guarded routes send anonymous visitors to sign in.
  await page.goto('/chat');
  await page.waitForURL('**/login?next=%2Fchat');

  await register(page, username);
  await expect(page.getByTestId('account-name')).toHaveText(username);
  await expect(page.getByTestId('chat-empty-sessions')).toBeVisible();

  // Create a session and upload a document from the dashboard.
  await page.getByTestId('new-session').first().click();
  await expect(page.getByTestId('chat-empty')).toBeVisible();
  await page.getByRole('link', { name: 'Upload documents' }).first().click();
  await page.waitForURL('**/dashboard?session=*');

  await page.getByTestId('file-input').setInputFiles(sampleFile());
  await page.getByTestId('upload-submit').click();
  await expect(page.getByTestId('job-row').first()).toBeVisible();
  await expect(page.getByTestId('job-status').first()).toHaveText('Completed', { timeout: 30_000 });

  // Ask in chat: the answer streams, cites [Source 1], and the source opens.
  await page.getByRole('link', { name: /Ask in chat/ }).click();
  await page.waitForURL('**/chat?session=*');
  await page.getByTestId('composer-input').fill('What is the mascot of the Chimera project?');
  await page.getByTestId('composer-input').press('Enter');

  const answer = page.getByTestId('message-assistant').last();
  await expect(answer).toContainText('purple heron named Ottoline', { timeout: 30_000 });
  await expect(page.getByTestId('composer-send')).toBeVisible();
  await answer.getByTestId('citation-1').click();
  await expect(page.locator('.sources-panel--desktop [data-testid="source-card"]')).toContainText(
    'heron.md',
  );

  // The session is titled after the first question.
  await expect(page.getByTestId('chat-title')).toHaveText(
    'What is the mascot of the Chimera project?',
  );

  // Refresh keeps the session and its history.
  await page.reload();
  await expect(page.getByTestId('message-assistant').last()).toContainText('Ottoline');

  // One-off query against the same session.
  await page.goto('/query');
  await page.getByTestId('query-input').fill('Who is Ottoline?');
  await page.getByTestId('query-submit').click();
  await expect(page.getByTestId('query-answer')).toContainText('purple heron');

  // Rename then delete the session.
  await page.goto('/chat');
  await page.getByTestId('rename-session').click();
  await page.getByTestId('rename-input').fill('Mascot research');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByTestId('chat-title')).toHaveText('Mascot research');

  await page.getByTestId('delete-session').click();
  await page.getByTestId('confirm-delete').click();
  await expect(page.getByTestId('chat-empty-sessions')).toBeVisible();

  // Sign out.
  await page.goto('/settings');
  await page.getByTestId('logout').click();
  await page.waitForURL((url) => url.pathname === '/login' && !url.search.includes('next='));
});

test('shows the server message for a failed sign in', async ({ page }) => {
  await page.goto('/login');
  await page.getByTestId('login-username').fill('nobody_here');
  await page.getByTestId('login-password').fill('wrong-password');
  await page.getByTestId('login-submit').click();
  await expect(page.getByTestId('login-error')).toBeVisible();
});

test('delete an ingest job, edit the profile, delete the account', async ({ page }) => {
  test.setTimeout(120_000);
  const username = `e2e_d${Date.now().toString(36)}`;
  await register(page, username);

  await page.getByTestId('new-session').first().click();
  await expect(page.getByTestId('chat-empty')).toBeVisible();
  await page.goto('/dashboard');
  await page.getByTestId('file-input').setInputFiles(sampleFile());
  await page.getByTestId('upload-submit').click();
  await expect(page.getByTestId('job-status').first()).toHaveText('Completed', { timeout: 30_000 });

  // Deleting the job removes it from the ledger and its passages from search.
  await page.getByTestId('job-row').first().getByRole('button').first().click();
  await page.getByTestId('delete-job').click();
  await page.getByTestId('confirm-delete-job').click();
  await expect(page.getByTestId('jobs-empty')).toBeVisible();
  await page.goto('/query');
  await page.getByTestId('query-input').fill('Who is Ottoline?');
  await page.getByTestId('query-submit').click();
  await expect(page.getByTestId('query-answer')).toContainText('No passages matched');

  // Profile edits no longer require password fields.
  await page.goto('/settings');
  const email = page.getByLabel('Email');
  await email.fill(`${username}+new@example.com`);
  await page.getByRole('button', { name: 'Save profile' }).click();
  await expect(page.getByText('Profile saved.')).toBeVisible();

  // Account deletion needs the password and signs the user out.
  await page.getByTestId('delete-account').click();
  await page.getByTestId('delete-account-password').fill('wrong-password');
  await page.getByTestId('confirm-delete-account').click();
  await expect(page.getByTestId('delete-account-dialog').getByRole('alert')).toBeVisible();
  await page.getByTestId('delete-account-password').fill(password);
  await page.getByTestId('confirm-delete-account').click();
  await page.waitForURL('**/register');

  await page.goto('/login');
  await page.getByTestId('login-username').fill(username);
  await page.getByTestId('login-password').fill(password);
  await page.getByTestId('login-submit').click();
  await expect(page.getByTestId('login-error')).toBeVisible();
});
