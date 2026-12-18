package convmeta

// Channel type values mirror the host's constant package without importing it,
// so relaykit remains independently buildable.
const (
	channelTypeOpenAI    = 1
	channelTypeAzure     = 3
	channelTypeOpenAIMax = 6
	channelTypeAnthropic = 14
	channelTypeAws       = 33
	channelTypeVertexAi  = 41
	channelTypeCodex     = 57
)

// AllowsUnsignedClaudeThinking reports whether the target channel accepts
// Claude thinking blocks without an Anthropic signature. Native Anthropic,
// AWS Bedrock and Vertex Claude require the original signature.
func AllowsUnsignedClaudeThinking(info Meta) bool {
	if info == nil {
		return true
	}
	switch info.GetChannelType() {
	case channelTypeAnthropic, channelTypeAws, channelTypeVertexAi:
		return false
	default:
		return true
	}
}

// AllowsSyntheticResponsesReasoning reports whether the target channel is
// expected to accept gateway-synthesized Responses reasoning items. Native
// OpenAI/Azure/Codex Responses require provider-issued reasoning items.
func AllowsSyntheticResponsesReasoning(info Meta) bool {
	if info == nil {
		return true
	}
	switch info.GetChannelType() {
	case channelTypeOpenAI, channelTypeAzure, channelTypeOpenAIMax, channelTypeCodex:
		return false
	default:
		return true
	}
}
