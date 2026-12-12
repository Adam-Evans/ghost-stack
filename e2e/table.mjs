// The UI kit's data table (/ui/table): search, filter, sort, page and a row
// action with JS on and off, priority columns folding into row details on
// narrow screens, and the theme reaching every part of it.
import assert from 'node:assert/strict';
import { applyTestTheme, browser, contrast, problems, step, testTheme, url, watch } from './lib.mjs';

const rowsText = (page) => page.locator('#invoices-body tr.ui-row').allInnerTexts();
const amounts = (page) => page.$$eval('#invoices-body tr.ui-row', (rows) =>
  rows.map((r) => Number(r.querySelectorAll('td')[6].innerText.replace(/[£,]/g, ''))));
const range = (page) => page.locator('.ui-pager p').innerText();

try {
  const ctx = await browser.newContext({ bypassCSP: true });
  const page = watch(await ctx.newPage(), 'table');
  assert.equal((await page.goto(url('/ui/table'))).status(), 200);
  await page.waitForFunction(() => window.htmx?.version);
  assert.equal((await rowsText(page)).length, 10);
  assert.equal(await range(page), '1–10 of 57');

  const amountHeader = page.locator('th', { hasText: 'Amount' });
  await amountHeader.getByRole('link').click();
  await page.waitForURL(/sort=amount/);
  await page.waitForFunction(() => document.querySelector('th[aria-sort="ascending"]')?.innerText.includes('Amount'));
  const up = await amounts(page);
  assert.deepEqual(up, [...up].sort((a, b) => a - b), 'ascending by amount');
  await amountHeader.getByRole('link').click();
  await page.waitForURL(/dir=desc/);
  await page.waitForFunction(() => document.querySelector('th[aria-sort="descending"]')?.innerText.includes('Amount'));
  const down = await amounts(page);
  assert.deepEqual(down, [...down].sort((a, b) => b - a), 'descending by amount');
  step('sorting swaps the table in place, flips direction, sets aria-sort and the URL');

  await page.locator('#invoices-q').pressSequentially('grace', { delay: 30 });
  await page.waitForURL(/q=grace/);
  await page.waitForFunction(() => document.querySelector('.ui-pager p').innerText === '1–6 of 6');
  assert.ok((await rowsText(page)).every((r) => r.includes('Grace Hopper')), 'every row matches the search');
  assert.equal(await page.evaluate(() => document.activeElement?.id), 'invoices-q', 'typing keeps focus in the search box');
  assert.match(page.url(), /sort=amount/, 'search keeps the sort');
  step('search narrows rows as you type, keeps focus and the sort');

  await page.goto(url('/ui/table'));
  await page.locator('#invoices-status').selectOption('overdue');
  await page.waitForURL(/status=overdue/);
  await page.waitForFunction(() => document.querySelector('.ui-pager p').innerText === '1–10 of 11');
  assert.ok((await page.locator('#invoices-body .ui-badge').allInnerTexts()).every((t) => t.trim() === 'Overdue'));
  assert.match(await page.locator('th', { hasText: 'Customer' }).getByRole('link').getAttribute('href'), /status=overdue/, 'sort links keep the filter');
  await page.getByRole('link', { name: 'Next' }).click();
  await page.waitForURL(/page=2/);
  await page.waitForFunction(() => document.querySelector('.ui-pager p').innerText === '11–11 of 11');
  step('status filter, and paging that keeps it');

  await page.goto(url('/ui/table?sort=id&dir=asc'));
  await page.getByRole('button', { name: 'Mark paid: INV-1002' }).click();
  await page.locator('#invoices-row-INV-1002 .ui-badge', { hasText: 'Paid' }).waitFor();
  assert.equal(await page.getByRole('button', { name: 'Mark paid: INV-1002' }).count(), 0);
  assert.match(page.url(), /sort=id/, 'the action leaves the view where it was');
  step('row action posts, and the table comes back in the same view');

  const nojs = await (await browser.newContext({ javaScriptEnabled: false })).newPage();
  await nojs.goto(url('/ui/table'));
  await nojs.locator('th', { hasText: 'Invoice' }).getByRole('link').click();
  await nojs.waitForURL(/sort=id/);
  await nojs.fill('#invoices-q', 'INV-100');
  await nojs.getByRole('button', { name: 'Search' }).click();
  await nojs.waitForURL(/q=INV-100/);
  assert.equal(await nojs.locator('.ui-pager p').innerText(), '1–9 of 9');
  await nojs.getByRole('button', { name: 'Mark paid: INV-1005' }).click();
  await nojs.waitForURL(/q=INV-100/);
  await nojs.locator('#invoices-row-INV-1005 .ui-badge', { hasText: 'Paid' }).waitFor();
  await nojs.goto(url('/ui/table'));
  await nojs.getByRole('link', { name: 'Next' }).click();
  await nojs.waitForURL(/page=2/);
  step('with JavaScript off: sort, search, a row action (303 back to the same view) and paging');

  for (const [width, hidden, shown] of [[360, ['Email', 'Status', 'Due'], ['Invoice', 'Customer', 'Amount']], [800, ['Email', 'Due'], ['Status']], [1280, [], ['Email', 'Status', 'Due']]]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(url('/ui/table'));
    const vis = await page.$$eval('thead th', (ths) => Object.fromEntries(ths.map((th) => [th.textContent.replace(/[▲▼↕]/g, '').trim(), getComputedStyle(th).display !== 'none'])));
    for (const h of hidden) assert.equal(vis[h], false, `${h} hidden at ${width}px`);
    for (const h of shown) assert.equal(vis[h], true, `${h} shown at ${width}px`);
    const toggle = page.locator('#invoices-row-INV-1003 .ui-row-toggle'); // overdue, so it has an action
    assert.equal(await toggle.isVisible(), hidden.length > 0, `row toggle only when columns are hidden (${width}px)`);
    if (hidden.length) {
      await toggle.click();
      const detail = page.locator('#invoices-detail-INV-1003');
      await detail.waitFor();
      const labels = await detail.locator('dt').evaluateAll((dts) => dts.filter((d) => d.checkVisibility()).map((d) => d.innerText));
      assert.deepEqual(labels, hidden, `details show exactly the hidden columns at ${width}px`);
      assert.equal(await detail.locator('.ui-detail-actions').isVisible(), width < 640, `row actions move into the details only on a phone (${width}px)`);
    }
    const { scroll, inner, boxScrolls } = await page.evaluate(() => {
      const box = document.querySelector('#invoices .ui-scroll-x');
      return { scroll: document.documentElement.scrollWidth, inner: innerWidth, boxScrolls: box.scrollWidth > box.clientWidth };
    });
    assert.ok(scroll <= inner, `no sideways scroll at ${width}px`);
    assert.equal(boxScrolls, false, `the table fits its box at ${width}px, with nothing scrolled out of sight`);
  }
  step('columns fold by priority at 360px and 800px; row details show exactly what is hidden, plus the actions on a phone; the table fits with nothing scrolled out of sight');

  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto(url('/ui/table?sort=amount&dir=asc'));
  const checks = [['th', 'text'], ['td', 'text'], ['.ui-badge', 'text'], ['.ui-sort-icon', 'text'], ['.ui-pager p', 'text'], ['.ui-btn', 'text']];
  for (const theme of ['dark', 'light']) {
    await page.evaluate((t) => { document.documentElement.dataset.theme = t; }, theme);
    const failing = (await page.evaluate(contrast, [checks, 'main'])).filter((r) => r.ratio < r.need);
    assert.deepEqual(failing, [], `contrast in ${theme}`);
  }
  const probe = () => page.evaluate(() => {
    const cs = (sel, p) => getComputedStyle(document.querySelector(sel)).getPropertyValue(p);
    return [cs('#invoices th', 'color'), cs('#invoices td', 'border-bottom-color'), cs('th[aria-sort] .ui-sort-icon', 'color'), cs('#invoices td', 'font-family')];
  });
  const before = await probe();
  await applyTestTheme(page);
  const after = await probe();
  assert.deepEqual(after, [testTheme['--color-fg-muted'], testTheme['--color-border'], testTheme['--color-accent'], testTheme['--font-sans']]);
  assert.ok(before.every((v, i) => v !== after[i]));
  step('table text meets WCAG AA in both themes, and follows the theme tokens');

  assert.deepEqual(problems, [], 'no console errors or CSP violations');
  step('no console errors or CSP violations');
} finally {
  await browser.close();
}
