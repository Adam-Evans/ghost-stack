// Shared setup for the browser tests. Node is only needed for these tests; the app has none.
import { chromium } from 'playwright-core';

export const base = process.env.BASE_URL ?? 'http://localhost:8097/';
export const url = (path) => new URL(path, base).href;
export const browser = await chromium.launch({ channel: process.env.CHROME_CHANNEL ?? 'chrome', headless: true });
export const problems = [];

// watch records page errors and console errors. Deliberate 4xx responses (422
// validation) are logged by the browser and aren't problems.
export function watch(page, name) {
  page.on('pageerror', e => problems.push(`${name}: ${e.message}`));
  page.on('console', m => {
    if (m.type() === 'error' && !m.text().includes('422')) problems.push(`${name}: ${m.text()}`);
  });
  return page;
}

export const step = (msg) => console.log('ok -', msg);
