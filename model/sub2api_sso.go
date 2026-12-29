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
	Issuer          string `json:"iss"`
	ClientID        string `json:"client_id"`
	RedirectURI     string `json:"redirect_uri"`
	Challenge       string `json:"code_challenge"`
	Method          string `json:"code_challenge_method"`
	State           string `json:"state,omitempty"`
	UserAuthVersion int64  `json:"auth_version,omitempty"`
	SessionVersion  int64  `json:"session_version,omitempty"`
}

func (authorization *Sub2APIAuthorization) matches(flow *AuthFlow, config *common.Sub2APISSOConfig) bool {
	return common.UnmarshalJsonStr(flow.Payload, authorization) == nil &&
		authorization.Issuer == config.Issuer && authorization.ClientID == config.ClientID &&
		authorization.RedirectURI == config.RedirectURI && authorization.Method == "S256"
}

func CheckSub2APIConsent(requestID string, config *common.Sub2APISSOConfig) error {
	flow, err := GetAuthFlow(requestID, AuthFlowMatch{Purpose: AuthFlowPurposeSub2APIConsent})
	if err != nil {
		return err
	}
	var authorization Sub2APIAuthorization
	if !authorization.matches(flow, config) || authorization.State == "" {
		return ErrAuthFlowInvalid
	}
	return nil
}

// DecideSub2APIConsent commits the decision and any resulting code together.
// Approval and cancellation contend for the same single-use request.
func DecideSub2APIConsent(requestID string, config *common.Sub2APISSOConfig, identity AuthSessionIdentity, approve bool) (state, code string, err error) {
	_, err = ConsumeAuthFlowWithAction(requestID, AuthFlowMatch{Purpose: AuthFlowPurposeSub2APIConsent}, func(tx *gorm.DB, flow *AuthFlow) error {
		var authorization Sub2APIAuthorization
		if !authorization.matches(flow, config) || authorization.State == "" {
			return ErrAuthFlowInvalid
		}
		if err := ValidateAuthSessionWithTx(tx, identity); err != nil {
			return err
		}
		state = authorization.State
		if !approve {
			return nil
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
			Payload: string(payload), ExpiresAt: time.Now().Add(time.Minute),
		})
		return err
	})
	if err != nil {
		return "", "", err
	}
	return state, code, nil
}

func ExchangeSub2APICode(code, challenge string, config *common.Sub2APISSOConfig) (int, string, error) {
	var user User
	_, err := ConsumeAuthFlowWithAction(code, AuthFlowMatch{Purpose: AuthFlowPurposeSub2APICode}, func(tx *gorm.DB, flow *AuthFlow) error {
		var authorization Sub2APIAuthorization
		if !authorization.matches(flow, config) || subtle.ConstantTimeCompare([]byte(authorization.Challenge), []byte(challenge)) != 1 {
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
		return tx.Select("id", "username").First(&user, flow.UserId).Error
	})
	if err != nil {
		return 0, "", err
	}
	return user.Id, user.Username, nil
}
