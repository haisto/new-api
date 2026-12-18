package service

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func resetReasoningReplayTestState(t *testing.T) {
	t.Helper()
	setting := model_setting.GetReasoningReplaySetting()
	original := *setting
	setting.Enabled = true
	setting.ModelPatterns = []string{"(?i)deepseek"}
	setting.TTLSeconds = 60
	setting.MaxEntries = 32
	setting.MaxCharsPerEntry = 1024
	setting.MissingFallback = "pass"
	if reasoningReplayCache != nil {
		_ = reasoningReplayCache.Purge()
	}
	t.Cleanup(func() {
		if reasoningReplayCache != nil {
			_ = reasoningReplayCache.Purge()
		}
		*setting = original
	})
}

func newReasoningReplayTestInfo(model string) *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		UserId:            7,
		TokenId:           9,
		OriginModelName:   model,
		UpstreamModelName: model,
		ChannelMeta:       &relaycommon.ChannelMeta{},
	}
}

func reasoningReplayTestToolCalls(callID string) json.RawMessage {
	raw, _ := common.Marshal([]map[string]any{
		{
			"id":   callID,
			"type": "function",
			"function": map[string]any{
				"name":      "lookup",
				"arguments": "{}",
			},
		},
	})
	return raw
}

func TestChatReasoningCaptureAndReplay(t *testing.T) {
	resetReasoningReplayTestState(t)
	info := newReasoningReplayTestInfo("deepseek-v4")

	capture := NewChatReasoningCapture(info)
	capture.ObserveRawChunk(`{"choices":[{"delta":{"reasoning_content":"step "}}]}`)
	capture.ObserveRawChunk(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_stream","type":"function","function":{"name":"lookup","arguments":""}}]}}]}`)
	capture.ObserveRawChunk(`{"choices":[{"delta":{"reasoning_content":"2","tool_calls":[{"index":0,"id":"call_stream"}]},"finish_reason":"tool_calls"}]}`)
	capture.Finish()

	reasoning, ok := RecallReasoning(info, []string{"call_stream"})
	require.True(t, ok)
	assert.Equal(t, "step 2", reasoning)

	// A different channel or API key still resolves the same cached entry.
	switched := newReasoningReplayTestInfo("deepseek-v4")
	switched.ChannelId = 42
	req := &dto.GeneralOpenAIRequest{
		Model: "deepseek-v4",
		Messages: []dto.Message{
			{Role: "assistant", Content: "", ToolCalls: reasoningReplayTestToolCalls("call_stream")},
		},
	}
	ReplayReasoningForChat(switched, req)
	require.NotNil(t, req.Messages[0].ReasoningContent)
	assert.Equal(t, "step 2", *req.Messages[0].ReasoningContent)
	assert.Equal(t, 1, switched.ReasoningReplayAudit.Replayed)

	// Client-provided reasoning is never overwritten.
	existing := "client reasoning"
	req.Messages[0].ReasoningContent = &existing
	ReplayReasoningForChat(switched, req)
	assert.Equal(t, "client reasoning", req.Messages[0].GetReasoningContent())
}

func TestChatReasoningReplayMissingFallback(t *testing.T) {
	resetReasoningReplayTestState(t)
	info := newReasoningReplayTestInfo("deepseek-v4")
	req := &dto.GeneralOpenAIRequest{
		Model: "deepseek-v4",
		Messages: []dto.Message{
			{Role: "assistant", Content: "", ToolCalls: reasoningReplayTestToolCalls("call_missing")},
		},
	}

	ReplayReasoningForChat(info, req)
	assert.Nil(t, req.Messages[0].ReasoningContent)
	assert.Equal(t, 1, info.ReasoningReplayAudit.Missed)

	model_setting.GetReasoningReplaySetting().MissingFallback = "space"
	ReplayReasoningForChat(info, req)
	require.NotNil(t, req.Messages[0].ReasoningContent)
	assert.Equal(t, " ", *req.Messages[0].ReasoningContent)
}

func TestReasoningReplayIsScopedAndModelGated(t *testing.T) {
	resetReasoningReplayTestState(t)
	info := newReasoningReplayTestInfo("deepseek-v4")
	think := "secret"
	toolCalls := reasoningReplayTestToolCalls("call_scope")
	RememberReasoningFromChatResponse(info, &dto.OpenAITextResponse{
		Choices: []dto.OpenAITextResponseChoice{{
			Message: dto.Message{Role: "assistant", ReasoningContent: &think, ToolCalls: toolCalls},
		}},
	})

	otherUser := newReasoningReplayTestInfo("deepseek-v4")
	otherUser.UserId = 8
	_, ok := RecallReasoning(otherUser, []string{"call_scope"})
	assert.False(t, ok)

	gated := newReasoningReplayTestInfo("gpt-4o")
	assert.Equal(t, 0, RememberReasoning(gated, []string{"call_gate"}, "think", "gpt-4o"))
	_, ok = RecallReasoning(gated, []string{"call_gate"})
	assert.False(t, ok)
}

func TestResponsesReasoningCaptureAndReplay(t *testing.T) {
	resetReasoningReplayTestState(t)
	info := newReasoningReplayTestInfo("deepseek-v4")

	capture := NewResponsesReasoningCapture(info)
	capture.ObserveEvent(&dto.ResponsesStreamResponse{
		Type: dto.ResponsesOutputTypeItemDone,
		Item: &dto.ResponsesOutput{
			Type:    "reasoning",
			Content: []dto.ResponsesOutputContent{{Type: "reasoning_text", Text: "stream think"}},
		},
	})
	capture.ObserveEvent(&dto.ResponsesStreamResponse{
		Type: dto.ResponsesOutputTypeItemDone,
		Item: &dto.ResponsesOutput{Type: "function_call", CallId: "call_resp"},
	})
	capture.ObserveEvent(&dto.ResponsesStreamResponse{Type: "response.completed"})
	capture.Finish()

	reasoning, ok := RecallReasoning(info, []string{"call_resp"})
	require.True(t, ok)
	assert.Equal(t, "stream think", reasoning)

	input, err := common.Marshal([]map[string]any{
		{"role": "user", "content": "hi"},
		{
			"type":    "message",
			"role":    "assistant",
			"content": []map[string]any{{"type": "output_text", "text": "calling"}},
		},
		{"type": "function_call", "call_id": "call_resp", "name": "lookup", "arguments": "{}"},
	})
	require.NoError(t, err)
	req := &dto.OpenAIResponsesRequest{Model: "deepseek-v4", Input: input}
	ReplayReasoningForResponses(info, req)

	assert.Equal(t, "reasoning", gjson.GetBytes(req.Input, "1.type").String())
	assert.Equal(t, "reasoning_text", gjson.GetBytes(req.Input, "1.content.0.type").String())
	assert.Equal(t, "stream think", gjson.GetBytes(req.Input, "1.content.0.text").String())
	assert.Equal(t, "assistant", gjson.GetBytes(req.Input, "2.role").String())
	assert.Equal(t, "function_call", gjson.GetBytes(req.Input, "3.type").String())
}

func TestResponsesReasoningReplayNormalizesAndReordersExistingItem(t *testing.T) {
	resetReasoningReplayTestState(t)
	info := newReasoningReplayTestInfo("deepseek-v4")

	input, err := common.Marshal([]map[string]any{
		{"role": "user", "content": "hi"},
		{"type": "message", "role": "assistant", "content": "calling"},
		{"type": "reasoning", "summary": []map[string]any{{"type": "summary_text", "text": "summary think"}}},
		{"type": "function_call", "call_id": "call_existing", "name": "lookup", "arguments": "{}"},
	})
	require.NoError(t, err)
	req := &dto.OpenAIResponsesRequest{Model: "deepseek-v4", Input: input}
	ReplayReasoningForResponses(info, req)

	assert.Equal(t, "reasoning", gjson.GetBytes(req.Input, "1.type").String())
	assert.Equal(t, "reasoning_text", gjson.GetBytes(req.Input, "1.content.0.type").String())
	assert.Equal(t, "summary think", gjson.GetBytes(req.Input, "1.content.0.text").String())
	assert.Equal(t, "assistant", gjson.GetBytes(req.Input, "2.role").String())
	assert.Equal(t, "function_call", gjson.GetBytes(req.Input, "3.type").String())
	assert.Equal(t, int64(4), gjson.GetBytes(req.Input, "#").Int())
}

func TestResponsesReasoningReplayMissingFallback(t *testing.T) {
	resetReasoningReplayTestState(t)
	info := newReasoningReplayTestInfo("deepseek-v4")
	input, err := common.Marshal([]map[string]any{
		{"role": "user", "content": "hi"},
		{"type": "function_call", "call_id": "call_unknown", "name": "lookup", "arguments": "{}"},
	})
	require.NoError(t, err)
	req := &dto.OpenAIResponsesRequest{Model: "deepseek-v4", Input: input}
	ReplayReasoningForResponses(info, req)
	assert.Equal(t, int64(2), gjson.GetBytes(req.Input, "#").Int())

	model_setting.GetReasoningReplaySetting().MissingFallback = "space"
	ReplayReasoningForResponses(info, req)
	assert.Equal(t, int64(3), gjson.GetBytes(req.Input, "#").Int())
	assert.Equal(t, "reasoning", gjson.GetBytes(req.Input, "1.type").String())
	assert.Equal(t, " ", gjson.GetBytes(req.Input, "1.content.0.text").String())
}

func TestResponsesReasoningCaptureSkipsFailedStream(t *testing.T) {
	resetReasoningReplayTestState(t)
	info := newReasoningReplayTestInfo("deepseek-v4")

	capture := NewResponsesReasoningCapture(info)
	capture.ObserveEvent(&dto.ResponsesStreamResponse{
		Type: dto.ResponsesOutputTypeItemDone,
		Item: &dto.ResponsesOutput{
			Type:    "reasoning",
			Content: []dto.ResponsesOutputContent{{Type: "reasoning_text", Text: "failed think"}},
		},
	})
	capture.ObserveEvent(&dto.ResponsesStreamResponse{
		Type: dto.ResponsesOutputTypeItemDone,
		Item: &dto.ResponsesOutput{Type: "function_call", CallId: "call_failed"},
	})
	capture.ObserveEvent(&dto.ResponsesStreamResponse{Type: "response.failed"})
	capture.Finish()

	_, ok := RecallReasoning(info, []string{"call_failed"})
	assert.False(t, ok)
}

func TestClaudeReasoningCaptureAndReplay(t *testing.T) {
	resetReasoningReplayTestState(t)
	info := newReasoningReplayTestInfo("deepseek-v4")
	think := "claude think"
	RememberReasoningFromClaudeResponse(info, &dto.ClaudeResponse{
		Type: "message",
		Content: []dto.ClaudeMediaMessage{
			{Type: "thinking", Thinking: &think},
			{Type: "tool_use", Id: "call_claude", Name: "lookup"},
		},
	})

	req := &dto.ClaudeRequest{
		Model: "deepseek-v4",
		Messages: []dto.ClaudeMessage{
			{Role: "user", Content: "hi"},
			{
				Role: "assistant",
				Content: []dto.ClaudeMediaMessage{
					{Type: "tool_use", Id: "call_claude", Name: "lookup"},
				},
			},
		},
	}
	ReplayReasoningForClaude(info, req)
	blocks, err := req.Messages[1].ParseContent()
	require.NoError(t, err)
	require.Len(t, blocks, 2)
	assert.Equal(t, "thinking", blocks[0].Type)
	require.NotNil(t, blocks[0].Thinking)
	assert.Equal(t, "claude think", *blocks[0].Thinking)
	assert.Equal(t, "tool_use", blocks[1].Type)
}
