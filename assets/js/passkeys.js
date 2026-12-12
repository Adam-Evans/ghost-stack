// Passkey sign-in and registration. Without WebAuthn (or JavaScript) the
// passkey controls stay hidden and the password and email-link forms still work.
// Every message comes translated from the server: the button's
// data-passkey-cancelled and data-passkey-failed, or a JSON error's message.
(() => {
  const supported = !!(window.PublicKeyCredential && PublicKeyCredential.parseCreationOptionsFromJSON);
  const reveal = () => document.querySelectorAll('[data-passkey]').forEach(el => { el.hidden = !supported; });
  document.addEventListener('DOMContentLoaded', reveal);
  document.addEventListener('htmx:after:swap', reveal);

  async function post(url, body) {
    const res = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw Object.assign(new Error(data.message), { fromServer: true });
    return data;
  }

  document.addEventListener('click', async (e) => {
    const btn = e.target.closest('[data-passkey-action]');
    if (!btn) return;
    e.preventDefault();
    const status = document.getElementById(btn.dataset.passkeyStatus);
    const say = (msg) => { if (status) status.textContent = msg; };
    btn.disabled = true;
    say('');
    try {
      if (btn.dataset.passkeyAction === 'login') {
        const { flow, options } = await post('/auth/passkeys/login/begin');
        const cred = await navigator.credentials.get({ publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(options.publicKey) });
        const { redirect } = await post('/auth/passkeys/login/finish?flow=' + encodeURIComponent(flow) + '&next=' + encodeURIComponent(btn.dataset.next || '/'), cred.toJSON());
        location.assign(redirect);
      } else {
        const { flow, options } = await post('/auth/passkeys/register/begin');
        const cred = await navigator.credentials.create({ publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(options.publicKey) });
        const { redirect } = await post('/auth/passkeys/register/finish?flow=' + encodeURIComponent(flow), cred.toJSON());
        location.assign(redirect);
      }
    } catch (err) {
      // NotAllowedError is the browser's answer when the person cancels or times
      // out. Other browser errors carry English text, so they get the general message.
      if (err.name === 'NotAllowedError') say(btn.dataset.passkeyCancelled);
      else say((err.fromServer && err.message) || btn.dataset.passkeyFailed);
      btn.disabled = false;
    }
  });
})();
