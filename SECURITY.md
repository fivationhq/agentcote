# Security policy

## Reporting a vulnerability

Please report security problems **privately** through GitHub: open the repository's **Security** tab and choose **Report a vulnerability**. Don't open a public issue or pull request for a vulnerability.

Include what you found, how to reproduce it, the version (`cote --version` and `server/VERSION`), and the impact you expect. You'll get an acknowledgement within a week. We'll agree a disclosure date with you once a fix is ready.

## Supported versions

Only the latest `1.x` release line receives security fixes.

## Especially in scope

| Area | Examples |
|---|---|
| Authorization | A node reading or writing another workspace; a node writing to a collection directly; a revoked node still being served |
| Owner login & control | Bypassing MFA (Authenticator TOTP, recovery codes, or email OTP); password-only login honoured off loopback; Ed25519 control-signing bypass |
| Enrollment | Guessing or replaying codes; collecting credentials twice |
| Dashboard | Data rendered as HTML (XSS) |
| Hooks | Anything that makes a hook block, slow or break a session, or write instructions to a harness |
| Supply chain | Installer checksum bypass; PocketBase pin or verification problems |

## Out of scope

Problems that need an attacker to already control the owner's email account or machine; denial of service against a self-hosted hub by its own owner; findings in PocketBase itself (report those upstream as well).

See also [docs/guide/security.md](docs/guide/security.md) for the security model.
