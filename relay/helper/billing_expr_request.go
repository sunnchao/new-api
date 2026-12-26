package helper

import (
	"maps"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
)

// ResolveIncomingBillingExprRequestInput freezes the request context a billing
// expression reads. Only expressions that call param() read the body; for the
// others it is not loaded, so a disk-cached body never moves into memory and
// the snapshot does not keep the whole request alive until settlement.
func ResolveIncomingBillingExprRequestInput(c *gin.Context, info *relaycommon.RelayInfo, readsBody bool) (billingexpr.RequestInput, error) {
	input := billingexpr.RequestInput{}
	if info != nil && info.BillingRequestInput != nil {
		input = cloneRequestInput(*info.BillingRequestInput)
		merged := cloneStringMap(info.RequestHeaders)
		maps.Copy(merged, input.Headers)
		input.Headers = merged
		if input.UsingGroup == "" {
			input.UsingGroup = info.UsingGroup
		}
	} else if info != nil {
		input.Headers = cloneStringMap(info.RequestHeaders)
		input.UsingGroup = info.UsingGroup
	}
	if !readsBody || input.Body != nil {
		return input, nil
	}

	bodyBytes, err := readIncomingBillingExprBody(c)
	if err != nil {
		return billingexpr.RequestInput{}, err
	}
	if bodyBytes == nil && info != nil {
		if imageReq, ok := info.Request.(*dto.ImageRequest); ok && imageReq != nil {
			count, err := imageReq.ImageCount(false)
			if err != nil {
				return billingexpr.RequestInput{}, err
			}
			bodyBytes, err = buildImageBillingMetadataBody(imageReq, count)
			if err != nil {
				return billingexpr.RequestInput{}, err
			}
		}
	}
	input.Body = bodyBytes
	return input, nil
}

// ResolveImageBillingRequestInput freezes only the validated scalar image
// parameters needed by pricing. Image files, prompts and base64 payloads are
// deliberately excluded, including for multipart edits.
func ResolveImageBillingRequestInput(c *gin.Context, info *relaycommon.RelayInfo, input billingexpr.RequestInput) (billingexpr.RequestInput, error) {
	request, ok := info.Request.(*dto.ImageRequest)
	if !ok {
		return input, nil
	}
	count, err := request.ImageCount(false)
	if err != nil {
		return input, err
	}
	encoded, err := buildImageBillingMetadataBody(request, count)
	if err != nil {
		return input, err
	}
	input.Body = encoded
	input.ImageCount = &count
	return input, nil
}

func buildImageBillingMetadataBody(request *dto.ImageRequest, count int) ([]byte, error) {
	body := map[string]any{"model": request.Model, "n": count, "size": request.Size, "quality": request.Quality}
	if raw, exists := request.Extra["resolution"]; exists && len(raw) > 0 {
		var resolution string
		if err := common.Unmarshal(raw, &resolution); err == nil {
			if trimmed := strings.TrimSpace(resolution); trimmed != "" {
				body["resolution"] = trimmed
			}
		}
	}
	if request.BillingParameters != nil {
		body["parameters"] = request.BillingParameters
	}
	return common.Marshal(body)
}

func BuildBillingExprRequestInputFromRequest(request dto.Request, headers map[string]string) (billingexpr.RequestInput, error) {
	input := billingexpr.RequestInput{
		Headers: cloneStringMap(headers),
	}
	if request == nil {
		return input, nil
	}

	bodyBytes, err := common.Marshal(request)
	if err != nil {
		return billingexpr.RequestInput{}, err
	}
	input.Body = bodyBytes
	return input, nil
}

func readIncomingBillingExprBody(c *gin.Context) ([]byte, error) {
	if c == nil || c.Request == nil || !isJSONContentType(c.Request.Header.Get("Content-Type")) {
		return nil, nil
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	return storage.Bytes()
}

func cloneRequestInput(src billingexpr.RequestInput) billingexpr.RequestInput {
	input := billingexpr.RequestInput{
		Headers:        cloneStringMap(src.Headers),
		FixedPriceUnit: src.FixedPriceUnit,
		UsingGroup:     src.UsingGroup,
	}
	if src.ImageCount != nil {
		count := *src.ImageCount
		input.ImageCount = &count
	}
	if len(src.Body) > 0 {
		input.Body = append([]byte(nil), src.Body...)
	}
	return input
}

func isJSONContentType(contentType string) bool {
	contentType = strings.ToLower(strings.TrimSpace(contentType))
	return strings.HasPrefix(contentType, "application/json")
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return map[string]string{}
	}
	dst := make(map[string]string, len(src))
	for key, value := range src {
		if strings.TrimSpace(key) == "" {
			continue
		}
		dst[key] = value
	}
	return dst
}
