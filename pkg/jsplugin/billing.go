package jsplugin

import (
	"slices"

	"github.com/QuantumNous/new-api/pluginkit"
)

type BillingMeta = pluginkit.BillingMeta
type RequestRuleBillingMeta = pluginkit.RequestRuleBillingMeta

// FixedRequestPriceUnit resolves the first declared billing policy for a model.
func (g *RoutingGeneration) FixedRequestPriceUnit(model string) string {
	if g != nil {
		for _, plugin := range g.plugins {
			if plugin.Meta.Billing != nil && slices.Contains(plugin.Meta.Models, model) {
				return plugin.Meta.Billing.RequestRules.FixedPriceUnit
			}
		}
	}
	return "request"
}
