// Identity in a real browser: sign up, add a passkey with Chrome's virtual
// authenticator, sign in with it, then with a password, and with JavaScript off.
import assert from 'node:assert/strict';
import { browser, problems, step, url, watch } from './lib.mjs';

try {
  const ctx = await browser.newContext();
  const page = watch(await ctx.newPage(), 'auth');
  // A software authenticator that holds discoverable credentials and always says yes.
  const cdp = await ctx.newCDPSession(page);
  await cdp.send('WebAuthn.enable');
  const { authenticatorId } = await cdp.send('WebAuthn.addVirtualAuthenticator', {
    options: { protocol: 'ctap2', transport: 'internal', hasResidentKey: true, hasUserVerification: true,
      isUserVerified: true, automaticPresenceSimulation: true },
  });

  const email = `e2e-${Date.now()}@example.com`;
  const password = 'correct horse battery staple';
  await page.goto(url('/signup'));
  await page.fill('#email', email);
  await page.fill('#password', password);
  await page.getByRole('button', { name: 'Create account' }).click();
  await page.getByRole('status').getByText('Your account is ready').waitFor();
  step('sign up with a password lands on the account page');

  await page.getByRole('button', { name: 'Add a passkey' }).click();
  await page.getByRole('status').getByText('Passkey added').waitFor();
  const { credentials } = await cdp.send('WebAuthn.getCredentials', { authenticatorId });
  assert.equal(credentials.length, 1);
  assert.ok(credentials[0].isResidentCredential, 'passkey should be discoverable');
  step('passkey registered: one discoverable credential on the authenticator');

  await page.getByRole('button', { name: 'Sign out' }).click();
  // Reached through a boosted link, the page arrives by swap rather than a full load.
  await page.getByRole('link', { name: 'Sign in' }).click();
  await page.waitForURL(url('/login'));
  const begins = [];
  page.on('request', (r) => { if (r.url().includes('/auth/passkeys/login/begin')) begins.push(r); });
  await page.getByRole('button', { name: 'Sign in with a passkey' }).click({ timeout: 3000 });
  await page.getByRole('link', { name: email }).waitFor();
  assert.equal(begins.length, 1, 'one click should start one passkey sign-in');
  step('after a boosted visit to the login page, the passkey button shows and one click signs in once');

  await page.getByRole('button', { name: 'Sign out' }).click();
  await page.getByRole('link', { name: 'Sign in' }).waitFor();
  await page.goto(url('/login?next=/account'));
  await page.getByRole('button', { name: 'Sign in with a passkey' }).click();
  await page.waitForURL(url('/account'));
  await page.getByRole('link', { name: email }).waitFor();
  step('signed in with the passkey, no email typed, and sent on to ?next');

  const after = await cdp.send('WebAuthn.getCredentials', { authenticatorId });
  assert.ok(after.credentials[0].signCount >= 1, 'sign count should advance');

  await page.getByRole('button', { name: 'Sign out' }).click();
  await page.goto(url('/login'));
  await page.fill('#email', email);
  await page.fill('#password', 'not the password at all');
  await page.getByRole('button', { name: 'Sign in with password' }).click();
  await page.getByText("don't match an account").waitFor();
  await page.fill('#password', password);
  await page.getByRole('button', { name: 'Sign in with password' }).click();
  await page.getByRole('link', { name: email }).waitFor();
  step('wrong password shows a message in place; the right one signs in');

  const nojs = await (await browser.newContext({ javaScriptEnabled: false })).newPage();
  await nojs.goto(url('/login'));
  assert.equal(await nojs.getByRole('button', { name: 'Sign in with a passkey' }).isVisible(), false);
  await nojs.fill('#email', email);
  await nojs.fill('#password', password);
  await nojs.getByRole('button', { name: 'Sign in with password' }).click();
  await nojs.getByRole('link', { name: email }).waitFor();
  step('with JavaScript off the passkey button stays hidden and password sign-in works');

  await nojs.goto(url('/account'));
  await nojs.fill('#new-password', 'another long enough password');
  await nojs.getByRole('button', { name: 'Change password' }).click();
  await nojs.getByRole('status').getByText('Password saved.').waitFor();
  await nojs.reload();
  assert.equal(await nojs.getByText('Password saved.').count(), 0, 'flash must show once');
  step('with JavaScript off a flash message shows after the redirect, once');

  // The 422 for the wrong password is deliberate; lib.mjs ignores it.
  assert.deepEqual(problems, [], 'no console errors or CSP violations');
  step('no console errors or CSP violations');
} finally {
  await browser.close();
}
