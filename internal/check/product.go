package check

import (
	"fmt"

	"github.com/lazy-ants/agent-ready-store/internal/jsonld"
)

// Weights of the product structured-data check. They add up to 32.
const (
	wProductFound  = 10
	wPriceCurrency = 7
	wAvailability  = 4
	wIdentifier    = 3
	wBrand         = 2
	wImage         = 2
	wRating        = 2
	wNameDesc      = 2
)

// scoreProduct rates one product and lists what is missing.
func scoreProduct(p jsonld.Product) (points int, missing []string) {
	points = wProductFound

	var priceOK, currencyOK, bothOK, availOK bool
	for _, o := range p.Offers {
		priceOK = priceOK || o.HasPrice()
		currencyOK = currencyOK || o.HasCurrency()
		bothOK = bothOK || (o.HasPrice() && o.HasCurrency())
		availOK = availOK || o.ValidAvailability()
	}
	switch {
	case bothOK:
		points += wPriceCurrency
	case priceOK || currencyOK:
		points += 3
		missing = append(missing, "offers need both a numeric price and an ISO 4217 priceCurrency")
	case len(p.Offers) == 0:
		missing = append(missing, "offers (price and priceCurrency)")
	default:
		missing = append(missing, "a numeric price and an ISO 4217 priceCurrency in offers")
	}
	if availOK {
		points += wAvailability
	} else {
		missing = append(missing, "offers.availability as a schema.org URL such as https://schema.org/InStock")
	}
	if p.HasIdentifier() {
		points += wIdentifier
	} else {
		missing = append(missing, "an identifier (sku, gtin or mpn)")
	}
	if p.Brand != "" {
		points += wBrand
	} else {
		missing = append(missing, "brand")
	}
	if p.Images > 0 {
		points += wImage
	} else {
		missing = append(missing, "image")
	}
	if p.HasRating {
		points += wRating
	} else {
		missing = append(missing, "aggregateRating (ratingValue and reviewCount)")
	}
	switch {
	case p.Name != "" && p.Description != "":
		points += wNameDesc
	case p.Name != "" || p.Description != "":
		points++
		if p.Name == "" {
			missing = append(missing, "name")
		} else {
			missing = append(missing, "description")
		}
	default:
		missing = append(missing, "name and description")
	}
	return points, missing
}

// ProductData checks schema.org Product markup, the data shopping agents
// read to understand what is for sale and at what price.
func ProductData(ev *Evidence) Result {
	max := wProductFound + wPriceCurrency + wAvailability + wIdentifier + wBrand + wImage + wRating + wNameDesc
	b := newResult("product-structured-data", "Product structured data (schema.org JSON-LD)", max).
		fix("Add schema.org Product JSON-LD to product pages: offers (price, priceCurrency, availability), sku or gtin, brand, image, aggregateRating.")

	if ev.Structured.Invalid > 0 {
		b.note(fmt.Sprintf("%d JSON-LD block(s) could not be parsed as JSON and were ignored.", ev.Structured.Invalid))
	}

	if len(ev.Structured.Products) == 0 {
		switch {
		case ev.ProductURL == "" && ev.pagesUnread():
			b.summary("the home page could not be read: " + describe(ev.Home)).fix(fixUnreadable)
			b.note("The markup of the store is unknown. A store that refuses this audit may refuse shopping agents too.")
		case ev.ProductURL == "":
			b.summary("no Product JSON-LD on the home page and no product page could be discovered")
		case ev.Product != nil && !ev.Product.OK():
			b.summary("the product page " + ev.ProductURL + " could not be read: " + describe(ev.Product))
			b.note("The markup of that page is unknown. A page that refuses this audit may refuse shopping agents too.")
		default:
			b.summary("no Product JSON-LD found on " + ev.ProductURL)
		}
		if ev.Platform.Headless {
			b.note("The storefront looks client-rendered (" + ev.Platform.Frontend + "). Markup injected by JavaScript after load is invisible to this audit and to many simple crawlers: render it on the server.")
		}
		return b.finish()
	}

	best, bestMissing, bestPoints := ev.Structured.Products[0], []string(nil), -1
	for _, p := range ev.Structured.Products {
		if pts, miss := scoreProduct(p); pts > bestPoints {
			best, bestPoints, bestMissing = p, pts, miss
		}
	}
	b.award(bestPoints)
	name := best.Name
	if name == "" {
		name = "(unnamed)"
	}
	b.summary(fmt.Sprintf("Product %q found, %d of %d points", name, bestPoints, max))
	for _, m := range bestMissing {
		b.note("missing: " + m)
	}
	return b.finish()
}
