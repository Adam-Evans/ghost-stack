// Every page, in both themes: readable, fits a phone, and coloured only by the theme tokens.
import assert from 'node:assert/strict';
import { browser, url, watch, step, problems, testTheme, applyTestTheme, contrast } from './lib.mjs';

// The demo pages go when the demos are stripped; whatever is still served gets checked.
const listed = ['/', '/architecture', '/traffic', '/ops', '/todos', '/login', '/signup', '/account',
  '/ui', '/ui/table', '/ui/photos/1'];

const ctx = await browser.newContext({ bypassCSP: true, viewport: { width: 360, height: 800 } });
const page = watch(await ctx.newPage(), 'pages');
await page.goto(url('/signup'));
await page.fill('#email', `pages-${Date.now()}@example.com`);
await page.fill('#password', 'a long enough password for pages');
await page.getByRole('button', { name: /create account/i }).click();
await page.waitForURL((u) => !u.pathname.startsWith('/signup'));
const pages = [];
for (const p of listed) if ((await page.request.get(url(p))).status() === 200) pages.push(p);
pages.push('/no-such-page');

// Marks visible elements that paint their own text, so contrast() checks
// exactly those; sr-only text and svg labels aren't painted.
const markText = () => {
  for (const el of document.querySelectorAll('[data-tc]')) el.removeAttribute('data-tc');
  for (const el of document.body.querySelectorAll('*')) {
    if (el.closest('svg, [hidden], dialog:not([open]), [popover]:not(:popover-open), .sr-only')) continue;
    const own = [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
    if (!own || !el.getClientRects().length) continue;
    const cs = getComputedStyle(el);
    if (cs.visibility !== 'visible' || parseFloat(cs.opacity) === 0) continue;
    el.dataset.tc = '';
  }
};

let lowest = { dark: 99, light: 99 }, checks = 0;
for (const theme of ['dark', 'light']) {
  for (const p of pages) {
    await page.goto(url(p));
    await page.evaluate((t) => { document.documentElement.dataset.theme = t; }, theme);
    await page.waitForTimeout(350);

    const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
    assert.ok(over <= 0, `${p} (${theme}) scrolls sideways by ${over}px at 360px`);

    await page.evaluate(markText);
    const res = await page.evaluate(contrast, [[['[data-tc]', 'text']], 'html']);
    const bad = res.filter((r) => r.ratio < r.need);
    assert.deepEqual(bad, [], `${p} (${theme}) text below WCAG AA`);
    checks += res.length;
    for (const r of res) lowest[theme] = Math.min(lowest[theme], r.ratio);
  }
}
step(`${pages.length} pages fit a 360px screen in both themes`);
step(`${checks} text contrast checks across every page pass WCAG AA; lowest dark ${lowest.dark}, light ${lowest.light}`);

// With every token swapped for an odd test value, any colour still showing
// that isn't one of them, or a color-mix of two of them, came from somewhere
// other than the theme. Mixes are straight lines in OKLab, so test there.
const allowed = Object.entries(testTheme).filter(([k]) => k.startsWith('--color')).map(([, v]) => v);
for (const p of pages) {
  await page.goto(url(p));
  await applyTestTheme(page);
  const stray = await page.evaluate((allowed) => {
    const probe = document.body.appendChild(document.createElement('i'));
    // "/ 1" drops the alpha, so token/20 compares as the token itself.
    const lab = (c) => { probe.style.color = `oklab(from ${c} l a b / 1)`; return getComputedStyle(probe).color.match(/-?[\d.e-]+/g).map(Number); };
    const tokens = allowed.map(lab);
    const near = (p, a, b) => {
      const d = a.map((v, i) => b[i] - v), len = d.reduce((s, v) => s + v * v, 0);
      const t = len ? Math.min(1, Math.max(0, d.reduce((s, v, i) => s + v * (p[i] - a[i]), 0) / len)) : 0;
      return Math.hypot(...p.map((v, i) => v - (a[i] + t * d[i]))) < 0.004;
    };
    const ok = (c) => {
      if (/ \/ 0\)$|^rgba\(0, 0, 0, 0\)$|^transparent$/.test(c)) return true;
      const p = lab(c);
      return tokens.some((a) => tokens.some((b) => near(p, a, b)));
    };
    const out = new Set();
    for (const el of document.body.querySelectorAll('*')) {
      if (!el.getClientRects().length || el.closest('[hidden], dialog:not([open]), [popover]:not(:popover-open)')) continue;
      const cs = getComputedStyle(el);
      const props = ['color', 'background-color'];
      for (const side of ['top', 'right', 'bottom', 'left']) if (parseFloat(cs[`border-${side}-width`]) > 0) props.push(`border-${side}-color`);
      if (cs.outlineStyle !== 'none' && parseFloat(cs.outlineWidth) > 0) props.push('outline-color');
      if (el instanceof SVGGeometryElement || el instanceof SVGTextElement) props.push('fill', 'stroke');
      for (const prop of props) {
        const v = cs.getPropertyValue(prop);
        if (v && v !== 'none' && !v.startsWith('url(') && !ok(v)) out.add(`${el.tagName.toLowerCase()}.${[...el.classList].join('.')} ${prop}: ${v}`);
      }
    }
    probe.remove();
    return [...out];
  }, allowed);
  assert.deepEqual(stray, [], `${p} paints colours that aren't theme tokens`);
}
step(`swapping only the theme tokens recolours every element on all ${pages.length} pages; nothing keeps a colour of its own`);

// /no-such-page is a 404 on purpose; the browser logs each load of it.
assert.deepEqual(problems.filter((m) => !m.includes('status of 404')), [], 'console errors or CSP violations');
step('no console errors or CSP violations');
await browser.close();
