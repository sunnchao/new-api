package model

import (
	"crypto/subtle"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const (
	AuthFlowPurposeSub2APIConsent = "sub2api_consent"
	AuthFlowPurposeSub2APICode    = "sub2api_code"
)

// Sub2APIAuthorization is captured before login. Only the approved code
// carries the issuing session's security versions, never a login credential.
type Sub2APIAuthorization struct {
	Issuer          string   `json:"iss"`
	ClientID        string   `json:"client_id"`
	RedirectURI     string   `json:"redirect_uri"`
	Challenge       string   `json:"code_challenge"`
	Method          string   `json:"code_challenge_method"`
	State           string   `json:"state,omitempty"`
	UserAuthVersion int64    `json:"auth_version,omitempty"`
	SessionVersion  int64    `json:"session_version,omitempty"`
	AppID           int      `json:"app_id,omitempty"`
	AppName         string   `json:"app_name,omitempty"`
	TargetOrigin    string   `json:"target_origin,omitempty"`
	ConfigVersion   int64    `json:"config_version,omitempty"`
	SecretVersion   int64    `json:"secret_version,omitempty"`
	Scopes          []string `json:"scopes,omitempty"`
	Intent          string   `json:"intent,omitempty"`
	Category        string   `json:"category,omitempty"`
	LegacyMode      bool     `json:"legacy_mode,omitempty"`
}

// Sub2APIExchangeResult holds the user and optional v2 revocable grant issued
// when exchanging an authorization code.
type Sub2APIExchangeResult struct {
	User          User
	Authorization Sub2APIAuthorization
	Grant         *Sub2APIOAuthGrant
	AccessToken   string
}

func (authorization *Sub2APIAuthorization) matchesClient(flow *AuthFlow, client *Sub2APIOAuthResolvedClient) bool {
	if client == nil || !client.Enabled {
		return false
	}
	if common.UnmarshalJsonStr(flow.Payload, authorization) != nil {
		return false
	}
	if authorization.Issuer != client.Issuer || authorization.ClientID != client.ClientID ||
		authorization.RedirectURI != client.RedirectURI || authorization.Method != "S256" {
		return false
	}
	if !client.IsLegacyEnv {
		if authorization.AppID != client.AppID() || authorization.ConfigVersion != client.ConfigVersion ||
			authorization.SecretVersion != client.SecretVersion || authorization.TargetOrigin != client.TargetOrigin {
			return false
		}
	} else if authorization.AppID != 0 {
		return false
	}
	return true
}

func CheckSub2APIConsent(requestID string, client *Sub2APIOAuthResolvedClient) (*Sub2APIAuthorization, error) {
	flow, err := GetAuthFlow(requestID, AuthFlowMatch{Purpose: AuthFlowPurposeSub2APIConsent})
	if err != nil {
		return nil, err
	}
	var authorization Sub2APIAuthorization
	if !authorization.matchesClient(flow, client) || authorization.State == "" {
		return nil, ErrAuthFlowInvalid
	}
	return &authorization, nil
}

// DecideSub2APIConsent commits the decision and any resulting code together.
// Approval and cancellation contend for the same single-use request.
func DecideSub2APIConsent(requestID string, client *Sub2APIOAuthResolvedClient, identity AuthSessionIdentity, approve bool) (state, code string, err error) {
	_, err = ConsumeAuthFlowWithAction(requestID, AuthFlowMatch{Purpose: AuthFlowPurposeSub2APIConsent}, func(tx *gorm.DB, flow *AuthFlow) error {
		var authorization Sub2APIAuthorization
		if !authorization.matchesClient(flow, client) || authorization.State == "" {
			return ErrAuthFlowInvalid
		}
		if err := ValidateAuthSessionWithTx(tx, identity); err != nil {
			return err
		}
		state = authorization.State
		if !approve {
			return nil
		}
		if !authorization.LegacyMode && !client.IsLegacyEnv {
			for _, scope := range authorization.Scopes {
				if !client.HasScope(scope) {
					return ErrSub2APIPermissionDenied
				}
			}
		}
		authorization.State = ""
		authorization.UserAuthVersion = identity.UserAuthVersion
		authorization.SessionVersion = identity.SessionVersion
		payload, err := common.Marshal(authorization)
		if err != nil {
			return err
		}
		code, _, err = createAuthFlowWithTx(tx, AuthFlowCreate{
			Purpose: AuthFlowPurposeSub2APICode, UserId: identity.UserID, SessionId: identity.SessionID,
			Payload: string(payload), ExpiresAt: time.Now().Add(common.Sub2APICodeTTL),
		})
		return err
	})
	if err != nil {
		return "", "", err
	}
	return state, code, nil
}

func ExchangeSub2APICode(code, challenge string, client *Sub2APIOAuthResolvedClient) (*Sub2APIExchangeResult, error) {
	var result Sub2APIExchangeResult
	_, err := ConsumeAuthFlowWithAction(code, AuthFlowMatch{Purpose: AuthFlowPurposeSub2APICode}, func(tx *gorm.DB, flow *AuthFlow) error {
		var authorization Sub2APIAuthorization
		if !authorization.matchesClient(flow, client) || subtle.ConstantTimeCompare([]byte(authorization.Challenge), []byte(challenge)) != 1 {
			return ErrAuthFlowInvalid
		}
		// Recheck the live user and the issuing session under lock, even if
		// a different node has cached a previously valid session.
		if err := ValidateAuthSessionWithTx(tx, AuthSessionIdentity{
			UserID: flow.UserId, SessionID: flow.SessionId,
			UserAuthVersion: authorization.UserAuthVersion, SessionVersion: authorization.SessionVersion,
		}); err != nil {
			return err
		}
		if err := tx.Select("id", "username", "display_name", "role", "status", "auth_version").First(&result.User, flow.UserId).Error; err != nil {
			return err
		}
		result.Authorization = authorization
		if authorization.LegacyMode || client.IsLegacyEnv {
			// Legacy SSO never issues a balance grant and never revokes existing ones.
			return nil
		}
		grant, rawToken, err := IssueSub2APIOAuthGrantWithTx(
			tx, client.App, client.Issuer, &result.User,
			authorization.Category, authorization.Intent, authorization.Scopes,
		)
		if err != nil {
			return err
		}
		result.Grant = grant
		result.AccessToken = rawToken
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// GetSub2APIConsentFlow resolves the client referenced by a consent request ID
// before inspecting client-specific state.
func GetSub2APIConsentFlow(requestID string) (*Sub2APIAuthorization, *Sub2APIOAuthResolvedClient, error) {
	flow, err := GetAuthFlow(requestID, AuthFlowMatch{Purpose: AuthFlowPurposeSub2APIConsent})
	if err != nil {
		return nil, nil, err
	}
	var authorization Sub2APIAuthorization
	if err := common.UnmarshalJsonStr(flow.Payload, &authorization); err != nil || authorization.ClientID == "" {
		return nil, nil, ErrAuthFlowInvalid
	}
	client, _, err := ResolveSub2APIClientByID(authorization.ClientID)
	if err != nil {
		return nil, nil, err
	}
	if client == nil {
		return nil, nil, ErrSub2APIAppNotFound
	}
	if !client.Enabled {
		return nil, nil, ErrSub2APIAppDisabled
	}
	if !authorization.matchesClient(flow, client) || authorization.State == "" {
		return nil, nil, ErrAuthFlowInvalid
	}
	return &authorization, client, nil
}
