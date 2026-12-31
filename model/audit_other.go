package model

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// AuditOther is the structured metadata stored with an audit event. Privileged
// fields are separate so API projections can remove them without re-encoding JSON.
type AuditOther struct {
	Op          *AuditOperation   `json:"op,omitempty"`
	AdminInfo   *AuditAdminInfo   `json:"admin_info,omitempty"`
	AuditInfo   *AuditRequestInfo `json:"audit_info,omitempty"`
	RootInfo    AuditFields       `json:"root_info,omitempty"`
	LoginMethod string            `json:"login_method,omitempty"`
	UserAgent   string            `json:"user_agent,omitempty"`
}

type AuditOperation struct {
	Action string      `json:"action"`
	Params AuditFields `json:"params,omitempty"`
}

type AuditAdminInfo struct {
	AdminID       int                        `json:"admin_id,omitempty"`
	AdminUsername string                     `json:"admin_username,omitempty"`
	AdminRole     int                        `json:"admin_role,omitempty"`
	AuthMethod    string                     `json:"auth_method,omitempty"`
	CallerIp      string                     `json:"caller_ip,omitempty"`
	Params        AuditAdminInfoParamsFields `json:"params,omitempty"`
}

type AuditRequestInfo struct {
	Method  string            `json:"method"`
	Route   string            `json:"route"`
	Path    string            `json:"path"`
	Status  int               `json:"status"`
	Success bool              `json:"success"`
	Params  map[string]string `json:"params,omitempty"`
}

// AuditFields holds action-specific parameters and root-only extensions.
// Retain their encoded values when reading so arbitrary nested integers do not
// round-trip through float64 and lose precision before the API returns them.
type AuditFields map[string]any
type AuditAdminInfoParamsFields map[string]any

func (fields *AuditFields) UnmarshalJSON(data []byte) error {
	var values map[string]json.RawMessage
	if err := common.Unmarshal(data, &values); err != nil {
		return err
	}
	if values == nil {
		*fields = nil
		return nil
	}
	decoded := make(AuditFields, len(values))
	for key, value := range values {
		decoded[key] = value
	}
	*fields = decoded
	return nil
}

func (other AuditOther) Value() (driver.Value, error) {
	data, err := common.Marshal(other)
	if err != nil {
		return nil, err
	}
	// PostgreSQL's simple protocol requires string, not a bytea parameter.
	return string(data), nil
}

func (other *AuditOther) Scan(value any) error {
	var data []byte
	switch value := value.(type) {
	case nil:
		*other = AuditOther{}
		return nil
	case string:
		data = []byte(value)
	case []byte:
		data = value
	default:
		return fmt.Errorf("unsupported audit metadata database type %T", value)
	}
	var decoded AuditOther
	if len(data) > 0 {
		if err := common.Unmarshal(data, &decoded); err != nil {
			return err
		}
	}
	*other = decoded
	return nil
}

// normalizeTopupCampaignAuditOp keeps matched_tier_index and target_tier_index
// mirrored on top-up campaign tier adjustment records so both current and
// older frontends resolve tier placeholders across stored v1/v2 rows.
func normalizeTopupCampaignAuditOp(op *AuditOperation) bool {
	if op == nil || len(op.Params) == 0 {
		return false
	}
	if op.Action != "topup_campaign.tier_adjust" && op.Action != "topup_campaign.tier_adjust_grant" {
		return false
	}
	isPresent := func(key string) bool {
		value, ok := op.Params[key]
		if !ok || value == nil {
			return false
		}
		if raw, isRaw := value.(json.RawMessage); isRaw {
			trimmed := bytes.TrimSpace(raw)
			return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
		}
		return true
	}

	hasMatched := isPresent("matched_tier_index")
	hasTarget := isPresent("target_tier_index")
	if hasMatched && hasTarget {
		return false
	}
	if hasMatched {
		op.Params["target_tier_index"] = op.Params["matched_tier_index"]
		return true
	}
	if hasTarget {
		op.Params["matched_tier_index"] = op.Params["target_tier_index"]
		return true
	}

	var label string
	switch value := op.Params["matched_tier"].(type) {
	case string:
		label = value
	case json.RawMessage:
		if err := common.Unmarshal(value, &label); err != nil {
			return false
		}
	default:
		return false
	}
	label = strings.TrimSpace(label)
	var index int
	if strings.EqualFold(label, "No tier yet") {
		index = 0
	} else if rest, ok := strings.CutPrefix(strings.ToLower(label), "tier "); ok {
		parsed, err := strconv.Atoi(strings.TrimSpace(rest))
		if err != nil || parsed < 0 {
			return false
		}
		index = parsed
	} else {
		return false
	}
	op.Params["matched_tier_index"] = index
	op.Params["target_tier_index"] = index
	return true
}
