package billingexpr_test

import (
	"encoding/base64"
	"testing"

	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func encodeRulePayload(raw string) string {
	return base64.StdEncoding.EncodeToString([]byte(raw))
}

func TestApplyRequestRulesMultiplierRule(t *testing.T) {
	exprStr := `apply_request_rules(tier("base", p * 2), "` + encodeRulePayload(`{"version":1,"groups":[{"conditions":[{"source":"header","path":"anthropic-beta","mode":"contains","value":"fast-mode"}],"action_type":"multiplier","multiplier":"2"}]}`) + `")`

	cost, trace, err := billingexpr.RunExprWithRequest(
		exprStr,
		billingexpr.TokenParams{P: 1000},
		billingexpr.RequestInput{
			Headers: map[string]string{
				"Anthropic-Beta": "fast-mode-2026-02-01",
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if cost != 4000 {
		t.Fatalf("cost = %f, want 4000", cost)
	}
	if trace.MatchedTier != "base" {
		t.Fatalf("tier = %q, want %q", trace.MatchedTier, "base")
	}
}

func TestApplyRequestRulesMultiplierOnFixedRequestPrice(t *testing.T) {
	exprStr := `apply_request_rules((tier("1", fixed(0.07))), "` + encodeRulePayload(`{"version":1,"groups":[{"conditions":[{"source":"token_group","path":"","mode":"eq","value":"token_plan"}],"action_type":"multiplier","multiplier":"4","fixed_price":""}]}`) + `")`

	cost, trace, err := billingexpr.RunExprWithRequest(
		exprStr,
		billingexpr.TokenParams{},
		billingexpr.RequestInput{UsingGroup: "token_plan"},
	)
	require.NoError(t, err)
	assert.Equal(t, 280000.0, cost)
	assert.Equal(t, "1", trace.MatchedTier)
	assert.Equal(t, billingexpr.BillingUnitRequest, trace.BillingUnit)
	require.NotNil(t, trace.FixedPrice)
	assert.Equal(t, 0.07, *trace.FixedPrice)

	cost, trace, err = billingexpr.RunExprWithRequest(
		exprStr,
		billingexpr.TokenParams{},
		billingexpr.RequestInput{UsingGroup: "default"},
	)
	require.NoError(t, err)
	assert.Equal(t, 70000.0, cost)
	assert.Equal(t, "1", trace.MatchedTier)

	_, _, err = billingexpr.RunExprWithRequest(
		`apply_request_rules(tier("bad", fixed(0.07) + p * 2), "`+encodeRulePayload(`{"version":1,"groups":[]}`)+`")`,
		billingexpr.TokenParams{},
		billingexpr.RequestInput{},
	)
	require.ErrorContains(t, err, "fixed pricing requires")
}

func TestApplyRequestRulesFixedPriceByTokenGroup(t *testing.T) {
	exprStr := `apply_request_rules(tier("base", p * 2), "` + encodeRulePayload(`{"version":1,"groups":[{"conditions":[{"source":"token_group","mode":"eq","value":"vip"}],"action_type":"fixed","fixed_price":"0.2"}]}`) + `")`

	cost, trace, err := billingexpr.RunExprWithRequest(
		exprStr,
		billingexpr.TokenParams{P: 1000},
		billingexpr.RequestInput{
			UsingGroup: "vip",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if cost != 200000 {
		t.Fatalf("cost = %f, want 200000", cost)
	}
	if trace.MatchedTier != "request_fixed_1" {
		t.Fatalf("tier = %q, want %q", trace.MatchedTier, "request_fixed_1")
	}
}

func TestApplyRequestRulesFixedPriceStillSupportsMultipliers(t *testing.T) {
	exprStr := `apply_request_rules(tier("base", p * 2), "` + encodeRulePayload(`{"version":1,"groups":[{"conditions":[{"source":"token_group","mode":"eq","value":"vip"}],"action_type":"fixed","fixed_price":"0.2"},{"conditions":[{"source":"param","path":"service_tier","mode":"eq","value":"fast"}],"action_type":"multiplier","multiplier":"0.5"}]}`) + `")`

	cost, trace, err := billingexpr.RunExprWithRequest(
		exprStr,
		billingexpr.TokenParams{P: 1000},
		billingexpr.RequestInput{
			UsingGroup: "vip",
			Body:       []byte(`{"service_tier":"fast"}`),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if cost != 100000 {
		t.Fatalf("cost = %f, want 100000", cost)
	}
	if trace.MatchedTier != "request_fixed_1" {
		t.Fatalf("tier = %q, want %q", trace.MatchedTier, "request_fixed_1")
	}
}

func TestApplyRequestRulesInvalidPayloadReturnsError(t *testing.T) {
	_, _, err := billingexpr.RunExprWithRequest(
		`apply_request_rules(tier("base", p * 2), "not-base64")`,
		billingexpr.TokenParams{P: 1000},
		billingexpr.RequestInput{},
	)
	if err == nil {
		t.Fatal("expected invalid request rule payload error")
	}
}

func TestPluginFixedPriceUnitAppliesOnlyToMatchedImageRules(t *testing.T) {
	exprStr := `apply_request_rules(tier("base", p * 2) * image_count, "` + encodeRulePayload(`{"version":1,"groups":[{"conditions":[{"source":"token_group","mode":"eq","value":"vip"}],"action_type":"fixed","fixed_price":"0.2"}]}`) + `")`
	count := 3
	for _, tc := range []struct {
		group     string
		priceUnit string
		wantCost  float64
		wantUnit  billingexpr.BillingUnit
	}{
		{group: "vip", priceUnit: "image", wantCost: 600000, wantUnit: billingexpr.BillingUnitRequest},
		{group: "vip", priceUnit: "request", wantCost: 200000, wantUnit: billingexpr.BillingUnitRequest},
		{group: "default", priceUnit: "image", wantCost: 6000, wantUnit: billingexpr.BillingUnitToken},
	} {
		t.Run(tc.group+"_"+tc.priceUnit, func(t *testing.T) {
			cost, trace, err := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{P: 1000}, billingexpr.RequestInput{
				UsingGroup: tc.group, ImageCount: &count, FixedPriceUnit: tc.priceUnit,
			})
			require.NoError(t, err)
			assert.Equal(t, tc.wantCost, cost)
			require.NotNil(t, trace.ImageCount)
			assert.Equal(t, count, *trace.ImageCount)
			assert.Equal(t, tc.wantUnit, trace.BillingUnit)
			if tc.wantUnit == billingexpr.BillingUnitRequest {
				require.NotNil(t, trace.FixedPrice)
				assert.Equal(t, 0.2, *trace.FixedPrice)
			} else {
				assert.Nil(t, trace.FixedPrice)
			}
		})
	}
}

func TestPluginFixedImageRuleValidatesQuantityWithoutImageVariable(t *testing.T) {
	expression := `apply_request_rules(tier("base", p * 2), "` + encodeRulePayload(`{"version":1,"groups":[{"conditions":[{"source":"token_group","mode":"eq","value":"vip"}],"action_type":"fixed","fixed_price":"0.2"}]}`) + `")`
	for _, count := range []int{0, 3, 129} {
		cost, trace, err := billingexpr.RunExprWithRequest(expression, billingexpr.TokenParams{}, billingexpr.RequestInput{
			UsingGroup: "vip", FixedPriceUnit: billingexpr.RequestPriceUnitImage, ImageCount: &count,
		})
		if count != 3 {
			require.ErrorContains(t, err, "image_count must be between 1 and 128")
			continue
		}
		require.NoError(t, err)
		assert.Equal(t, 600000.0, cost)
		require.NotNil(t, trace.ImageCount)
		assert.Equal(t, count, *trace.ImageCount)
	}
}

func TestApplyRequestRulesExtractsUsedVars(t *testing.T) {
	tests := []struct {
		name        string
		expr        string
		wantPresent []string
		wantAbsent  []string
	}{
		{
			name: "gemini resolution fixed per-image rule extracts param and image_count",
			expr: `apply_request_rules(tier("base", p * 1.5 + c * 7.5 + img * 1.5 + img_o * 30), "` + encodeRulePayload(
				`{"version":1,"groups":[{"conditions":[{"source":"param","path":"generationConfig.imageConfig.imageSize","mode":"eq","value":"4K"}],"action_type":"fixed","fixed_price":"0.151","fixed_price_unit":"image"}]}`,
			) + `")`,
			wantPresent: []string{"apply_request_rules", "param", "image_count", "p", "c", "img", "img_o"},
			wantAbsent:  []string{"header", "token_group"},
		},
		{
			name: "empty source defaults to param and header/token_group/time are extracted",
			expr: `apply_request_rules(tier("base", p * 2), "` + encodeRulePayload(
				`{"version":1,"groups":[{"conditions":[{"path":"service_tier","mode":"eq","value":"fast"},{"source":"header","path":"anthropic-beta","mode":"contains","value":"fast"},{"source":"token_group","mode":"eq","value":"vip"},{"source":"time","timeFunc":"weekday","timezone":"Asia/Shanghai","mode":"eq","value":"0"}],"action_type":"multiplier","multiplier":"2"}]}`,
			) + `")`,
			wantPresent: []string{"param", "header", "token_group", "weekday"},
			wantAbsent:  []string{"image_count"},
		},
		{
			name: "time rule without timeFunc defaults to hour and tokens rule does not pollute subtraction vars",
			expr: `apply_request_rules(tier("base", p * 2 + c * 8), "` + encodeRulePayload(
				`{"version":1,"groups":[{"conditions":[{"source":"time","mode":"eq","value":"2"},{"source":"tokens","path":"cr","mode":"gt","value":"100"}],"action_type":"multiplier","multiplier":"0.5"}]}`,
			) + `")`,
			wantPresent: []string{"hour", "p", "c"},
			wantAbsent:  []string{"param", "header", "token_group", "cr", "image_count"},
		},
		{
			name:        "existing gemini-nano-banana-3-c expression stays backward compatible",
			expr:        `apply_request_rules((tier("1", fixed(0.12))), "eyJ2ZXJzaW9uIjoxLCJncm91cHMiOlt7ImNvbmRpdGlvbnMiOlt7InNvdXJjZSI6InRva2VuX2dyb3VwIiwicGF0aCI6IiIsIm1vZGUiOiJlcSIsInZhbHVlIjoidG9rZW5fcGxhbiJ9XSwiYWN0aW9uX3R5cGUiOiJtdWx0aXBsaWVyIiwibXVsdGlwbGllciI6IjQiLCJmaXhlZF9wcmljZSI6IiJ9XX0=")`,
			wantPresent: []string{"token_group", "fixed"},
			wantAbsent:  []string{"param", "header", "image_count"},
		},
		{
			name: "unreachable branch still extracts apply_request_rules param dependency",
			expr: `false ? apply_request_rules(tier("alt", p * 1), "` + encodeRulePayload(
				`{"version":1,"groups":[{"conditions":[{"source":"param","path":"size","mode":"eq","value":"2K"}],"action_type":"fixed","fixed_price":"0.1"}]}`,
			) + `") : tier("base", p * 2)`,
			wantPresent: []string{"param"},
			wantAbsent:  []string{"image_count"},
		},
		{
			name: "fixed per-request rule does not extract image_count",
			expr: `apply_request_rules(tier("base", p * 2), "` + encodeRulePayload(
				`{"version":1,"groups":[{"conditions":[{"source":"param","path":"generationConfig.imageConfig.imageSize","mode":"eq","value":"1K"}],"action_type":"fixed","fixed_price":"0.067","fixed_price_unit":"request"}]}`,
			) + `")`,
			wantPresent: []string{"param"},
			wantAbsent:  []string{"image_count"},
		},
		{
			name: "openai resolution 8K per-image rule extracts param and image_count",
			expr: `apply_request_rules(tier("image", fixed(0.04)) * image_count, "` + encodeRulePayload(
				`{"version":1,"groups":[{"conditions":[{"source":"param","path":"resolution","mode":"eq","value":"8K"}],"action_type":"fixed","fixed_price":"0.20","fixed_price_unit":"image"}]}`,
			) + `")`,
			wantPresent: []string{"param", "image_count", "fixed"},
			wantAbsent:  []string{"header", "token_group"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			used := billingexpr.UsedVars(tc.expr)
			require.NotNil(t, used)
			for _, key := range tc.wantPresent {
				assert.True(t, used[key], "expected UsedVars[%q] to be true, got %v", key, used)
			}
			for _, key := range tc.wantAbsent {
				assert.False(t, used[key], "expected UsedVars[%q] to be false, got %v", key, used)
			}
		})
	}
}

func TestApplyRequestRulesFixedPriceUnitOverrideAndBackwardCompatibility(t *testing.T) {
	t.Run("per-image fixed_price_unit multiplies by image_count without plugin policy", func(t *testing.T) {
		exprStr := `apply_request_rules(tier("base", p * 1.5), "` + encodeRulePayload(
			`{"version":1,"groups":[{"conditions":[{"source":"param","path":"generationConfig.imageConfig.imageSize","mode":"eq","value":"2K"}],"action_type":"fixed","fixed_price":"0.101","fixed_price_unit":"image"},{"conditions":[{"source":"param","path":"generationConfig.imageConfig.imageSize","mode":"eq","value":"8K"}],"action_type":"fixed","fixed_price":"0.226","fixed_price_unit":"image"}]}`,
		) + `")`
		count := 3
		cost, trace, err := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{P: 1000}, billingexpr.RequestInput{
			Body:       []byte(`{"generationConfig":{"imageConfig":{"imageSize":"2K"}}}`),
			ImageCount: &count,
		})
		require.NoError(t, err)
		assert.InDelta(t, 303000.0, cost, 0.001)
		assert.Equal(t, billingexpr.BillingUnitRequest, trace.BillingUnit)
		assert.Equal(t, "request_fixed_1", trace.MatchedTier)
		require.NotNil(t, trace.FixedPrice)
		assert.Equal(t, 0.101, *trace.FixedPrice)
		require.NotNil(t, trace.ImageCount)
		assert.Equal(t, 3, *trace.ImageCount)

		two := 2
		cost8K, trace8K, err := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{P: 1000}, billingexpr.RequestInput{
			Body:       []byte(`{"generationConfig":{"imageConfig":{"imageSize":"8K"}}}`),
			ImageCount: &two,
		})
		require.NoError(t, err)
		assert.InDelta(t, 452000.0, cost8K, 0.001)
		assert.Equal(t, billingexpr.BillingUnitRequest, trace8K.BillingUnit)
		assert.Equal(t, "request_fixed_2", trace8K.MatchedTier)
		require.NotNil(t, trace8K.FixedPrice)
		assert.Equal(t, 0.226, *trace8K.FixedPrice)
		require.NotNil(t, trace8K.ImageCount)
		assert.Equal(t, 2, *trace8K.ImageCount)

		for _, bad := range []int{0, 129} {
			_, _, err = billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{}, billingexpr.RequestInput{
				Body:       []byte(`{"generationConfig":{"imageConfig":{"imageSize":"2K"}}}`),
				ImageCount: &bad,
			})
			require.ErrorContains(t, err, "image_count must be between 1 and 128")
		}
	})

	t.Run("explicit request fixed_price_unit overrides plugin image policy and clears image_count", func(t *testing.T) {
		exprStr := `apply_request_rules(tier("base", p * 2) * image_count, "` + encodeRulePayload(
			`{"version":1,"groups":[{"conditions":[{"source":"token_group","mode":"eq","value":"vip"}],"action_type":"fixed","fixed_price":"0.2","fixed_price_unit":"request"}]}`,
		) + `")`
		count := 3
		cost, trace, err := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{P: 1000}, billingexpr.RequestInput{
			UsingGroup:     "vip",
			FixedPriceUnit: billingexpr.RequestPriceUnitImage,
			ImageCount:     &count,
		})
		require.NoError(t, err)
		assert.Equal(t, 200000.0, cost)
		assert.Equal(t, billingexpr.BillingUnitRequest, trace.BillingUnit)
		assert.Nil(t, trace.ImageCount)
	})

	t.Run("invalid fixed_price_unit returns error", func(t *testing.T) {
		exprStr := `apply_request_rules(tier("base", p * 2), "` + encodeRulePayload(
			`{"version":1,"groups":[{"conditions":[{"source":"token_group","mode":"eq","value":"vip"}],"action_type":"fixed","fixed_price":"0.2","fixed_price_unit":"batch"}]}`,
		) + `")`
		_, _, err := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{}, billingexpr.RequestInput{
			UsingGroup: "vip",
		})
		require.ErrorContains(t, err, "unsupported fixed price unit")
	})

	t.Run("gemini-nano-banana-3-c expression evaluates identically", func(t *testing.T) {
		const exprStr = `apply_request_rules((tier("1", fixed(0.12))), "eyJ2ZXJzaW9uIjoxLCJncm91cHMiOlt7ImNvbmRpdGlvbnMiOlt7InNvdXJjZSI6InRva2VuX2dyb3VwIiwicGF0aCI6IiIsIm1vZGUiOiJlcSIsInZhbHVlIjoidG9rZW5fcGxhbiJ9XSwiYWN0aW9uX3R5cGUiOiJtdWx0aXBsaWVyIiwibXVsdGlwbGllciI6IjQiLCJmaXhlZF9wcmljZSI6IiJ9XX0=")`

		cost, trace, err := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{}, billingexpr.RequestInput{
			UsingGroup: "default",
		})
		require.NoError(t, err)
		assert.Equal(t, 120000.0, cost)
		assert.Equal(t, "1", trace.MatchedTier)
		assert.Equal(t, billingexpr.BillingUnitRequest, trace.BillingUnit)

		cost, trace, err = billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{}, billingexpr.RequestInput{
			UsingGroup: "token_plan",
		})
		require.NoError(t, err)
		assert.Equal(t, 480000.0, cost)
		assert.Equal(t, "1", trace.MatchedTier)
		assert.Equal(t, billingexpr.BillingUnitRequest, trace.BillingUnit)
	})
}
