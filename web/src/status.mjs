export const MAX_STATUS_BYTES = 64 * 1024;

export function validateStatus(data, expectedService) {
  if (!data || typeof data !== 'object' || data.service !== expectedService ||
      typeof data.version !== 'string' || !data.version || data.version.length > 128 ||
      typeof data.live !== 'boolean' || data.ready !== false ||
      data.status !== 'development' || data.error != null || data.live !== true) {
    throw new Error('Unexpected development service status');
  }
  return data;
}

export async function fetchStatus(expectedService, { signal, request = globalThis.fetch, timeoutMs = 3000 } = {}) {
  if (!Number.isInteger(timeoutMs) || timeoutMs <= 0 || timeoutMs > 30_000) {
    throw new Error('Status timeout must be within 1–30000 ms');
  }
  const timeout = AbortSignal.timeout(timeoutMs);
  const response = await request('/api/v1/status', {
    signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
    cache: 'no-store',
    redirect: 'error',
    credentials: 'omit',
    headers: { Accept: 'application/json' },
  });
  if (!response.ok) throw new Error('Development service is unavailable');
  if (response.headers.get('content-type')?.split(';')[0].trim() !== 'application/json' || !response.body) {
    throw new Error('Development service did not return JSON');
  }
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let bytes = 0;
  let text = '';
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      bytes += value.byteLength;
      if (bytes > MAX_STATUS_BYTES) {
        await reader.cancel();
        throw new Error('Development status exceeds 64 KiB');
      }
      text += decoder.decode(value, { stream: true });
    }
    text += decoder.decode();
  } finally {
    reader.releaseLock();
  }
  return validateStatus(JSON.parse(text), expectedService);
}
