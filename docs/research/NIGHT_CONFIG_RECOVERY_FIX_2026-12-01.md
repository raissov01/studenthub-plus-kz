# Runtime configuration recovery

A temporary `/api/config` failure could hide a feature in two ways. The browser treated the fallback defaults as a settled answer. The quiz family layout also returned Next.js `notFound()` when its server-side configuration request failed. [Site frontend audit, finding 9](SITE_FRONTEND_AUDIT_2026-11-30.md)

The browser now shares one in-flight configuration request and records whether its switches come from a current response or a saved copy. A failed first request without a usable copy leaves the feature unavailable. A saved enabled switch keeps the feature accessible during the outage. A cached disabled switch remains provisional until a current answer confirms it. Successful configuration reads update the saved copy.

The app frame shows a keyboard-operable retry with a live status message when configuration is unavailable, including when other API requests are healthy. Primary tabs can refresh a saved copy. A direct feature URL with a provisional off switch has its own retry. Browser reconnection and the existing network banner retry can also recover the configuration. After a successful read, the browser uses that configuration for the rest of the document.

The quiz layout uses the browser gate, so recovery keeps the original path, query, and supported in-page fragment. Quiz detail metadata uses its existing server lookup, and the Go API enforces the feature flag. When the flag is confirmed off, the quiz document returns HTTP 200 and displays the normal missing-page screen. Disabled quiz API routes return HTTP 404.

## Local verification

`npm run build` passed with `API_ORIGIN=http://127.0.0.1:4387` and a 2 GB Node heap. The prerender manifest includes `/`, `/learn`, `/ai`, `/all`, and `/sim`. Next.js skipped 27 files from the shared dependency symlink when generating the standalone output. The browser run used the Playwright configuration’s `next start` server. Changed-file ESLint and all five English dictionary checks passed.

Chromium passed all ten cases with one worker across Kazakh and Russian at 390 px. The spec covers recovery of the quiz shortcut on Learn when only configuration fails, an initial 503 followed by keyboard retry on an open quiz link, an explicit `quiz: false`, a 503 with a saved enabled switch, and browser reconnection with a saved disabled switch. The quiz retry and reconnection scenarios check that the URL and document both remain the same. The browser routes and the SSR metadata API use independent fixtures. The initial browser run used a bare fragment that the legacy router interpreted as home. The passing run uses the app’s supported key/value fragment.

```sh
E2E_SERVER_CONFIG_UNAVAILABLE=1 E2E_PORT=4386 E2E_API_PORT=4387 \
  npm run e2e -- --workers=1 --project=kk-390 --project=ru-390 e2e/config-recovery.spec.ts
```
