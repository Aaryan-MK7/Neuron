import test from 'node:test';
import assert from 'node:assert/strict';
import { fetchStatus, validateStatus, MAX_STATUS_BYTES } from './status.mjs';

const fixture = () => ({ service: 'unit-service', version: '0.2.0-dev', live: true, ready: false, status: 'development' });
const jsonResponse = (value = fixture()) => new Response(JSON.stringify(value), { headers: { 'content-type': 'application/json; charset=utf-8' } });

test('valid development status never implies product readiness', async () => {
  let options;
  const result = await fetchStatus('unit-service', { request: async (path, init) => {
    assert.equal(path, '/api/v1/status');
    options = init;
    return jsonResponse();
  } });
  assert.equal(result.live, true);
  assert.equal(result.ready, false);
  assert.equal(options.redirect, 'error');
  assert.equal(options.credentials, 'omit');
  assert.equal(options.cache, 'no-store');
});

test('malformed or misleading status cannot become a healthy UI state', async t => {
  const cases = [
    null, {}, { ...fixture(), service: 'another-service' }, { ...fixture(), live: false },
    { ...fixture(), live: 'true' }, { ...fixture(), ready: true }, { ...fixture(), ready: undefined },
    { ...fixture(), version: '' }, { ...fixture(), version: 'x'.repeat(129) },
    { ...fixture(), status: 'not_implemented' }, { ...fixture(), error: { message: 'failed' } },
  ];
  for (const [index, value] of cases.entries()) {
    await t.test(String(index), () => assert.throws(() => validateStatus(value, 'unit-service')));
  }
});

test('HTTP failures, HTML, invalid JSON, and oversized payloads are rejected', async t => {
  const cases = [
    new Response('unavailable', { status: 503 }),
    new Response('<html>not a status</html>', { headers: { 'content-type': 'text/html' } }),
    new Response('{', { headers: { 'content-type': 'application/json' } }),
    new Response(JSON.stringify(fixture()) + '{}', { headers: { 'content-type': 'application/json' } }),
    new Response('x'.repeat(MAX_STATUS_BYTES + 1), { headers: { 'content-type': 'application/json' } }),
  ];
  for (const [index, response] of cases.entries()) {
    await t.test(String(index), () => assert.rejects(fetchStatus('unit-service', { request: async () => response })));
  }
});

test('status fetching has a finite deadline and supports cancellation', async () => {
  const slowRequest = async (_path, { signal }) => new Promise((resolve, reject) => {
    const timer = setTimeout(() => resolve(jsonResponse()), 1000);
    const abort = () => { clearTimeout(timer); reject(signal.reason); };
    if (signal.aborted) abort();
    else signal.addEventListener('abort', abort, { once: true });
  });
  await assert.rejects(fetchStatus('unit-service', { request: slowRequest, timeoutMs: 10 }), { name: 'TimeoutError' });
  const controller = new AbortController();
  controller.abort();
  await assert.rejects(fetchStatus('unit-service', { request: slowRequest, signal: controller.signal }), { name: 'AbortError' });
  for (const timeoutMs of [0, -1, Infinity, 30_001, 1.5]) {
    await assert.rejects(fetchStatus('unit-service', { timeoutMs }), /timeout/);
  }
});
