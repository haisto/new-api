package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/cachex"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/samber/hot"
)

const (
	reasoningReplayCacheNamespace = "new-api:reasoning_replay:v1"
	reasoningReplayMaxCallIDLen   = 128
)

var (
	reasoningReplayCacheOnce sync.Once
	reasoningReplayCache     *cachex.HybridCache[ReasoningReplayEntry]
)

// ReasoningReplayEntry is the cached reasoning text for one tool call.
type ReasoningReplayEntry struct {
	Reasoning string `json:"reasoning"`
	Model     string `json:"model,omitempty"`
	CreatedAt int64  `json:"at"`
}

func getReasoningReplayCache() *cachex.HybridCache[ReasoningReplayEntry] {
	reasoningReplayCacheOnce.Do(func() {
		setting := model_setting.GetReasoningReplaySetting()
		capacity := setting.MaxEntries
		if capacity <= 0 {
			capacity = 4096
		}
		ttlSeconds := setting.TTLSeconds
		if ttlSeconds <= 0 {
			ttlSeconds = 21600
		}
		reasoningReplayCache = cachex.NewHybridCache[ReasoningReplayEntry](cachex.HybridCacheConfig[ReasoningReplayEntry]{
			Namespace: cachex.Namespace(reasoningReplayCacheNamespace),
			Redis:     common.RDB,
			RedisEnabled: func() bool {
				return common.RedisEnabled && common.RDB != nil
			},
			RedisCodec: cachex.JSONCodec[ReasoningReplayEntry]{},
			Memory: func() *hot.HotCache[string, ReasoningReplayEntry] {
				return hot.NewHotCache[string, ReasoningReplayEntry](hot.LRU, capacity).
					WithTTL(time.Duration(ttlSeconds) * time.Second).
					WithJanitor().
					Build()
			},
		})
	})
	return reasoningReplayCache
}

func reasoningReplayModel(info *relaycommon.RelayInfo) string {
	if info == nil {
		return ""
	}
	if model := strings.TrimSpace(info.UpstreamModelName); model != "" {
		return model
	}
	if model := strings.TrimSpace(info.OriginModelName); model != "" {
		return model
	}
	switch req := info.Request.(type) {
	case *dto.GeneralOpenAIRequest:
		if req != nil {
			return strings.TrimSpace(req.Model)
		}
	case *dto.OpenAIResponsesRequest:
		if req != nil {
			return strings.TrimSpace(req.Model)
		}
	case *dto.ClaudeRequest:
		if req != nil {
			return strings.TrimSpace(req.Model)
		}
	}
	return ""
}

// ShouldReplayReasoning reports whether the gateway should remember and replay
// reasoning content for this request.
func ShouldReplayReasoning(info *relaycommon.RelayInfo) bool {
	if info == nil {
		return false
	}
	setting := model_setting.GetReasoningReplaySetting()
	if setting == nil || !setting.Enabled {
		return false
	}
	if model_setting.GetGlobalSettings().PassThroughRequestEnabled {
		return false
	}
	if info.ChannelMeta != nil && info.ChannelSetting.PassThroughBodyEnabled {
		return false
	}
	candidates := []string{
		strings.TrimSpace(info.UpstreamModelName),
		strings.TrimSpace(info.OriginModelName),
	}
	switch req := info.Request.(type) {
	case *dto.GeneralOpenAIRequest:
		if req != nil {
			candidates = append(candidates, strings.TrimSpace(req.Model))
		}
	case *dto.OpenAIResponsesRequest:
		if req != nil {
			candidates = append(candidates, strings.TrimSpace(req.Model))
		}
	case *dto.ClaudeRequest:
		if req != nil {
			candidates = append(candidates, strings.TrimSpace(req.Model))
		}
	}
	for _, model := range candidates {
		if model != "" && matchAnyModelPattern(setting.ModelPatterns, model) {
			return true
		}
	}
	return false
}

func reasoningReplayScope(info *relaycommon.RelayInfo) (string, bool) {
	if info == nil || (info.UserId == 0 && info.TokenId == 0) {
		return "", false
	}
	return fmt.Sprintf("u%d:t%d", info.UserId, info.TokenId), true
}

func normalizeReasoningReplayCallID(callID string) string {
	callID = strings.TrimSpace(callID)
	if len(callID) > reasoningReplayMaxCallIDLen {
		callID = callID[:reasoningReplayMaxCallIDLen]
	}
	return callID
}

func reasoningReplayAuditFor(info *relaycommon.RelayInfo) *relaycommon.ReasoningReplayAudit {
	if info == nil {
		return nil
	}
	if info.ReasoningReplayAudit == nil {
		info.ReasoningReplayAudit = &relaycommon.ReasoningReplayAudit{}
	}
	return info.ReasoningReplayAudit
}

func reasoningReplayMissingFallbackIsSpace(setting *model_setting.ReasoningReplaySetting) bool {
	return setting != nil && strings.EqualFold(strings.TrimSpace(setting.MissingFallback), "space")
}

// RememberReasoning stores reasoning content under every tool call id. It
// returns the number of cache entries written.
func RememberReasoning(info *relaycommon.RelayInfo, callIDs []string, reasoning string, model string) int {
	if strings.TrimSpace(reasoning) == "" || !ShouldReplayReasoning(info) {
		return 0
	}
	setting := model_setting.GetReasoningReplaySetting()
	if setting.MaxCharsPerEntry > 0 && len(reasoning) > setting.MaxCharsPerEntry {
		return 0
	}
	scope, ok := reasoningReplayScope(info)
	if !ok {
		return 0
	}
	ttlSeconds := setting.TTLSeconds
	if ttlSeconds <= 0 {
		ttlSeconds = 21600
	}
	ttl := time.Duration(ttlSeconds) * time.Second
	cache := getReasoningReplayCache()
	entry := ReasoningReplayEntry{
		Reasoning: reasoning,
		Model:     model,
		CreatedAt: time.Now().Unix(),
	}
	seen := make(map[string]struct{}, len(callIDs))
	stored := 0
	for _, rawCallID := range callIDs {
		callID := normalizeReasoningReplayCallID(rawCallID)
		if callID == "" {
			continue
		}
		if _, duplicate := seen[callID]; duplicate {
			continue
		}
		seen[callID] = struct{}{}
		if err := cache.SetWithTTL(scope+":"+callID, entry, ttl); err != nil {
			common.SysLog("reasoning replay cache store failed: " + err.Error())
			continue
		}
		stored++
	}
	if stored > 0 {
		reasoningReplayAuditFor(info).Stored += stored
	}
	return stored
}

// RecallReasoning returns the first cached reasoning text for the given tool
// call ids.
func RecallReasoning(info *relaycommon.RelayInfo, callIDs []string) (string, bool) {
	if !ShouldReplayReasoning(info) {
		return "", false
	}
	scope, ok := reasoningReplayScope(info)
	if !ok {
		return "", false
	}
	cache := getReasoningReplayCache()
	for _, rawCallID := range callIDs {
		callID := normalizeReasoningReplayCallID(rawCallID)
		if callID == "" {
			continue
		}
		entry, found, err := cache.Get(scope + ":" + callID)
		if err != nil {
			common.SysLog("reasoning replay cache read failed: " + err.Error())
			continue
		}
		if found && entry.Reasoning != "" {
			return entry.Reasoning, true
		}
	}
	return "", false
}

func chatToolCallIDs(msg *dto.Message) []string {
	if msg == nil {
		return nil
	}
	toolCalls := msg.ParseToolCalls()
	if len(toolCalls) == 0 {
		return nil
	}
	ids := make([]string, 0, len(toolCalls))
	for _, toolCall := range toolCalls {
		if id := strings.TrimSpace(toolCall.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// RememberReasoningFromChatResponse captures reasoning and tool call ids from
// a non-streaming Chat Completions response.
func RememberReasoningFromChatResponse(info *relaycommon.RelayInfo, resp *dto.OpenAITextResponse) {
	if !ShouldReplayReasoning(info) || resp == nil {
		return
	}
	model := reasoningReplayModel(info)
	for i := range resp.Choices {
		msg := &resp.Choices[i].Message
		reasoning := msg.GetReasoningContent()
		if reasoning == "" {
			continue
		}
		RememberReasoning(info, chatToolCallIDs(msg), reasoning, model)
	}
}

// ChatReasoningCapture accumulates reasoning and tool call ids from a
// streaming Chat Completions response.
type ChatReasoningCapture struct {
	info        *relaycommon.RelayInfo
	enabled     bool
	reasoning   strings.Builder
	callIDs     []string
	seenCallIDs map[string]struct{}
	completed   bool
}

func NewChatReasoningCapture(info *relaycommon.RelayInfo) *ChatReasoningCapture {
	return &ChatReasoningCapture{
		info:        info,
		enabled:     ShouldReplayReasoning(info),
		seenCallIDs: make(map[string]struct{}),
	}
}

func (c *ChatReasoningCapture) addCallID(callID string) {
	callID = strings.TrimSpace(callID)
	if callID == "" {
		return
	}
	if _, exists := c.seenCallIDs[callID]; exists {
		return
	}
	c.seenCallIDs[callID] = struct{}{}
	c.callIDs = append(c.callIDs, callID)
}

func (c *ChatReasoningCapture) ObserveChunk(chunk *dto.ChatCompletionsStreamResponse) {
	if c == nil || !c.enabled || chunk == nil {
		return
	}
	for i := range chunk.Choices {
		choice := &chunk.Choices[i]
		if reasoning := choice.Delta.GetReasoningContent(); reasoning != "" {
			c.reasoning.WriteString(reasoning)
		}
		for j := range choice.Delta.ToolCalls {
			c.addCallID(choice.Delta.ToolCalls[j].ID)
		}
		if choice.FinishReason != nil && *choice.FinishReason != "" {
			c.completed = true
		}
	}
}

func (c *ChatReasoningCapture) ObserveRawChunk(data string) {
	if c == nil || !c.enabled {
		return
	}
	var chunk dto.ChatCompletionsStreamResponse
	if err := common.UnmarshalJsonStr(data, &chunk); err != nil {
		return
	}
	c.ObserveChunk(&chunk)
}

func (c *ChatReasoningCapture) Finish() {
	if c == nil || !c.enabled || !c.completed {
		return
	}
	if c.info != nil && c.info.StreamStatus != nil && c.info.StreamStatus.ResponseFailed() {
		return
	}
	if c.reasoning.Len() == 0 || len(c.callIDs) == 0 {
		return
	}
	RememberReasoning(c.info, c.callIDs, c.reasoning.String(), reasoningReplayModel(c.info))
}

func responsesReasoningItemText(item *dto.ResponsesOutput) string {
	if item == nil {
		return ""
	}
	var content strings.Builder
	for i := range item.Content {
		part := &item.Content[i]
		if part.Type == "reasoning_text" && part.Text != "" {
			content.WriteString(part.Text)
		}
	}
	if content.Len() > 0 {
		return content.String()
	}
	var summary strings.Builder
	for i := range item.Summary {
		if item.Summary[i].Text != "" {
			summary.WriteString(item.Summary[i].Text)
		}
	}
	return summary.String()
}

func isResponsesToolCallItemType(itemType string) bool {
	return itemType == "function_call" || itemType == "custom_tool_call"
}

func responsesOutputReasoningText(output []dto.ResponsesOutput) string {
	var builder strings.Builder
	for i := range output {
		if output[i].Type != "reasoning" {
			continue
		}
		if text := responsesReasoningItemText(&output[i]); text != "" {
			builder.WriteString(text)
		}
	}
	return builder.String()
}

func responsesOutputCallIDs(output []dto.ResponsesOutput) []string {
	ids := make([]string, 0)
	for i := range output {
		if !isResponsesToolCallItemType(output[i].Type) {
			continue
		}
		if callID := strings.TrimSpace(output[i].CallId); callID != "" {
			ids = append(ids, callID)
		}
	}
	return ids
}

func isResponsesResponseFailed(resp *dto.OpenAIResponsesResponse) bool {
	if resp == nil {
		return true
	}
	if oaiErr := resp.GetOpenAIError(); oaiErr != nil && oaiErr.Type != "" {
		return true
	}
	if len(resp.Status) > 0 {
		var status string
		if err := common.Unmarshal(resp.Status, &status); err == nil {
			switch strings.ToLower(strings.TrimSpace(status)) {
			case "failed", "incomplete", "cancelled", "canceled":
				return true
			}
		}
	}
	return false
}

// RememberReasoningFromResponsesResponse captures reasoning and tool call ids
// from a non-streaming Responses response.
func RememberReasoningFromResponsesResponse(info *relaycommon.RelayInfo, resp *dto.OpenAIResponsesResponse) {
	if !ShouldReplayReasoning(info) || resp == nil || isResponsesResponseFailed(resp) {
		return
	}
	reasoning := responsesOutputReasoningText(resp.Output)
	callIDs := responsesOutputCallIDs(resp.Output)
	if reasoning == "" || len(callIDs) == 0 {
		return
	}
	RememberReasoning(info, callIDs, reasoning, reasoningReplayModel(info))
}

// ResponsesReasoningCapture accumulates reasoning and tool call ids from a
// streaming Responses response.
type ResponsesReasoningCapture struct {
	info        *relaycommon.RelayInfo
	enabled     bool
	reasoning   strings.Builder
	callIDs     []string
	seenCallIDs map[string]struct{}
	completed   bool
	failed      bool
}

func NewResponsesReasoningCapture(info *relaycommon.RelayInfo) *ResponsesReasoningCapture {
	return &ResponsesReasoningCapture{
		info:        info,
		enabled:     ShouldReplayReasoning(info),
		seenCallIDs: make(map[string]struct{}),
	}
}

func (c *ResponsesReasoningCapture) reset() {
	c.reasoning.Reset()
	c.callIDs = c.callIDs[:0]
	c.seenCallIDs = make(map[string]struct{})
}

func (c *ResponsesReasoningCapture) addCallID(callID string) {
	callID = strings.TrimSpace(callID)
	if callID == "" {
		return
	}
	if _, exists := c.seenCallIDs[callID]; exists {
		return
	}
	c.seenCallIDs[callID] = struct{}{}
	c.callIDs = append(c.callIDs, callID)
}

func (c *ResponsesReasoningCapture) observeItem(item *dto.ResponsesOutput) {
	if item == nil {
		return
	}
	switch item.Type {
	case "reasoning":
		if text := responsesReasoningItemText(item); text != "" {
			c.reasoning.WriteString(text)
		}
	case "function_call", "custom_tool_call":
		c.addCallID(item.CallId)
	}
}

func (c *ResponsesReasoningCapture) ObserveEvent(event *dto.ResponsesStreamResponse) {
	if c == nil || !c.enabled || event == nil {
		return
	}
	switch event.Type {
	case "response.failed", "response.error", "error", "response.incomplete", "response.cancelled", "response.canceled":
		c.failed = true
	case dto.ResponsesOutputTypeItemDone:
		c.observeItem(event.Item)
	case "response.completed", "response.done":
		if event.Response != nil {
			if isResponsesResponseFailed(event.Response) {
				c.failed = true
			}
			if len(event.Response.Output) > 0 {
				c.reset()
				for i := range event.Response.Output {
					c.observeItem(&event.Response.Output[i])
				}
			}
		}
		c.completed = true
	}
}

func (c *ResponsesReasoningCapture) Finish() {
	if c == nil || !c.enabled || !c.completed || c.failed {
		return
	}
	if c.info != nil && c.info.StreamStatus != nil && c.info.StreamStatus.ResponseFailed() {
		return
	}
	if c.reasoning.Len() == 0 || len(c.callIDs) == 0 {
		return
	}
	RememberReasoning(c.info, c.callIDs, c.reasoning.String(), reasoningReplayModel(c.info))
}

// ReplayReasoningForChat fills missing reasoning_content on assistant tool
// call messages from the replay cache. Existing client-provided reasoning is
// never overwritten.
func ReplayReasoningForChat(info *relaycommon.RelayInfo, req *dto.GeneralOpenAIRequest) {
	if !ShouldReplayReasoning(info) || req == nil {
		return
	}
	setting := model_setting.GetReasoningReplaySetting()
	spaceFallback := reasoningReplayMissingFallbackIsSpace(setting)
	for i := range req.Messages {
		msg := &req.Messages[i]
		if msg.Role != "assistant" || msg.GetReasoningContent() != "" {
			continue
		}
		callIDs := chatToolCallIDs(msg)
		if len(callIDs) == 0 {
			continue
		}
		if reasoning, ok := RecallReasoning(info, callIDs); ok {
			msg.ReasoningContent = &reasoning
			reasoningReplayAuditFor(info).Replayed++
			continue
		}
		reasoningReplayAuditFor(info).Missed++
		if spaceFallback {
			space := " "
			msg.ReasoningContent = &space
		}
	}
}

type responsesReplayItemMeta struct {
	Type   string `json:"type"`
	Role   string `json:"role"`
	CallID string `json:"call_id"`
}

func isResponsesAssistantStepItem(meta responsesReplayItemMeta) bool {
	switch meta.Type {
	case "reasoning", "function_call", "custom_tool_call":
		return true
	case "message", "":
		return meta.Role == "assistant"
	}
	return false
}

func normalizeResponsesReplayReasoningItem(raw json.RawMessage) (json.RawMessage, string, bool) {
	var item map[string]any
	if err := common.Unmarshal(raw, &item); err != nil {
		return raw, "", false
	}

	if content, ok := item["content"].(string); ok && content != "" {
		item["content"] = []any{map[string]any{"type": "reasoning_text", "text": content}}
		encoded, err := common.Marshal(item)
		if err != nil {
			return raw, content, false
		}
		return encoded, content, true
	}

	var contentText strings.Builder
	if content, ok := item["content"].([]any); ok {
		for _, rawPart := range content {
			part, ok := rawPart.(map[string]any)
			if !ok {
				continue
			}
			partType, _ := part["type"].(string)
			if partType != "reasoning_text" {
				continue
			}
			if text, _ := part["text"].(string); text != "" {
				contentText.WriteString(text)
			}
		}
	}
	if contentText.Len() > 0 {
		return raw, contentText.String(), false
	}

	var summaryText strings.Builder
	if summary, ok := item["summary"].([]any); ok {
		for _, rawPart := range summary {
			part, ok := rawPart.(map[string]any)
			if !ok {
				continue
			}
			if text, _ := part["text"].(string); text != "" {
				summaryText.WriteString(text)
			}
		}
	}
	if summaryText.Len() > 0 {
		text := summaryText.String()
		item["content"] = []any{map[string]any{"type": "reasoning_text", "text": text}}
		encoded, err := common.Marshal(item)
		if err != nil {
			return raw, text, false
		}
		return encoded, text, true
	}

	return raw, "", false
}

func buildResponsesReplayReasoningItem(text string) json.RawMessage {
	encoded, _ := common.Marshal(map[string]any{
		"type": "reasoning",
		"content": []any{
			map[string]any{"type": "reasoning_text", "text": text},
		},
	})
	return encoded
}

func processResponsesReplayStep(info *relaycommon.RelayInfo, step []json.RawMessage, metas []responsesReplayItemMeta, spaceFallback bool) ([]json.RawMessage, bool) {
	callIDs := make([]string, 0)
	for i := range metas {
		if !isResponsesToolCallItemType(metas[i].Type) {
			continue
		}
		if callID := strings.TrimSpace(metas[i].CallID); callID != "" {
			callIDs = append(callIDs, callID)
		}
	}
	if len(callIDs) == 0 {
		return step, false
	}

	items := make([]json.RawMessage, len(step))
	copy(items, step)
	changed := false
	validReasoningIdx := -1
	invalidReasoning := make(map[int]struct{})

	for i := range step {
		if metas[i].Type != "reasoning" {
			continue
		}
		normalized, text, normalizedChanged := normalizeResponsesReplayReasoningItem(step[i])
		if normalizedChanged {
			items[i] = normalized
			changed = true
		}
		if text != "" && validReasoningIdx == -1 {
			validReasoningIdx = i
			continue
		}
		if text == "" {
			invalidReasoning[i] = struct{}{}
		}
	}

	if validReasoningIdx >= 0 {
		if validReasoningIdx != 0 {
			validItem := items[validReasoningIdx]
			reordered := make([]json.RawMessage, 0, len(items))
			reordered = append(reordered, validItem)
			reordered = append(reordered, items[:validReasoningIdx]...)
			reordered = append(reordered, items[validReasoningIdx+1:]...)
			items = reordered
			changed = true
		}
		return items, changed
	}

	reasoning, found := RecallReasoning(info, callIDs)
	if !found && !spaceFallback {
		reasoningReplayAuditFor(info).Missed++
		return items, changed
	}
	if found {
		reasoningReplayAuditFor(info).Replayed++
	} else {
		reasoningReplayAuditFor(info).Missed++
		reasoning = " "
	}

	cleaned := make([]json.RawMessage, 0, len(items)+1)
	cleaned = append(cleaned, buildResponsesReplayReasoningItem(reasoning))
	for i := range items {
		if _, drop := invalidReasoning[i]; drop {
			continue
		}
		cleaned = append(cleaned, items[i])
	}
	return cleaned, true
}

// ReplayReasoningForResponses fills missing reasoning input items for
// assistant tool-call steps from the replay cache. Existing valid reasoning
// items are preserved and ordered before the rest of the assistant step.
func ReplayReasoningForResponses(info *relaycommon.RelayInfo, req *dto.OpenAIResponsesRequest) {
	if !ShouldReplayReasoning(info) || req == nil || len(req.Input) == 0 {
		return
	}
	if common.GetJsonType(req.Input) != "array" {
		return
	}
	var items []json.RawMessage
	if err := common.Unmarshal(req.Input, &items); err != nil {
		return
	}
	spaceFallback := reasoningReplayMissingFallbackIsSpace(model_setting.GetReasoningReplaySetting())
	metas := make([]responsesReplayItemMeta, len(items))
	for i := range items {
		_ = common.Unmarshal(items[i], &metas[i])
	}

	result := make([]json.RawMessage, 0, len(items))
	changed := false
	for i := 0; i < len(items); {
		if !isResponsesAssistantStepItem(metas[i]) {
			result = append(result, items[i])
			i++
			continue
		}
		end := i
		for end < len(items) && isResponsesAssistantStepItem(metas[end]) {
			end++
		}
		processed, stepChanged := processResponsesReplayStep(info, items[i:end], metas[i:end], spaceFallback)
		result = append(result, processed...)
		if stepChanged {
			changed = true
		}
		i = end
	}
	if !changed {
		return
	}
	encoded, err := common.Marshal(result)
	if err != nil {
		return
	}
	req.Input = encoded
}

func claudeContentReasoningText(blocks []dto.ClaudeMediaMessage) string {
	var reasoning strings.Builder
	for i := range blocks {
		block := &blocks[i]
		if block.Type == "thinking" && block.Thinking != nil {
			reasoning.WriteString(*block.Thinking)
		}
	}
	return reasoning.String()
}

func claudeContentToolUseIDs(blocks []dto.ClaudeMediaMessage) []string {
	ids := make([]string, 0)
	for i := range blocks {
		block := &blocks[i]
		if block.Type != "tool_use" {
			continue
		}
		if id := strings.TrimSpace(block.Id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// RememberReasoningFromClaudeResponse captures thinking blocks and tool_use
// ids from a non-streaming Claude Messages response.
func RememberReasoningFromClaudeResponse(info *relaycommon.RelayInfo, resp *dto.ClaudeResponse) {
	if !ShouldReplayReasoning(info) || resp == nil {
		return
	}
	if claudeErr := resp.GetClaudeError(); claudeErr != nil && claudeErr.Type != "" {
		return
	}
	reasoning := claudeContentReasoningText(resp.Content)
	callIDs := claudeContentToolUseIDs(resp.Content)
	if reasoning == "" || len(callIDs) == 0 {
		return
	}
	RememberReasoning(info, callIDs, reasoning, reasoningReplayModel(info))
}

// ClaudeReasoningCapture accumulates thinking blocks and tool_use ids from a
// streaming Claude Messages response.
type ClaudeReasoningCapture struct {
	info        *relaycommon.RelayInfo
	enabled     bool
	reasoning   strings.Builder
	callIDs     []string
	seenCallIDs map[string]struct{}
	completed   bool
	failed      bool
}

func NewClaudeReasoningCapture(info *relaycommon.RelayInfo) *ClaudeReasoningCapture {
	return &ClaudeReasoningCapture{
		info:        info,
		enabled:     ShouldReplayReasoning(info),
		seenCallIDs: make(map[string]struct{}),
	}
}

func (c *ClaudeReasoningCapture) addCallID(callID string) {
	callID = strings.TrimSpace(callID)
	if callID == "" {
		return
	}
	if _, exists := c.seenCallIDs[callID]; exists {
		return
	}
	c.seenCallIDs[callID] = struct{}{}
	c.callIDs = append(c.callIDs, callID)
}

func (c *ClaudeReasoningCapture) ObserveEvent(event *dto.ClaudeResponse) {
	if c == nil || !c.enabled || event == nil {
		return
	}
	if claudeErr := event.GetClaudeError(); claudeErr != nil && claudeErr.Type != "" {
		c.failed = true
		return
	}
	switch event.Type {
	case "content_block_start":
		if event.ContentBlock == nil {
			return
		}
		switch event.ContentBlock.Type {
		case "thinking":
			if event.ContentBlock.Thinking != nil {
				c.reasoning.WriteString(*event.ContentBlock.Thinking)
			}
		case "tool_use":
			c.addCallID(event.ContentBlock.Id)
		}
	case "content_block_delta":
		if event.Delta != nil && (event.Delta.Type == "thinking_delta" || event.Delta.Thinking != nil) && event.Delta.Thinking != nil {
			c.reasoning.WriteString(*event.Delta.Thinking)
		}
	case "message_stop":
		c.completed = true
	case "error":
		c.failed = true
	}
}

func (c *ClaudeReasoningCapture) ObserveRawEvent(data string) {
	if c == nil || !c.enabled {
		return
	}
	var event dto.ClaudeResponse
	if err := common.UnmarshalJsonStr(data, &event); err != nil {
		return
	}
	c.ObserveEvent(&event)
}

func (c *ClaudeReasoningCapture) Finish() {
	if c == nil || !c.enabled || !c.completed || c.failed {
		return
	}
	if c.info != nil && c.info.StreamStatus != nil && c.info.StreamStatus.ResponseFailed() {
		return
	}
	if c.reasoning.Len() == 0 || len(c.callIDs) == 0 {
		return
	}
	RememberReasoning(c.info, c.callIDs, c.reasoning.String(), reasoningReplayModel(c.info))
}

// ReplayReasoningForClaude inserts a missing thinking block on assistant tool
// use messages from the replay cache. Existing thinking blocks are preserved.
func ReplayReasoningForClaude(info *relaycommon.RelayInfo, req *dto.ClaudeRequest) {
	if !ShouldReplayReasoning(info) || req == nil {
		return
	}
	spaceFallback := reasoningReplayMissingFallbackIsSpace(model_setting.GetReasoningReplaySetting())
	for i := range req.Messages {
		msg := &req.Messages[i]
		if msg.Role != "assistant" {
			continue
		}
		blocks, err := msg.ParseContent()
		if err != nil || len(blocks) == 0 {
			continue
		}
		if claudeContentReasoningText(blocks) != "" {
			continue
		}
		callIDs := claudeContentToolUseIDs(blocks)
		if len(callIDs) == 0 {
			continue
		}
		if reasoning, ok := RecallReasoning(info, callIDs); ok {
			thinking := dto.ClaudeMediaMessage{Type: "thinking", Thinking: &reasoning}
			msg.Content = append([]dto.ClaudeMediaMessage{thinking}, blocks...)
			reasoningReplayAuditFor(info).Replayed++
			continue
		}
		reasoningReplayAuditFor(info).Missed++
		if spaceFallback {
			space := " "
			thinking := dto.ClaudeMediaMessage{Type: "thinking", Thinking: &space}
			msg.Content = append([]dto.ClaudeMediaMessage{thinking}, blocks...)
		}
	}
}
