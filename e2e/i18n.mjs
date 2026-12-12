// Languages: the picker keeps you on your page with JavaScript on and off,
// the page says which language it is in, every word on every page comes from
// the catalogue, and the pretend languages (on with PSEUDO_LOCALES=true) fit
// and mirror: en-XA is accented and about 40% longer, ar-XB is right to left.
import assert from 'node:assert/strict';
import { axePage, base, browser, problems, step, untranslated, url, visitors, watch } from './lib.mjs';

async function inLanguage(code, options, name) {
  const v = await visitors(options, name);
  for (const p of [v.anon, v.user]) await p.context().addCookies([{ name: 'lang', value: code, url: base }]);
  return v;
}

const sideways = (page) => page.evaluate(() => document.documentElement.scrollWidth - innerWidth);

const lang = (page) => page.evaluate(() => [document.documentElement.lang, document.documentElement.dir]);

async function choose(page, code) {
  await page.locator('#ui-language').selectOption(code);
  await Promise.all([page.waitForNavigation(), page.locator('.ui-language-picker button').click()]);
}

try {
  for (const javaScriptEnabled of [true, false]) {
    const how = javaScriptEnabled ? 'with JavaScript' : 'without JavaScript';
    const ctx = await browser.newContext({ javaScriptEnabled, locale: 'en-GB' });
    const page = watch(await ctx.newPage(), `i18n ${how}`);
    await page.goto(url('/ui/table?page=2'));
    assert.deepEqual(await lang(page), ['en', 'ltr']);

    await choose(page, 'es');
    assert.equal(new URL(page.url()).pathname + new URL(page.url()).search, '/ui/table?page=2', 'stays on the page');
    assert.deepEqual(await lang(page), ['es', 'ltr']);
    assert.match(await page.locator('.ui-pager').innerText(), /Página 2 de \d+/);
    assert.equal(await page.getByLabel('Idioma').first().inputValue(), 'es');

    await page.goto(url('/architecture'));
    assert.deepEqual(await lang(page), ['es', 'ltr'], 'the choice sticks across pages');
    await choose(page, 'en');
    assert.equal(new URL(page.url()).pathname, '/architecture');
    assert.deepEqual(await lang(page), ['en', 'ltr']);
    step(`the language picker switches language and keeps you on the page, ${how}`);
    await ctx.close();
  }

  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const page = watch(await ctx.newPage(), 'i18n rtl');
  await page.goto(url('/ui/table'));
  const box = async (sel) => (await page.locator(sel).first().boundingBox());
  const ltr = { picker: await box('.ui-language-picker'), first: await box('#invoices thead th:nth-child(2)'), last: await box('#invoices thead th:last-child') };
  await choose(page, 'ar-XB');
  assert.deepEqual(await lang(page), ['ar-XB', 'rtl']);
  const rtl = { picker: await box('.ui-language-picker'), first: await box('#invoices thead th:nth-child(2)'), last: await box('#invoices thead th:last-child') };
  assert.ok(ltr.picker.x > 640 && rtl.picker.x < 640, `account bar moves to the other side (${ltr.picker.x} → ${rtl.picker.x})`);
  assert.ok(ltr.first.x < ltr.last.x && rtl.first.x > rtl.last.x, 'table columns run right to left');
  assert.equal(await page.locator('.ui-pager').evaluate((e) => getComputedStyle(e).direction), 'rtl');
  step('the right-to-left pretend language mirrors the account bar and the table');

  const xa = await inLanguage('en-XA', { viewport: { width: 360, height: 740 } }, 'en-XA');
  for (const p of xa.pages) {
    const page = xa.at(p);
    await page.goto(url(p));
    await page.waitForTimeout(200);
    assert.deepEqual(await untranslated(page), [], `${p}: text that skipped the catalogue`);
    const over = await sideways(page);
    assert.ok(over <= 0, `${p} in en-XA scrolls sideways by ${over}px at 360px`);
  }
  step(`every word on ${xa.pages.length} pages comes from the catalogue, and 40% longer text still fits at 360px`);

  // Messages that appear only after an interaction: the passkey prompt is
  // cancelled, then fails with a browser error (whose own text is English).
  const login = xa.at('/login');
  for (const [name, error, want] of [['NotAllowedError', 'cancelled', 'Cancelled. Nothing was changed.'], ['InvalidStateError', 'failed', 'Something went wrong. Try again.']]) {
    await login.goto(url('/login'));
    await login.evaluate((n) => { navigator.credentials.get = () => Promise.reject(new DOMException('browser text', n)); }, name);
    await login.locator('[data-passkey-action="login"]').click();
    const status = login.locator('#passkey-status');
    await status.filter({ hasText: '⟦' }).waitFor({ timeout: 3000 });
    const text = await status.textContent();
    assert.ok(text.startsWith('⟦') && text.endsWith('⟧') && !text.includes('browser text'), `${error} passkey message should be translated, got ${text}`);
    assert.equal(await login.locator('[data-passkey-action="login"]').getAttribute(`data-passkey-${error}`), text, want);
  }
  step('a cancelled or failed passkey prompt says so in the reader\'s language');

  const xb = await inLanguage('ar-XB', { viewport: { width: 360, height: 740 } }, 'ar-XB');
  for (const p of xb.pages) {
    const page = xb.at(p);
    await page.goto(url(p));
    assert.equal(await page.evaluate(() => document.documentElement.dir), 'rtl');
    const over = await sideways(page);
    assert.ok(over <= 0, `${p} in ar-XB scrolls sideways by ${over}px at 360px`);
  }
  step(`all ${xb.pages.length} pages lay out right to left at 360px without sideways scroll`);

  const es = await inLanguage('es', { bypassCSP: true }, 'es');
  for (const p of es.pages) {
    const page = es.at(p);
    await page.goto(url(p));
    await page.waitForTimeout(300);
    assert.equal(await page.evaluate(() => document.documentElement.lang), 'es');
    assert.deepEqual(await axePage(page, p), [], `${p} in Spanish: axe-core violations`);
  }
  step(`axe-core finds no violations on ${es.pages.length} pages in Spanish`);

  assert.deepEqual(problems.filter((m) => !m.includes('status of 404')), [], 'no console errors or CSP violations (/no-such-page is a deliberate 404)');
  step('no console errors or CSP violations');
} finally {
  await browser.close();
}
