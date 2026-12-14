# Security audit

**Review date:** 2026-12-14
**Status:** Findings and proposed remediations only; no remediation has been implemented.

This static review considered obvious credential and personal-data exposure risks in the web application. It did not assess a live deployment, hosting-provider behavior, or reverse-proxy access-log configuration.

## Issues to resolve

### 1. Cached certificate images can outlive a privacy change

`/home/runner/work/CertsForever/CertsForever/internal/web/public.go` (lines 100–114) serves generated certificate images with `Cache-Control: public, max-age=86400`. The image contains the recipient name and certificate details. If a recipient makes a certificate private, a browser or intermediary that already cached the image may continue serving it for up to a day.

**Proposed remediation:** Revisit the cache policy for certificate images. Use a policy that limits stale copies after visibility changes (for example, require revalidation or purge/version cached images when privacy changes). Preserve efficient sharing for images of public certificates where feasible.

### 2. Sensitive authenticated pages lack a general no-store policy

`/home/runner/work/CertsForever/CertsForever/internal/web/server.go` (lines 401–410) renders HTML without setting a cache policy. Some authenticated pages display student names, email addresses, certificate information, or administrative details. Those responses could remain in browser history/cache or be cached by an intermediary, depending on client and proxy behavior.

**Proposed remediation:** Set `Cache-Control: no-store` for authenticated and other sensitive HTML responses by default, with narrowly scoped exceptions for intentionally public content. Add response-header tests covering representative console pages and public pages.

### 3. Sign-in and claim credentials appear in URL paths

Sign-in and claim credentials are embedded directly in their URLs' path segments. The application redacts these paths in its own request logs (`/home/runner/work/CertsForever/CertsForever/internal/web/server.go`, lines 300–325), and sensitive confirmation pages set `no-store`. However, reverse-proxy, CDN, hosting, or other intermediary access logs may record full request paths. The sign-in confirmation page also uses a `same-origin` referrer policy (`/home/runner/work/CertsForever/CertsForever/internal/web/auth.go`, lines 315–329); same-origin requests may include its token-bearing URL as a referrer.

**Proposed remediation:** Review the token-in-URL flow and minimize credential lifetime and exposure where practical without breaking email-link sign-in or claim flows. Ensure production proxies and hosting services redact token-bearing paths from logs, and choose a referrer policy that does not expose credentials while preserving the sign-in flow's origin checks. Add tests for application logs, traces, and relevant response headers.

## Existing protections observed

- Session cookies are `HttpOnly`, `SameSite=Lax`, and `Secure` when configured for HTTPS (`/home/runner/work/CertsForever/CertsForever/internal/web/auth.go`, lines 43–59).
- Authenticated state-changing requests use same-origin and CSRF checks (`/home/runner/work/CertsForever/CertsForever/internal/web/auth.go`, lines 99–115 and 142–146).
- The application redacts sign-in and claim tokens in its request logs and trace path attributes; existing tests cover those protections (`/home/runner/work/CertsForever/CertsForever/internal/web/server.go`, lines 314–325 and 515–526; `/home/runner/work/CertsForever/CertsForever/internal/web/requestlog_test.go`, lines 95–105; `/home/runner/work/CertsForever/CertsForever/internal/web/telemetry_test.go`, lines 113–131).
- HTML responses use Go's `html/template`, and the application sets a Content Security Policy (`/home/runner/work/CertsForever/CertsForever/internal/web/server.go`, lines 280–289 and 401–410).
