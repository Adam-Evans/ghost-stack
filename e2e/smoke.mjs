// Browser smoke test: two live tabs plus a no-JavaScript tab against a running app.
// Run with `task e2e`. Node is only needed for this test; the app has no Node anywhere.
import { chromium } from 'playwright-core';
import assert from 'node:assert/strict';

const base = process.env.BASE_URL ?? 'http://localhost:8097/';
const todos = new URL('todos', base).href;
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
  await a.getByRole('button', { name: 'Ping the server' }).click();
  await a.locator('#ping').getByText('Go rendered this at').waitFor();
  step('welcome page: ping swaps in a server-rendered fragment');

  await a.getByRole('link', { name: 'How it\'s built' }).click();
  await a.locator('h3', { hasText: 'internal/todo' }).waitFor();
  step('architecture page renders the layer table');

  await a.goto(new URL('traffic', base).href);
  const polls = [];
  a.on('response', res => { if (res.url().includes('/traffic/feed')) polls.push(res.status()); });
  const rps = () => a.locator('#traffic-metrics dd').first().textContent();
  const before = await rps();
  const bars = await a.locator('#traffic-metrics rect').count();
  await a.waitForFunction(n => document.querySelectorAll('#traffic-metrics rect').length > n, bars, { timeout: 4000 });
  step(`traffic metrics pushed over SSE (requests/s ${before} -> ${await rps()})`);
  for (let i = 0; i < 40 && !polls.includes(304); i++) await a.waitForTimeout(250);
  assert.ok(polls.includes(304), `expected a skipped poll, got ${polls}`);
  step(`feed polled every 2 s; unchanged polls answered 304 (${polls.join(', ')})`);

  await a.goto(todos);
  await b.goto(todos);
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
  await nojs.getByRole('button', { name: 'Ping the server' }).click();
  await nojs.getByText('Go rendered this at').waitFor();
  await nojs.goto(todos);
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
