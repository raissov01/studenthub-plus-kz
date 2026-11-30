// Kaspi may emit an operation ID as an unquoted integer larger than Number can represent.
export const parsePaymentResponse = (raw) =>
  JSON.parse(raw, (key, value, context) => {
    if (key !== 'QrOperationId' || typeof value !== 'number') return value;

    const source = context?.source;
    if (source !== undefined && /^[0-9]{1,64}$/.test(source)) {
      return Number.isSafeInteger(value) ? value : source;
    }
    if (source === undefined && Number.isSafeInteger(value) && value >= 0) return value;

    throw new Error('Kaspi returned a numeric operation ID that could not be preserved');
  });

export const parsePaymentCreation = (raw) => {
  const response = parsePaymentResponse(raw);
  const data = response?.Data;
  if (data == null && response?.StatusCode !== 0 && response?.StatusCode !== '0') return response;

  const id = data?.QrOperationId;
  const valid =
    typeof id === 'number'
      ? Number.isSafeInteger(id) && id > 0
      : typeof id === 'string' && /^[0-9A-Za-z_-]{1,64}$/.test(id) && !/^(?:0+|-\d+)$/.test(id);
  if (!valid) throw new Error('Kaspi returned a payment without a valid operation ID');
  return response;
};
