// The UI kit's images and gallery: no layout shift while images load, a
// lightbox that steps with buttons and arrow keys and gives focus back, and
// every picture reachable with JavaScript off.
import assert from 'node:assert/strict';
import { applyTestTheme, browser, problems, step, testTheme, url, watch } from './lib.mjs';

try {
  const ctx = await browser.newContext({ bypassCSP: true });
  const page = watch(await ctx.newPage(), 'gallery');
  await page.addInitScript(() => {
    window.__cls = 0;
    new PerformanceObserver((list) => {
      for (const e of list.getEntries()) if (!e.hadRecentInput) window.__cls += e.value;
    }).observe({ type: 'layout-shift', buffered: true });
  });
  await page.goto(url('/ui'));
  await page.waitForFunction(() => window.htmx?.version);
  await page.locator('#images').scrollIntoViewIfNeeded();
  await page.waitForFunction(() => [...document.querySelectorAll('#images img')].every((i) => i.complete && i.naturalWidth > 0));
  const imgs = await page.$$eval('#images img', (list) => list.map((i) => [i.getAttribute('width'), i.getAttribute('height'), i.loading]));
  assert.ok(imgs.every(([w, h]) => w && h), 'every image declares its size');
  assert.ok(imgs.filter(([, , l]) => l === 'lazy').length === imgs.length, 'gallery images load lazily');
  assert.equal(await page.evaluate(() => window.__cls), 0, 'no layout shift');
  step(`${imgs.length} images load lazily with their size declared; cumulative layout shift 0`);

  const dark = page.locator('[data-kit-pane="dark"]');
  const thumb = dark.locator('.ui-gallery-item').nth(1);
  await thumb.focus();
  await page.keyboard.press('Enter');
  const box = page.locator('#d-photos');
  await box.waitFor({ state: 'visible' });
  await box.getByText('2 of 6').waitFor();
  assert.equal(await box.locator('img').getAttribute('alt'), 'Pink dawn sky above layered plum hills');
  await page.keyboard.press('ArrowRight');
  await box.getByText('3 of 6').waitFor();
  await box.getByRole('link', { name: 'Previous' }).click();
  await box.getByText('2 of 6').waitFor();
  await page.keyboard.press('ArrowLeft');
  await box.getByText('1 of 6').waitFor();
  assert.equal(await box.locator('a[rel="prev"]').count(), 0, 'no previous link on the first picture');
  await page.keyboard.press('Escape');
  await box.waitFor({ state: 'hidden' });
  assert.ok(await thumb.evaluate((a) => a === document.activeElement), 'focus returns to the thumbnail');
  step('lightbox opens from a thumbnail, steps with buttons and arrow keys, closes with Esc, and gives focus back');

  await thumb.click();
  await box.getByText('2 of 6').waitFor();
  const probe = () => page.evaluate(() => {
    const cs = (sel, p) => getComputedStyle(document.querySelector(sel)).getPropertyValue(p);
    return [cs('#d-photos', 'background-color'), cs('#d-photos', 'border-top-left-radius'), cs('[data-kit-pane="dark"] .ui-gallery-item img', 'border-top-left-radius'), cs('#d-photos .ui-lightbox-count', 'color')];
  });
  const before = await probe();
  await applyTestTheme(page);
  const after = await probe();
  assert.deepEqual(after, [testTheme['--color-surface-raised'], testTheme['--radius-panel'], testTheme['--radius-control'], testTheme['--color-fg-muted']]);
  assert.ok(before.every((v, i) => v !== after[i]));
  step('gallery and lightbox follow the theme tokens');

  for (const width of [360, 1280]) {
    await page.setViewportSize({ width, height: 800 });
    const fits = await page.evaluate(() => {
      const img = document.querySelector('#d-photos img').getBoundingClientRect();
      return img.right <= innerWidth && img.bottom <= innerHeight;
    });
    assert.ok(fits, `lightbox picture fits the screen at ${width}px`);
  }
  await page.keyboard.press('Escape');
  step('the lightbox picture fits the screen at 360px and 1280px');

  const nojs = await (await browser.newContext({ javaScriptEnabled: false, viewport: { width: 360, height: 800 } })).newPage();
  await nojs.goto(url('/ui'));
  await nojs.locator('[data-kit-pane="light"] .ui-gallery-item').nth(4).click();
  await nojs.waitForURL(/\/ui\/photos\/5$/);
  await nojs.getByText('5 of 6').waitFor();
  await nojs.getByRole('link', { name: 'Next' }).click();
  await nojs.waitForURL(/\/ui\/photos\/6$/);
  assert.equal(await nojs.locator('a[rel="next"]').count(), 0, 'no next link on the last picture');
  const overflow = await nojs.evaluate(() => document.documentElement.scrollWidth > innerWidth);
  assert.equal(overflow, false, 'picture page fits a phone');
  await nojs.getByRole('link', { name: 'Back to gallery' }).click();
  await nojs.waitForURL(/\/ui#images$/);
  assert.equal((await nojs.goto(url('/ui/photos/7'))).status(), 404);
  assert.equal((await nojs.goto(url('/ui/photos/0x1'))).status(), 404);
  step('with JavaScript off, thumbnails open each picture\'s page with previous, next and back; bad numbers are 404');

  assert.deepEqual(problems, [], 'no console errors or CSP violations');
  step('no console errors or CSP violations');
} finally {
  await browser.close();
}
