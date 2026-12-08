import { isIP } from 'node:net';

export function loopbackTarget(value) {
  let target;
  try { target = new URL(value); } catch { throw new Error('API target must be a literal loopback HTTP origin with a port'); }
  const host = target.hostname.replace(/^\[|\]$/g, '');
  const loopback = host === '::1' || (isIP(host) === 4 && host.startsWith('127.'));
  if (!loopback || target.protocol !== 'http:' || !target.port ||
      target.username || target.password || target.pathname !== '/' ||
      target.search || target.hash || value.includes('?') || value.includes('#')) {
    throw new Error('API target must be a literal loopback HTTP origin with a port');
  }
  return target.origin;
}

export function requireLoopbackListeners(config) {
  if (config.server.host !== '127.0.0.1' || config.preview.host !== '127.0.0.1') {
    throw new Error('Development listeners must remain on 127.0.0.1 until authentication is implemented');
  }
}
