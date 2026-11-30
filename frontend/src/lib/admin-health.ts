const completionStates = ['recent', 'stale', 'recorded'] as const;
const cronStates = ['unknown', 'disabled', 'misconfigured', 'no_success', ...completionStates] as const;
const attemptStates = ['ok', 'partial', 'failed', 'running'] as const;

export type CronState = typeof cronStates[number];
export type CronAttemptState = 'unknown' | typeof attemptStates[number];

interface CronAttempt {
  state: CronAttemptState;
  at: string | null;
}

interface CronRun {
  endpoint: string;
  state: CronState;
  lastSuccessAt: string | null;
  lastAttempt: CronAttempt | null;
}

// Go serializes time.Time as RFC 3339, with up to nine fractional digits.
const rfc3339 = /^\d{4}-\d{2}-\d{2}T(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d{1,9})?(?:Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$/;

function timestamp(value: unknown): string | null {
  if (typeof value !== 'string' || !rfc3339.test(value) || !Number.isFinite(Date.parse(value))) return null;
  const day = value.slice(0, 10);
  // Date.parse can normalize an impossible date, such as February 30.
  const midnight = new Date(`${day}T00:00:00Z`);
  return Number.isFinite(midnight.getTime()) && midnight.toISOString().slice(0, 10) === day ? value : null;
}

function record(value: unknown): Record<string, unknown> | null {
  return value !== null && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : null;
}

function readAttempt(value: unknown): CronAttempt | null {
  if (value == null) return null;
  const attempt = record(value);
  const at = timestamp(attempt?.at);
  const state = attemptStates.find(state => state === attempt?.state);
  return { state: at && state ? state : 'unknown', at };
}

export function readCronRuns(rows: unknown[], { partial, failed }: { partial: boolean; failed: boolean }): CronRun[] {
  return rows.flatMap(value => {
    const row = record(value);
    const endpoint = row?.endpoint;
    if (!row || typeof endpoint !== 'string' || (endpoint !== '/api/cron' && !endpoint.startsWith('/api/cron/'))) return [];
    const lastSuccessAt = timestamp(row.lastSuccessAt);
    let state: CronState = cronStates.find(state => state === row.state) ?? 'unknown';
    if (failed || (row.lastSuccessAt != null && !lastSuccessAt)) {
      state = 'unknown';
    } else if (row.state === undefined && lastSuccessAt && !partial) {
      state = 'recorded'; // legacy response with a valid completion timestamp
    } else if ((!lastSuccessAt && completionStates.some(completion => completion === state)) ||
      (state === 'no_success' && row.lastSuccessAt !== null)) {
      state = 'unknown';
    }
    return [{ endpoint, state, lastSuccessAt, lastAttempt: readAttempt(row.lastAttempt) }];
  });
}
