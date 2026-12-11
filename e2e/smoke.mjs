// Browser smoke test: two live tabs plus a no-JavaScript tab against a running app.
// Run with `task e2e`. Node is only needed for this test; the app has no Node anywhere.
import { chromium } from 'playwright-core';
import assert from 'node:assert/strict';

const base = process.env.BASE_URL ?? 'http://localhost:8097/';
const browser = await chromium.launch({ channel: process.env.CHROME_CHANNEL ?? 'chrome', headless: true });
const problems = [];
const watch = (page, name) => {
  page.on('pageerror', e => problems.push(`${name}: ${e.message}`));
  page.on('console', m => {
    // The 422 for an invalid title is deliberate; the browser logs every 4xx.
    if (m.type() === 'error' && !m.text().includes('422')) problems.push(`${name}: ${m.text()}`);
  });
};
const step = (msg) => console.log('ok -', msg);

try {
  const ctx = await browser.newContext();
  const a = await ctx.newPage(); watch(a, 'tab A');
  const b = await ctx.newPage(); watch(b, 'tab B');
  await a.goto(base);
  await b.goto(base);
  await a.waitForFunction(() => window.htmx?.version);
  await a.waitForTimeout(300); // let both SSE connections open

  const title = `ghost ${Date.now()}`;
  await a.fill('#title', title);
  await a.press('#title', 'Enter');
  await a.waitForFunction(t => document.querySelector('#todo-list').textContent.includes(t) && document.querySelector('#title').value === '', title);
  step('add via htmx swaps the list and clears the form');

  await b.locator('#todo-list').getByText(title).waitFor({ timeout: 3000 });
  step('the other tab got the change over SSE');

  await b.locator('li', { hasText: title }).locator('button[aria-pressed]').click();
  await a.locator('li', { hasText: title }).locator('button[aria-pressed="true"]').waitFor({ timeout: 3000 });
  step('toggle in tab B reached tab A');

  await a.fill('#title', '   ');
  await a.press('#title', 'Enter');
  await a.locator('#title-error').waitFor();
  assert.ok(await a.isVisible('#todo-list'), 'list survives a 422');
  step('invalid title shows a 422 message in place');

  const nojs = await (await browser.newContext({ javaScriptEnabled: false })).newPage();
  await nojs.goto(base);
  const plain = `${title} no-js`;
  await nojs.fill('#title', plain);
  await nojs.press('#title', 'Enter');
  await nojs.getByText(plain).waitFor();
  await nojs.locator('li', { hasText: plain }).locator('button[aria-label^="Delete"]').click();
  await nojs.getByText(plain).waitFor({ state: 'detached' });
  step('add and delete work with JavaScript off');

  await b.locator('li', { hasText: title }).locator('button[aria-label^="Delete"]').click();
  await a.locator('li', { hasText: title }).waitFor({ state: 'detached', timeout: 3000 });
  step('cleanup delete synced');

  assert.deepEqual(problems, [], 'no console errors or CSP violations');
  step('no console errors or CSP violations');
} finally {
  await browser.close();
}
