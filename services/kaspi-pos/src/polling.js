import crypto from 'crypto';
import fs from 'fs';
import path from 'path';
import fetch from 'node-fetch';
import { KASPI_QRPAY_URL, DATA_DIR } from './config.js';
import { signedQrPayHeaders } from './helpers.js';
import { decryptSecret } from './crypto.js';
import { getWebhooksByEvent } from './webhookStore.js';
import { logger } from './logger.js';
import { writePrivateFile } from './security.js';
import { archiveWebhook, pruneWebhookArchive } from './webhookArchive.js';
import { parsePaymentResponse } from './paymentResponse.js';

const TRACKED_FILE = path.join(DATA_DIR, 'tracked-payments.json');
const RETRY_FILE = path.join(DATA_DIR, 'webhook-retries.json');
const RETRY_DELAYS = [5000, 30000];
const MAX_ATTEMPTS = RETRY_DELAYS.length + 1;
const QR_RECONCILIATION_MS = 10 * 60_000;
const MAX_TRACKING_MS = 24 * 60 * 60_000;
const MAX_ACTIVE_PAYMENTS = 128;
const ARCHIVE_PRUNE_MS = 60 * 60_000;
let nextArchivePrune = 0;

// ─── Tracked payments ───

const trackedPayments = new Map();
let pendingCreations = 0;
let trackingNeedsSave = false;

// Reserve capacity before the provider can create a new payable operation.
export const reservePaymentTracking = () => {
  if (trackedPayments.size + pendingCreations >= MAX_ACTIVE_PAYMENTS) return null;
  pendingCreations++;
  return () => {
    pendingCreations--;
  };
};

// ─── Persistence ───

const saveTracked = () => {
  const temporary = TRACKED_FILE + '.tmp';
  writePrivateFile(temporary, JSON.stringify(Object.fromEntries(trackedPayments), null, 2));
  fs.renameSync(temporary, TRACKED_FILE);
  trackingNeedsSave = false;
};

const loadTracked = () => {
  try {
    if (!fs.existsSync(TRACKED_FILE)) return;
    const raw = fs.readFileSync(TRACKED_FILE, 'utf8');
    const data = JSON.parse(raw);
    for (const [id, entry] of Object.entries(data)) {
      trackedPayments.set(id, entry);
    }
    if (trackedPayments.size > 0) {
      logger.info('POLLING', `Restored ${trackedPayments.size} tracked payments from file`);
    }
  } catch (err) {
    logger.error('POLLING', 'Failed to load tracked payments', err.message);
  }
};

const addDelivery = (entry, delivery) => {
  entry.deliveries ??= [];
  if (!entry.deliveries.some((d) => d.event === delivery.event && d.hook.url === delivery.hook.url)) {
    entry.deliveries.push(delivery);
  }
};

// Merge the old retry file into the tracking state before starting either poll or delivery.
const migrateRetries = () => {
  try {
    if (!fs.existsSync(RETRY_FILE)) return;
    const retries = JSON.parse(fs.readFileSync(RETRY_FILE, 'utf8'));
    for (const { hook, payload, attempt, executeAfter } of retries) {
      const id = String(payload.paymentId);
      let entry = trackedPayments.get(id);
      if (!entry) {
        entry = { paymentId: id, type: payload.type, status: payload.status, pollComplete: true };
        trackedPayments.set(id, entry);
      }
      addDelivery(entry, {
        event: payload.event,
        body: JSON.stringify(payload),
        hook,
        attempts: attempt - 1,
        executeAfter,
      });
    }
    saveTracked();
    fs.unlinkSync(RETRY_FILE);
    logger.info('WEBHOOK', `Migrated ${retries.length} legacy retries`);
  } catch (err) {
    logger.error('WEBHOOK', 'Failed to migrate legacy retries', err.message);
  }
};

// ─── Status → event mapping ───

const QR_FINAL_STATUSES = {
  Processed: 'payment.success',
  CancelledByUser: 'payment.failed',
  NotConfirmedByUser: 'payment.failed',
  CancelledByExternalSource: 'payment.failed',
  ProcessingFailed: 'payment.failed',
  Rejected: 'payment.failed',
  InsufficientFunds: 'payment.failed',
  InsufficientFundsError: 'payment.failed',
  Error: 'payment.failed',
  IrisSrcBlockCode1: 'payment.failed',
  IrisSrcBlockCode3: 'payment.failed',
  IrisSrcBlockCode9: 'payment.failed',
  IrisDestBlockCode3: 'payment.failed',
  IrisDestBlockCode5: 'payment.failed',
  IrisDestBlockCode7: 'payment.failed',
  IrisDestBlockCode10: 'payment.failed',
  QrTokenDiscarded: 'payment.expired',
  Expired: 'payment.expired',
};

const INVOICE_FINAL_STATUSES = {
  Processed: 'payment.success',
  RemotePaymentCanceled: 'payment.failed',
  RemotePaymentRejected: 'payment.failed',
  Expired: 'payment.expired',
};

const QR_INTERMEDIATE = new Set(['QrTokenCreated', 'Wait']);
const INVOICE_INTERMEDIATE = new Set(['RemotePaymentCreated']);

// ─── Track a payment ───

export const trackPayment = (paymentId, type, sessionHeaders, meta = {}) => {
  const id = String(paymentId);
  if (trackedPayments.has(id)) {
    saveTracked();
    return;
  }
  trackedPayments.set(id, {
    paymentId: id,
    type,
    status: type === 'qr' ? 'QrTokenCreated' : 'RemotePaymentCreated',
    sessionHeaders,
    meta,
    createdAt: Date.now(),
    retryCount: 0,
  });
  trackingNeedsSave = true;
  saveTracked();
  logger.info('POLLING', `Tracking ${type} payment ${paymentId}`);
};

// ─── Fetch status from Kaspi (quiet — no loggedFetch) ───

const fetchStatus = async (entry) => {
  const { paymentId, type, sessionHeaders } = entry;

  let decryptedSecret;
  try {
    decryptedSecret = decryptSecret(sessionHeaders.vtokenSecret);
  } catch {
    logger.error('POLLING', `Failed to decrypt session for payment ${paymentId} — session may have expired`);
    return { error: 'session_expired' };
  }

  const session = {
    tokenSN: sessionHeaders.tokenSN,
    decryptedSecret,
    profileId: sessionHeaders.profileId,
  };

  let url;
  if (type === 'qr') {
    url = `${KASPI_QRPAY_URL}/v02/kaspi-qr/status?qrOperationId=${paymentId}`;
  } else {
    url = `${KASPI_QRPAY_URL}/v02/remote/details?operationId=${paymentId}`;
  }

  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 15000);
  try {
    const resp = await fetch(url, {
      headers: signedQrPayHeaders(url, session),
      signal: controller.signal,
      size: 64 * 1024,
    });
    if (!resp.ok) {
      resp.body?.destroy();
      throw new Error(`HTTP ${resp.status}`);
    }
    return parsePaymentResponse(await resp.text());
  } catch (err) {
    logger.error('POLLING', `Error fetching status for ${paymentId}:`, err.message);
    return null;
  } finally {
    clearTimeout(timer);
  }
};

// ─── Send webhooks ───

const sendWebhook = async ({ hook, body }) => {
  const signature = 'sha256=' + crypto.createHmac('sha256', hook.secret).update(body).digest('hex');
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 10_000);
  let resp;
  try {
    resp = await fetch(hook.url, {
      method: 'POST',
      redirect: 'error',
      signal: controller.signal,
      size: 16 * 1024,
      headers: {
        'Content-Type': 'application/json',
        'X-Webhook-Signature': signature,
      },
      body,
    });
    if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
    if (new URL(hook.url).pathname === '/api/cafe/kaspi/webhook') {
      const receipt = await resp.json().catch(() => null);
      if (receipt?.ok !== true || typeof receipt.outcome !== 'string' || !receipt.outcome.trim()) {
        throw new Error('Invalid SIVA webhook receipt');
      }
      const outcome = receipt.outcome === 'duplicate' ? receipt.previousOutcome : receipt.outcome;
      if (typeof outcome !== 'string' || !outcome.trim() || ['unknown_operation', 'pending'].includes(outcome)) {
        throw new Error('SIVA webhook receipt does not confirm a resolved operation');
      }
    }
  } finally {
    clearTimeout(timer);
    resp?.body?.destroy();
  }
};

const queueWebhooks = (entry, event, data) => {
  const body = JSON.stringify(buildPayload(event, entry, data));
  for (const hook of getWebhooksByEvent(event)) {
    addDelivery(entry, { event, body, hook, attempts: 0, executeAfter: 0 });
  }
};

const tryDelivery = async (entry, delivery) => {
  // Claim the attempt durably before sending. A crash can cost an attempt, but leaves the
  // exact notification available for a retry or manual reconciliation.
  const previousDue = delivery.executeAfter;
  delivery.attempts++;
  delivery.executeAfter = Date.now() + (RETRY_DELAYS[delivery.attempts - 1] ?? 0);
  try {
    saveTracked();
  } catch (err) {
    delivery.attempts--;
    delivery.executeAfter = previousDue;
    throw err;
  }
  try {
    await sendWebhook(delivery);
    logger.info('WEBHOOK', `Payment ${entry.paymentId} ${delivery.event} → ${delivery.hook.url} acknowledged`);
    return true;
  } catch (err) {
    logger.error(
      'WEBHOOK',
      `Payment ${entry.paymentId} ${delivery.event} → ${delivery.hook.url} | attempt ${delivery.attempts}/${MAX_ATTEMPTS}: ${err.message}`,
    );
    if (delivery.attempts < MAX_ATTEMPTS) {
      delivery.executeAfter = Date.now() + RETRY_DELAYS[delivery.attempts - 1];
      saveTracked();
    }
    return false;
  }
};

const processDeliveries = async (entry) => {
  for (const delivery of entry.deliveries || []) {
    if (delivery.executeAfter > Date.now()) continue;
    const acknowledged = delivery.attempts < MAX_ATTEMPTS && (await tryDelivery(entry, delivery));
    if (!acknowledged) {
      if (delivery.attempts < MAX_ATTEMPTS) continue;
      try {
        archiveWebhook(entry, delivery);
      } catch (err) {
        logger.error('WEBHOOK', `Could not archive payment ${entry.paymentId} ${delivery.event}`, err.message);
        continue;
      }
    }
    entry.deliveries = entry.deliveries.filter((item) => item !== delivery);
    saveTracked();
  }
};

// ─── Resolve event from status ───

// Student Hub patch (audit 2026-12-04 M5): only a status Kaspi is known to use ends a payment. A status
// missing from the tables above is not an answer — the money may still arrive — so it is never reported as
// payment.failed: polling goes on and, once it has to stop, the payment is reported as payment.lost.
const resolveEvent = (type, status) => {
  const finals = type === 'qr' ? QR_FINAL_STATUSES : INVOICE_FINAL_STATUSES;
  return Object.hasOwn(finals, status) ? finals[status] : null;
};

const isWaiting = (type, status) => (type === 'qr' ? QR_INTERMEDIATE : INVOICE_INTERMEDIATE).has(status);

// ─── Poll cycle ───

const finishPolling = (entry, event, data) => {
  queueWebhooks(entry, event, data);
  entry.pollComplete = true;
  return true;
};

const reconcileQrExpiry = (entry, data) => {
  if (entry.type !== 'qr') return false;
  const now = Date.now();
  const expiry = Date.parse(entry.meta.expireDate);
  const providerExpired = data && QR_FINAL_STATUSES[data.Status] === 'payment.expired';
  // Our own clock may call a QR expired only while Kaspi itself still reports a waiting state in this
  // very poll. An unreadable or unknown status is not an answer, so no expiry is invented for it.
  const stillWaiting = Boolean(data) && isWaiting(entry.type, data.Status);
  let changed = false;
  if (!entry.reconcileUntil && (providerExpired || (stillWaiting && now >= expiry))) {
    entry.reconcileUntil = (now >= expiry ? expiry : now) + QR_RECONCILIATION_MS;
    // An expired QR can still settle after the customer has opened a replacement.
    // Student Hub patch (ledger review 2026-12-04): an expiry worked out from our own clock is marked
    // `synthetic` in the payload. Kaspi did not report it (it still said «waiting»), so the receiver must
    // not treat it as Kaspi's final word and keeps asking about the operation.
    queueWebhooks(
      entry,
      'payment.expired',
      providerExpired
        ? data
        : {
            Status: 'Expired',
            StatusDesc: 'Время оплаты истекло',
            Synthetic: true,
          },
    );
    changed = true;
  }
  if (data && now >= entry.reconcileUntil) {
    entry.pollComplete = true;
    changed = true;
  }
  return changed;
};

const pollStatus = async (entry) => {
  const result = await fetchStatus(entry);
  const trackingExpired = Date.now() - entry.createdAt >= MAX_TRACKING_MS;
  const status = result?.Data?.Status;
  if (typeof status === 'string' && status) {
    const changed = entry.status !== status || entry.retryCount !== 0;
    if (entry.status !== status) {
      logger.info('POLLING', `Payment ${entry.paymentId}: ${entry.status} → ${status}`);
    }
    entry.status = status;
    entry.retryCount = 0;
    const event = resolveEvent(entry.type, status);
    if (event && (event !== 'payment.expired' || entry.type !== 'qr')) {
      return finishPolling(entry, event, result.Data);
    }
    if (!event && !isWaiting(entry.type, status)) {
      if (changed) logger.warn('POLLING', `Payment ${entry.paymentId}: unknown status ${status}, not treated as final`);
      // Bounded: once the QR is past its reconciliation window (or the tracking age limit) the payment is
      // handed over as unresolved; the receiver keeps its own check and decides.
      const expiry = entry.type === 'qr' ? Date.parse(entry.meta?.expireDate) : NaN;
      if (trackingExpired || Date.now() >= expiry + QR_RECONCILIATION_MS) {
        return finishPolling(entry, 'payment.lost', {
          ...result.Data,
          Status: 'UnknownStatus',
          StatusDesc: `Неизвестный статус Kaspi (${status}), итог платежа неизвестен`,
        });
      }
      return changed;
    }
    const reconciled = reconcileQrExpiry(entry, result.Data);
    if (entry.pollComplete || !trackingExpired) return reconciled || changed;
  }

  entry.retryCount++;
  // An unreadable session says nothing about the payment: unresolved (payment.lost), never failed.
  if (result?.error === 'session_expired' && entry.retryCount > 3) {
    return finishPolling(entry, 'payment.lost', {
      Status: 'SessionExpired',
      StatusDesc: 'Сессия Kaspi истекла, невозможно проверить статус платежа',
    });
  }
  // Kaspi returns -101001 when a login from another device evicts this session.
  if (result?.StatusCode === -101001) {
    return finishPolling(entry, 'payment.lost', {
      Status: 'SessionExpired',
      StatusDesc: 'Сессия Kaspi вытеснена (вход с другого устройства), статус платежа неизвестен',
    });
  }
  if (trackingExpired || (entry.retryCount > 10 && !(entry.reconcileUntil > Date.now()))) {
    return finishPolling(entry, 'payment.lost', {
      Status: 'PollingFailed',
      StatusDesc: trackingExpired
        ? 'Срок отслеживания истёк, итоговый статус платежа неизвестен'
        : `Не удалось получить статус платежа после ${entry.retryCount} попыток`,
    });
  }
  return true;
};

const runPollCycle = async () => {
  if (trackingNeedsSave) saveTracked();
  if (Date.now() >= nextArchivePrune) {
    try {
      pruneWebhookArchive();
    } catch (err) {
      logger.error('WEBHOOK', 'Could not prune webhook archive', err.message);
    }
    nextArchivePrune = Date.now() + ARCHIVE_PRUNE_MS;
  }
  for (const entry of trackedPayments.values()) {
    if (!entry.pollComplete && (await pollStatus(entry))) saveTracked();
  }
  for (const [id, entry] of trackedPayments) {
    await processDeliveries(entry);
    if (entry.pollComplete && !entry.deliveries?.length) {
      trackedPayments.delete(id);
      saveTracked();
    }
  }
};

const buildPayload = (event, entry, data) => ({
  event,
  paymentId: entry.paymentId,
  type: entry.type,
  status: data.Status || entry.status,
  statusDesc: data.StatusDesc || '',
  // true: the sidecar worked this status out itself (a QR past its lifetime); Kaspi did not report it
  synthetic: data.Synthetic === true,
  // Final status amount wins when Kaspi reports one; otherwise the amount the QR/invoice was created with
  amount: Number(data.Amount) > 0 ? Number(data.Amount) : (entry.meta.amount ?? null),
  qrToken: entry.meta.qrToken || null,
  receiptUrl: entry.meta.receiptUrl || data.ReceiptUrl || null,
  orderNumber: entry.meta.orderNumber || data.OrderNumber || null,
  data,
  timestamp: new Date().toISOString(),
});

// ─── Polling loop (setTimeout-based, no overlap) ───

let pollActive = false;
let pollTimer = null;
let stateLoaded = false;
let pollInFlight = null;
const POLL_MS = 3000;

export const pollOnce = () => {
  pollInFlight ??= runPollCycle().finally(() => {
    pollInFlight = null;
  });
  return pollInFlight;
};

const scheduleNext = () => {
  if (!pollActive || pollTimer) return;
  pollTimer = setTimeout(async () => {
    pollTimer = null;
    try {
      await pollOnce();
    } catch (err) {
      logger.error('POLLING', 'Unexpected error:', err.message);
    }
    scheduleNext();
  }, POLL_MS);
};

export const startPolling = () => {
  if (pollActive) return;

  // A stop/start in the same process can overlap the current cycle.
  if (!stateLoaded) {
    loadTracked();
    migrateRetries();
    stateLoaded = true;
  }

  pollActive = true;
  scheduleNext();
  logger.info('POLLING', 'Started (interval: 3s, persistence: enabled)');
};

export const stopPolling = () => {
  pollActive = false;
  if (pollTimer) {
    clearTimeout(pollTimer);
    pollTimer = null;
  }
  try {
    saveTracked();
  } catch (err) {
    logger.error('POLLING', 'Failed to save tracked payments', err.message);
  }
  logger.info('POLLING', 'Stopped');
};

export const getTrackedPayments = () => Object.fromEntries(trackedPayments);
