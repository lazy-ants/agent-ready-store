# Security policy

## Supported versions

The latest release receives security fixes.

## Reporting a vulnerability

Please do not open a public issue. Use GitHub's private vulnerability reporting: open the **Security** tab of this repository and choose **Report a vulnerability**.

Include the version (`agentready -version`), what you did and what happened. You can expect an acknowledgement within a few working days.

## What counts

`agentready` fetches URLs given by the user and parses untrusted HTML, XML, JSON and robots files. These are the areas we treat as security relevant:

- **Network guard bypasses.** Any way to make the tool connect to a loopback, private, link-local or metadata address without `-allow-private`, including through redirects, DNS tricks, IPv4-mapped IPv6 addresses or URLs listed in a sitemap or `robots.txt`.
- **Parser problems.** Crashes, hangs or unbounded memory use caused by crafted HTML, JSON-LD, sitemaps or `robots.txt`.
- **Resource limits.** Ways around the timeout, redirect, body size or request limits.
- **Output injection.** Untrusted page content that breaks the structure of the Markdown or JSON output.

## Out of scope

- Findings that a store scores badly. That is the tool working.
- Issues that need `-allow-private`, which is meant for local testing.
- The correctness of heuristics (platform detection, policy link detection). These are documented as heuristics. Report them as ordinary bugs.
