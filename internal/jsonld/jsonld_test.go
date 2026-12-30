package jsonld

import (
	"reflect"
	"testing"
)

const fullProduct = `{
  "@context": "https://schema.org",
  "@type": "Product",
  "name": "Blue Widget",
  "description": "A widget.",
  "sku": "BW-1",
  "gtin13": "4006381333931",
  "mpn": "M-1",
  "brand": {"@type": "Brand", "name": "Acme"},
  "image": ["https://shop.example/a.jpg", "https://shop.example/b.jpg"],
  "aggregateRating": {"@type": "AggregateRating", "ratingValue": 4.6, "reviewCount": 31},
  "offers": {
    "@type": "Offer",
    "price": "19.90",
    "priceCurrency": "EUR",
    "availability": "https://schema.org/InStock"
  }
}`

func TestParseFullProduct(t *testing.T) {
	res := Parse([]string{fullProduct})
	if len(res.Products) != 1 {
		t.Fatalf("products = %d, want 1", len(res.Products))
	}
	p := res.Products[0]
	if p.Name != "Blue Widget" || p.SKU != "BW-1" || p.GTIN != "4006381333931" || p.MPN != "M-1" {
		t.Fatalf("identity fields wrong: %+v", p)
	}
	if p.Brand != "Acme" || p.Images != 2 || !p.HasRating || p.Description != "A widget." {
		t.Fatalf("descriptive fields wrong: %+v", p)
	}
	if len(p.Offers) != 1 {
		t.Fatalf("offers = %d", len(p.Offers))
	}
	o := p.Offers[0]
	if o.Price != "19.90" || o.Currency != "EUR" || o.Availability != "InStock" {
		t.Fatalf("offer wrong: %+v", o)
	}
	if !o.HasPrice() || !o.HasCurrency() || !o.ValidAvailability() {
		t.Fatalf("offer validators wrong: %+v", o)
	}
	if !p.HasIdentifier() {
		t.Fatal("product has identifiers")
	}
}

func TestParseFindsProductsInGraph(t *testing.T) {
	res := Parse([]string{`{"@context":"https://schema.org","@graph":[
		{"@type":"Organization","name":"Acme"},
		{"@type":"WebSite","name":"Shop"},
		{"@type":"Product","name":"Graph Product","offers":{"price":5,"priceCurrency":"USD"}}
	]}`})
	if len(res.Products) != 1 || res.Products[0].Name != "Graph Product" {
		t.Fatalf("products = %+v", res.Products)
	}
	if !reflect.DeepEqual(res.Types, []string{"Organization", "Product", "WebSite"}) {
		t.Fatalf("types = %v", res.Types)
	}
}

func TestParseTopLevelArray(t *testing.T) {
	res := Parse([]string{`[{"@type":"BreadcrumbList"},{"@type":"Product","name":"A"}]`})
	if len(res.Products) != 1 || res.Products[0].Name != "A" {
		t.Fatalf("products = %+v", res.Products)
	}
}

func TestParseMultipleBlocks(t *testing.T) {
	res := Parse([]string{`{"@type":"Product","name":"One"}`, `{"@type":"Product","name":"Two"}`})
	if len(res.Products) != 2 {
		t.Fatalf("products = %d, want 2", len(res.Products))
	}
}

func TestParseTypeArrayAndNamespacedType(t *testing.T) {
	res := Parse([]string{
		`{"@type":["Product","Thing"],"name":"A"}`,
		`{"@type":"schema:Product","name":"B"}`,
		`{"@type":"https://schema.org/Product","name":"C"}`,
	})
	if len(res.Products) != 3 {
		t.Fatalf("products = %d, want 3", len(res.Products))
	}
}

func TestParseCountsInvalidBlocks(t *testing.T) {
	res := Parse([]string{`{not json`, ``, `   `, `{"@type":"Product","name":"ok"}`, `[1,2`})
	if res.Invalid != 2 {
		t.Fatalf("invalid = %d, want 2 (empty blocks are ignored)", res.Invalid)
	}
	if len(res.Products) != 1 {
		t.Fatalf("valid blocks must still be read, got %d products", len(res.Products))
	}
}

func TestParseProductGroupMergesVariants(t *testing.T) {
	res := Parse([]string{`{
		"@type":"ProductGroup","name":"Tee","brand":"Acme","image":"https://x/i.jpg",
		"hasVariant":[
		  {"@type":"Product","sku":"TEE-S","gtin":"123","offers":{"price":"10","priceCurrency":"EUR","availability":"https://schema.org/InStock"}},
		  {"@type":"Product","sku":"TEE-M","offers":{"price":"11","priceCurrency":"EUR","availability":"https://schema.org/OutOfStock"}}
		]}`})
	if len(res.Products) != 1 {
		t.Fatalf("a ProductGroup must yield one product, got %d", len(res.Products))
	}
	p := res.Products[0]
	if len(p.Offers) != 2 || p.SKU != "TEE-S" || p.GTIN != "123" || p.Brand != "Acme" || p.Images != 1 {
		t.Fatalf("merged group wrong: %+v", p)
	}
}

func TestParseAggregateOffer(t *testing.T) {
	res := Parse([]string{`{"@type":"Product","name":"A","offers":{"@type":"AggregateOffer","lowPrice":"9.5","highPrice":"20","priceCurrency":"GBP"}}`})
	o := res.Products[0].Offers[0]
	if o.Price != "9.5" || o.Currency != "GBP" || !o.HasPrice() {
		t.Fatalf("offer = %+v", o)
	}
}

func TestParseAggregateOfferListingOffers(t *testing.T) {
	res := Parse([]string{`{"@type":"Product","name":"A","offers":{"@type":"AggregateOffer","offers":[
		{"@type":"Offer","price":"7","priceCurrency":"USD","availability":"InStock"}]}}`})
	if len(res.Products[0].Offers) != 1 || res.Products[0].Offers[0].Price != "7" {
		t.Fatalf("offers = %+v", res.Products[0].Offers)
	}
}

func TestParseOffersAsArray(t *testing.T) {
	res := Parse([]string{`{"@type":"Product","name":"A","offers":[
		{"price":"1","priceCurrency":"USD"},{"price":"2","priceCurrency":"USD"}]}`})
	if len(res.Products[0].Offers) != 2 {
		t.Fatalf("offers = %d, want 2", len(res.Products[0].Offers))
	}
}

func TestParsePriceSpecification(t *testing.T) {
	res := Parse([]string{`{"@type":"Product","name":"A","offers":{"priceSpecification":{"price":"12","priceCurrency":"CHF"}}}`})
	o := res.Products[0].Offers[0]
	if o.Price != "12" || o.Currency != "CHF" {
		t.Fatalf("offer = %+v", o)
	}
}

func TestParseNumericPrice(t *testing.T) {
	res := Parse([]string{`{"@type":"Product","name":"A","offers":{"price":29.99,"priceCurrency":"USD"}}`})
	if o := res.Products[0].Offers[0]; o.Price != "29.99" || !o.HasPrice() {
		t.Fatalf("offer = %+v", o)
	}
}

func TestParseBrandVariants(t *testing.T) {
	tests := []struct{ in, want string }{
		{`{"@type":"Product","brand":"Plain"}`, "Plain"},
		{`{"@type":"Product","brand":{"@type":"Brand","name":"Obj"}}`, "Obj"},
		{`{"@type":"Product","brand":[{"name":"First"},{"name":"Two"}]}`, "First"},
		{`{"@type":"Product"}`, ""},
	}
	for _, tc := range tests {
		if got := Parse([]string{tc.in}).Products[0].Brand; got != tc.want {
			t.Errorf("brand of %s = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseImageVariants(t *testing.T) {
	tests := map[string]int{
		`{"@type":"Product","image":"https://x/a.jpg"}`:                         1,
		`{"@type":"Product","image":["https://x/a.jpg","https://x/b.jpg",""]}`:  2,
		`{"@type":"Product","image":{"@type":"ImageObject","url":"https://x"}}`: 1,
		`{"@type":"Product","image":""}`:                                        0,
		`{"@type":"Product"}`:                                                   0,
	}
	for in, want := range tests {
		if got := Parse([]string{in}).Products[0].Images; got != want {
			t.Errorf("images of %s = %d, want %d", in, got, want)
		}
	}
}

func TestParseRatingNeedsValueAndCount(t *testing.T) {
	tests := map[string]bool{
		`{"@type":"Product","aggregateRating":{"ratingValue":4,"reviewCount":3}}`: true,
		`{"@type":"Product","aggregateRating":{"ratingValue":4,"ratingCount":3}}`: true,
		`{"@type":"Product","aggregateRating":{"ratingValue":4}}`:                 false,
		`{"@type":"Product"}`: false,
	}
	for in, want := range tests {
		if got := Parse([]string{in}).Products[0].HasRating; got != want {
			t.Errorf("HasRating of %s = %v, want %v", in, got, want)
		}
	}
}

func TestParseGTINFamily(t *testing.T) {
	for _, k := range []string{"gtin", "gtin8", "gtin12", "gtin13", "gtin14", "isbn"} {
		res := Parse([]string{`{"@type":"Product","` + k + `":"123456"}`})
		if res.Products[0].GTIN != "123456" || !res.Products[0].HasIdentifier() {
			t.Errorf("%s was not recognised as a GTIN", k)
		}
	}
}

func TestParseReturnAndShippingMarkup(t *testing.T) {
	res := Parse([]string{`{"@type":"Product","name":"A","offers":{
		"@type":"Offer","price":"1","priceCurrency":"USD",
		"hasMerchantReturnPolicy":{"@type":"MerchantReturnPolicy"},
		"shippingDetails":{"@type":"OfferShippingDetails"}}}`})
	if !res.ReturnPolicy || !res.ShippingDetails {
		t.Fatalf("flags = %v/%v, want true/true", res.ReturnPolicy, res.ShippingDetails)
	}
	o := res.Products[0].Offers[0]
	if !o.HasReturnPolicy || !o.HasShippingDetails {
		t.Fatalf("offer flags wrong: %+v", o)
	}
}

func TestParseReturnPolicyOnOrganization(t *testing.T) {
	res := Parse([]string{`{"@type":"Organization","hasMerchantReturnPolicy":{"@type":"MerchantReturnPolicy"}}`})
	if !res.ReturnPolicy {
		t.Fatal("a policy declared on the organization must be detected")
	}
	if res.ShippingDetails {
		t.Fatal("no shipping markup was present")
	}
}

func TestParseFindsProductInsideMainEntity(t *testing.T) {
	res := Parse([]string{`{"@type":"ItemPage","mainEntity":{"@type":"Product","name":"Nested"}}`})
	if len(res.Products) != 1 || res.Products[0].Name != "Nested" {
		t.Fatalf("products = %+v", res.Products)
	}
}

func TestParseNoProducts(t *testing.T) {
	res := Parse([]string{`{"@type":"Organization","name":"Acme"}`})
	if len(res.Products) != 0 {
		t.Fatalf("products = %+v", res.Products)
	}
}

func TestParseDeepNestingDoesNotRecurseForever(t *testing.T) {
	deep := `{"@type":"Product","name":"A"}`
	for i := 0; i < 200; i++ {
		deep = `{"x":` + deep + `}`
	}
	res := Parse([]string{deep})
	if len(res.Products) != 0 {
		t.Fatal("a product buried deeper than the depth limit must be ignored")
	}
}

func TestOfferValidators(t *testing.T) {
	tests := []struct {
		name                 string
		o                    Offer
		price, currency, avl bool
	}{
		{"complete", Offer{Price: "10", Currency: "EUR", Availability: "InStock"}, true, true, true},
		{"comma decimal", Offer{Price: "10,50", Currency: "EUR"}, true, true, false},
		{"zero price", Offer{Price: "0", Currency: "USD"}, true, true, false},
		{"text price", Offer{Price: "call us", Currency: "USD"}, false, true, false},
		{"negative price", Offer{Price: "-3", Currency: "USD"}, false, true, false},
		{"empty price", Offer{Currency: "USD"}, false, true, false},
		{"symbol currency", Offer{Price: "5", Currency: "€"}, true, false, false},
		{"long currency", Offer{Price: "5", Currency: "EURO"}, true, false, false},
		{"lowercase currency", Offer{Price: "5", Currency: "eur"}, true, true, false},
		{"unknown availability", Offer{Availability: "Available"}, false, false, false},
		{"case-insensitive availability", Offer{Availability: "instock"}, false, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.o.HasPrice() != tc.price || tc.o.HasCurrency() != tc.currency || tc.o.ValidAvailability() != tc.avl {
				t.Fatalf("price/currency/availability = %v/%v/%v, want %v/%v/%v", tc.o.HasPrice(), tc.o.HasCurrency(),
					tc.o.ValidAvailability(), tc.price, tc.currency, tc.avl)
			}
		})
	}
}

func TestNormaliseAvailability(t *testing.T) {
	tests := map[string]string{
		"https://schema.org/InStock": "InStock",
		"http://schema.org/SoldOut":  "SoldOut",
		"schema:PreOrder":            "PreOrder",
		"InStock":                    "InStock",
		"":                           "",
	}
	for in, want := range tests {
		if got := normaliseAvailability(in); got != want {
			t.Errorf("normaliseAvailability(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAggregateOfferWithAPriceKeepsTheOffersItLists(t *testing.T) {
	res := Parse([]string{`{"@type":"Product","name":"Shoe","offers":{"@type":"AggregateOffer","lowPrice":"40","highPrice":"60","priceCurrency":"EUR",
"offers":[{"@type":"Offer","price":"40","availability":"https://schema.org/OutOfStock"},{"@type":"Offer","price":"60","availability":"https://schema.org/InStock"}]}}`})
	got := res.Products[0].Offers
	if len(got) != 3 {
		t.Fatalf("offers = %+v, want the aggregate and its two offers", got)
	}
	if !got[0].HasPrice() || !got[0].HasCurrency() {
		t.Errorf("aggregate = %+v", got[0])
	}
	if !got[1].ValidAvailability() || !got[2].ValidAvailability() {
		t.Errorf("listed offers = %+v", got[1:])
	}
}

func TestEveryItemAvailabilityMemberIsValid(t *testing.T) {
	for _, v := range []string{"BackOrder", "Discontinued", "InStock", "InStoreOnly", "LimitedAvailability", "MadeToOrder",
		"OnlineOnly", "OutOfStock", "PreOrder", "PreSale", "Reserved", "SoldOut"} {
		if o := (Offer{Availability: normaliseAvailability("https://schema.org/" + v)}); !o.ValidAvailability() {
			t.Errorf("%s is a schema.org ItemAvailability value and was refused", v)
		}
	}
}
