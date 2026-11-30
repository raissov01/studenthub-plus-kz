import crypto from 'crypto';
import fs from 'fs';
import path from 'path';
import { DATA_DIR } from './config.js';
import { logger } from './logger.js';
import { ensurePrivateDir, writePrivateFile } from './security.js';

const ARCHIVE_DIR = path.join(DATA_DIR, 'webhook-deadletters');
const MAX_FILES = 128;
const MAX_BYTES = 8 * 1024 * 1024;
const RETENTION_MS = 14 * 24 * 60 * 60_000;
const FILE_NAME = /^[a-f0-9]{64}\.json$/;

export const pruneWebhookArchive = (incomingBytes = 0) => {
  if (!fs.existsSync(ARCHIVE_DIR)) return 0;
  const files = fs
    .readdirSync(ARCHIVE_DIR)
    .filter((name) => FILE_NAME.test(name))
    .map((name) => {
      const file = path.join(ARCHIVE_DIR, name);
      const { mtimeMs, size } = fs.statSync(file);
      return { file, mtimeMs, size };
    })
    .sort((a, b) => a.mtimeMs - b.mtimeMs);
  let count = files.length;
  let bytes = files.reduce((total, file) => total + file.size, 0);
  const cutoff = Date.now() - RETENTION_MS;
  for (const { file, mtimeMs, size } of files) {
    if (mtimeMs > cutoff && count + Number(incomingBytes > 0) <= MAX_FILES && bytes + incomingBytes <= MAX_BYTES) {
      break;
    }
    fs.unlinkSync(file);
    count--;
    bytes -= size;
  }
  if (count !== files.length) {
    logger.warn(
      'WEBHOOK',
      `Removed ${files.length - count} archived unresolved deliveries by retention policy, ${count} remain`,
    );
  }
  return count;
};

export const archiveWebhook = (entry, delivery) => {
  const { paymentId, sessionHeaders } = entry;
  const { event, body, attempts, hook } = delivery;
  const key = crypto
    .createHash('sha256')
    .update(JSON.stringify([paymentId, event, hook.url]))
    .digest('hex');
  const file = path.join(ARCHIVE_DIR, key + '.json');
  if (fs.existsSync(file)) return;
  const record = JSON.stringify({
    paymentId,
    event,
    profileId: sessionHeaders?.profileId,
    url: hook.url,
    attempts,
    body,
  });
  const size = Buffer.byteLength(record);
  if (size > MAX_BYTES) throw new Error('Unresolved delivery exceeds webhook archive capacity');
  ensurePrivateDir(ARCHIVE_DIR);
  const count = pruneWebhookArchive(size);
  writePrivateFile(file + '.tmp', record);
  fs.renameSync(file + '.tmp', file);
  logger.error(
    'WEBHOOK',
    `Payment ${paymentId} ${event} archived without acknowledgement, ${count + 1} unresolved records`,
  );
};
