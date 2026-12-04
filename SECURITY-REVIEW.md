# Security Review Summary

This was a read-only source review of the local manga-hub web application. No live exploitation or external testing was performed.

| # | Severity | File | Lines | Vulnerability | Confidence |
|---|----------|------|-------|---------------|------------|
| 1 | HIGH | `.env` | 22 | A fixed application signing secret is stored in configuration. Disclosure could allow forged verification tokens and may enable forged session cookies when paired with a valid database session token. | 10/10 |
| 2 | MEDIUM | `app/views/layouts/base_layout.templ` | 18-21 | CDN scripts use mutable version selectors without Subresource Integrity, exposing users to script execution if the CDN resource or delivery path is compromised. | 9/10 |
| 3 | MEDIUM | `app/events/auth.go` | 17, 26 | Signup and resend handlers log serialized user data and verification tokens, exposing password hashes and tokens to anyone with log access. | 10/10 |

## Recommended remediation

1. Remove the signing secret from tracked configuration, rotate it using a per-deployment secret manager, and invalidate existing sessions and verification tokens.
2. Vendor the JavaScript dependencies or pin immutable versions and add verified Subresource Integrity hashes.
3. Stop logging serialized user and token payloads. Log only non-sensitive identifiers.

## Additional hardening suggestions

- Add CSRF tokens or Origin/Referer validation to profile update and logout operations.
- Add abuse controls for signup and verification resend, and avoid allowing resend requests based only on an arbitrary user ID.

## Local demo configuration

The local, untracked `.env` keeps `SUPERKIT_AUTH_SKIP_VERIFY=true` so demo accounts can sign in while verification email delivery is not configured. Docker Compose reads this setting and defaults it to `false` when unset. Keep verification bypass disabled in production.
