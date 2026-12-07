# Security Policy

ThunderID is an [LF Decentralized Trust](https://www.lfdecentralizedtrust.org/) project and follows the [LF Decentralized Trust Security Vulnerability Disclosure Policy](https://lf-decentralized-trust.github.io/governance/governing-documents/security/).


## Reporting a Vulnerability

**Please do not report security vulnerabilities through public GitHub issues, discussions, or pull requests.**

Report privately using **GitHub Private Vulnerability Reporting**:

1. Go to the [Security Advisories](https://github.com/thunder-id/thunderid/security/advisories) page.
2. Click **Report a vulnerability** to open a private draft advisory.
3. Include as much detail as you can: affected version or commit, a description of the issue, reproduction steps, and any potential impact.

### Vulnerabilities in the ThunderID SDKs

Report a vulnerability in a ThunderID SDK in that SDK's repository, the same way:

| SDK | Report at |
| --- | --- |
| JavaScript (React, Vue, Next.js, Nuxt, Express, React Router, TanStack Router, browser and Node.js) | [thunder-id/javascript-sdks](https://github.com/thunder-id/javascript-sdks/security/advisories) |
| iOS | [thunder-id/ios-sdks](https://github.com/thunder-id/ios-sdks/security/advisories) |
| Android | [thunder-id/android-sdks](https://github.com/thunder-id/android-sdks/security/advisories) |
| Flutter | [thunder-id/flutter-sdks](https://github.com/thunder-id/flutter-sdks/security/advisories) |

If you are not sure whether an issue is in an SDK or in ThunderID itself, report it here.

You can expect an acknowledgement of your report within **2 business days**. We will keep you informed as we investigate, and we will coordinate the disclosure timeline and any credit with you.

## Disclosure Process

We follow coordinated disclosure. When a report is confirmed, the security team will work on a fix privately, agree an embargo period with the reporter (not longer than 90 days), and publish a GitHub security advisory when the fix is released. CVEs are issued through GitHub Security Advisories.

## Security Team

The Core Maintainers of ThunderID as defined in the [MAINTAINERS.md](./MAINTAINERS.md#core-maintainers) file will be the security team. The security team is responsible for triaging and fixing security issues, coordinating with reporters, and publishing advisories. The security team will also be responsible for reviewing and approving any changes to this policy.
