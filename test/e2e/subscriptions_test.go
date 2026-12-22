//go:build e2e

package e2e_test

// SubscriptionsSuite covers the subscriptions group with the tests of [billSuite]. The subscriptions operations are
// the same as those of bills, on the same objects, under /v1/subscriptions; the fixtures use that endpoint too, so the
// suite does not depend on the bills operations.
type SubscriptionsSuite struct {
	billSuite
}

// newSubscriptionsSuite returns the suite of the subscriptions group on env.
func newSubscriptionsSuite(env *fireflyEnv) *SubscriptionsSuite {
	return &SubscriptionsSuite{billSuite{env: env, group: "subscriptions", year: "2029"}}
}
