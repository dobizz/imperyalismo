// Package billing sells products and maps them to entitlements. It must never affect simulation state.
//
// A Provider translates between us and a payment company; Service decides what a payment means and is
// the only one that writes. To add a provider, write one package below this one that passes
// billingtest.Run, and give it an entry in the configuration. See docs/decisions/0001-payment-provider.md.
package billing
