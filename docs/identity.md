# Identity

Sign-in is built in and needs no identity server. People can use any of:

| Method | How | Why it's here |
|---|---|---|
| **Passkey** | Fingerprint, face or device PIN, via WebAuthn | Can't be phished, guessed or reused. Offered first. |
| **Password** | argon2id, at least 15 characters, no composition rules | Works everywhere, including with JavaScript off |
| **Emailed link** | One-time, 15 minutes | Recovery and password-free sign-in. Needs `SMTP_URL`. |
| **OIDC** | Any OpenID Connect provider | Company SSO through Keycloak, Authentik, Zitadel, Entra ID, Okta or Google |

Code: `internal/auth` (rules, no HTTP), `internal/web/auth.go` (routes and cookies), `internal/view/auth.templ`,
`assets/js/passkeys.js`. Schema: `internal/db/migrations/00002_auth.sql`.

## Protect a page

```go
mux.HandleFunc("GET /invoices", s.requireUser(s.invoices))

func (s *server) invoices(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r.Context())
	list, err := s.Invoices.List(r.Context(), u.ID) // always scope by the user
	...
}
```

`requireUser` sends visitors to `/login?next=…` (with `HX-Redirect` for htmx requests) and marks the response
`Cache-Control: private, no-store`. For JSON API endpoints, add an ogen security scheme when you need one.

## Sessions

- **Server-side and opaque.** The cookie holds 32 random bytes. The database stores only their SHA-256, so a
  leaked backup can't be replayed. Signing out deletes the row, so a copied cookie stops working at once
  (unlike a JWT).
- **Cookie:** `__Host-session`, `HttpOnly`, `Secure`, `SameSite=Lax`. The `__Host-` prefix stops subdomains
  and plain-HTTP pages from setting it. Browsers treat `localhost` as secure, so development works too.
- **Testing from a phone on your network:** browsers drop `Secure` cookies over plain http to anything but
  `localhost`, so with `BASE_URL=http://192.168.x.x:8080` (or a `.local` name) the app leaves `Secure` and
  the `__Host-` prefix off, and sign-in and the language picker work. `BASE_URL` is always `https://` in
  production, where both stay on. Passkeys still need https or `localhost`: browsers allow WebAuthn nowhere
  else, so test them on the phone through an https tunnel or proxy.
- **Lifetime:** ends after 7 days idle or 30 days in total. A new token is issued at every sign-in, so a token
  planted before sign-in is useless (no session fixation).
- **CSRF:** Go's `CrossOriginProtection` rejects cross-origin POSTs, and `SameSite=Lax` is a second layer.
  No tokens are needed in forms.
- The account page lists active sessions by device, and has "sign out everywhere else".

## Passwords

- argon2id with the OWASP minimum (19 MiB memory, 2 passes, 1 lane), stored as a PHC string, so the settings can
  be raised later without breaking old hashes.
- At least 15 characters and at most 128, with no symbol or digit rules. That's NIST SP 800-63B-4 for
  password-only accounts.
- **Rate limits:** 10 failures per email and 50 per IP in 15 minutes. Unknown emails take as long as wrong
  passwords, so timing doesn't reveal which accounts exist. Set `TRUST_PROXY=true` behind a proxy, or every
  request appears to come from the proxy's address.

## Passkeys

- The relying party ID is the host of `BASE_URL`. A passkey made on `app.example.com` works only there, so set
  `BASE_URL` before going live. In `task dev` it's the live-reload proxy, `http://localhost:7331`.
- Passkeys are discoverable (stored on the device), so signing in needs no email: the browser offers the
  passkeys it holds for the site.
- The sign count is stored after each use. A count that goes backwards is a sign of a cloned authenticator.
- Without WebAuthn support (or JavaScript) the passkey buttons stay hidden and the other methods still work.
- Tested end to end in `e2e/auth.mjs` with Chrome's virtual authenticator.

## Emailed links

- Without `SMTP_URL`: links are written to the log in `DEV=true`, and the option is switched off in production.
  A sign-in link in a production log would be a key to that account.
- Asking for a link reveals nothing: the page says the same thing whether or not the email has an account.
- Links are sent by a background job (`internal/jobs`), so requests for real and unknown accounts take the same
  time. The job holds only the user ID and makes the token when it sends, so no working link is ever stored.
- The link opens a page with a "Sign in" button rather than signing in on `GET`, because mail scanners open
  every link in a message and would spend the one-time token first.

## OIDC (Keycloak, Authentik and others)

1. In the provider, create a confidential client with the redirect URL `https://<your host>/auth/oidc/callback`.
2. Set `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, and optionally `OIDC_NAME` for the button label.

| Provider | Issuer looks like |
|---|---|
| Keycloak | `https://sso.example.com/realms/<realm>` |
| Authentik | `https://auth.example.com/application/o/<app-slug>/` |
| Zitadel | `https://<instance>.zitadel.cloud` |
| Entra ID | `https://login.microsoftonline.com/<tenant-id>/v2.0` |
| Google | `https://accounts.google.com` |

The flow is the authorization code flow with PKCE, state and nonce. The app is the client (the
backend-for-frontend pattern), so provider tokens never reach the browser: the app checks the ID token, then
starts its own session.

**Linking accounts:** the first OIDC sign-in looks the identity up by issuer and subject. If there isn't one, it
links to an existing account with the same email **only if the provider marks that email as verified**.
Otherwise anyone who could set that address at the provider could take over the account. Discovery runs on
first use, so a provider that's down doesn't stop the app from starting.

**When to run Keycloak or Authentik instead:** when several apps share one login, or you need SAML, SCIM user
provisioning, or admin-managed groups and policies. Point `OIDC_ISSUER` at it and keep the built-in methods,
or remove them.

## Left out on purpose

- **TOTP (authenticator-app codes):** passkeys are stronger and simpler. If customers ask for TOTP, add a
  `totp_secret` column and a second step after password sign-in.
- **Sign-up doesn't hide which emails exist.** It says "already has an account", because the alternative
  (always "check your email") needs SMTP before anyone can sign up. Sign-in and link requests don't reveal it.
- **Email verification at sign-up:** the emailed link proves the address when it's used. If your app needs
  verified addresses before first use, send a link at sign-up and gate features on it.
- **Roles and permissions:** these depend on the app. Add a column or table, and check it in the feature
  package, not in handlers.
- **Expired sessions and links** are deleted by an hourly job.
- **Sessions survive restarts but rate limits don't:** the limiter is in memory per process, which is right for
  one binary. With several replicas, move it to SQLite or Redis.
