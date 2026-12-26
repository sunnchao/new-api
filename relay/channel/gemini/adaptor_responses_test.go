package gemini

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConvertOpenAIResponsesRequestToGeminiInstructionsAndInput(t *testing.T) {
	got := mustConvertResponsesToGemini(t, dto.OpenAIResponsesRequest{
		Model:        "gemini-test",
		Instructions: mustGeminiRawMessage(t, "system rules"),
		Input:        mustGeminiRawMessage(t, "hello"),
	})

	require.NotNil(t, got.SystemInstructions)
	require.Len(t, got.SystemInstructions.Parts, 1)
	assert.Equal(t, "system rules", got.SystemInstructions.Parts[0].Text)
	require.Len(t, got.Contents, 1)
	assert.Equal(t, "user", got.Contents[0].Role)
	require.Len(t, got.Contents[0].Parts, 1)
	assert.Equal(t, "hello", got.Contents[0].Parts[0].Text)
}

func TestConvertOpenAIResponsesRequestToGeminiFunctionToolAndChoice(t *testing.T) {
	got := mustConvertResponsesToGemini(t, dto.OpenAIResponsesRequest{
		Model: "gemini-test",
		Input: mustGeminiRawMessage(t, "lookup weather"),
		Tools: mustGeminiRawMessage(t, []map[string]any{
			{
				"type":        "function",
				"name":        "lookup",
				"description": "Lookup data",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"q": map[string]any{"type": "string"},
					},
				},
			},
			{"type": "custom", "name": "freeform"},
		}),
		ToolChoice: mustGeminiRawMessage(t, map[string]any{
			"type": "function",
			"name": "lookup",
		}),
	})

	tools := got.GetTools()
	require.Len(t, tools, 1)
	assert.Equal(t, "lookup", ojson.GetBytes(got.Tools, "0.functionDeclarations.0.name").String())
	assert.Equal(t, "Lookup data", ojson.GetBytes(got.Tools, "0.functionDeclarations.0.description").String())
	require.NotNil(t, got.ToolConfig)
	require.NotNil(t, got.ToolConfig.FunctionCallingConfig)
	assert.Equal(t, dto.FunctionCallingConfigMode("ANY"), got.ToolConfig.FunctionCallingConfig.Mode)
	assert.Equal(t, []string{"lookup"}, got.ToolConfig.FunctionCallingConfig.AllowedFunctionNames)
}

func TestConvertOpenAIResponsesRequestToGeminiFunctionCallConversation(t *testing.T) {
	got := mustConvertResponsesToGemini(t, dto.OpenAIResponsesRequest{
		Model: "gemini-test",
		Input: mustGeminiRawMessage(t, []map[string]any{
			{
				"role": "assistant",
				"content": []map[string]any{
					{"type": "output_text", "text": "I will call."},
				},
			},
			{
				"type":      "function_call",
				"call_id":   "call_1",
				"name":      "lookup",
				"arguments": map[string]any{"q": "x"},
			},
			{
				"type":    "function_call_output",
				"call_id": "call_1",
				"output":  map[string]any{"ok": true},
			},
		}),
		Tools: mustGeminiRawMessage(t, []map[string]any{
			{"type": "function", "name": "lookup", "parameters": map[string]any{"type": "object"}},
		}),
	})

	require.Len(t, got.Contents, 2)
	assert.Equal(t, "model", got.Contents[0].Role)
	require.Len(t, got.Contents[0].Parts, 2)
	require.NotNil(t, got.Contents[0].Parts[0].FunctionCall)
	assert.Equal(t, "lookup", got.Contents[0].Parts[0].FunctionCall.FunctionName)
	assert.Equal(t, map[string]any{"q": "x"}, got.Contents[0].Parts[0].FunctionCall.Arguments)
	assert.Equal(t, "I will call.", got.Contents[0].Parts[1].Text)

	assert.Equal(t, "user", got.Contents[1].Role)
	require.Len(t, got.Contents[1].Parts, 1)
	require.NotNil(t, got.Contents[1].Parts[0].FunctionResponse)
	assert.Equal(t, "lookup", got.Contents[1].Parts[0].FunctionResponse.Name)
	assert.Equal(t, map[string]any{"ok": true}, got.Contents[1].Parts[0].FunctionResponse.Response)
}

func TestConvertOpenAIResponsesRequestToGeminiKeepsCustomToolCalls(t *testing.T) {
	got := mustConvertResponsesToGemini(t, dto.OpenAIResponsesRequest{
		Model: "gemini-test",
		Input: mustGeminiRawMessage(t, []map[string]any{
			{
				"role": "assistant",
				"content": []map[string]any{
					{"type": "output_text", "text": "before custom"},
				},
			},
			{
				"type":    "custom_tool_call",
				"call_id": "call_custom",
				"name":    "apply_patch",
				"input":   "patch body",
			},
			{
				"type":    "custom_tool_call_output",
				"call_id": "call_custom",
				"output":  "ok",
			},
			{
				"type":    "function_call_output",
				"call_id": "call_custom",
				"output":  "legacy custom output",
			},
			{
				"role":    "user",
				"content": "next turn",
			},
		}),
		Tools: mustGeminiRawMessage(t, []map[string]any{
			{"type": "custom", "name": "apply_patch"},
			{"type": "unknown", "name": "unknown"},
		}),
	})

	// The cleaned schema has no additionalProperties, and the unknown tool is dropped.
	assert.JSONEq(t, `[{"functionDeclarations":[{
		"name":"apply_patch",
		"description":"This tool takes freeform text. Put the complete raw text in the \"input\" argument.",
		"parameters":{"type":"OBJECT","properties":{"input":{"type":"STRING","description":"Raw input for the tool."}},"required":["input"]}
	}]}]`, string(got.Tools))

	require.Len(t, got.Contents, 3)
	assert.Equal(t, "model", got.Contents[0].Role)
	require.Len(t, got.Contents[0].Parts, 2)
	require.NotNil(t, got.Contents[0].Parts[0].FunctionCall)
	assert.Equal(t, "apply_patch", got.Contents[0].Parts[0].FunctionCall.FunctionName)
	assert.Equal(t, map[string]any{"input": "patch body"}, got.Contents[0].Parts[0].FunctionCall.Arguments)
	assert.Equal(t, "before custom", got.Contents[0].Parts[1].Text)

	assert.Equal(t, "user", got.Contents[1].Role)
	require.Len(t, got.Contents[1].Parts, 2)
	for i, output := range []string{"ok", "legacy custom output"} {
		response := got.Contents[1].Parts[i].FunctionResponse
		require.NotNil(t, response)
		assert.Equal(t, "apply_patch", response.Name)
		assert.Equal(t, map[string]any{"content": output}, response.Response)
		assert.JSONEq(t, `"call_custom"`, string(response.ID))
	}

	assert.Equal(t, "user", got.Contents[2].Role)
	require.Len(t, got.Contents[2].Parts, 1)
	assert.Equal(t, "next turn", got.Contents[2].Parts[0].Text)
}

func mustConvertResponsesToGemini(t *testing.T, req dto.OpenAIResponsesRequest) *dto.GeminiChatRequest {
	t.Helper()
	info := &relaycommon.RelayInfo{
		OriginModelName: req.Model,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: req.Model,
		},
	}
	got, err := (&Adaptor{}).ConvertOpenAIResponsesRequest(nil, info, req)
	require.NoError(t, err)
	geminiReq, ok := got.(*dto.GeminiChatRequest)
	require.True(t, ok)
	return geminiReq
}

func mustGeminiRawMessage(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := common.Marshal(value)
	require.NoError(t, err)
	return raw
}

// Gemini embeds plain text only. A content part fails the request with a 400
// that skips retries, because the request estimate billed for this channel
// counts parts Gemini would never receive.
func TestConvertEmbeddingRequestRejectsContentParts(t *testing.T) {
	imagePart := map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://example.com/cat.png"}}
	textPart := map[string]any{"type": "text", "text": "a cat"}
	for _, input := range []any{[]any{"a cat", imagePart}, []any{textPart}} {
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gemini-embedding-001"}}
		_, err := (&Adaptor{}).ConvertEmbeddingRequest(nil, info, dto.EmbeddingRequest{Model: "gemini-embedding-001", Input: input})
		var apiErr *types.NewAPIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
		assert.True(t, types.IsSkipRetryError(apiErr))
	}

	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gemini-embedding-001"}}
	got, err := (&Adaptor{}).ConvertEmbeddingRequest(nil, info, dto.EmbeddingRequest{Model: "gemini-embedding-001", Input: []any{"a cat", "a dog"}})
	require.NoError(t, err)
	wire, err := common.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, `["a cat","a dog"]`, ojson.GetBytes(wire, "requests.#.content.parts.0.text").Raw)
}

func TestConvertImageRequestResolutionAndQuality(t *testing.T) {
	tests := []struct {
		name            string
		request         dto.ImageRequest
		wantAspectRatio string
		wantImageSize   string
	}{
		{
			name:            "explicit extra resolution 8K overrides quality and size",
			request:         dto.ImageRequest{Model: "imagen-4.0-generate-001", Prompt: "cat", Size: "7680x4320", Quality: "standard", Extra: map[string]json.RawMessage{"resolution": json.RawMessage(`"8K"`)}},
			wantAspectRatio: "16:9",
			wantImageSize:   "8K",
		},
		{
			name:            "lowercase extra resolution 8k normalizes to 8K",
			request:         dto.ImageRequest{Model: "imagen-4.0-generate-001", Prompt: "cat", Size: "4320x7680", Extra: map[string]json.RawMessage{"resolution": json.RawMessage(`" 8k "`)}},
			wantAspectRatio: "9:16",
			wantImageSize:   "8K",
		},
		{
			name:            "extra resolution 4k and 512px",
			request:         dto.ImageRequest{Model: "imagen-4.0-generate-001", Prompt: "cat", Size: "8192x8192", Extra: map[string]json.RawMessage{"resolution": json.RawMessage(`"4k"`)}},
			wantAspectRatio: "1:1",
			wantImageSize:   "4K",
		},
		{
			name:            "quality 8K and 4K and 512px",
			request:         dto.ImageRequest{Model: "imagen-4.0-generate-001", Prompt: "cat", Size: "3840x2160", Quality: "8k"},
			wantAspectRatio: "16:9",
			wantImageSize:   "8K",
		},
		{
			name:            "quality 4K",
			request:         dto.ImageRequest{Model: "imagen-4.0-generate-001", Prompt: "cat", Size: "2160x3840", Quality: "4K"},
			wantAspectRatio: "9:16",
			wantImageSize:   "4K",
		},
		{
			name:            "quality 512px",
			request:         dto.ImageRequest{Model: "imagen-4.0-generate-001", Prompt: "cat", Size: "4096x4096", Quality: "512px"},
			wantAspectRatio: "1:1",
			wantImageSize:   "512px",
		},
		{
			name:            "quality hd maps to 2K",
			request:         dto.ImageRequest{Model: "imagen-4.0-generate-001", Prompt: "cat", Quality: "hd"},
			wantAspectRatio: "1:1",
			wantImageSize:   "2K",
		},
		{
			name:            "unknown quality defaults to 1K",
			request:         dto.ImageRequest{Model: "imagen-4.0-generate-001", Prompt: "cat", Quality: "ultra-custom"},
			wantAspectRatio: "1:1",
			wantImageSize:   "1K",
		},
		{
			name:            "literal size 8K sets imageSize",
			request:         dto.ImageRequest{Model: "imagen-4.0-generate-001", Prompt: "cat", Size: "8K"},
			wantAspectRatio: "1:1",
			wantImageSize:   "8K",
		},
		{
			name:            "plain WxH without quality or resolution leaves imageSize empty",
			request:         dto.ImageRequest{Model: "imagen-4.0-generate-001", Prompt: "cat", Size: "7680x4320"},
			wantAspectRatio: "16:9",
			wantImageSize:   "",
		},
		{
			name:            "whitespace extra resolution falls through to quality",
			request:         dto.ImageRequest{Model: "imagen-4.0-generate-001", Prompt: "cat", Quality: "4k", Extra: map[string]json.RawMessage{"resolution": json.RawMessage(`"   "`)}},
			wantAspectRatio: "1:1",
			wantImageSize:   "4K",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "imagen-4.0-generate-001"}}
			got, err := (&Adaptor{}).ConvertImageRequest(nil, info, tc.request)
			require.NoError(t, err)
			imagenReq, ok := got.(dto.GeminiImageRequest)
			require.True(t, ok)
			assert.Equal(t, tc.wantAspectRatio, imagenReq.Parameters.AspectRatio)
			assert.Equal(t, tc.wantImageSize, imagenReq.Parameters.ImageSize)
		})
	}
}
