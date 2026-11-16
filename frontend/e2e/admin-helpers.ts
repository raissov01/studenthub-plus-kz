import type { Page } from '@playwright/test';
import { config } from './content';
import type { Lang } from '../src/lib/types';

/* shared by admin-console.spec.ts and desktop.spec.ts: a signed-in account with a role and scopes, mocked API */
export const none = { admin: false, moderator: false, blocked: false, moderation: null, cafes: [], printShops: [], clubs: [], university: null, feedback: [], employer: null, ambassador: false, mentor: false };

export async function signedIn(page: Page, lang: Lang, role: string, scopes: string[], features: Record<string, boolean> = {}) {
  // the home screen's own widgets of the switched-on features (not under test here)
  await page.route('**/api/clubs?**', route => route.fulfill({ json: { clubs: [] } }));
  await page.route('**/api/clubs', route => route.fulfill({ json: { clubs: [] } }));
  await page.route('**/api/cafe/orders/mine', route => route.fulfill({ json: { orders: [] } }));
  await page.route('**/api/print/jobs/mine', route => route.fulfill({ json: { jobs: [] } }));
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, cafe: true, print: true, clubs: true, market: true, feeds: true, ...features } } }));
  await page.route('**/api/me', route => route.fulfill({ json: {
    user: { id: 501, name: 'Аружан Тест', role, scopes, blocked: false, lang, consentAt: '2026-01-01', isAdult: true, university: 'KATU', faculty: 'it', course: 2 },
    needsConsent: false, inboxUnread: 0, console: true,
  } }));
}
