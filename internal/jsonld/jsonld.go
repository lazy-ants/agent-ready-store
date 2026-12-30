// Package jsonld extracts schema.org commerce data (Product, ProductGroup and
// their offers) from the raw bodies of <script type="application/ld+json">
// blocks. It is deliberately tolerant: a block that is not valid JSON is
// counted and skipped instead of failing the audit.
package jsonld

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
)

const maxDepth = 12

// Offer is the part of a schema.org Offer that matters to a shopping agent.
type Offer struct {
	Price              string
	Currency           string
	Availability       string // normalised: the schema.org prefix is removed
	HasReturnPolicy    bool
	HasShippingDetails bool
}

// HasPrice reports whether the offer carries a numeric, non-negative price.
func (o Offer) HasPrice() bool {
	f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(o.Price), ",", "."), 64)
	return err == nil && f >= 0
}

// HasCurrency reports whether the currency looks like an ISO 4217 code.
func (o Offer) HasCurrency() bool {
	if len(o.Currency) != 3 {
		return false
	}
	for _, r := range o.Currency {
		if !(r >= 'A' && r <= 'Z') && !(r >= 'a' && r <= 'z') {
			return false
		}
	}
	return true
}

// validAvailability holds the members of https://schema.org/ItemAvailability.
var validAvailability = map[string]bool{
	"instock": true, "outofstock": true, "preorder": true, "backorder": true,
	"soldout": true, "limitedavailability": true, "instoreonly": true,
	"onlineonly": true, "discontinued": true, "presale": true,
	"madetoorder": true, "reserved": true,
}

// ValidAvailability reports whether the offer uses a schema.org
// ItemAvailability value.
func (o Offer) ValidAvailability() bool {
	return validAvailability[strings.ToLower(o.Availability)]
}

// Product is a schema.org Product, or a ProductGroup merged with its variants.
type Product struct {
	Name        string
	Description string
	SKU         string
	GTIN        string
	MPN         string
	Brand       string
	Images      int
	HasRating   bool
	Offers      []Offer
}

// HasIdentifier reports whether the product has a SKU, GTIN or MPN.
func (p Product) HasIdentifier() bool { return p.SKU != "" || p.GTIN != "" || p.MPN != "" }

// Result is everything found in a set of JSON-LD blocks.
type Result struct {
	Products        []Product
	Types           []string // distinct schema.org types seen, sorted
	ReturnPolicy    bool     // hasMerchantReturnPolicy appears anywhere
	ShippingDetails bool     // shippingDetails appears anywhere
	Invalid         int      // blocks that were not valid JSON
}

// Parse reads JSON-LD blocks.
func Parse(blocks []string) Result {
	var res Result
	types := map[string]bool{}
	for _, b := range blocks {
		b = strings.TrimSpace(b)
		if b == "" {
			continue
		}
		var v any
		if err := json.Unmarshal([]byte(b), &v); err != nil {
			res.Invalid++
			continue
		}
		if containsKey(v, "hasMerchantReturnPolicy", 0) {
			res.ReturnPolicy = true
		}
		if containsKey(v, "shippingDetails", 0) {
			res.ShippingDetails = true
		}
		walk(v, 0, func(m map[string]any) bool {
			for _, t := range typesOf(m) {
				types[t] = true
			}
			switch {
			case hasType(m, "ProductGroup"):
				res.Products = append(res.Products, productGroup(m))
				return false // variants are merged, do not count them again
			case hasType(m, "Product"):
				res.Products = append(res.Products, product(m))
				return false
			}
			return true
		})
	}
	for t := range types {
		res.Types = append(res.Types, t)
	}
	sort.Strings(res.Types)
	return res
}

// walk visits every object in v. visit returns whether to descend into it.
func walk(v any, depth int, visit func(map[string]any) bool) {
	if depth > maxDepth {
		return
	}
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			walk(e, depth+1, visit)
		}
	case map[string]any:
		if !visit(x) {
			return
		}
		for _, e := range x {
			walk(e, depth+1, visit)
		}
	}
}

func containsKey(v any, key string, depth int) bool {
	if depth > maxDepth {
		return false
	}
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if containsKey(e, key, depth+1) {
				return true
			}
		}
	case map[string]any:
		if _, ok := x[key]; ok {
			return true
		}
		for _, e := range x {
			if containsKey(e, key, depth+1) {
				return true
			}
		}
	}
	return false
}

func typesOf(m map[string]any) []string {
	var out []string
	add := func(s string) {
		if i := strings.LastIndexAny(s, "/:#"); i >= 0 {
			s = s[i+1:]
		}
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	switch t := m["@type"].(type) {
	case string:
		add(t)
	case []any:
		for _, e := range t {
			if s, ok := e.(string); ok {
				add(s)
			}
		}
	}
	return out
}

func hasType(m map[string]any, want string) bool {
	for _, t := range typesOf(m) {
		if strings.EqualFold(t, want) {
			return true
		}
	}
	return false
}

// str renders a JSON scalar as text. Objects and arrays yield "".
func str(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	return ""
}

func product(m map[string]any) Product {
	p := Product{
		Name:        str(m["name"]),
		Description: str(m["description"]),
		SKU:         str(m["sku"]),
		MPN:         str(m["mpn"]),
		Brand:       brandName(m["brand"]),
		Images:      countImages(m["image"]),
		HasRating:   hasRating(m["aggregateRating"]),
		Offers:      offers(m["offers"], 0),
	}
	for _, k := range []string{"gtin", "gtin8", "gtin12", "gtin13", "gtin14", "isbn"} {
		if s := str(m[k]); s != "" {
			p.GTIN = s
			break
		}
	}
	return p
}

func productGroup(m map[string]any) Product {
	p := product(m)
	variants, _ := m["hasVariant"].([]any)
	for _, raw := range variants {
		vm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		v := product(vm)
		p.Offers = append(p.Offers, v.Offers...)
		if p.SKU == "" {
			p.SKU = v.SKU
		}
		if p.GTIN == "" {
			p.GTIN = v.GTIN
		}
		if p.MPN == "" {
			p.MPN = v.MPN
		}
		if p.Images == 0 {
			p.Images = v.Images
		}
		if p.Brand == "" {
			p.Brand = v.Brand
		}
	}
	return p
}

func brandName(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case map[string]any:
		return str(x["name"])
	case []any:
		for _, e := range x {
			if s := brandName(e); s != "" {
				return s
			}
		}
	}
	return ""
}

func countImages(v any) int {
	switch x := v.(type) {
	case string:
		if strings.TrimSpace(x) != "" {
			return 1
		}
	case map[string]any:
		if str(x["url"]) != "" || str(x["contentUrl"]) != "" {
			return 1
		}
	case []any:
		n := 0
		for _, e := range x {
			n += countImages(e)
		}
		return n
	}
	return 0
}

func hasRating(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	return str(m["ratingValue"]) != "" && (str(m["reviewCount"]) != "" || str(m["ratingCount"]) != "")
}

func offers(v any, depth int) []Offer {
	if depth > 3 {
		return nil
	}
	switch x := v.(type) {
	case map[string]any:
		o := offer(x)
		// An AggregateOffer may state the price range itself and leave the
		// availability to the offers it lists, so both count.
		nested := offers(x["offers"], depth+1)
		if len(nested) > 0 && o.Price == "" {
			return nested
		}
		return append([]Offer{o}, nested...)
	case []any:
		var out []Offer
		for _, e := range x {
			out = append(out, offers(e, depth+1)...)
		}
		return out
	}
	return nil
}

func offer(m map[string]any) Offer {
	o := Offer{
		Price:              str(m["price"]),
		Currency:           str(m["priceCurrency"]),
		Availability:       normaliseAvailability(str(m["availability"])),
		HasReturnPolicy:    containsKey(m, "hasMerchantReturnPolicy", 0),
		HasShippingDetails: containsKey(m, "shippingDetails", 0),
	}
	if o.Price == "" {
		o.Price = str(m["lowPrice"])
	}
	if spec := firstMap(m["priceSpecification"]); spec != nil {
		if o.Price == "" {
			o.Price = str(spec["price"])
		}
		if o.Currency == "" {
			o.Currency = str(spec["priceCurrency"])
		}
	}
	return o
}

func firstMap(v any) map[string]any {
	switch x := v.(type) {
	case map[string]any:
		return x
	case []any:
		for _, e := range x {
			if m, ok := e.(map[string]any); ok {
				return m
			}
		}
	}
	return nil
}

func normaliseAvailability(s string) string {
	for _, prefix := range []string{"https://schema.org/", "http://schema.org/", "schema:"} {
		if strings.HasPrefix(s, prefix) {
			return strings.TrimPrefix(s, prefix)
		}
	}
	return s
}
