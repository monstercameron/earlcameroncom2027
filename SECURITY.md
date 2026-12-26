# Security

Please report security problems by email to [cam@earlcameron.com](mailto:cam@earlcameron.com), not in a public issue. Say what you found, how to reproduce it and what it could lead to.

Only the newest version on `main` is supported.

Please test against your own copy (the [README](README.md) says how to run one), not against earlcameron.com, and don't use anyone else's data.

What the site protects, and how, is described in [docs/quality.md](docs/quality.md#security-headers), [docs/blog.md](docs/blog.md) and [docs/chat.md](docs/chat.md#security-and-privacy).

## How the owner signs in

There is one account. Signing in takes a password (at least 12 characters, stored as an Argon2id hash) and a six-digit code from an authenticator app, which works once.

| | Default | "Trust this device for 30 days" ticked |
|---|---|---|
| Needed to sign in | Password and code | Password and code, then the password alone until day 30 |
| Session ends | After 24 hours, or 12 hours without use | After 30 days, used or not |
| Session cookie (`ec_admin`) | Goes when the browser closes | Kept until the 30 days end |
| Device cookie (`ec_device`) | None | A separate random value, kept until the 30 days end |

- **The 30 days don't move.** Signing in with the password alone never makes them longer: the new session ends when the device's trust does. After that the code is needed again. Only a fresh code with the box ticked starts another 30 days, and it replaces the device cookie, so the old one stops working.
- **The device cookie isn't a session.** It opens nothing without the password. Wrong passwords from a trusted device are written down and count towards the same lock as any others.
- **Five wrong tries in 15 minutes lock sign-in for everyone**, for a minute at first and up to 15. A stranger can therefore delay the owner; that is the price of a limit that changing addresses doesn't get around.
- **Both cookies are `HttpOnly`, `Secure` and `SameSite=Lax`,** and the server keeps only SHA-256 hashes of them.
- **Signing out ends the session and leaves the device trusted.** "Forget this device" on the sign-in page ends the trust.
- **Revoking works at once.** `/admin/security` lists every trusted device and every session. Revoking a device also ends the sessions that began on it. The browser you revoke from stays signed in as an ordinary session, for up to 24 hours.
- **A new password or authenticator, or `server blog-reset`, ends every session and every device's trust.**
