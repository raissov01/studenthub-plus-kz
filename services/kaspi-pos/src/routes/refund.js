import { Router } from 'express';
import { KASPI_QRPAY_URL } from '../config.js';
import { loggedFetch, signedQrPayHeaders } from '../helpers.js';
import { decryptSecret } from '../crypto.js';
import { parseAmount, maxRefundAmount } from '../security.js';

const notSent = (res, status, error) => res.status(status).json({ refundOutcome: 'not_sent', error });
const unknown = (res, status = 502) =>
  res.status(status).json({ refundOutcome: 'unknown', error: 'Refund outcome unknown. Check Kaspi Pay history before returning money.' });

// Extract session from request headers
const extractSession = (req) => ({
  tokenSN: req.headers['x-token-sn'] || null,
  profileId: req.headers['x-profile-id'] || null,
  vtokenSecret: req.headers['x-vtoken-secret'] || null,
});

const requireAuth = (req, res, next) => {
  const session = extractSession(req);
  if (!session.tokenSN) return notSent(res, 401, 'Missing X-Token-SN header.');
  if (!session.vtokenSecret) return notSent(res, 401, 'Missing X-Vtoken-Secret header.');
  try {
    session.decryptedSecret = decryptSecret(session.vtokenSecret);
  } catch {
    return notSent(res, 401, 'Invalid or expired vtokenSecret. Re-authenticate.');
  }
  req.session = session;
  next();
};

export const createRefundRouter = (fetchRefund = loggedFetch) => {
  const router = Router();
  router.use(requireAuth);
  router.post('/create', async (req, res) => {
    const { qrOperationId } = req.body || {};
    const operationID = String(qrOperationId);
    if (!/^[1-9]\d{0,29}$/.test(operationID) || (typeof qrOperationId !== 'string' && !Number.isSafeInteger(qrOperationId))) {
      return notSent(res, 400, 'invalid qrOperationId');
    }
    const returnAmount = parseAmount(req.body?.returnAmount, maxRefundAmount());
    if (returnAmount === null) return notSent(res, 400, 'invalid returnAmount');
    try {
      const url = `${KASPI_QRPAY_URL}/v01/kaspi-qr/history-pos-return`;
      // The provider expects a JSON number. Writing the validated digits preserves long IDs exactly.
      const payload = `{"ReturnAmount":${returnAmount},"QrOperationId":${operationID},"DeviceInterface":"Pos"}`;
      const headers = { ...signedQrPayHeaders(url, req.session, payload), 'Content-Type': 'application/json' };
      const resp = await fetchRefund(url, {
        method: 'POST',
        headers,
        body: payload,
        redirect: 'manual',
        size: 1 << 20,
      });
      if (resp.status !== 200) {
        resp.body?.destroy?.();
        return unknown(res, resp.ok ? 502 : resp.status);
      }
      const body = await resp.json();
      // The existing Kaspi POS integration uses numeric StatusCode 0 as its acknowledgement.
      if (!Number.isSafeInteger(body?.StatusCode) || body.success === false || body.Success === false ||
          ['error', 'errors', 'Error', 'Errors'].some((key) => Object.hasOwn(body, key))) {
        return unknown(res);
      }
      const { StatusCode } = body;
      return res.status(200).json({ refundOutcome: StatusCode === 0 ? 'confirmed' : 'refused', StatusCode });
    } catch {
      return unknown(res);
    }
  });
  return router;
};

export default createRefundRouter();
