package core

// KindMetaCohorts is a rolling snapshot, never a ledger or confirmed payer
// record. GA4 purchase events can include promotional redemptions.
const KindMetaCohorts = "ga4_meta_cohorts"

type MetaCohorts struct {
	PropertyID string       `json:"property_id"`
	From       string       `json:"from"`
	AsOf       string       `json:"as_of"`
	Currency   string       `json:"currency"`
	TimeZone   string       `json:"time_zone"`
	Rows       []MetaCohort `json:"rows"`
}

type MetaCohort struct {
	AdID            string  `json:"ad_id"`
	FirstSession    string  `json:"first_session"`
	NewUsers        int     `json:"new_users"`
	FirstPurchasers int     `json:"first_time_purchasers"`
	GrossRevenue    float64 `json:"gross_purchase_revenue"`
}
