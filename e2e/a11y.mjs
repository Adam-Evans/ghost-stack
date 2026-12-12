// WCAG 2.2 AA on every page: axe-core's rules in both themes, plus the checks a
// rule engine can't make (keyboard skip, reflow, text spacing, motion, Windows
// high contrast, live regions). axe-core runs in the test browser only; the app
// never serves it.
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { browser, url, step, problems, visitors } from './lib.mjs';

const axePath = fileURLToPath(new URL('./node_modules/axe-core/axe.min.js', import.meta.url));
const tags = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa', 'best-practice'];
const v = await visitors({ bypassCSP: true }, 'a11y');
const { pages } = v;

async function audit(page, context = null, options = {}) {
  await page.addScriptTag({ path: axePath });
  const r = await page.evaluate(([c, o]) => axe.run(c ?? document, o), [context, { runOnly: { type: 'tag', values: tags }, ...options }]);
  return r.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).slice(0, 3).join(', ')}`);
}

// /ui shows every component twice, once per theme, so names repeat by design:
// landmarks must be unique within each copy instead.
async function auditPage(page, p) {
  if (p !== '/ui') return audit(page);
  const all = await audit(page, null, { rules: { 'landmark-unique': { enabled: false } } });
  const dark = await audit(page, { exclude: [['[data-kit-pane="light"]']] }, { runOnly: ['landmark-unique'] });
  return [...all, ...dark];
}

let audited = 0;
for (const theme of ['dark', 'light']) {
  for (const p of pages) {
    const page = v.at(p);
    await page.goto(url(p));
    await page.evaluate((t) => { document.documentElement.dataset.theme = t; }, theme);
    await page.waitForTimeout(300);
    assert.deepEqual(await auditPage(page, p), [], `${p} (${theme}) axe-core violations`);
    audited++;
  }
}
const page = v.anon;
await page.goto(url('/ui'));
await page.getByRole('button', { name: 'Delete project…' }).first().click();
await page.locator('dialog[open]').first().waitFor();
await page.waitForTimeout(500); // let the open animation finish
assert.deepEqual(await audit(page, 'dialog[open]'), [], 'open modal axe-core violations');
step(`axe-core finds no WCAG 2.2 AA or best-practice violations on ${pages.length} pages × 2 themes (${audited} audits) or in an open modal`);

for (const p of pages) {
  const page = v.at(p);
  await page.goto(url(p));
  assert.equal(await page.locator('h1').count(), 1, `${p} should have exactly one h1`);
  await page.keyboard.press('Tab');
  const first = await page.evaluate(() => ({ text: document.activeElement.textContent.trim(), href: document.activeElement.getAttribute('href'), shown: document.activeElement.getBoundingClientRect().top >= 0 }));
  assert.deepEqual(first, { text: 'Skip to content', href: '#main', shown: true }, `${p}: first Tab should show the skip link`);
  await page.keyboard.press('Enter');
  await page.keyboard.press('Tab');
  assert.ok(await page.evaluate(() => !!document.activeElement.closest('main')), `${p}: after skipping, Tab should land inside main`);
}
step('every page has one h1, and the first Tab shows a skip link that jumps past the header into main');

// 1.4.10 Reflow (320 CSS px is 1280 px at 400% zoom) and 1.4.12 Text spacing.
await v.resize({ width: 320, height: 640 });
for (const p of pages) {
  const page = v.at(p);
  await page.goto(url(p));
  // Wide fonts, so the result doesn't depend on what the machine falls back to.
  await page.addStyleTag({ content: ':root { --font-sans: Verdana, "DejaVu Sans", sans-serif; --font-mono: "DejaVu Sans Mono", monospace; } * { line-height: 1.5 !important; letter-spacing: .12em !important; word-spacing: .16em !important; } p { margin-bottom: 2em !important; }' });
  await page.waitForTimeout(100);
  const res = await page.evaluate(() => {
    const over = document.documentElement.scrollWidth - innerWidth;
    // Text cut off by its own box: overflow hides it and nothing scrolls to it.
    // Ellipsis truncation is deliberate and keeps the full text in a title or detail view.
    const clipped = [];
    for (const el of document.body.querySelectorAll('*')) {
      const cs = getComputedStyle(el);
      if (!el.getClientRects().length || el.closest('.sr-only, [hidden], dialog:not([open])') || cs.textOverflow === 'ellipsis') continue;
      if (!['hidden', 'clip'].includes(cs.overflowX) && !['hidden', 'clip'].includes(cs.overflowY)) continue;
      if (!el.textContent.trim()) continue;
      if (el.scrollHeight > el.clientHeight + 2 || el.scrollWidth > el.clientWidth + 2) clipped.push(`${el.tagName.toLowerCase()}.${[...el.classList].join('.')}`);
    }
    return { over, clipped };
  });
  assert.ok(res.over <= 0, `${p} scrolls sideways by ${res.over}px at 320px with wide text spacing`);
  assert.deepEqual(res.clipped, [], `${p} clips text at 320px with wide text spacing`);
}
step('every page reflows at 320px (400% zoom) with WCAG text spacing: no sideways scroll, no clipped text');

const rv = await visitors({ reducedMotion: 'reduce' }, 'reduced motion');
for (const p of pages) {
  const reduced = rv.at(p);
  await reduced.goto(url(p));
  await reduced.waitForTimeout(800);
  const moving = await reduced.evaluate(() => document.getAnimations()
    // A live update can start a 1 ms transition just as we look; that isn't motion.
    .filter((a) => a.playState === 'running' && !a.effect?.target?.closest?.('.ui-spinner'))
    .filter((a) => { const t = a.effect.getComputedTiming(); return t.iterations === Infinity || t.duration > 50; })
    .map((a) => `${a.animationName ?? a.transitionProperty ?? 'animation'} on ${a.effect?.target?.className}`));
  assert.deepEqual(moving, [], `${p} keeps moving under reduced motion`);
}
step('with reduced motion on, nothing on any page keeps moving (busy spinners slow down instead)');

const fv = await visitors({ forcedColors: 'active' }, 'forced colours');
for (const p of pages) {
  const forced = fv.at(p);
  await forced.goto(url(p));
  // In Windows high contrast backgrounds and shadows are dropped, so a control
  // whose shape came only from them would vanish: each needs a border.
  const shapeless = await forced.evaluate(() => [...document.querySelectorAll('button, input:not([type=hidden]):not([type=checkbox]):not([type=radio]), select, textarea')]
    .filter((el) => el.getClientRects().length && !el.closest('.sr-only, [hidden], dialog:not([open]), [popover]:not(:popover-open)'))
    .filter((el) => { const cs = getComputedStyle(el); return ['Top', 'Right', 'Bottom', 'Left'].every((s) => parseFloat(cs[`border${s}Width`]) === 0); })
    .map((el) => `${el.tagName.toLowerCase()} "${(el.textContent || el.getAttribute('aria-label') || el.name || '').trim()}"`));
  assert.deepEqual(shapeless, [], `${p}: controls with no border vanish in forced colours`);
  for (let i = 0; i < 4; i++) {
    await forced.keyboard.press('Tab');
    const ring = await forced.evaluate(() => { const cs = getComputedStyle(document.activeElement); return cs.outlineStyle !== 'none' && parseFloat(cs.outlineWidth) > 0; });
    assert.ok(ring, `${p}: focused element ${i + 1} shows no outline in forced colours`);
  }
}
step('in Windows high contrast every control keeps a visible edge and the focus ring stays');

// Regions the server pushes into every second must not be live regions, or a
// screen reader would talk over the user on every tick.
await v.resize({ width: 1280, height: 900 });
if (pages.includes('/ops')) {
  await page.goto(url('/ops'));
  // The regions OpsUpdate pushes into each tick, and the table each tick refetches.
  const pushed = ['#ops-clock', '#ops-kpis', '#ops-services', '#ops-team', '#ops-activity', '#ops-load', '#ops-tasks'];
  const live = await page.evaluate((pushed) => pushed.flatMap((id) => {
    const region = document.querySelector(id);
    if (!region) return [`${id} missing`];
    return [region, ...region.querySelectorAll('*')]
      .filter((el) => el.matches('[aria-live]:not([aria-live=off]), [role=status], [role=log], [role=alert]') && !el.closest('[aria-hidden=true]'))
      .map((el) => `${id}: ${el.outerHTML.slice(0, 80)}`);
  }), pushed);
  assert.deepEqual(live, [], 'live regions inside the server-pushed ops console');
}
assert.equal(await page.locator('#flash').getAttribute('aria-live'), 'polite', 'flash messages should be announced politely');
step('flash messages are announced politely; the server-pushed ops console is not a live region');

assert.deepEqual(problems.filter((m) => !m.includes('status of 404')), [], 'console errors or CSP violations');
step('no console errors or CSP violations');
await browser.close();
