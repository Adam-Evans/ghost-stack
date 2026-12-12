// The UI kit at /ui: one theme file restyles every component, both themes meet
// WCAG AA contrast, and the modal and dismissible alert work with JS on and off.
import assert from 'node:assert/strict';
import { browser, problems, step, url, watch } from './lib.mjs';

// Every token set to a value no real theme would use, so a component that
// ignores a token keeps its old look and fails the comparison below.
const testTheme = {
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
const t = (name) => testTheme[name];

// What each component must look like under the test theme: [selector, property, expected].
const expected = [
  ['[data-kit-pane="dark"]', 'background-color', t('--color-canvas')],
  ['#d-name', 'background-color', t('--color-surface')],
  ['#d-name', 'border-top-color', t('--color-border-strong')],
  ['#d-name', 'border-top-width', t('--ui-border-width')],
  ['#d-name', 'border-top-left-radius', t('--radius-control')],
  ['#d-name', 'color', t('--color-fg')],
  ['#d-name', 'font-family', t('--font-sans')],
  ['#d-email', 'border-top-color', t('--color-danger')],
  ['#buttons .ui-btn-primary', 'background-color', t('--color-primary')],
  ['#buttons .ui-btn-primary', 'color', t('--color-primary-fg')],
  ['#buttons .ui-btn-primary', 'border-top-left-radius', t('--radius-control')],
  ['#buttons .ui-btn-primary', 'font-family', t('--font-sans')],
  ['#buttons .ui-btn-secondary', 'background-color', t('--color-surface-raised')],
  ['#buttons .ui-btn-secondary', 'border-top-color', t('--color-border-strong')],
  ['#buttons .ui-btn-ghost', 'color', t('--color-fg-muted')],
  ['#buttons .ui-btn-danger', 'color', t('--color-danger')],
  ['#buttons .ui-btn-danger', 'border-top-color', t('--color-danger')],
  ['#forms .ui-label', 'color', t('--color-fg')],
  ['#forms .ui-hint', 'color', t('--color-fg-muted')],
  ['#forms .ui-error', 'color', t('--color-danger')],
  ['#feedback .ui-badge.ui-tone-success', 'color', t('--color-success')],
  ['#feedback .ui-badge.ui-tone-warning', 'color', t('--color-warning')],
  ['#feedback .ui-badge.ui-tone-info', 'color', t('--color-info')],
  ['#feedback .ui-badge.ui-tone-primary', 'color', t('--color-accent')],
  ['#feedback .ui-badge', 'border-top-left-radius', t('--radius-pill')],
  ['#feedback .ui-alert.ui-tone-danger .ui-alert-title', 'color', t('--color-danger')],
  ['#feedback .ui-alert', 'color', t('--color-fg')],
  ['#feedback .ui-alert', 'border-top-left-radius', t('--radius-control')],
  ['#surfaces .ui-card', 'background-color', t('--color-surface')],
  ['#surfaces .ui-card', 'border-top-color', t('--color-border')],
  ['#surfaces .ui-card', 'border-top-left-radius', t('--radius-panel')],
  ['#surfaces .ui-card', 'box-shadow', 'rgb(9, 9, 9) 0px 0px 0px 4px'],
  ['#surfaces .ui-card-title', 'font-family', t('--font-display')],
  ['#surfaces .ui-empty', 'border-top-color', t('--color-border-strong')],
  ['#surfaces .ui-empty', 'border-top-left-radius', t('--radius-panel')],
  ['#d-confirm', 'background-color', t('--color-surface-raised')],
  ['#d-confirm', 'border-top-left-radius', t('--radius-panel')],
  ['#d-confirm', 'box-shadow', 'rgb(8, 8, 8) 0px 0px 0px 6px'],
  ['#d-confirm .ui-modal-title', 'font-family', t('--font-display')],
  ['#d-activity', 'background-color', t('--color-surface')],
  ['#d-activity', 'border-top-color', t('--color-border')],
  ['#d-activity', 'border-top-left-radius', t('--radius-panel')],
  ['#d-activity', 'box-shadow', 'rgb(9, 9, 9) 0px 0px 0px 4px'],
  ['#d-activity-title', 'font-family', t('--font-display')],
  ['#d-activity .ui-panel-body', 'scrollbar-color', 'rgb(7, 7, 7) rgba(0, 0, 0, 0)'],
  ['#d-wide .ui-scroll-x', 'scrollbar-color', 'rgb(7, 7, 7) rgba(0, 0, 0, 0)'],
  ['[data-kit-pane="dark"] .ui-navbar', 'background-color', t('--color-surface')],
  ['[data-kit-pane="dark"] .ui-navbar', 'border-top-left-radius', t('--radius-panel')],
  ['[data-kit-pane="dark"] .ui-navbar-brand', 'color', t('--color-accent')],
  ['[data-kit-pane="dark"] .ui-page-title', 'color', t('--color-accent')],
  ['[data-kit-pane="dark"] .ui-page-title', 'font-family', t('--font-display')],
  ['[data-kit-pane="dark"] .ui-tab[aria-current]', 'border-bottom-color', t('--color-primary')],
  ['[data-kit-pane="dark"] .ui-tab:not([aria-current])', 'color', t('--color-fg-muted')],
  ['#d-menu', 'background-color', t('--color-surface-raised')],
  ['#d-menu', 'border-top-left-radius', t('--radius-control')],
  ['#d-menu', 'box-shadow', 'rgb(8, 8, 8) 0px 0px 0px 6px'],
  ['#d-menu .ui-menu-item-danger', 'color', t('--color-danger')],
  ['#flash .ui-toast', 'box-shadow', 'rgb(8, 8, 8) 0px 0px 0px 6px'],
  ['#flash .ui-toast', 'border-top-left-radius', t('--radius-control')],
];

const styleOf = (page) => page.evaluate((list) => list.map(([sel, prop]) => {
  const el = document.querySelector(sel);
  return el ? getComputedStyle(el).getPropertyValue(prop) : `missing ${sel}`;
}), expected);

// contrast measures text (and, for 'ui', boundary) colours against what is
// really painted behind them, compositing translucent layers on a canvas.
function contrast(checks) {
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
      if (n.matches('[data-kit-pane]')) break;
    }
    return layers;
  };
  const out = [];
  for (const pane of document.querySelectorAll('[data-kit-pane]')) {
    for (const [sel, kind, prop] of checks) {
      for (const el of pane.querySelectorAll(sel)) {
        if (el.disabled || el.closest('dialog:not([open])')) continue;
        const cs = getComputedStyle(el, kind === 'placeholder' ? '::placeholder' : null);
        const fg = kind === 'ui' ? cs.getPropertyValue(prop) : cs.color;
        const under = kind === 'ui' ? backdrop(el.parentElement) : backdrop(el);
        const r = ratio(paint([...under, fg]), paint(under));
        const size = parseFloat(cs.fontSize), bold = parseInt(cs.fontWeight) >= 700;
        const need = kind === 'ui' || size >= 24 || (bold && size >= 18.66) ? 3 : 4.5;
        out.push({ theme: pane.dataset.kitPane, sel, kind, ratio: Math.round(r * 100) / 100, need });
      }
    }
  }
  return out;
}

const contrastChecks = [
  ['.ui-btn:not(.ui-btn-ghost)', 'text'], ['.ui-btn-ghost', 'text'],
  ['.ui-label', 'text'], ['.ui-hint', 'text'], ['.ui-error', 'text'], ['.ui-choice span', 'text'],
  ['.ui-input', 'text'], ['.ui-input', 'placeholder'], ['.ui-input', 'ui', 'border-top-color'],
  ['.ui-badge', 'text'], ['.ui-alert-body', 'text'], ['.ui-alert-title', 'text'],
  ['.ui-card p', 'text'], ['.ui-card-title', 'text'], ['.ui-empty p', 'text'],
  ['.ui-switch:not(:checked)', 'ui', 'background-color'], ['p.text-fg-subtle', 'text'],
  ['.ui-panel-title', 'text'], ['.ui-panel-footer', 'text'], ['.ui-panel-body li', 'text'],
  ['.ui-nav-link', 'text'], ['.ui-navbar-brand', 'text'], ['.ui-tab', 'text'],
  ['.ui-breadcrumbs a', 'text'], ['.ui-breadcrumbs [aria-current]', 'text'],
  ['.ui-page-title', 'text'], ['.ui-page-description', 'text'],
];

try {
  const ctx = await browser.newContext({ bypassCSP: true });
  const page = watch(await ctx.newPage(), 'ui');
  assert.equal((await page.goto(url('/ui'))).status(), 200);
  await page.waitForFunction(() => window.htmx?.version);

  // A notice toast, and the modal and menu open, so their styles resolve.
  await page.getByRole('button', { name: 'Show a notice' }).click();
  await page.locator('#flash .ui-toast').waitFor();
  await page.locator('[data-kit-pane="dark"]').getByRole('button', { name: 'Actions' }).click();
  await page.locator('#d-menu').waitFor();
  await page.locator('#modal [data-kit-pane="dark"]').getByRole('button', { name: 'Delete project…' }).click();
  const before = await styleOf(page);
  await page.evaluate((vars) => {
    const s = document.createElement('style');
    s.textContent = `:root { ${Object.entries(vars).map(([k, v]) => `${k}: ${v};`).join(' ')} }`;
    document.head.append(s);
  }, testTheme);
  await page.waitForTimeout(500); // let colour transitions finish
  const after = await styleOf(page);
  const wrong = expected
    .map(([sel, prop, want], i) => ({ sel, prop, want, got: after[i], was: before[i] }))
    .filter((r) => r.got !== r.want || r.was === r.want);
  assert.deepEqual(wrong, [], 'every component follows the theme tokens');
  step(`changing only the theme tokens restyled ${expected.length} component properties (colour, border, radius, shadow, font)`);

  await page.keyboard.press('Escape');
  await page.reload();
  const results = await page.evaluate(contrast, contrastChecks);
  const failing = results.filter((r) => r.ratio < r.need);
  assert.deepEqual(failing, [], 'WCAG AA contrast in both themes');
  const lowest = (theme) => Math.min(...results.filter((r) => r.theme === theme && r.kind !== 'ui').map((r) => r.ratio));
  step(`${results.length} contrast checks pass WCAG AA; lowest text ratio dark ${lowest('dark')}, light ${lowest('light')}`);

  const opener = page.locator('#modal [data-kit-pane="dark"]').getByRole('button', { name: 'Delete project…' });
  await opener.focus();
  await page.keyboard.press('Enter');
  const dialog = page.locator('#d-confirm');
  await dialog.waitFor({ state: 'visible' });
  assert.ok(await dialog.evaluate((d) => d.matches(':modal') && d.contains(document.activeElement)), 'modal is open and holds focus');
  await page.keyboard.press('Escape');
  await dialog.waitFor({ state: 'hidden' });
  assert.ok(await opener.evaluate((b) => b === document.activeElement), 'focus returns to the opener');
  await opener.click();
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await dialog.waitFor({ state: 'hidden' });
  step('modal opens from its button, holds focus, closes with Esc and Cancel, and gives focus back');

  await page.locator('#modal [data-kit-pane="dark"]').getByRole('button', { name: 'Open with loaded content' }).click();
  await page.locator('#d-loaded-body').getByText('GET /ui/sample').waitFor();
  await page.keyboard.press('Escape');
  await page.locator('#d-loaded').waitFor({ state: 'hidden' });
  step('modal content loads with htmx as it opens');

  const dark = page.locator('[data-kit-pane="dark"]');
  const activity = page.locator('#d-activity .ui-panel-body');
  await activity.focus();
  await page.keyboard.press('PageDown');
  await page.waitForFunction(() => document.querySelector('#d-activity .ui-panel-body').scrollTop > 0);
  step('scrolling panel takes focus and scrolls with the keyboard');

  const trigger = dark.getByRole('button', { name: 'Actions' });
  const menu = page.locator('#d-menu');
  await trigger.click();
  await menu.waitFor({ state: 'visible' });
  const [tb, mb] = [await trigger.boundingBox(), await menu.boundingBox()];
  assert.ok(Math.abs(mb.y - (tb.y + tb.height)) < 16 || Math.abs(tb.y - (mb.y + mb.height)) < 16, `menu sits against its button (${JSON.stringify({ tb, mb })})`);
  await page.keyboard.press('Escape');
  await menu.waitFor({ state: 'hidden' });
  await trigger.click();
  await menu.waitFor({ state: 'visible' });
  await page.mouse.click(5, 5);
  await menu.waitFor({ state: 'hidden' });
  step('dropdown opens against its button and closes with Esc or a click outside');

  await dark.getByRole('link', { name: 'Usage' }).click();
  await page.waitForURL(/tab=usage/);
  await dark.getByText('Showing: Usage').waitFor();
  assert.equal(await dark.locator('.ui-tab[aria-current="page"]').innerText(), 'Usage');
  step('tabs are links: the server marks the current one and the URL follows');

  const errs = await browser.newPage();
  await errs.goto(url('/ui'));
  await errs.waitForFunction(() => window.htmx?.version);
  await errs.getByRole('button', { name: 'Trigger an htmx error' }).click();
  const errToast = errs.locator('#flash .ui-toast[role="alert"]');
  await errToast.waitFor();
  assert.equal(await errToast.evaluate((e) => e.classList.contains('ui-toast-auto')), false, 'errors do not fade');
  await errToast.locator('.ui-dismiss-label').click();
  await errToast.waitFor({ state: 'hidden' });
  await errs.close();
  step('an htmx error shows as a toast that stays until dismissed');

  const nojs = await (await browser.newContext({ javaScriptEnabled: false })).newPage();
  await nojs.goto(url('/ui'));
  await nojs.locator('#modal [data-kit-pane="light"]').getByRole('button', { name: 'Delete project…' }).click();
  await nojs.locator('#l-confirm').waitFor({ state: 'visible' });
  await nojs.locator('#l-confirm').getByRole('button', { name: 'Cancel' }).click();
  await nojs.locator('#l-confirm').waitFor({ state: 'hidden' });
  const alert = nojs.locator('[data-kit-pane="light"] .ui-alert.ui-tone-success');
  await alert.locator('.ui-dismiss-label').click();
  await alert.waitFor({ state: 'hidden' });
  await nojs.locator('[data-kit-pane="light"]').getByRole('button', { name: 'Actions' }).click();
  await nojs.locator('#l-menu').getByRole('link', { name: 'Print' }).waitFor();
  await nojs.keyboard.press('Escape');
  await nojs.getByRole('button', { name: 'Show a notice' }).click();
  await nojs.locator('#flash').getByText('Saved. This notice fades').waitFor();
  await nojs.setViewportSize({ width: 360, height: 800 });
  await nojs.locator('[data-kit-pane="light"] .ui-navbar-menu summary').click();
  await nojs.locator('[data-kit-pane="light"] .ui-navbar-menu').getByRole('link', { name: 'Projects' }).waitFor();
  step('with JavaScript off, the modal, alert dismiss, dropdown, toast and navbar menu all work');

  for (const width of [360, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    await page.reload();
    const { scroll, inner, tableScrolls, linksShown } = await page.evaluate(() => {
      const box = document.querySelector('#d-wide .ui-scroll-x');
      return {
        scroll: document.documentElement.scrollWidth, inner: innerWidth,
        tableScrolls: box.scrollWidth > box.clientWidth,
        linksShown: getComputedStyle(document.querySelector('[data-kit-pane="dark"] .ui-navbar-links')).display !== 'none',
      };
    });
    assert.ok(scroll <= inner, `no sideways scroll at ${width}px (${scroll} > ${inner})`);
    if (width === 360) assert.ok(tableScrolls && !linksShown, 'at 360px the wide table scrolls in its box and the navbar folds into its menu');
    else assert.ok(linksShown, 'at 1280px the navbar shows its links');
    if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/ui-${width}.png`, fullPage: true });
  }
  step('no sideways scroll at 360px or 1280px; on a phone the wide table scrolls in its own box and the navbar folds');

  assert.deepEqual(problems, [], 'no console errors or CSP violations');
  step('no console errors or CSP violations');
} finally {
  await browser.close();
}
