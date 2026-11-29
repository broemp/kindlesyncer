package registration

// Marketplace is a closed, nonsecret native-registration profile identifier.
type Marketplace string

const (
	MarketplaceUS Marketplace = "us"
	MarketplaceDE Marketplace = "de"
)

// ParseMarketplace preserves the legacy US default for missing identifiers.
// All nonempty values other than the two exact identifiers fail closed.
func ParseMarketplace(value string) (Marketplace, error) {
	switch value {
	case "", string(MarketplaceUS):
		return MarketplaceUS, nil
	case string(MarketplaceDE):
		return MarketplaceDE, nil
	default:
		return "", failure(CodeUnsupportedMarketplace)
	}
}

type profile struct {
	marketplace                            Marketplace
	host, associationHandle, marketplaceID string
	registerURL, cookieDomain              string
}

// All regional constants move together, following pinned Flyleaf
// 42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6. In particular DE uses its Amazon
// retail marketplace ID, not Audible's different AN7V1F1VY261K identifier.
// Return values, not a mutable profile map or caller-controlled endpoints.
func profileFor(marketplace Marketplace) (profile, bool) {
	switch marketplace {
	case MarketplaceUS:
		return profile{MarketplaceUS, "www.amazon.com", "amzn_audible_ios_us", "ATVPDKIKX0DER", "https://api.amazon.com/auth/register", ".amazon.com"}, true
	case MarketplaceDE:
		return profile{MarketplaceDE, "www.amazon.de", "amzn_audible_ios_de", "A1PA6795UKMFR9", "https://api.amazon.de/auth/register", ".amazon.de"}, true
	default:
		return profile{}, false
	}
}
