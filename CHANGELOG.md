# Changelog

## 0.2.3

Scores can fall compared with 0.2.2 for stores that turn the audit away: these fixes remove points that were not earned.

### Fixed
- check: a `robots.txt` that answers 401, 403 or 429 no longer earns 12 points as "nothing blocks retrieval agents". Agent access is reported as unknown.
- audit: when the home page does not answer with 2xx, its body is no longer scored as the storefront and its links are not followed. The checks say why the page could not be read.

## 0.2.2

Scores can rise compared with 0.2.1: these fixes remove points that were lost by mistake.

### Fixed
- sitemap: a sitemap longer than `-max-body`, or than 16 MiB decompressed, is judged by the part that was read. It was reported as invalid XML.
- audit: Product markup on the home page no longer stops the audit from opening a product page.
- jsonld: availability is read from the offers listed in an AggregateOffer that has its own price.
- jsonld: `MadeToOrder` and `Reserved` are accepted as availability.
- check: a product page that could not be read is reported as such, not as a page without markup. HTTP 401, 403 and 429 are no longer called "not found".

## 0.2.1

### Fixed
- robots.txt: a lone CR is accepted as a line terminator.
- robots.txt: records of other agents no longer split a user-agent group.
- audit: the product child sitemap is also looked for in the sitemap query.

### Changed
- The Docker build image is now golang 1.27-alpine.

## 0.2.0

First tracked release.
