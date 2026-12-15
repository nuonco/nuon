package cloudconnections

import (
	"strings"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/oidcissuer"
)

const (
	// MarketplaceEventsTokenHeader carries the per-connection token the seller account's
	// EventBridge API destination sends with each AWS Marketplace agreement event.
	MarketplaceEventsTokenHeader = "X-Nuon-Marketplace-Token"
	MarketplaceEventsPathPrefix  = "/v1/aws-marketplace/events/"

	// AWS Marketplace delivers seller agreement events only to the default event bus in
	// us-east-1, and the Catalog and Agreement APIs are only served there.
	MarketplaceSellerRegion = "us-east-1"

	marketplaceEventsTokenPurpose = "aws-marketplace-events"
)

var MarketplaceAgreementEventTypes = []string{
	"Purchase Agreement Created - Proposer",
	"Purchase Agreement Ended - Proposer",
}

const MarketplaceAgreementEventSource = "aws.agreement-marketplace"

// MarketplaceEventsToken is a bearer credential for one seller connection's agreement
// events. The events route must still confirm each agreement with the Agreement API
// instead of trusting the event body.
func MarketplaceEventsToken(issuer *oidcissuer.Issuer, connection *app.CloudConnection) string {
	return issuer.DeriveToken(marketplaceEventsTokenPurpose, connection.ID)
}

func VerifyMarketplaceEventsToken(issuer *oidcissuer.Issuer, connectionID, token string) bool {
	if issuer == nil || connectionID == "" || token == "" {
		return false
	}
	return issuer.VerifyDerivedToken(marketplaceEventsTokenPurpose, connectionID, token)
}

func MarketplaceEventsURL(issuer *oidcissuer.Issuer, connection *app.CloudConnection) string {
	return strings.TrimRight(issuer.Issuer(), "/") + MarketplaceEventsPathPrefix + connection.ID
}

// MarketplacePackageBucket names the S3 bucket that serves a seller's Quick Launch
// templates. Bucket names are global, so the account and connection keep it unique.
func MarketplacePackageBucket(connection *app.CloudConnection) string {
	return "nuon-marketplace-" + connection.TargetID + "-" + strings.ToLower(connection.ID)
}
