package service

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
)

// Match whole product markers, preferring the application over its SDK, HTTP
// library or embedded browser. Only fixed labels can reach public log metadata.
var usageLogClients = []struct {
	name    string
	markers []string
}{
	{"Codex", codexUserAgentPrefixes},
	{"Codex", []string{"codex/", "codex-cli/"}},
	{"Claude Code", []string{"claude-cli/", "claude code/", "claude-code/"}},
	{"Cherry Studio", []string{"cherrystudio/", "cherry studio/", "cherry-studio/"}},
	{"ChatGPT", []string{"chatgpt/", "chatgpt-ios/", "chatgpt-android/"}},
	{"Cursor", []string{"cursor/"}},
	{"OpenCode", []string{"opencode/"}},
	{"Gemini CLI", []string{"geminicli/", "gemini-cli/"}},
	{"OpenAI SDK", []string{"openai-python/", "openai-node/", "openai/python ", "openai/js ", "openai/node ", "openai/typescript ", "openai/go "}},
	{"Anthropic SDK", []string{"anthropic-sdk-python/", "anthropic-sdk-typescript/", "anthropic/python ", "anthropic/js ", "anthropic/go "}},
	{"Google GenAI SDK", []string{"google-genai/", "google-genai-sdk/", "google-genai-sdk-python/", "google-generativeai/"}},
	{"Postman", []string{"postmanruntime/"}},
	{"Insomnia", []string{"insomnia/"}},
	{"curl", []string{"curl/"}},
	{"Wget", []string{"wget/"}},
	{"Python Requests", []string{"python-requests/"}},
	{"HTTPX", []string{"python-httpx/"}},
	{"Axios", []string{"axios/"}},
	{"OkHttp", []string{"okhttp/"}},
	{"Go HTTP Client", []string{"go-http-client/"}},
	{"Edge", []string{"edg/", "edge/", "edga/", "edgios/"}},
	{"Opera", []string{"opr/", "opios/"}},
	{"Firefox", []string{"firefox/", "fxios/"}},
	{"Chrome", []string{"chrome/", "crios/"}},
	{"Safari", []string{"safari/"}},
}

var userAgentSeparators = strings.NewReplacer("(", " ", ")", " ", ";", " ", ",", " ", "\t", " ")

// CaptureUsageLogClient runs before relay code can replace request headers.
func CaptureUsageLogClient(c *gin.Context) {
	ua := c.Request.UserAgent()
	if ua == "" || len(ua) > 4096 {
		return
	}
	ua = " " + userAgentSeparators.Replace(strings.ToLower(ua)) + " "
	for _, client := range usageLogClients {
		for _, marker := range client.markers {
			if strings.Contains(ua, " "+marker) {
				common.SetContextKey(c, constant.ContextKeyUsageLogClient, client.name)
				return
			}
		}
	}
}
