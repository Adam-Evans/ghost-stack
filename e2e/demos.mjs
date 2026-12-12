// Browser tests for the demos: two live tabs plus a no-JavaScript tab.
// `task init` deletes this file along with the demos.
import assert from 'node:assert/strict';
import { base, browser, problems, step, url, watch } from './lib.mjs';

const todos = url('todos');

try {
  const ctx = await browser.newContext();
  const a = watch(await ctx.newPage(), 'tab A');
  const b = watch(await ctx.newPage(), 'tab B');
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
  // Any pushed change will do: the chart is a fixed window, so on a server that
  // has been up a while its bar count no longer grows.
  const metrics = await a.locator('#traffic-metrics').innerHTML();
  await a.waitForFunction(h => document.querySelector('#traffic-metrics').innerHTML !== h, metrics, { timeout: 4000 });
  step(`traffic metrics pushed over SSE (requests/s ${before} -> ${await rps()})`);
  for (let i = 0; i < 40 && !polls.includes(304); i++) await a.waitForTimeout(250);
  assert.ok(polls.includes(304), `expected a skipped poll, got ${polls}`);
  step(`feed polled every 2 s; unchanged polls answered 304 (${polls.join(', ')})`);

  await a.goto(url('ops'));
  await a.locator('#ops-speed dl').waitFor({ timeout: 10000 });
  step(`ops console measured itself: full render ${await a.locator('#ops-speed dd').first().textContent()}`);
  const clock = await a.locator('#ops-clock').textContent();
  await a.waitForFunction(c => document.querySelector('#ops-clock').textContent !== c, clock, { timeout: 4000 });
  step('ops console regions pushed over SSE');

  const rowsBefore = await a.locator('#ops-tasks-body').innerHTML();
  await a.waitForFunction(h => document.querySelector('#ops-tasks-body').innerHTML !== h, rowsBefore, { timeout: 5000 });
  step('task table re-fetched on the "tasks" signal');

  await a.locator('label', { hasText: 'Running' }).click();
  await a.waitForTimeout(600);
  const statuses = await a.locator('#ops-tasks-body tr.ui-row td:nth-child(5)').allTextContents();
  assert.ok(statuses.length > 0 && statuses.every(s => s.trim() === 'Running'), `running filter shows ${statuses}`);
  step(`status filter: ${statuses.length} running tasks, nothing else`);

  // The simulator moves tasks every second, so the row we pick can change under us; retry with a fresh pick.
  let completed = '';
  const tries = [];
  for (let attempt = 0; attempt < 5 && !completed; attempt++) {
    const id = (await a.locator('#ops-tasks-body tr.ui-row').first().getAttribute('id')).replace('ops-tasks-row-', '');
    try {
      await a.locator(`#ops-tasks-row-${id}`).getByRole('button', { name: `Complete #${id}` }).click({ timeout: 1500 });
      await a.locator(`#ops-tasks-row-${id}`).waitFor({ state: 'detached', timeout: 3000 });
      completed = id;
    } catch (e) { // usually the row moved before the click landed
      tries.push(`#${id}: ${e.message.split('\n')[0]}`);
    }
  }
  assert.ok(completed, `could not complete a running task in 5 tries:\n${tries.join('\n')}`);
  step(`completing #${completed} drops it from the running view`);

  await a.fill('#ops-tasks-q', 'gateway');
  await a.waitForTimeout(700);
  const services = await a.locator('#ops-tasks-body tr.ui-row td:nth-child(3)').allTextContents();
  assert.ok(services.every(s => s.trim() === 'gateway') || (await a.locator('#ops-tasks-body').textContent()).includes('No tasks match'), `search leaked ${services}`);
  step('active search narrows rows as you type');

  const opsNoJS = await (await browser.newContext({ javaScriptEnabled: false })).newPage();
  await opsNoJS.goto(url('ops?q=zzz-nothing'));
  await opsNoJS.getByText('No tasks match.').waitFor();
  step('ops filters work as a plain GET form with JavaScript off');

  // Wait for each tab's stream to open, not a fixed delay: slow CI runners need longer.
  const streamOpen = (page) => page.waitForResponse(r => r.url().includes('/todos/stream'), { timeout: 10000 });
  await Promise.all([streamOpen(a), a.goto(todos)]);
  await Promise.all([streamOpen(b), b.goto(todos)]);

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
  // (no-JS pages run no scripts, so there is nothing to watch)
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
