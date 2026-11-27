import { defineConfig } from '@playwright/test';
import { randomBytes } from 'node:crypto';
import { botToken, adminTelegramID } from './e2e/real-api/settings';

// Exam simulator (FEATURE_EXAMSIM) against the real Go API + a fresh local Postgres, like playwright.real.config.ts.
// Run: npx playwright test --config=playwright.exam.config.ts   (needs Postgres at 127.0.0.1:54329)
process.env.E2E_DB_NAME ||= `studenthub_browser_${process.pid}_${randomBytes(6).toString('hex')}`;
const port = Number(process.env.E2E_EXAM_PORT || 4330);
const apiPort = Number(process.env.E2E_EXAM_API_PORT || 4331);

export default defineConfig({
  testDir: './e2e/exam', testMatch: '**/*.spec.ts',
  fullyParallel: false, workers: 1, retries: 0,
  timeout: 180_000, expect: { timeout: 15_000 }, forbidOnly: !!process.env.CI,
  reporter: [['list'], ['html', { outputFolder: 'playwright-report/exam', open: 'never' }]],
  outputDir: 'test-results/exam',
  use: {
    baseURL: `http://127.0.0.1:${port}`, browserName: 'chromium',
    actionTimeout: 15_000, navigationTimeout: 60_000,
    serviceWorkers: 'block', trace: 'retain-on-failure', screenshot: 'only-on-failure',
  },
  projects: [
    { name: 'kk-360', metadata: { lang: 'kk' }, use: { viewport: { width: 360, height: 740 }, locale: 'kk-KZ' } },
    { name: 'kk-390', metadata: { lang: 'kk' }, use: { viewport: { width: 390, height: 844 }, locale: 'kk-KZ' } },
    { name: 'kk-1440', metadata: { lang: 'kk' }, use: { viewport: { width: 1440, height: 900 }, locale: 'kk-KZ' } },
  ],
  webServer: [
    {
      command: 'mkdir -p .fe-deps && (cd ../backend && go build -o ../frontend/.fe-deps/real-api ./cmd/e2etest) && exec .fe-deps/real-api',
      url: `http://127.0.0.1:${apiPort}/api/health`, reuseExistingServer: false,
      timeout: 180_000, gracefulShutdown: { signal: 'SIGTERM', timeout: 15_000 },
      env: {
        API_ADDR: `127.0.0.1:${apiPort}`, BOT_TOKEN: botToken, BOT_USERNAME: 'local_playwright_bot',
        SESSION_SECRET: 'local-playwright-session-secret-32-characters',
        ADMIN_TELEGRAM_IDS: String(adminTelegramID), ALLOWED_HOSTS: '127.0.0.1',
        RATE_WRITE_PER_MIN: '2000', TELEGRAM_API_BASE: 'http://127.0.0.1:1',
        FEATURE_EXAMSIM: 'true', EXAM_ATTEMPTS_PER_DAY: '1000', EXAM_SYNC_PER_MIN: '2000',
      },
    },
    {
      command: `npx next dev --webpack --hostname 127.0.0.1 --port ${port}`,
      url: `http://127.0.0.1:${port}`, reuseExistingServer: false, timeout: 180_000,
      gracefulShutdown: { signal: 'SIGTERM', timeout: 10_000 },
      env: { API_ORIGIN: `http://127.0.0.1:${apiPort}` },
    },
  ],
});
