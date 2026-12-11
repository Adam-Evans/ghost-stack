// Browser smoke test for any GHOST app: the home page loads with htmx, with
// JavaScript off, and without console errors or CSP violations.
import assert from 'node:assert/strict';
import { browser, problems, step, url, watch } from './lib.mjs';

try {
  const page = watch(await browser.newPage(), 'home');
  const res = await page.goto(url('/'));
  assert.equal(res.status(), 200);
  await page.waitForFunction(() => window.htmx?.version);
  step(`home page loads with htmx ${await page.evaluate(() => htmx.version)}`);

  const nojs = await (await browser.newContext({ javaScriptEnabled: false })).newPage();
  assert.equal((await nojs.goto(url('/'))).status(), 200);
  step('home page loads with JavaScript off');

  const health = await page.request.get(url('/healthz'));
  assert.equal(await health.text(), 'ok');
  step('health check answers');

  const status = await page.request.get(url('/api/v1/status'));
  assert.equal((await status.json()).status, 'ok');
  step('JSON API answers /api/v1/status');

  assert.deepEqual(problems, [], 'no console errors or CSP violations');
  step('no console errors or CSP violations');
} finally {
  await browser.close();
}
