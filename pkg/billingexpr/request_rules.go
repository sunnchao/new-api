package billingexpr

import (
	"encoding/base64"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/expr-lang/expr/ast"
	"github.com/tidwall/gjson"
)

const (
	requestRuleSourceParam      = "param"
	requestRuleSourceHeader     = "header"
	requestRuleSourceTime       = "time"
	requestRuleSourceTokenGroup = "token_group"

	requestRuleModeEQ       = "eq"
	requestRuleModeContains = "contains"
	requestRuleModeGT       = "gt"
	requestRuleModeGTE      = "gte"
	requestRuleModeLT       = "lt"
	requestRuleModeLTE      = "lte"
	requestRuleModeExists   = "exists"
	requestRuleModeRange    = "range"

	requestRuleActionMultiplier = "multiplier"
	requestRuleActionFixed      = "fixed"
)

type requestRulePayload struct {
	Version int                `json:"version"`
	Groups  []requestRuleGroup `json:"groups"`
}

type requestRuleGroup struct {
	Conditions     []requestRuleCondition `json:"conditions"`
	ActionType     string                 `json:"action_type"`
	Multiplier     string                 `json:"multiplier,omitempty"`
	FixedPrice     string                 `json:"fixed_price,omitempty"`
	FixedPriceUnit string                 `json:"fixed_price_unit,omitempty"`
}

type requestRuleCondition struct {
	Source     string `json:"source"`
	Path       string `json:"path,omitempty"`
	Mode       string `json:"mode"`
	Value      string `json:"value,omitempty"`
	TimeFunc   string `json:"timeFunc,omitempty"`
	Timezone   string `json:"timezone,omitempty"`
	RangeStart string `json:"rangeStart,omitempty"`
	RangeEnd   string `json:"rangeEnd,omitempty"`
}

// ApplyRequestPricingRules applies serialized request rule groups to a base
// billing expression result. Fixed-price rules replace the base cost, and a
// plugin billing policy can make that price apply to each image. Multiplier
// rules continue to scale the chosen base cost.
func ApplyRequestPricingRules(baseCost float64, payload string, request RequestInput, params TokenParams, trace *TraceResult) (float64, error) {
	return applyRequestPricingRules(baseCost, payload, request, params, time.Now(), trace)
}

func applyRequestPricingRules(baseCost float64, payload string, request RequestInput, params TokenParams, now time.Time, trace *TraceResult) (float64, error) {
	if strings.TrimSpace(payload) == "" {
		return baseCost, nil
	}

	parsed, err := decodeRequestRulePayload(payload)
	if err != nil {
		return 0, err
	}
	if len(parsed.Groups) == 0 {
		return baseCost, nil
	}

	headers := normalizeHeaders(request.Headers)
	finalCost := baseCost
	multiplier := 1.0
	fixedIndex := -1

	for index, group := range parsed.Groups {
		if len(group.Conditions) == 0 {
			continue
		}
		matched, err := requestRuleGroupMatches(group, request, headers, params, now)
		if err != nil {
			return 0, err
		}
		if !matched {
			continue
		}

		actionType := strings.TrimSpace(group.ActionType)
		if actionType == "" {
			actionType = requestRuleActionMultiplier
		}

		switch actionType {
		case requestRuleActionFixed:
			if fixedIndex >= 0 {
				continue
			}
			price, err := strconv.ParseFloat(strings.TrimSpace(group.FixedPrice), 64)
			if err != nil {
				return 0, fmt.Errorf("invalid fixed price in request rule %d: %w", index+1, err)
			}
			if price < 0 || math.IsNaN(price) || math.IsInf(price, 0) {
				return 0, fmt.Errorf("invalid fixed price in request rule %d: must be finite and non-negative", index+1)
			}
			ruleUnit := strings.TrimSpace(group.FixedPriceUnit)
			if ruleUnit != "" && ruleUnit != RequestPriceUnitRequest && ruleUnit != RequestPriceUnitImage {
				return 0, fmt.Errorf("unsupported fixed price unit %q in request rule %d", ruleUnit, index+1)
			}
			effectiveUnit := ruleUnit
			if effectiveUnit == "" {
				effectiveUnit = request.FixedPriceUnit
			}
			priceCount := 1
			if effectiveUnit == RequestPriceUnitImage {
				priceCount, err = resolveRequestImageCount(request)
				if err != nil {
					return 0, fmt.Errorf("request rule %d: %w", index+1, err)
				}
				if trace != nil {
					trace.ImageCount = &priceCount
				}
			} else if trace != nil && ruleUnit == RequestPriceUnitRequest {
				trace.ImageCount = nil
			}
			finalCost = price * 1_000_000 * float64(priceCount)
			if math.IsNaN(finalCost) || math.IsInf(finalCost, 0) {
				return 0, fmt.Errorf("fixed price in request rule %d exceeds the supported range", index+1)
			}
			if trace != nil {
				trace.BillingUnit = BillingUnitRequest
				trace.FixedPrice = &price
			}
			fixedIndex = index
		case requestRuleActionMultiplier:
			value, err := strconv.ParseFloat(strings.TrimSpace(group.Multiplier), 64)
			if err != nil {
				return 0, fmt.Errorf("invalid multiplier in request rule %d: %w", index+1, err)
			}
			multiplier *= value
		default:
			return 0, fmt.Errorf("unsupported request rule action %q", actionType)
		}
	}

	finalCost *= multiplier

	if trace != nil {
		trace.Cost = finalCost
		if fixedIndex >= 0 {
			trace.MatchedTier = fmt.Sprintf("request_fixed_%d", fixedIndex+1)
		}
	}

	return finalCost, nil
}

func decodeRequestRulePayload(payload string) (requestRulePayload, error) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
	if err != nil {
		return requestRulePayload{}, fmt.Errorf("decode request pricing rules: %w", err)
	}
	var parsed requestRulePayload
	if err := common.Unmarshal(decoded, &parsed); err != nil {
		return requestRulePayload{}, fmt.Errorf("parse request pricing rules: %w", err)
	}
	return parsed, nil
}

func requestRuleUsesFixedPrice(node ast.Node) bool {
	call, ok := node.(*ast.CallNode)
	if !ok || len(call.Arguments) != 2 {
		return false
	}
	callee, ok := call.Callee.(*ast.IdentifierNode)
	if !ok || callee.Value != "apply_request_rules" {
		return false
	}
	payload, ok := call.Arguments[1].(*ast.StringNode)
	if !ok {
		return false
	}
	parsed, err := decodeRequestRulePayload(payload.Value)
	if err != nil {
		return false
	}
	for _, group := range parsed.Groups {
		if strings.TrimSpace(group.ActionType) == requestRuleActionFixed {
			return true
		}
	}
	return false
}

func extractRequestRuleVars(node ast.Node, vars map[string]bool) {
	call, ok := node.(*ast.CallNode)
	if !ok || len(call.Arguments) != 2 {
		return
	}
	callee, ok := call.Callee.(*ast.IdentifierNode)
	if !ok || callee.Value != "apply_request_rules" {
		return
	}
	payload, ok := call.Arguments[1].(*ast.StringNode)
	if !ok {
		return
	}
	parsed, err := decodeRequestRulePayload(payload.Value)
	if err != nil {
		return
	}
	for _, group := range parsed.Groups {
		if strings.TrimSpace(group.ActionType) == requestRuleActionFixed &&
			strings.TrimSpace(group.FixedPriceUnit) == RequestPriceUnitImage {
			vars["image_count"] = true
		}
		for _, cond := range group.Conditions {
			switch strings.TrimSpace(cond.Source) {
			case requestRuleSourceParam, "":
				vars["param"] = true
			case requestRuleSourceHeader:
				vars["header"] = true
			case requestRuleSourceTokenGroup:
				vars["token_group"] = true
			case requestRuleSourceTime:
				timeFunc := strings.TrimSpace(cond.TimeFunc)
				if timeFunc == "" {
					timeFunc = "hour"
				}
				vars[timeFunc] = true
			}
		}
	}
}

func requestRuleGroupMatches(group requestRuleGroup, request RequestInput, headers map[string]string, params TokenParams, now time.Time) (bool, error) {
	for _, cond := range group.Conditions {
		matched, err := requestRuleConditionMatches(cond, request, headers, params, now)
		if err != nil {
			return false, err
		}
		if !matched {
			return false, nil
		}
	}
	return true, nil
}

func requestRuleConditionMatches(cond requestRuleCondition, request RequestInput, headers map[string]string, params TokenParams, now time.Time) (bool, error) {
	switch strings.TrimSpace(cond.Source) {
	case requestRuleSourceTime:
		return matchTimeCondition(cond, now)
	case requestRuleSourceHeader:
		return matchStringCondition(headers[strings.ToLower(strings.TrimSpace(cond.Path))], cond, true)
	case requestRuleSourceTokenGroup:
		return matchStringCondition(strings.TrimSpace(request.UsingGroup), cond, true)
	case requestRuleSourceTokens:
		return matchTokenCondition(cond, params)
	case requestRuleSourceParam, "":
		return matchParamCondition(request.Body, cond)
	default:
		return false, fmt.Errorf("unsupported request rule source %q", cond.Source)
	}
}

func matchTimeCondition(cond requestRuleCondition, now time.Time) (bool, error) {
	current, err := timeConditionValue(cond.TimeFunc, cond.Timezone, now)
	if err != nil {
		return false, err
	}

	switch strings.TrimSpace(cond.Mode) {
	case requestRuleModeRange:
		start, err := strconv.ParseFloat(strings.TrimSpace(cond.RangeStart), 64)
		if err != nil {
			return false, fmt.Errorf("invalid range start for %s: %w", cond.TimeFunc, err)
		}
		end, err := strconv.ParseFloat(strings.TrimSpace(cond.RangeEnd), 64)
		if err != nil {
			return false, fmt.Errorf("invalid range end for %s: %w", cond.TimeFunc, err)
		}
		return current >= start || current < end, nil
	default:
		target, err := strconv.ParseFloat(strings.TrimSpace(cond.Value), 64)
		if err != nil {
			return false, fmt.Errorf("invalid time condition value for %s: %w", cond.TimeFunc, err)
		}
		return compareNumericCondition(current, target, cond.Mode)
	}
}

func timeConditionValue(timeFunc, timezone string, now time.Time) (float64, error) {
	local := timeInZone(now, timezone)
	switch strings.TrimSpace(timeFunc) {
	case "hour", "":
		return float64(local.Hour()), nil
	case "minute":
		return float64(local.Minute()), nil
	case "weekday":
		return float64(local.Weekday()), nil
	case "month":
		return float64(local.Month()), nil
	case "day":
		return float64(local.Day()), nil
	default:
		return 0, fmt.Errorf("unsupported time function %q", timeFunc)
	}
}

func matchStringCondition(source string, cond requestRuleCondition, allowContains bool) (bool, error) {
	source = strings.TrimSpace(source)
	value := strings.TrimSpace(cond.Value)

	switch strings.TrimSpace(cond.Mode) {
	case requestRuleModeExists:
		return source != "", nil
	case requestRuleModeContains:
		if !allowContains {
			return false, fmt.Errorf("contains is not supported for source %q", cond.Source)
		}
		return value != "" && strings.Contains(source, value), nil
	case requestRuleModeEQ, "":
		return source == value, nil
	default:
		return false, fmt.Errorf("unsupported string match mode %q for source %q", cond.Mode, cond.Source)
	}
}

func matchParamCondition(body []byte, cond requestRuleCondition) (bool, error) {
	path := strings.TrimSpace(cond.Path)
	if path == "" {
		return false, nil
	}

	result := gjson.GetBytes(body, path)
	switch strings.TrimSpace(cond.Mode) {
	case requestRuleModeExists:
		return result.Exists(), nil
	case requestRuleModeContains:
		return result.Exists() && strings.Contains(fmt.Sprint(result.Value()), strings.TrimSpace(cond.Value)), nil
	case requestRuleModeGT, requestRuleModeGTE, requestRuleModeLT, requestRuleModeLTE:
		if !result.Exists() {
			return false, nil
		}
		target, err := strconv.ParseFloat(strings.TrimSpace(cond.Value), 64)
		if err != nil {
			return false, fmt.Errorf("invalid numeric request rule value for %s: %w", path, err)
		}
		return compareNumericCondition(result.Float(), target, cond.Mode)
	case requestRuleModeEQ, "":
		if !result.Exists() {
			return false, nil
		}
		return compareResultEQ(result, strings.TrimSpace(cond.Value)), nil
	default:
		return false, fmt.Errorf("unsupported request rule mode %q for path %q", cond.Mode, path)
	}
}

func compareNumericCondition(left, right float64, mode string) (bool, error) {
	switch strings.TrimSpace(mode) {
	case requestRuleModeGT:
		return left > right, nil
	case requestRuleModeGTE:
		return left >= right, nil
	case requestRuleModeLT:
		return left < right, nil
	case requestRuleModeLTE:
		return left <= right, nil
	case requestRuleModeEQ, "":
		return left == right, nil
	default:
		return false, fmt.Errorf("unsupported numeric match mode %q", mode)
	}
}

func compareResultEQ(result gjson.Result, raw string) bool {
	switch strings.ToLower(raw) {
	case "true":
		return result.Type == gjson.True
	case "false":
		return result.Type == gjson.False
	}

	if parsed, err := strconv.ParseFloat(raw, 64); err == nil {
		return result.Float() == parsed
	}

	return fmt.Sprint(result.Value()) == raw
}
