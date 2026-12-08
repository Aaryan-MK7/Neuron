import test from 'node:test';
import assert from 'node:assert/strict';
import { spawn, spawnSync } from 'node:child_process';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../..', import.meta.url));
const web = join(root, 'web');
const require = createRequire(join(web, 'package.json'));
const { chromium, expect } = require('@playwright/test');
const project = 'neuron';
const serviceName = 'neuron';
const environment = { ...process.env, GOTOOLCHAIN: 'local' };

async function freePort() {
  const server = createServer();
  await new Promise((resolve, reject) => { server.once('error', reject); server.listen(0, '127.0.0.1', resolve); });
  const port = server.address().port;
  await new Promise(resolve => server.close(resolve));
  return port;
}

function launch(command, args, options = {}) {
  const child = spawn(command, args, { cwd: root, env: environment, stdio: ['ignore', 'pipe', 'pipe'], ...options });
  const record = { child, log: '', error: null };
  for (const stream of [child.stdout, child.stderr]) stream.on('data', chunk => { record.log = (record.log + chunk).slice(-64_000); });
  child.on('error', error => { record.error = error; });
  record.closed = new Promise(resolve => child.once('close', resolve));
  return record;
}

async function stop(record) {
  if (!record) return;
  if (record.child.exitCode !== null || record.child.signalCode !== null) { await record.closed; return; }
  record.child.kill('SIGTERM');
  const timer = setTimeout(() => record.child.kill('SIGKILL'), 3000);
  try { await record.closed; } finally { clearTimeout(timer); }
}

async function waitForHTTP(url, record) {
  const deadline = Date.now() + 15_000;
  while (Date.now() < deadline) {
    if (record.error || record.child.exitCode !== null) throw new Error(`Process exited: ${record.error ?? record.log}`);
    try {
      const response = await fetch(url, { signal: AbortSignal.timeout(500) });
      await response.arrayBuffer();
      if (response.ok) return;
    } catch { /* Wait only within the explicit startup budget. */ }
    await new Promise(resolve => setTimeout(resolve, 30));
  }
  throw new Error(`Listener startup timed out: ${record.log}`);
}

test('real development and production consoles preserve fail-closed service state', { timeout: 120_000 }, async t => {
  const temporary = await mkdtemp(join(tmpdir(), `${project}-browser-`));
  const binary = join(temporary, serviceName);
  const build = spawnSync(process.env.GO || 'go', ['build', '-o', binary, `./cmd/${serviceName}`], {
    cwd: root, env: environment, encoding: 'utf8', timeout: 90_000,
  });
  assert.equal(build.status, 0, `Go build failed: ${build.error ?? build.stderr}`);
  const apiPort = await freePort();
  const uiPort = await freePort();
  const apiURL = `http://127.0.0.1:${apiPort}`;
  const uiURL = `http://127.0.0.1:${uiPort}`;
  const serviceEnvironment = { ...environment, NEURON_LISTEN: `127.0.0.1:${apiPort}`, NEURON_SHUTDOWN_TIMEOUT: '2s' };
  const frontendEnvironment = { ...environment, NEURON_API_TARGET: apiURL };
  const startBackend = () => launch(binary, ['serve'], { env: serviceEnvironment });
  let backend = startBackend();
  let frontend;
  let preview;
  let browser;
  try {
    await waitForHTTP(`${apiURL}/healthz`, backend);
    frontend = launch(process.execPath, [join(web, 'node_modules/vite/bin/vite.js'), '--port', String(uiPort)], { cwd: web, env: frontendEnvironment });
    await waitForHTTP(uiURL, frontend);
    browser = await chromium.launch({ headless: true, ...(process.env.PLAYWRIGHT_CHANNEL ? { channel: process.env.PLAYWRIGHT_CHANNEL } : {}) });
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
    const pageErrors = [];
    page.on('pageerror', error => pageErrors.push(error.message));
    await t.test('real service status, readiness, and refresh', async () => {
      await page.goto(uiURL);
      await expect(page.getByRole('heading', { level: 1 })).toHaveText('Neuron development');
      await expect(page.getByTestId('service-connection')).toHaveText('Live');
      await expect(page.getByTestId('product-readiness')).toHaveText('Not ready');
      const response = await page.request.get(`${uiURL}/readyz`);
      assert.equal(response.status(), 503);
      assert.equal((await response.json()).ready, false);
      await page.getByRole('button', { name: 'Refresh status' }).click();
      await expect(page.getByTestId('service-connection')).toHaveText('Live');
      assert.equal(await page.locator('form, input, textarea').count(), 0);
    });
    await t.test('desktop and narrow mobile layouts do not overflow', async () => {
      for (const width of [1440, 390, 320]) {
        await page.setViewportSize({ width, height: 900 });
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), true, `overflow at ${width}px`);
        await expect(page.getByRole('button', { name: 'Refresh status' })).toBeVisible();
      }
    });
    await t.test('backend outage clears stale liveness and restart recovers', async () => {
      await stop(backend);
      await page.getByRole('button', { name: 'Refresh status' }).click();
      await expect(page.getByTestId('service-connection')).toHaveText('Unavailable');
      await expect(page.getByRole('alert')).toContainText('Service unavailable');
      await expect(page.locator('.version')).toHaveText('Not connected');
      backend = startBackend();
      await waitForHTTP(`${apiURL}/healthz`, backend);
      await page.getByRole('button', { name: 'Refresh status' }).click();
      await expect(page.getByTestId('service-connection')).toHaveText('Live');
      await expect(page.getByRole('alert')).toHaveCount(0);
    });
    await t.test('invalid protocol or claimed readiness cannot appear healthy', async () => {
      await page.route('**/api/v1/status', route => route.fulfill({
        json: { service: serviceName, version: 'unverified', live: true, ready: true, status: 'development' },
      }));
      await page.getByRole('button', { name: 'Refresh status' }).click();
      await expect(page.getByTestId('service-connection')).toHaveText('Unavailable');
      await expect(page.getByTestId('product-readiness')).toHaveText('Not ready');
      await page.unroute('**/api/v1/status');
      await page.getByRole('button', { name: 'Refresh status' }).click();
      await expect(page.getByTestId('service-connection')).toHaveText('Live');
    });
    await t.test('production assets retain real status behavior', async () => {
      const result = spawnSync(process.execPath, [join(web, 'node_modules/vite/bin/vite.js'), 'build'], { cwd: web, env: frontendEnvironment, encoding: 'utf8', timeout: 30_000 });
      assert.equal(result.status, 0, result.stderr);
      await readFile(join(web, 'dist/index.html'));
      const port = await freePort();
      preview = launch(process.execPath, [join(web, 'node_modules/vite/bin/vite.js'), 'preview', '--port', String(port)], { cwd: web, env: frontendEnvironment });
      await waitForHTTP(`http://127.0.0.1:${port}`, preview);
      await page.goto(`http://127.0.0.1:${port}`);
      await expect(page.getByTestId('service-connection')).toHaveText('Live');
      await expect(page.getByTestId('product-readiness')).toHaveText('Not ready');
    });
    assert.deepEqual(pageErrors, [], 'browser runtime errors');
  } finally {
    await browser?.close();
    await stop(preview);
    await stop(frontend);
    await stop(backend);
    await rm(temporary, { recursive: true, force: true });
  }
});
