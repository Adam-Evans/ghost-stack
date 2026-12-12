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

// Every token set to a value no real theme would use, so a component that
// ignores a token keeps its old look and fails the comparison below.
export const testTheme = {
  '--color-canvas': 'rgb(10, 20, 30)',
  '--color-surface': 'rgb(11, 21, 31)',
  '--color-surface-raised': 'rgb(12, 22, 32)',
  '--color-fg': 'rgb(240, 230, 220)',
  '--color-fg-muted': 'rgb(200, 190, 180)',
  '--color-fg-subtle': 'rgb(170, 160, 150)',
  '--color-border': 'rgb(1, 100, 1)',
  '--color-border-strong': 'rgb(2, 150, 2)',
  '--color-primary': 'rgb(200, 0, 100)',
  '--color-primary-fg': 'rgb(255, 255, 250)',
  '--color-accent': 'rgb(0, 200, 200)',
  '--color-success': 'rgb(0, 210, 0)',
  '--color-warning': 'rgb(210, 210, 0)',
  '--color-danger': 'rgb(250, 60, 60)',
  '--color-info': 'rgb(60, 60, 250)',
  '--color-focus': 'rgb(255, 200, 0)',
  '--font-sans': '"Courier New", monospace',
  '--font-display': 'Georgia, serif',
  '--radius-control': '3px',
  '--radius-panel': '5px',
  '--radius-pill': '7px',
  '--shadow-panel': '0 0 0 4px rgb(9, 9, 9)',
  '--shadow-overlay': '0 0 0 6px rgb(8, 8, 8)',
  '--color-scrollbar': 'rgb(7, 7, 7)',
  '--ui-border-width': '3px',
};

// applyTestTheme swaps every token for the test theme's, overriding theme.css.
// The page's context needs bypassCSP, since this adds an inline <style>.
export async function applyTestTheme(page) {
  await page.evaluate((vars) => {
    const s = document.createElement('style');
    s.textContent = `:root { ${Object.entries(vars).map(([k, v]) => `${k}: ${v};`).join(' ')} }`;
    document.head.append(s);
  }, testTheme);
  await page.waitForTimeout(500); // let colour transitions finish
}

// contrast measures text (and, for 'ui', boundary) colours against what is
// really painted behind them, compositing translucent layers on a canvas.
export function contrast([checks, scope]) {
  const cv = document.createElement('canvas');
  cv.width = cv.height = 1;
  const ctx = cv.getContext('2d', { willReadFrequently: true });
  const paint = (layers) => {
    ctx.clearRect(0, 0, 1, 1);
    for (const c of layers) { ctx.fillStyle = c; ctx.fillRect(0, 0, 1, 1); }
    return [...ctx.getImageData(0, 0, 1, 1).data].slice(0, 3);
  };
  const lum = (rgb) => {
    const [r, g, b] = rgb.map((v) => { v /= 255; return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
  const backdrop = (el) => {
    const layers = [];
    for (let n = el; n; n = n.parentElement) {
      const bg = getComputedStyle(n).backgroundColor;
      if (bg && bg !== 'rgba(0, 0, 0, 0)') layers.unshift(bg);
      if (n.matches(scope)) break;
    }
    return layers;
  };
  const out = [];
  for (const pane of document.querySelectorAll(scope)) {
    for (const [sel, kind, prop] of checks) {
      for (const el of pane.querySelectorAll(sel)) {
        if (el.disabled || el.closest('dialog:not([open])')) continue;
        const cs = getComputedStyle(el, kind === 'placeholder' ? '::placeholder' : null);
        const fg = kind === 'ui' ? cs.getPropertyValue(prop) : cs.color;
        const under = kind === 'ui' ? backdrop(el.parentElement) : backdrop(el);
        const r = ratio(paint([...under, fg]), paint(under));
        const size = parseFloat(cs.fontSize), bold = parseInt(cs.fontWeight) >= 700;
        const need = kind === 'ui' || size >= 24 || (bold && size >= 18.66) ? 3 : 4.5;
        out.push({ theme: pane.dataset.kitPane ?? document.documentElement.dataset.theme ?? 'dark', sel, kind, ratio: Math.round(r * 100) / 100, need });
      }
    }
  }
  return out;
}


// Every page the app serves, for suites that check them all. The demo pages go
// when the demos are stripped; whatever is still served gets checked, plus a 404.
export const listedPages = ['/', '/architecture', '/traffic', '/ops', '/todos', '/login', '/signup', '/account',
  '/ui', '/ui/table', '/ui/photos/1'];

// signedIn opens a page in a new context with a fresh account, so /account is reachable.
export async function signedIn(options = {}) {
  const ctx = await browser.newContext(options);
  const page = await ctx.newPage();
  await page.goto(url('/signup'));
  await page.fill('#email', `pages-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`);
  await page.fill('#password', 'a long enough password for pages');
  await page.getByRole('button', { name: /create account/i }).click();
  await page.waitForURL((u) => !u.pathname.startsWith('/signup'));
  return { ctx, page };
}

// visitors gives a signed-out page and a signed-in one in the same browser
// settings: signed in, /login and /signup redirect away, and signed out,
// /account does. at(path) is the one that sees the page itself.
export async function visitors(options = {}, name = 'pages') {
  const anon = watch(await (await browser.newContext(options)).newPage(), `${name} (signed out)`);
  const { page } = await signedIn(options);
  const user = watch(page, `${name} (signed in)`);
  const at = (p) => (p === '/account' ? user : anon);
  const pages = [];
  for (const p of listedPages) {
    const res = await at(p).request.get(url(p));
    if (res.status() === 200 && new URL(res.url()).pathname === p) pages.push(p);
  }
  pages.push('/no-such-page');
  return { anon, user, at, pages, resize: (size) => Promise.all([anon.setViewportSize(size), user.setViewportSize(size)]) };
}
