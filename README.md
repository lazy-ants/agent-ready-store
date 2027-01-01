# agent-ready-store

[![CI](https://github.com/lazy-ants/agent-ready-store/actions/workflows/ci.yml/badge.svg)](https://github.com/lazy-ants/agent-ready-store/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

`agentready` audits whether an online store is ready for **AI shopping agents**: the assistants that read product pages, compare offers and increasingly help people buy. It fetches a handful of public files, scores them out of 100 and tells you what to fix first.

It works on any store and has extra checks for Shopify. One static binary, standard library only, no accounts and no API keys.

```
agentready https://shop.example
```

<p align="center">
  <img src="docs/demo.gif" alt="agentready auditing a Shopify-style test store: score 89/100, grade B" width="85%">
</p>

<p align="center"><em>Demo: a run against the bundled Shopify-style test fixture. Long lines are trimmed to fit the window.</em></p>

## Why

An assistant cannot recommend what it cannot read. It needs to be allowed in (`robots.txt`), to find your products (sitemap), and to understand them without guessing (schema.org `Product` and `Offer` data with a price, a currency and a stock status). Stores in the US and the EU are all moving in this direction, and most of the work is plain, boring web hygiene that a script can check.

## Install

With Go 1.22 or newer:

```
go install github.com/lazy-ants/agent-ready-store/cmd/agentready@latest
```

Prebuilt binaries for Linux, macOS and Windows (amd64 and arm64) are attached to every [release](https://github.com/lazy-ants/agent-ready-store/releases).

A `Dockerfile` is included (`docker build -t agentready .`). No image is published.

## Usage

```
agentready [flags] <url> [<url>...]
```

A URL without a scheme is treated as `https`. Flags may appear before or after the URLs.

| Flag | Default | Meaning |
|---|---|---|
| `-json` | off | Print a JSON array, one entry per URL |
| `-markdown` | off | Print Markdown, handy for a pull request comment |
| `-verbose`, `-v` | off | Show the notes of every check |
| `-fail-under N` | `0` (off) | Exit with status 1 when a score is below `N` |
| `-timeout` | `10s` | Timeout of each HTTP request |
| `-max-body KiB` | `2048` | Largest response body to read |
| `-concurrency` | `2` | Stores audited at the same time (1 to 8) |
| `-user-agent` | `agentready/<version> (+repo URL)` | User-Agent header to send |
| `-allow-private` | off | Allow loopback and private network targets |
| `-version` | | Print the version |

Exit status: `0` success, `1` a score is below `-fail-under`, `2` bad usage or a store that could not be audited (an error takes precedence over a low score).

### In CI

Fail a pipeline when a staging store regresses:

```yaml
- run: go install github.com/lazy-ants/agent-ready-store/cmd/agentready@latest
- run: agentready -fail-under 80 https://staging.example.com
```

Post the report on a pull request with `-markdown`.

## Sample output

This is a real run against the headless storefront fixture that ships in this repository's tests (a Next.js-style shop that blocks two assistants and has incomplete product markup). It is served locally, so the timings are tiny, and the address was replaced with `shop.example`. It is not a real shop.

```
Agent-readiness audit: https://shop.example/
Score 46/100, grade F. Next.js storefront (platform not recognised). 5 requests in 5 ms.

STATUS  CHECK                                         POINTS  RESULT
PASS    robots.txt                                    5/5     present: 3 group(s), 0 sitemap line(s)
WARN    AI retrieval agents may read the store        4/12    1 of 3 retrieval agents fully allowed
INFO    Policy towards AI training crawlers           -       0 of 5 sampled training crawlers blocked. A policy choice, not scored
WARN    XML sitemap                                   4/8     valid urlset with 2 entries; not referenced in robots.txt
FAIL    llms.txt                                      0/5     no llms.txt: not found (HTTP 404)
WARN    Product structured data (schema.org JSON-LD)  18/32   Product "Hoodie" found, 18 of 32 points
WARN    Page metadata                                 4/10    2 of 5 tags present on the product page
FAIL    Return and shipping policies                  0/10    returns: not found; shipping: not found
WARN    HTTPS, HSTS and response time                 8/10    HTTPS, no HSTS, TTFB 4 ms
WARN    Catalogue discovery                           3/8     found: product URLs in the sitemap
INFO    Platform detection                            -       Next.js storefront, platform not recognised

Fix next (largest gains first):
  1. +14  Product structured data (schema.org JSON-LD): Add schema.org Product JSON-LD to product pages: offers (price, priceCurrency, availability), sku or gtin, brand, image, aggregateRating.
  2. +10  Return and shipping policies: Describe returns and shipping with schema.org hasMerchantReturnPolicy and shippingDetails on your offers, and link the policy pages from every page.
  3. +8  AI retrieval agents may read the store: Allow ChatGPT-User, OAI-SearchBot and PerplexityBot (or drop the blanket Disallow) so assistants can read product pages.
```

## What is checked

The weights add up to 100. A test enforces that.

| Check | Points | How it is scored |
|---|---:|---|
| Product structured data | 32 | A `Product` is found (10). Offers carry a numeric price and an ISO 4217 currency (7). `availability` is a schema.org value (4). `sku`, `gtin` or `mpn` (3). `brand` (2). `image` (2). `aggregateRating` with a count (2). `name` and `description` (2). `ProductGroup` variants are merged. |
| AI retrieval agents may read the store | 12 | `ChatGPT-User`, `OAI-SearchBot` and `PerplexityBot`, 4 points each when `robots.txt` lets them read `/`, `/products/…`, `/product/…` and `/collections/all`; 2 when only part is open. No `robots.txt` means nothing is blocked. An unreadable one, or one that answers 401, 403 or 429, scores 0 because the policy is unknown. |
| Page metadata | 10 | 2 points each for canonical link, meta description, `og:title`, `og:image` and `<html lang>`, on the product page when one was found. |
| Return and shipping policies | 10 | For each of returns and shipping: structured markup (`hasMerchantReturnPolicy`, `shippingDetails`) 5, a discoverable policy page link 3. Link detection uses keywords in English, German, French, Spanish and Dutch (Italian for shipping only). |
| HTTPS, HSTS and response time | 10 | HTTPS 3. HSTS with at least 180 days 2 (a shorter one 1). Time to first byte up to 800 ms 5, up to 1.8 s 3, up to 3 s 1. |
| XML sitemap | 8 | A valid sitemap 4 (2 if it lists nothing), referenced from `robots.txt` 4. A sitemap index is followed one level. |
| Catalogue discovery | 8 | Product-like URLs in the sitemap 3. Collection pages 2. A machine-readable catalogue: Shopify `/products.json`, or an advertised alternate feed link, 3. |
| robots.txt | 5 | Present and containing at least one `User-agent` group (2 when it has none). |
| llms.txt | 5 | Present with a Markdown H1 first line 5, present otherwise 3. |
| Policy towards AI training crawlers | 0 | Reported, never scored. `GPTBot`, `Google-Extended`, `CCBot`, `Applebot-Extended` and `Bytespider` are sampled. Blocking them is a legitimate choice. |
| Platform detection | 0 | Shopify, Magento, WooCommerce, BigCommerce, Sylius and common JavaScript frontends, with a confidence level and the evidence. |

Grades: **A** 90 and up, **B** 80, **C** 70, **D** 60, **F** below.

## JSON output

`-json` prints an array. Every entry has `target`; a store that could not be audited has an `error` and nothing else, otherwise it has:

```
final_url, score, grade, points, max, platform{platform, confidence, frontend, headless, evidence},
product_url, requests, duration_ms,
checks[{id, title, status, points, max, summary, notes, fix}]
```

`status` is one of `pass`, `warn`, `fail`, `info`. Field names may still change before 1.0.

## Safety and politeness

- **No SSRF.** Loopback, private, link-local, carrier-grade NAT, multicast and cloud-metadata addresses are refused at connection time, after DNS resolution, so redirects and DNS rebinding cannot get around it. `-allow-private` turns the guard off for local testing.
- **Bounded.** Per-request timeout, at most five redirects, a response size limit and a cap on sitemap entries kept in memory. Only `http` and `https` are followed. Proxy environment variables are ignored.
- **Same host only.** Sitemap entries and links that point to other hosts are never fetched.
- **Few requests.** One audit makes at most nine requests (home page, `robots.txt`, `llms.txt`, sitemap, one child sitemap, one product page and, for Shopify, `/products.json` and `/collections/all`), with at most three at once per host.
- **Honest identity.** The default `User-Agent` names the tool and links to this repository.

Only audit stores you own or are allowed to test.

## Limits and honesty

- **A checklist, not a ranking.** A high score means the basics are in place. It does not mean any assistant will recommend your products, and nobody outside the vendors knows how they choose.
- **One product page.** The product checks look at a single page picked from the sitemap or the home page. If the URL you pass is itself a product page, that page is used. A catalogue can be inconsistent. Audit more than one URL for confidence.
- **Block pages are not stores.** When the home page does not answer with a 2xx status, for example because bot protection refused the audit, its content is not scored and the report says why. Allow the audit's User-Agent in your firewall to get a real score.
- **No JavaScript.** Pages are not rendered. Structured data added by client-side scripts is invisible to this tool and to many simple crawlers, which is exactly why it is reported.
- **robots.txt is a convention.** Agents acting for a user may not honour it the way search crawlers do. The check reports what your file says, not what every agent does. The bot lists are samples of well-known user agents, not complete registries.
- **llms.txt is a proposal.** It is not a standard and few products read it yet, so it carries a small weight.
- **Heuristics.** Platform detection, policy link detection and "advertised feed" detection work from page markers and keywords and can be wrong. Notes say so.
- **Shopify `/products.json`.** It is public on most Shopify stores and useful to agents, and equally to scrapers. Whether to keep it open is a business decision. The check only rewards it being machine-readable.
- **No vendor agent protocols.** Vendor-specific agent endpoints and APIs are not probed: they change fast and cannot be verified from outside.
- **gzip sitemaps** (`.xml.gz`) are read up to 16 MiB decompressed; the compressed download is still bound by `-max-body`. A sitemap beyond either limit is judged by its beginning, and the report says so. `robots.txt` rules and paths are compared percent-encoded as RFC 9309 describes.
- **Speed is yours.** Time to first byte is measured from the machine that runs the audit and includes DNS, TLS and redirects.

Shopify, Magento, WooCommerce, BigCommerce, Sylius, ChatGPT, Perplexity and the other names above are trademarks of their owners. This project is not affiliated with or endorsed by any of them.

## Development

```
make check    # gofmt, go vet and go test -race, the same as CI
make build    # bin/agentready
```

Layout: `internal/fetch` (guarded HTTP client), `internal/netguard`, `internal/robots`, `internal/sitemap`, `internal/jsonld`, `internal/htmlmeta` (tolerant HTML tokenizer), `internal/platform`, `internal/check` (the checks and the scoring), `internal/audit` (fetch orchestration), `internal/report`, `internal/cli`, and `internal/testsite` (four fake stores used by the tests: good, bare, Shopify-like and headless).

CI runs on Go 1.22 and the current stable release. See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

## License

MIT © Lazy Ants
