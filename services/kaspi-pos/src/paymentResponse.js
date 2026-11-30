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
