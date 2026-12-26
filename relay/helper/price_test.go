package helper

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	_ "github.com/QuantumNous/new-api/plugins"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relaymode "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestModelPriceHelperTieredUsesPreloadedRequestInput(t *testing.T) {
	gin.SetMode(gin.TestMode)

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode": `{"tiered-test-model":"tiered_expr"}`,
		"billing_setting.billing_expr": `{"tiered-test-model":"param(\"stream\") == true ? tier(\"stream\", p * 3) : tier(\"base\", p * 2)"}`,
	}))

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	req := httptest.NewRequest(http.MethodPost, "/api/channel/test/1", nil)
	req.Body = nil
	req.ContentLength = 0
	req.Header.Set("Content-Type", "application/json")
	ctx.Request = req
	ctx.Set("group", "default")

	info := &relaycommon.RelayInfo{
		OriginModelName: "tiered-test-model",
		UserGroup:       "default",
		UsingGroup:      "default",
		RequestHeaders:  map[string]string{"Content-Type": "application/json"},
		BillingRequestInput: &billingexpr.RequestInput{
			Headers: map[string]string{"Content-Type": "application/json"},
			Body:    []byte(`{"stream":true}`),
		},
	}

	priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{
		BillingRatios: map[string]float64{"n": 3},
	})
	require.NoError(t, err)
	require.Equal(t, 1500, priceData.QuotaToPreConsume)
	require.NotNil(t, info.TieredBillingSnapshot)
	require.Equal(t, "stream", info.TieredBillingSnapshot.EstimatedTier)
	require.Equal(t, billing_setting.BillingModeTieredExpr, info.TieredBillingSnapshot.BillingMode)
	require.Equal(t, common.QuotaPerUnit, info.TieredBillingSnapshot.QuotaPerUnit)
}

func TestSunburstPluginImagePricing(t *testing.T) {
	previous := config.GlobalConfig.ExportAllConfigs()
	previousRatios, previousPrices := ratio_setting.ModelRatio2JSONString(), ratio_setting.ModelPrice2JSONString()
	previousQuotaPerUnit := common.QuotaPerUnit
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(previous))
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(previousRatios))
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(previousPrices))
		common.QuotaPerUnit = previousQuotaPerUnit
	})
	common.QuotaPerUnit = 500000
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{}`))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{}`))
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":          `{"gpt-image-2.5-sunburst":"tiered_expr","gpt-image-2":"tiered_expr"}`,
		"group_ratio_setting.group_ratio":       `{"default":1,"vip":1}`,
		"group_ratio_setting.group_group_ratio": `{}`,
		"quota_setting.pre_consume_multiplier":  "2",
	}))
	payload := base64.StdEncoding.EncodeToString([]byte(`{"version":1,"groups":[{"conditions":[{"source":"token_group","mode":"eq","value":"vip"}],"action_type":"fixed","fixed_price":"0.2"}]}`))
	for _, tc := range []struct {
		name, model, group, finalGroup string
		rule                           bool
		outbound, actual               int
		preConsume, reserved, quota    int
		unit                           billingexpr.BillingUnit
	}{
		{name: "default token price times count", model: "gpt-image-2.5-sunburst", group: "default", outbound: 3, actual: 2, preConsume: 15000, reserved: 15000, quota: 5000, unit: billingexpr.BillingUnitToken},
		{name: "matched fixed rule reserves outbound count", model: "gpt-image-2.5-sunburst", group: "vip", rule: true, outbound: 4, actual: 2, preConsume: 300000, reserved: 400000, quota: 200000, unit: billingexpr.BillingUnitRequest},
		{name: "unmatched rule retains token pricing", model: "gpt-image-2.5-sunburst", group: "default", rule: true, outbound: 3, actual: 2, preConsume: 15000, reserved: 15000, quota: 5000, unit: billingexpr.BillingUnitToken},
		{name: "retry matches fixed rule at same group ratio", model: "gpt-image-2.5-sunburst", group: "default", finalGroup: "vip", rule: true, outbound: 3, actual: 2, preConsume: 15000, reserved: 300000, quota: 200000, unit: billingexpr.BillingUnitRequest},
		{name: "retry returns to token pricing", model: "gpt-image-2.5-sunburst", group: "vip", finalGroup: "default", rule: true, outbound: 3, actual: 2, preConsume: 300000, reserved: 300000, quota: 5000, unit: billingexpr.BillingUnitToken},
		{name: "missing actual count keeps outbound quantity", model: "gpt-image-2.5-sunburst", group: "vip", rule: true, outbound: 4, preConsume: 300000, reserved: 400000, quota: 400000, unit: billingexpr.BillingUnitRequest},
		{name: "policy tracks quantity without expression variable", model: "gpt-image-2.5-flare", group: "vip", rule: true, outbound: 4, actual: 2, preConsume: 300000, reserved: 400000, quota: 200000, unit: billingexpr.BillingUnitRequest},
		{name: "retry tracks quantity without expression variable", model: "gpt-image-2.5-flare", group: "default", finalGroup: "vip", rule: true, outbound: 4, actual: 2, preConsume: 5000, reserved: 400000, quota: 200000, unit: billingexpr.BillingUnitRequest},
		{name: "other models keep per-request fixed rules", model: "gpt-image-2", group: "vip", rule: true, outbound: 3, actual: 2, preConsume: 100000, reserved: 100000, quota: 100000, unit: billingexpr.BillingUnitRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expression, exists := billing_setting.GetBuiltinBillingExpr(tc.model)
			require.True(t, exists)
			if tc.rule {
				expression = `apply_request_rules(` + expression + `, "` + payload + `")`
			}
			encoded, err := common.Marshal(map[string]string{tc.model: expression})
			require.NoError(t, err)
			require.NoError(t, model.ValidateModelPricing(tc.model, model.PricingValues{"billing_setting.billing_mode": "tiered_expr", "billing_setting.billing_expr": expression}))
			require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{"billing_setting.billing_expr": string(encoded)}))
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
			info := &relaycommon.RelayInfo{
				OriginModelName: tc.model, UserGroup: "default", UsingGroup: tc.group, RelayFormat: types.RelayFormatOpenAI,
				Request: &dto.ImageRequest{Model: tc.model, N: common.GetPointer(uint(3))},
			}
			price, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
			require.NoError(t, err)
			assert.Equal(t, tc.preConsume, price.QuotaToPreConsume)
			reservation := &priceTestReservation{held: price.QuotaToPreConsume}
			info.Billing = reservation
			if tc.finalGroup != "" {
				info.UsingGroup = tc.finalGroup
				require.Nil(t, service.PrepareTieredBillingForSelectedGroup(ctx, info))
				assert.Equal(t, tc.unit, info.TieredBillingSnapshot.EstimatedBillingUnit)
			}
			require.Nil(t, service.PrepareImageBillingForRequest(ctx, info, tc.outbound))
			assert.Equal(t, tc.reserved, reservation.held)
			info.UpdateImageCount(int64(tc.actual))
			ok, quota, result := service.TryTieredSettle(info, billingexpr.TokenParams{P: 1000, Len: 1000})
			require.True(t, ok)
			require.NotNil(t, result)
			assert.Equal(t, tc.quota, quota)
			assert.Equal(t, tc.unit, result.BillingUnit)
			if info.BillingRequestInput.FixedPriceUnit == billingexpr.RequestPriceUnitImage {
				require.NotNil(t, info.BillingRequestInput.ImageCount)
				assert.Equal(t, 3, *info.BillingRequestInput.ImageCount)
			}
		})
	}
}

func TestFixedPricePreConsumeAndRealtimeRejection(t *testing.T) {
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() { require.NoError(t, config.GlobalConfig.LoadFromDB(saved)) })
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":    `{"fixed-test":"tiered_expr"}`,
		"billing_setting.billing_expr":    `{"fixed-test":"len <= 32000 ? tier(\"short\", fixed(0.01)) : tier(\"long\", p * 2)"}`,
		"group_ratio_setting.group_ratio": `{"default":1.5}`,
	}))
	for _, tc := range []struct {
		name      string
		format    types.RelayFormat
		prompt    int
		wantError bool
	}{
		{"HTTP charges once", types.RelayFormatOpenAI, 0, false},
		{"Realtime rejects even unselected fixed branch", types.RelayFormatOpenAIRealtime, 50000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{OriginModelName: "fixed-test", UserGroup: "default", UsingGroup: "default", RelayFormat: tc.format, BillingRequestInput: &billingexpr.RequestInput{}}
			price, err := ModelPriceHelper(ctx, info, tc.prompt, &types.TokenCountMeta{})
			if tc.wantError {
				require.ErrorContains(t, err, "Realtime")
				assert.Nil(t, info.TieredBillingSnapshot)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, 7500, price.QuotaToPreConsume)
			require.NotNil(t, info.TieredBillingSnapshot)
			assert.Equal(t, billingexpr.BillingUnitRequest, info.TieredBillingSnapshot.EstimatedBillingUnit)
			require.NotNil(t, info.TieredBillingSnapshot.EstimatedFixedPrice)
			assert.Equal(t, 0.01, *info.TieredBillingSnapshot.EstimatedFixedPrice)
		})
	}
}

func TestModelPriceHelperTieredInputPreConsumeMultiplier(t *testing.T) {
	gin.SetMode(gin.TestMode)

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":    `{"tiered-fallback-model":"tiered_expr"}`,
		"billing_setting.billing_expr":    `{"tiered-fallback-model":"len <= 1200 ? tier(\"base\", p * 3 + c * 15) : tier(\"long\", p * 30 + c * 150)"}`,
		"group_ratio_setting.group_ratio": `{"default":1,"free":0}`,
	}))

	cases := []struct {
		name       string
		group      string
		prompt     int
		maxTokens  int
		multiplier float64
		expected   int
	}{
		{"default uses only input", "default", 1000, 0, 1, 1500},
		{"explicit output limit does not increase reservation", "default", 1000, 100, 1, 1500},
		{"fraction below one", "default", 1000, 0, 0.5, 750},
		{"fraction above one preserves context tier", "default", 1000, 0, 2.5, 3750},
		{"small input has no token floor", "default", 100, 0, 1, 150},
		{"zero input", "default", 0, 100, 1, 0},
		{"free group", "free", 1000, 0, 2.5, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			req.Header.Set("Content-Type", "application/json")
			ctx.Request = req
			ctx.Set("group", tc.group)

			info := &relaycommon.RelayInfo{
				OriginModelName: "tiered-fallback-model",
				UserGroup:       tc.group,
				UsingGroup:      tc.group,
				RequestHeaders:  map[string]string{"Content-Type": "application/json"},
				BillingRequestInput: &billingexpr.RequestInput{
					Headers: map[string]string{"Content-Type": "application/json"},
					Body:    []byte(`{}`),
				},
			}

			operation_setting.GetQuotaSetting().PreConsumeMultiplier = tc.multiplier
			priceData, err := ModelPriceHelper(ctx, info, tc.prompt, &types.TokenCountMeta{MaxTokens: tc.maxTokens})
			require.NoError(t, err)
			assert.Equal(t, tc.expected, priceData.QuotaToPreConsume)
			require.NotNil(t, info.TieredBillingSnapshot)
			actual, err := billingexpr.ComputeTieredQuotaWithRequest(info.TieredBillingSnapshot, billingexpr.TokenParams{P: 1000, C: 100, Len: 1000}, *info.BillingRequestInput)
			require.NoError(t, err)
			wantActual := 2250
			if tc.group == "free" {
				wantActual = 0
			}
			assert.Equal(t, wantActual, actual.ActualQuotaAfterGroup, "reservation multiplier must not change settlement")
		})
	}
}

func TestModelPriceHelperTieredRejectsPreConsumeOverflow(t *testing.T) {
	gin.SetMode(gin.TestMode)

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":    `{"tiered-overflow-model":"tiered_expr"}`,
		"billing_setting.billing_expr":    `{"tiered-overflow-model":"tier(\"overflow\", p * 100000000000000000)"}`,
		"group_ratio_setting.group_ratio": `{"default":1}`,
	}))

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Set("group", "default")
	info := &relaycommon.RelayInfo{
		OriginModelName: "tiered-overflow-model",
		UserGroup:       "default",
		UsingGroup:      "default",
		BillingRequestInput: &billingexpr.RequestInput{
			Body: []byte(`{}`),
		},
	}

	_, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})

	var clamp *common.QuotaClamp
	require.ErrorAs(t, err, &clamp)
	require.Equal(t, "QuotaRound", clamp.Op)
	require.Equal(t, common.QuotaClampOverflow, clamp.Kind)
}

func TestModelPriceHelperRequestBillingRatiosOnlyApplyToFixedPrice(t *testing.T) {
	gin.SetMode(gin.TestMode)
	savedModelPrices := ratio_setting.ModelPrice2JSONString()
	savedModelRatios := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(savedModelPrices))
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(savedModelRatios))
	})

	modelPrices, err := common.Marshal(map[string]float64{
		"fixed-image-price":      0.04,
		"fractional-image-price": 0.0000012,
		"overflow-image-price":   float64(common.MaxQuota) / common.QuotaPerUnit / 2,
	})
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(string(modelPrices)))
	modelRatios, err := common.Marshal(map[string]float64{"ratio-image-price": 15})
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(modelRatios)))

	tests := []struct {
		name           string
		model          string
		wantQuota      int
		wantUsePrice   bool
		wantImageCount bool
	}{
		{
			name:           "fixed price applies image count",
			model:          "fixed-image-price",
			wantQuota:      180000,
			wantUsePrice:   true,
			wantImageCount: true,
		},
		{
			name:         "ratio price ignores request billing ratios",
			model:        "ratio-image-price",
			wantQuota:    15000,
			wantUsePrice: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Set("group", "default")
			info := &relaycommon.RelayInfo{
				OriginModelName: tt.model,
				UserGroup:       "default",
				UsingGroup:      "default",
			}
			meta := &types.TokenCountMeta{
				ImagePriceRatio: 3,
				BillingRatios:   map[string]float64{"n": 3},
			}

			priceData, err := ModelPriceHelper(ctx, info, 1000, meta)

			require.NoError(t, err)
			require.Equal(t, tt.wantQuota, priceData.QuotaToPreConsume)
			require.Equal(t, tt.wantUsePrice, priceData.UsePrice)
			require.Equal(t, tt.wantImageCount, priceData.HasOtherRatio("n"))
			require.Equal(t, priceData.OtherRatios(), info.PriceData.OtherRatios())
		})
	}

	newInfo := func(model string) (*gin.Context, *relaycommon.RelayInfo) {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Set("group", "default")
		return ctx, &relaycommon.RelayInfo{
			OriginModelName: model,
			UserGroup:       "default",
			UsingGroup:      "default",
		}
	}
	meta := &types.TokenCountMeta{BillingRatios: map[string]float64{"n": 3}}

	ctx, info := newInfo("fractional-image-price")
	priceData, err := ModelPriceHelper(ctx, info, 0, meta)
	require.NoError(t, err)
	// 0.0000012 * 500000 * 3 = 1.8, then truncate once to 1.
	require.Equal(t, 1, priceData.QuotaToPreConsume)

	ctx, info = newInfo("overflow-image-price")
	_, err = ModelPriceHelper(ctx, info, 0, meta)
	var clamp *common.QuotaClamp
	require.ErrorAs(t, err, &clamp)
	require.Equal(t, "QuotaFromFloat", clamp.Op)
	require.Equal(t, common.QuotaClampOverflow, clamp.Kind)
	require.Nil(t, info.Billing)
}

// Pricing identity is resolved once in ModelPriceHelper via the candidate
// ladder: raw name (only when it has no @ modifiers) → canonical
// base@effort:E@thinking:S → base@thinking:S → base. Each level is looked up
// after FormatMatchingModelName wildcard normalization. A hit on the raw
// gemini-2.5-flash-thinking-* wildcard must keep the client origin as the
// consume-log name.
func TestModelPriceHelperUsesSuffixedOriginLikeMain(t *testing.T) {
	gin.SetMode(gin.TestMode)

	savedRatios := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(savedRatios))
	})
	ratios := ratio_setting.GetModelRatioCopy()
	ratios["gemini-2.5-flash"] = 0.15
	ratios["gemini-2.5-flash-thinking-*"] = 0.075
	ratioJSON, err := common.Marshal(ratios)
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(ratioJSON)))

	oldSelfUse := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = true
	t.Cleanup(func() { operation_setting.SelfUseModeEnabled = oldSelfUse })

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set("group", "default")

	suffixed := &relaycommon.RelayInfo{
		OriginModelName: "gemini-2.5-flash-thinking-8192",
		UserGroup:       "default",
		UsingGroup:      "default",
	}
	suffixedPrice, err := ModelPriceHelper(ctx, suffixed, 1000, &types.TokenCountMeta{})
	require.NoError(t, err)
	assert.Empty(t, suffixed.BillingModelName)
	assert.Equal(t, "gemini-2.5-flash-thinking-8192", suffixed.GetBillingModelName())
	assert.Equal(t, 0.075, suffixedPrice.ModelRatio)

	geminiSettings := model_setting.GetGeminiSettings()
	oldThinking := geminiSettings.ThinkingAdapterEnabled
	geminiSettings.ThinkingAdapterEnabled = true
	t.Cleanup(func() { geminiSettings.ThinkingAdapterEnabled = oldThinking })

	adapterOn := &relaycommon.RelayInfo{
		OriginModelName: "gemini-2.5-flash-thinking-8192",
		UserGroup:       "default",
		UsingGroup:      "default",
	}
	adapterOnPrice, err := ModelPriceHelper(ctx, adapterOn, 1000, &types.TokenCountMeta{})
	require.NoError(t, err)
	assert.Empty(t, adapterOn.BillingModelName)
	assert.Equal(t, "gemini-2.5-flash-thinking-8192", adapterOn.GetBillingModelName())
	assert.Equal(t, 0.075, adapterOnPrice.ModelRatio)

	base := &relaycommon.RelayInfo{
		OriginModelName: "gemini-2.5-flash",
		UserGroup:       "default",
		UsingGroup:      "default",
	}
	basePrice, err := ModelPriceHelper(ctx, base, 1000, &types.TokenCountMeta{})
	require.NoError(t, err)
	assert.Empty(t, base.BillingModelName)
	assert.Equal(t, "gemini-2.5-flash", base.GetBillingModelName())
	assert.Equal(t, 0.15, basePrice.ModelRatio)
}

func TestModelPriceHelperHonorsCustomClaudeThinkingAlias(t *testing.T) {
	gin.SetMode(gin.TestMode)

	savedRatios := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(savedRatios))
	})
	ratios := ratio_setting.GetModelRatioCopy()
	ratios["claude-3-7-sonnet"] = 1.5
	ratios["claude-3-7-sonnet-thinking"] = 3.0
	ratioJSON, err := common.Marshal(ratios)
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(ratioJSON)))

	oldSelfUse := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = false
	t.Cleanup(func() { operation_setting.SelfUseModeEnabled = oldSelfUse })

	claudeSettings := model_setting.GetClaudeSettings()
	oldThinking := claudeSettings.ThinkingAdapterEnabled
	claudeSettings.ThinkingAdapterEnabled = true
	t.Cleanup(func() { claudeSettings.ThinkingAdapterEnabled = oldThinking })

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set("group", "default")
	info := &relaycommon.RelayInfo{
		OriginModelName: "claude-3-7-sonnet-thinking",
		UserGroup:       "default",
		UsingGroup:      "default",
	}
	priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
	require.NoError(t, err)
	assert.Empty(t, info.BillingModelName)
	assert.Equal(t, "claude-3-7-sonnet-thinking", info.GetBillingModelName())
	assert.Equal(t, 3.0, priceData.ModelRatio)
}

func TestModelPriceHelperCanonicalBillingLadder(t *testing.T) {
	gin.SetMode(gin.TestMode)

	savedRatios := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(savedRatios))
	})
	oldSelfUse := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = false
	t.Cleanup(func() { operation_setting.SelfUseModeEnabled = oldSelfUse })

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set("group", "default")

	t.Run("level2 full form", func(t *testing.T) {
		ratios := ratio_setting.GetModelRatioCopy()
		delete(ratios, "qwen3-max")
		ratios["qwen3-max@effort:high@thinking:on"] = 4.0
		ratios["qwen3-max@thinking:on"] = 3.0
		ratioJSON, err := common.Marshal(ratios)
		require.NoError(t, err)
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(ratioJSON)))

		info := &relaycommon.RelayInfo{
			OriginModelName: "qwen3-max@thinking:on@effort:high@temperature:0.2",
			UserGroup:       "default",
			UsingGroup:      "default",
		}
		priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.Equal(t, "qwen3-max@effort:high@thinking:on", info.BillingModelName)
		assert.Equal(t, 4.0, priceData.ModelRatio)
	})

	t.Run("level3 thinking form shuffled budget", func(t *testing.T) {
		ratios := ratio_setting.GetModelRatioCopy()
		delete(ratios, "qwen3-max")
		delete(ratios, "qwen3-max@effort:high@thinking:on")
		ratios["qwen3-max@thinking:on"] = 3.0
		ratioJSON, err := common.Marshal(ratios)
		require.NoError(t, err)
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(ratioJSON)))

		info := &relaycommon.RelayInfo{
			OriginModelName: "qwen3-max@temperature:0.3@thinking:8192",
			UserGroup:       "default",
			UsingGroup:      "default",
		}
		priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.Equal(t, "qwen3-max@thinking:on", info.BillingModelName)
		assert.Equal(t, 3.0, priceData.ModelRatio)
	})

	t.Run("level4 base fallback", func(t *testing.T) {
		ratios := ratio_setting.GetModelRatioCopy()
		delete(ratios, "qwen3-max@thinking:on")
		delete(ratios, "qwen3-max@effort:high@thinking:on")
		ratios["qwen3-max"] = 1.25
		ratioJSON, err := common.Marshal(ratios)
		require.NoError(t, err)
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(ratioJSON)))

		info := &relaycommon.RelayInfo{
			OriginModelName: "qwen3-max@thinking:off",
			UserGroup:       "default",
			UsingGroup:      "default",
		}
		priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.Equal(t, "qwen3-max", info.BillingModelName)
		assert.Equal(t, 1.25, priceData.ModelRatio)
	})

	t.Run("thinking minus one bills as on", func(t *testing.T) {
		ratios := ratio_setting.GetModelRatioCopy()
		ratios["qwen3-max@thinking:on"] = 3.0
		ratioJSON, err := common.Marshal(ratios)
		require.NoError(t, err)
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(ratioJSON)))

		info := &relaycommon.RelayInfo{
			OriginModelName: "qwen3-max@thinking:-1",
			UserGroup:       "default",
			UsingGroup:      "default",
		}
		priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.Equal(t, "qwen3-max@thinking:on", info.BillingModelName)
		assert.Equal(t, 3.0, priceData.ModelRatio)
	})
}

func TestModelPriceHelperMigratesLegacyGeminiWildcardToCanonical(t *testing.T) {
	gin.SetMode(gin.TestMode)

	savedRatios := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(savedRatios))
	})
	ratios := ratio_setting.GetModelRatioCopy()
	delete(ratios, "gemini-2.5-flash-thinking-*")
	ratios["gemini-2.5-flash"] = 0.15
	ratios["gemini-2.5-flash@thinking:on"] = 0.09
	ratioJSON, err := common.Marshal(ratios)
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(ratioJSON)))

	oldSelfUse := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = false
	t.Cleanup(func() { operation_setting.SelfUseModeEnabled = oldSelfUse })

	geminiSettings := model_setting.GetGeminiSettings()
	oldThinking := geminiSettings.ThinkingAdapterEnabled
	geminiSettings.ThinkingAdapterEnabled = true
	t.Cleanup(func() { geminiSettings.ThinkingAdapterEnabled = oldThinking })

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set("group", "default")
	info := &relaycommon.RelayInfo{
		OriginModelName: "gemini-2.5-flash-thinking-8192",
		UserGroup:       "default",
		UsingGroup:      "default",
	}
	priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
	require.NoError(t, err)
	assert.Equal(t, "gemini-2.5-flash@thinking:on", info.BillingModelName)
	assert.Equal(t, 0.09, priceData.ModelRatio)
}

func TestModelPriceHelperModifierNameFallsBackToBase(t *testing.T) {
	gin.SetMode(gin.TestMode)

	savedRatios := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(savedRatios))
	})
	ratios := ratio_setting.GetModelRatioCopy()
	ratios["qwen3.8-max"] = 2.0
	ratioJSON, err := common.Marshal(ratios)
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(ratioJSON)))

	oldSelfUse := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = false
	t.Cleanup(func() { operation_setting.SelfUseModeEnabled = oldSelfUse })

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set("group", "default")
	info := &relaycommon.RelayInfo{
		OriginModelName: "qwen3.8-max@thinking:on@temperature:0.2",
		UserGroup:       "default",
		UsingGroup:      "default",
	}
	priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
	require.NoError(t, err)
	assert.Equal(t, "qwen3.8-max", info.BillingModelName)
	assert.Equal(t, 2.0, priceData.ModelRatio)
}

func TestModelPriceHelperExemptAtNameBillsVerbatim(t *testing.T) {
	gin.SetMode(gin.TestMode)

	settings := model_setting.GetGlobalSettings()
	originalBlacklist := append([]string(nil), settings.ThinkingModelBlacklist...)
	t.Cleanup(func() { settings.ThinkingModelBlacklist = originalBlacklist })
	settings.ThinkingModelBlacklist = append(originalBlacklist, "re:.*@sha256:.*")

	savedRatios := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(savedRatios))
	})
	ratios := ratio_setting.GetModelRatioCopy()
	ratios["opaque"] = 1.0
	ratios["opaque@sha256:deadbeef"] = 7.0
	ratioJSON, err := common.Marshal(ratios)
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(ratioJSON)))

	oldSelfUse := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = false
	t.Cleanup(func() { operation_setting.SelfUseModeEnabled = oldSelfUse })

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set("group", "default")
	info := &relaycommon.RelayInfo{
		OriginModelName: "opaque@sha256:deadbeef",
		UserGroup:       "default",
		UsingGroup:      "default",
	}
	priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
	require.NoError(t, err)
	assert.Empty(t, info.BillingModelName)
	assert.Equal(t, "opaque@sha256:deadbeef", info.GetBillingModelName())
	assert.Equal(t, 7.0, priceData.ModelRatio)
}

func TestModelPriceHelperPreservesGpt51CodexMaxIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)

	savedRatios := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(savedRatios))
	})
	ratios := ratio_setting.GetModelRatioCopy()
	ratios["gpt-5.1-codex-max"] = 1.75
	ratios["gpt-5.1-codex"] = 9.9
	ratioJSON, err := common.Marshal(ratios)
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(ratioJSON)))

	oldSelfUse := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = false
	t.Cleanup(func() { operation_setting.SelfUseModeEnabled = oldSelfUse })

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set("group", "default")
	info := &relaycommon.RelayInfo{
		OriginModelName: "gpt-5.1-codex-max",
		UserGroup:       "default",
		UsingGroup:      "default",
	}
	priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
	require.NoError(t, err)
	assert.Empty(t, info.BillingModelName)
	assert.Equal(t, "gpt-5.1-codex-max", info.GetBillingModelName())
	assert.Equal(t, 1.75, priceData.ModelRatio)
}

// DeepSeek thinking tails and @ modifiers bill at the base model's built-in
// expression; a name on the thinking-suffix blacklist stays opaque and needs
// its own price.
func TestModelPriceHelperDeepSeekThinkingTailsBillAtBase(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() { require.NoError(t, config.GlobalConfig.LoadFromDB(saved)) })
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode": `{}`,
		"billing_setting.billing_expr": `{}`,
	}))
	oldSelfUse := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = false
	t.Cleanup(func() { operation_setting.SelfUseModeEnabled = oldSelfUse })
	settings := model_setting.GetGlobalSettings()
	originalBlacklist := append([]string(nil), settings.ThinkingModelBlacklist...)
	t.Cleanup(func() { settings.ThinkingModelBlacklist = originalBlacklist })
	settings.ThinkingModelBlacklist = append(originalBlacklist, "deepseek-v4-pro-max")

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Set("group", "default")
	for origin, base := range map[string]string{
		"deepseek-flash-none":           "deepseek-flash",
		"deepseek-flash-low":            "deepseek-flash",
		"deepseek-flash-max":            "deepseek-flash",
		"deepseek-v4-pro-low":           "deepseek-v4-pro",
		"deepseek-flash@effort:max":     "deepseek-flash",
		"deepseek-flash-max@effort:low": "deepseek-flash",
		"deepseek-v4-pro@thinking:off":  "deepseek-v4-pro",
	} {
		info := &relaycommon.RelayInfo{
			OriginModelName: origin, UserGroup: "default", UsingGroup: "default",
			BillingRequestInput: &billingexpr.RequestInput{Body: []byte(`{}`)},
		}
		_, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
		require.NoError(t, err, origin)
		assert.Equal(t, base, info.BillingModelName, origin)
		expression, _ := billing_setting.GetBuiltinBillingExpr(base)
		require.NotNil(t, info.TieredBillingSnapshot, origin)
		assert.Equal(t, expression, info.TieredBillingSnapshot.ExprString, origin)
	}

	info := &relaycommon.RelayInfo{OriginModelName: "deepseek-v4-pro-max", UserGroup: "default", UsingGroup: "default"}
	_, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
	require.Error(t, err)
	assert.Equal(t, "deepseek-v4-pro-max", info.GetBillingModelName())
}

func TestModelPriceHelperNativeGeminiNoThinkingDoesNotAliasBillingModel(t *testing.T) {
	gin.SetMode(gin.TestMode)

	savedRatios := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(savedRatios))
	})
	ratios := ratio_setting.GetModelRatioCopy()
	ratios["gemini-3-pro"] = 1.25
	ratioJSON, err := common.Marshal(ratios)
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(ratioJSON)))

	oldSelfUse := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = true
	t.Cleanup(func() { operation_setting.SelfUseModeEnabled = oldSelfUse })

	geminiSettings := model_setting.GetGeminiSettings()
	oldThinking := geminiSettings.ThinkingAdapterEnabled
	geminiSettings.ThinkingAdapterEnabled = true
	t.Cleanup(func() { geminiSettings.ThinkingAdapterEnabled = oldThinking })

	budget := 0
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set("group", "default")
	info := &relaycommon.RelayInfo{
		OriginModelName: "gemini-3-pro",
		UserGroup:       "default",
		UsingGroup:      "default",
		Request: &dto.GeminiChatRequest{
			GenerationConfig: dto.GeminiChatGenerationConfig{
				ThinkingConfig: &dto.GeminiThinkingConfig{
					ThinkingBudget: &budget,
				},
			},
		},
	}

	priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
	require.NoError(t, err)
	assert.Empty(t, info.BillingModelName)
	assert.Equal(t, "gemini-3-pro", info.GetBillingModelName())
	assert.Equal(t, 1.25, priceData.ModelRatio)
	assert.NotEqual(t, 37.5, priceData.ModelRatio)
}

func TestInputPreConsumeMultiplierLegacyAndRequestPrices(t *testing.T) {
	previous := config.GlobalConfig.ExportAllConfigs()
	previousRatios, previousPrices := ratio_setting.ModelRatio2JSONString(), ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(previous))
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(previousRatios))
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(previousPrices))
	})
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"legacy-input-policy":1.5}`))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"request-input-policy":0.01}`))
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":    `{"fixed-input-policy":"tiered_expr","image-input-policy":"tiered_expr"}`,
		"billing_setting.billing_expr":    `{"fixed-input-policy":"tier(\"request\", fixed(0.01))","image-input-policy":"tier(\"image\", p * 3) * image_count"}`,
		"group_ratio_setting.group_ratio": `{"default":1}`,
	}))
	for _, tc := range []struct {
		model        string
		multiplier   float64
		prompt, want int
	}{
		{"legacy-input-policy", 0.5, 100, 75},
		{"legacy-input-policy", 2.5, 100, 375},
		{"legacy-input-policy", 1, 0, 0},
		{"request-input-policy", 2.5, 100, 5000},
		{"fixed-input-policy", 2.5, 100, 5000},
		{"image-input-policy", 2.5, 100, 375},
	} {
		t.Run(tc.model+"/"+fmt.Sprint(tc.multiplier, "/", tc.prompt), func(t *testing.T) {
			operation_setting.GetQuotaSetting().PreConsumeMultiplier = tc.multiplier
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{OriginModelName: tc.model, UserGroup: "default", UsingGroup: "default", BillingRequestInput: &billingexpr.RequestInput{}}
			price, err := ModelPriceHelper(ctx, info, tc.prompt, &types.TokenCountMeta{MaxTokens: 10000})
			require.NoError(t, err)
			assert.Equal(t, tc.want, price.QuotaToPreConsume)
			if tc.model == "image-input-policy" {
				reservation := &priceTestReservation{held: price.QuotaToPreConsume}
				info.Billing = reservation
				operation_setting.GetQuotaSetting().PreConsumeMultiplier = 10
				require.Nil(t, service.PrepareImageBillingForRequest(ctx, info, 2))
				assert.Equal(t, 750, reservation.held, "retry must reuse the original fractional multiplier")
			}
		})
	}
}

// priceTestReservation observes the reservation requested before image submission.
type priceTestReservation struct{ held int }

func (s *priceTestReservation) Settle(int) error         { return nil }
func (s *priceTestReservation) Refund(*gin.Context)      {}
func (s *priceTestReservation) NeedsRefund() bool        { return false }
func (s *priceTestReservation) GetPreConsumedQuota() int { return s.held }
func (s *priceTestReservation) Reserve(quota int) error  { s.held = max(s.held, quota); return nil }

func TestModelPriceHelperOverlaysImageSpecPrice(t *testing.T) {
	gin.SetMode(gin.TestMode)

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.image_spec_price": `{"grok-imagine-image-2.0":{"2k/medium":0.07}}`,
	}))

	savedPrices := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(savedPrices))
	})
	prices := ratio_setting.GetModelPriceCopy()
	prices["grok-imagine-image-2.0"] = 0.02
	priceJSON, err := common.Marshal(prices)
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(string(priceJSON)))

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set("group", "default")
	info := &relaycommon.RelayInfo{
		OriginModelName: "grok-imagine-image-2.0",
		UserGroup:       "default",
		UsingGroup:      "default",
		Request: &dto.ImageRequest{
			Quality: "medium",
			Extra: map[string]json.RawMessage{
				"resolution": json.RawMessage(`"2k"`),
			},
		},
	}

	priceData, err := ModelPriceHelper(ctx, info, 0, &types.TokenCountMeta{})
	require.NoError(t, err)
	assert.True(t, priceData.UsePrice)
	assert.Equal(t, 0.07, priceData.ModelPrice)
	assert.Equal(t, 35000, priceData.QuotaToPreConsume)
}

func TestModelPriceHelperOverlaysOpenAIImageSize(t *testing.T) {
	gin.SetMode(gin.TestMode)

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.image_spec_price": `{"grok-imagine-image-2.0":{"1k/low":0.02}}`,
	}))

	savedPrices := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(savedPrices))
	})
	prices := ratio_setting.GetModelPriceCopy()
	prices["grok-imagine-image-2.0"] = 0.08
	priceJSON, err := common.Marshal(prices)
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(string(priceJSON)))

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set("group", "default")
	info := &relaycommon.RelayInfo{
		OriginModelName: "grok-imagine-image-2.0",
		UserGroup:       "default",
		UsingGroup:      "default",
		Request: &dto.ImageRequest{
			Size:    "1024x1024",
			Quality: "standard",
		},
	}

	priceData, err := ModelPriceHelper(ctx, info, 0, &types.TokenCountMeta{})
	require.NoError(t, err)
	assert.True(t, priceData.UsePrice)
	assert.Equal(t, 0.02, priceData.ModelPrice)
	assert.Equal(t, 10000, priceData.QuotaToPreConsume)
}

func TestModelPriceHelperApplyRequestRulesReadsRealJSONBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previous := config.GlobalConfig.ExportAllConfigs()
	previousQuotaPerUnit := common.QuotaPerUnit
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(previous))
		common.QuotaPerUnit = previousQuotaPerUnit
	})
	common.QuotaPerUnit = 500000

	payload := base64.StdEncoding.EncodeToString([]byte(`{
		"version": 1,
		"groups": [
			{"conditions": [{"source": "param", "path": "generationConfig.imageConfig.imageSize", "mode": "eq", "value": "512px"}], "action_type": "fixed", "fixed_price": "0.045", "fixed_price_unit": "image"},
			{"conditions": [{"source": "param", "path": "generationConfig.imageConfig.imageSize", "mode": "eq", "value": "1K"}], "action_type": "fixed", "fixed_price": "0.067", "fixed_price_unit": "image"},
			{"conditions": [{"source": "param", "path": "generationConfig.imageConfig.imageSize", "mode": "eq", "value": "2K"}], "action_type": "fixed", "fixed_price": "0.101", "fixed_price_unit": "image"},
			{"conditions": [{"source": "param", "path": "generationConfig.imageConfig.imageSize", "mode": "eq", "value": "4K"}], "action_type": "fixed", "fixed_price": "0.151", "fixed_price_unit": "image"},
			{"conditions": [{"source": "param", "path": "generationConfig.imageConfig.imageSize", "mode": "eq", "value": "8K"}], "action_type": "fixed", "fixed_price": "0.226", "fixed_price_unit": "image"}
		]
	}`))
	expr := `apply_request_rules(tier("base", p * 1.5 + c * 7.5 + img * 1.5 + img_o * 30), "` + payload + `")`

	chatPayload := base64.StdEncoding.EncodeToString([]byte(`{
		"version": 1,
		"groups": [
			{"conditions": [{"source": "param", "path": "service_tier", "mode": "eq", "value": "fast"}, {"source": "header", "path": "x-plan", "mode": "eq", "value": "pro"}, {"source": "token_group", "mode": "eq", "value": "vip"}], "action_type": "fixed", "fixed_price": "0.25", "fixed_price_unit": "request"}
		]
	}`))
	chatExpr := `apply_request_rules(tier("base", p * 2 + c * 8), "` + chatPayload + `")`

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":         `{"gemini-res-test":"tiered_expr","chat-rule-test":"tiered_expr"}`,
		"billing_setting.billing_expr":         fmt.Sprintf(`{"gemini-res-test":%q,"chat-rule-test":%q}`, expr, chatExpr),
		"group_ratio_setting.group_ratio":      `{"default":1,"vip":1}`,
		"quota_setting.pre_consume_multiplier": "1",
	}))
	billingexpr.InvalidateCache()
	require.NoError(t, billing_setting.SmokeTestExpr(expr))
	require.NoError(t, billing_setting.SmokeTestExpr(chatExpr))

	for _, tc := range []struct {
		name           string
		model          string
		path           string
		relayMode      int
		group          string
		headers        map[string]string
		body           string
		actualImages   int64
		wantPreConsume int
		wantSettle     int
		wantTier       string
		wantUnit       billingexpr.BillingUnit
		wantImageCount *int
	}{
		{
			name:           "gemini 512px single image",
			model:          "gemini-res-test",
			path:           "/v1beta/models/gemini-res-test:generateContent",
			relayMode:      relaymode.RelayModeGemini,
			group:          "default",
			body:           `{"contents":[{"parts":[{"text":"cat"}]}],"generationConfig":{"imageConfig":{"imageSize":"512px"}}}`,
			actualImages:   1,
			wantPreConsume: 22500,
			wantSettle:     22500,
			wantTier:       "request_fixed_1",
			wantUnit:       billingexpr.BillingUnitRequest,
			wantImageCount: common.GetPointer(1),
		},
		{
			name:           "gemini 1K two rendered images",
			model:          "gemini-res-test",
			path:           "/v1beta/models/gemini-res-test:generateContent",
			relayMode:      relaymode.RelayModeGemini,
			group:          "default",
			body:           `{"contents":[{"parts":[{"text":"cat"}]}],"generationConfig":{"imageConfig":{"imageSize":"1K"}}}`,
			actualImages:   2,
			wantPreConsume: 33500,
			wantSettle:     67000,
			wantTier:       "request_fixed_2",
			wantUnit:       billingexpr.BillingUnitRequest,
			wantImageCount: common.GetPointer(2),
		},
		{
			name:           "gemini 2K",
			model:          "gemini-res-test",
			path:           "/v1beta/models/gemini-res-test:generateContent",
			relayMode:      relaymode.RelayModeGemini,
			group:          "default",
			body:           `{"contents":[{"parts":[{"text":"cat"}]}],"generationConfig":{"imageConfig":{"imageSize":"2K"}}}`,
			actualImages:   1,
			wantPreConsume: 50500,
			wantSettle:     50500,
			wantTier:       "request_fixed_3",
			wantUnit:       billingexpr.BillingUnitRequest,
			wantImageCount: common.GetPointer(1),
		},
		{
			name:           "gemini 4K",
			model:          "gemini-res-test",
			path:           "/v1beta/models/gemini-res-test:generateContent",
			relayMode:      relaymode.RelayModeGemini,
			group:          "default",
			body:           `{"contents":[{"parts":[{"text":"cat"}]}],"generationConfig":{"imageConfig":{"imageSize":"4K"}}}`,
			actualImages:   1,
			wantPreConsume: 75500,
			wantSettle:     75500,
			wantTier:       "request_fixed_4",
			wantUnit:       billingexpr.BillingUnitRequest,
			wantImageCount: common.GetPointer(1),
		},
		{
			name:           "gemini 8K two rendered images",
			model:          "gemini-res-test",
			path:           "/v1beta/models/gemini-res-test:generateContent",
			relayMode:      relaymode.RelayModeGemini,
			group:          "default",
			body:           `{"contents":[{"parts":[{"text":"cat"}]}],"generationConfig":{"imageConfig":{"imageSize":"8K"}}}`,
			actualImages:   2,
			wantPreConsume: 113000,
			wantSettle:     226000,
			wantTier:       "request_fixed_5",
			wantUnit:       billingexpr.BillingUnitRequest,
			wantImageCount: common.GetPointer(2),
		},
		{
			name:           "gemini missing imageSize falls back to token base",
			model:          "gemini-res-test",
			path:           "/v1beta/models/gemini-res-test:generateContent",
			relayMode:      relaymode.RelayModeGemini,
			group:          "default",
			body:           `{"contents":[{"parts":[{"text":"cat"}]}]}`,
			wantPreConsume: 750,
			wantSettle:     750,
			wantTier:       "base",
			wantUnit:       billingexpr.BillingUnitToken,
			wantImageCount: common.GetPointer(1),
		},
		{
			name:           "chat completions matches param header and token_group",
			model:          "chat-rule-test",
			path:           "/v1/chat/completions",
			relayMode:      relaymode.RelayModeChatCompletions,
			group:          "vip",
			headers:        map[string]string{"X-Plan": "pro"},
			body:           `{"model":"chat-rule-test","service_tier":"fast","messages":[{"role":"user","content":"hi"}]}`,
			actualImages:   3,
			wantPreConsume: 125000,
			wantSettle:     125000,
			wantTier:       "request_fixed_1",
			wantUnit:       billingexpr.BillingUnitRequest,
			wantImageCount: nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			for key, val := range tc.headers {
				req.Header.Set(key, val)
			}
			ctx.Request = req
			ctx.Set("group", tc.group)
			t.Cleanup(func() { common.CleanupBodyStorage(ctx) })

			info := &relaycommon.RelayInfo{
				OriginModelName: tc.model,
				UserGroup:       tc.group,
				UsingGroup:      tc.group,
				RelayMode:       tc.relayMode,
				RequestHeaders:  tc.headers,
			}

			priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
			require.NoError(t, err)
			assert.Equal(t, tc.wantPreConsume, priceData.QuotaToPreConsume)
			require.NotNil(t, info.BillingRequestInput)
			assert.JSONEq(t, tc.body, string(info.BillingRequestInput.Body))
			require.NotNil(t, info.TieredBillingSnapshot)
			assert.Equal(t, tc.wantTier, info.TieredBillingSnapshot.EstimatedTier)
			assert.Equal(t, tc.wantUnit, info.TieredBillingSnapshot.EstimatedBillingUnit)

			if tc.actualImages > 0 {
				info.UpdateImageCount(tc.actualImages)
			}
			ok, quota, res := service.TryTieredSettle(info, billingexpr.TokenParams{P: 1000, Len: 1000})
			require.True(t, ok)
			require.NotNil(t, res)
			assert.Equal(t, tc.wantSettle, quota)
			assert.Equal(t, tc.wantTier, res.MatchedTier)
			assert.Equal(t, tc.wantUnit, res.BillingUnit)
			assert.Equal(t, tc.wantImageCount, res.ImageCount)
		})
	}

	t.Run("openai image resolution 8K works for json generations and multipart edits in per-image and per-request modes", func(t *testing.T) {
		perImagePayload := base64.StdEncoding.EncodeToString([]byte(`{
			"version": 1,
			"groups": [
				{"conditions": [{"source": "param", "path": "resolution", "mode": "eq", "value": "8K"}], "action_type": "fixed", "fixed_price": "0.20", "fixed_price_unit": "image"}
			]
		}`))
		perRequestPayload := base64.StdEncoding.EncodeToString([]byte(`{
			"version": 1,
			"groups": [
				{"conditions": [{"source": "param", "path": "resolution", "mode": "eq", "value": "8K"}, {"source": "param", "path": "quality", "mode": "eq", "value": "high"}], "action_type": "fixed", "fixed_price": "0.35", "fixed_price_unit": "request"}
			]
		}`))
		perImageExpr := `apply_request_rules(tier("image", fixed(0.04)) * image_count, "` + perImagePayload + `")`
		perRequestExpr := `apply_request_rules(tier("base", p * 2 + c * 8), "` + perRequestPayload + `")`

		require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
			"billing_setting.billing_mode":         `{"oai-img-per-image":"tiered_expr","oai-img-per-request":"tiered_expr"}`,
			"billing_setting.billing_expr":         fmt.Sprintf(`{"oai-img-per-image":%q,"oai-img-per-request":%q}`, perImageExpr, perRequestExpr),
			"group_ratio_setting.group_ratio":      `{"default":1}`,
			"quota_setting.pre_consume_multiplier": "1",
		}))
		billingexpr.InvalidateCache()
		require.NoError(t, billing_setting.SmokeTestExpr(perImageExpr))
		require.NoError(t, billing_setting.SmokeTestExpr(perRequestExpr))

		buildMultipartCtx := func(t *testing.T, modelName string) (*gin.Context, *dto.ImageRequest) {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			require.NoError(t, writer.WriteField("model", modelName))
			require.NoError(t, writer.WriteField("prompt", "secret prompt"))
			require.NoError(t, writer.WriteField("n", "2"))
			require.NoError(t, writer.WriteField("size", "7680x4320"))
			require.NoError(t, writer.WriteField("quality", "high"))
			require.NoError(t, writer.WriteField("resolution", "8K"))
			part, err := writer.CreateFormFile("image", "input.png")
			require.NoError(t, err)
			_, err = part.Write([]byte("raw-image-bytes"))
			require.NoError(t, err)
			require.NoError(t, writer.Close())

			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/images/edits", &body)
			ctx.Request.Header.Set("Content-Type", writer.FormDataContentType())
			ctx.Set("group", "default")
			parsed, err := GetAndValidOpenAIImageRequest(ctx, relaymode.RelayModeImagesEdits)
			require.NoError(t, err)
			return ctx, parsed
		}

		// Multipart per-image
		ctx, req := buildMultipartCtx(t, "oai-img-per-image")
		info := &relaycommon.RelayInfo{OriginModelName: "oai-img-per-image", UserGroup: "default", UsingGroup: "default", RelayMode: relaymode.RelayModeImagesEdits, Request: req}
		priceData, err := ModelPriceHelper(ctx, info, 100, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.Equal(t, 200000, priceData.QuotaToPreConsume)
		assert.NotContains(t, string(info.BillingRequestInput.Body), "raw-image-bytes")
		assert.NotContains(t, string(info.BillingRequestInput.Body), "secret prompt")
		ok, settleQuota, res := service.TryTieredSettle(info, billingexpr.TokenParams{})
		require.True(t, ok)
		assert.Equal(t, 200000, settleQuota)
		assert.Equal(t, common.GetPointer(2), res.ImageCount)

		// Multipart pure per-request (no image_count in expression)
		ctx, req = buildMultipartCtx(t, "oai-img-per-request")
		info = &relaycommon.RelayInfo{OriginModelName: "oai-img-per-request", UserGroup: "default", UsingGroup: "default", RelayMode: relaymode.RelayModeImagesEdits, Request: req}
		priceData, err = ModelPriceHelper(ctx, info, 100, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.Equal(t, 175000, priceData.QuotaToPreConsume)
		assert.Nil(t, info.BillingRequestInput.ImageCount)
		assert.NotContains(t, string(info.BillingRequestInput.Body), "raw-image-bytes")
		assert.NotContains(t, string(info.BillingRequestInput.Body), "secret prompt")
		ok, settleQuota, res = service.TryTieredSettle(info, billingexpr.TokenParams{})
		require.True(t, ok)
		assert.Equal(t, 175000, settleQuota)
		assert.Equal(t, "request_fixed_1", res.MatchedTier)
		assert.Nil(t, res.ImageCount)

		// JSON generations per-image
		jsonBody := `{"model":"oai-img-per-image","prompt":"cat","n":2,"resolution":"8K","size":"8192x8192"}`
		ctx, _ = gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", bytes.NewBufferString(jsonBody))
		ctx.Request.Header.Set("Content-Type", "application/json")
		ctx.Set("group", "default")
		t.Cleanup(func() { common.CleanupBodyStorage(ctx) })
		req, err = GetAndValidOpenAIImageRequest(ctx, relaymode.RelayModeImagesGenerations)
		require.NoError(t, err)
		info = &relaycommon.RelayInfo{OriginModelName: "oai-img-per-image", UserGroup: "default", UsingGroup: "default", RelayMode: relaymode.RelayModeImagesGenerations, Request: req}
		priceData, err = ModelPriceHelper(ctx, info, 100, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.Equal(t, 200000, priceData.QuotaToPreConsume)
		ok, settleQuota, res = service.TryTieredSettle(info, billingexpr.TokenParams{})
		require.True(t, ok)
		assert.Equal(t, 200000, settleQuota)
		assert.Equal(t, common.GetPointer(2), res.ImageCount)
	})
}

func (s *priceTestReservation) ReserveBeforeSubmit(quota int) error { return s.Reserve(quota) }
