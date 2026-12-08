import test from 'node:test';
import assert from 'node:assert/strict';
import { loopbackTarget, requireLoopbackListeners } from './proxy.mjs';

test('development proxy accepts only bounded loopback HTTP origins', () => {
  assert.equal(loopbackTarget('http://127.0.0.1:8080'), 'http://127.0.0.1:8080');
  assert.equal(loopbackTarget('http://[::1]:8080/'), 'http://[::1]:8080');
  for (const value of [
    '', 'not-a-url', 'http://localhost:8080', 'http://0.0.0.0:8080', 'http://192.0.2.1:8080',
    'https://127.0.0.1:8080', 'http://127.0.0.1', 'http://127.0.0.1:8080/api',
    'http://user:password@127.0.0.1:8080', 'http://127.0.0.1:8080/?', 'http://127.0.0.1:8080/#',
  ]) assert.throws(() => loopbackTarget(value), /literal loopback/);
});

test('public dev and preview host overrides fail before listener startup', () => {
  requireLoopbackListeners({ server: { host: '127.0.0.1' }, preview: { host: '127.0.0.1' } });
  for (const host of ['0.0.0.0', '::', 'localhost', true, undefined]) {
    assert.throws(() => requireLoopbackListeners({ server: { host }, preview: { host: '127.0.0.1' } }));
    assert.throws(() => requireLoopbackListeners({ server: { host: '127.0.0.1' }, preview: { host } }));
  }
});
