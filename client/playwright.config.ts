import { defineConfig, devices } from '@playwright/test';

const baseURL = process.env.E2E_BASE_URL ?? 'http://localhost:4321';

/**
 * E2E suite. It expects the full stack (worker + AI Core + Postgres) to be
 * reachable from the client build. Run it against compose with:
 *
 *   E2E_BASE_URL=http://localhost:3000 E2E_NO_WEB_SERVER=1 bun run test:e2e
 *
 * For a local preview without compose, omit E2E_NO_WEB_SERVER and Playwright
 * will build + preview the client on :4321. The API still has to be running.
 */
export default defineConfig({
  testDir: './e2e',
  fullyParallel: false,
  workers: 1,
  timeout: 90_000,
  expect: { timeout: 15_000 },
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL,
    trace: 'on-first-retry',
    screenshot: 'only-on-failure',
  },
  projects: [
    {
      name: 'chromium',
      use: { ...devices['Desktop Chrome'] },
    },
  ],
  webServer: process.env.E2E_NO_WEB_SERVER
    ? undefined
    : {
        command: 'bun run build && bun run preview --port 4321',
        url: baseURL,
        reuseExistingServer: !process.env.CI,
        timeout: 180_000,
      },
});
