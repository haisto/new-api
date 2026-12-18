package oairesponses

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/convmeta"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/internal/convdiag"
	relaymedia "github.com/QuantumNous/new-api/relaykit/relayconvert/internal/media"
	sharedclaude "github.com/QuantumNous/new-api/relaykit/relayconvert/internal/shared/claude"
	kitutil "github.com/QuantumNous/new-api/relaykit/relayconvert/kitutil"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"github.com/QuantumNous/new-api/relaykit/types"
)

func convertOpenAIResponsesRequestToClaudeMessages(c context.Context, info convmeta.Meta, request any) (any, error) {
	responsesRequest, err := OpenAIResponsesRequestFromAny(request)
	if err != nil {
		return nil, err
	}
	return OpenAIResponsesRequestToClaudeMessages(c, info, responsesRequest)
}

func OpenAIResponsesRequestToClaudeMessages(c context.Context, info convmeta.Meta, req *dto.OpenAIResponsesRequest) (*dto.ClaudeRequest, error) {
	if req == nil {
		return nil, fmt.Errorf("request is nil")
	}
	if req.Model == "" {
		return nil, fmt.Errorf("model is required")
	}
	if err := ValidateRequestChatUnsupportedFields(req); err != nil {
		return nil, err
	}

	claudeRequest := &dto.ClaudeRequest{
		Model:       req.Model,
		Temperature: req.Temperature,
		TopP:        req.TopP,
		Stream:      req.Stream,
	}
	if req.MaxOutputTokens != nil && *req.MaxOutputTokens > 0 {
		claudeRequest.MaxTokens = kitutil.GetPointer(*req.MaxOutputTokens)
	}
	functions, err := RequestFunctionDeclarations(req.Tools)
	if err != nil {
		return nil, err
	}
	if len(functions) > 0 {
		claudeRequest.Tools = responsesFunctionDeclarationsToClaudeTools(functions)
	}

	toolChoice, err := RequestToolChoiceToChat(req.ToolChoice)
	if err != nil {
		return nil, err
	}
	if toolChoice != nil || RawJSONPresent(req.ParallelToolCalls) {
		claudeRequest.ToolChoice = sharedclaude.MapOpenAIToolChoice(toolChoice, ParallelToolCalls(req.ParallelToolCalls))
	}
	sourceReasoning, diagnostics, err := reasoning.FromOpenAIResponses(req)
	if err != nil {
		return nil, reasoning.AsClientError(err)
	}
	convdiag.Add(c, diagnostics...)
	if err := sharedclaude.ApplyReasoning(c, claudeRequest, info, sourceReasoning, true); err != nil {
		return nil, reasoning.AsClientError(err)
	}
	if claudeRequest.MaxTokens == nil {
		if defaultMaxTokens, configured := convmeta.OptionsOf(info).Claude.DefaultMaxTokensFor(claudeRequest.Model); configured {
			value := uint(defaultMaxTokens)
			claudeRequest.MaxTokens = &value
		}
	}

	systemMessages := make([]dto.ClaudeMediaMessage, 0)
	if RawJSONPresent(req.Instructions) {
		instructions, err := JSONString(req.Instructions)
		if err != nil {
			return nil, fmt.Errorf("invalid instructions: %w", err)
		}
		if strings.TrimSpace(instructions) != "" {
			systemMessages = append(systemMessages, dto.ClaudeMediaMessage{
				Type: "text",
				Text: kitutil.GetPointer(instructions),
			})
		}
	}

	inputItems, err := InputItems(req.Input)
	if err != nil {
		return nil, err
	}
	pendingReasoning := ""
	for _, item := range inputItems {
		itemType := strings.TrimSpace(kitutil.Interface2String(item["type"]))
		switch itemType {
		case ResponsesInputTypeReasoning:
			if text := responsesReasoningItemToText(item); text != "" {
				if pendingReasoning == "" {
					pendingReasoning = text
				} else {
					pendingReasoning += "\n" + text
				}
			}
			continue
		case ResponsesInputTypeFunctionCall:
			claudeRequest.Messages = appendClaudeToolUse(claudeRequest.Messages, responsesFunctionCallItemToClaudeToolUse(item))
			claudeRequest.Messages = appendPendingClaudeReasoning(claudeRequest.Messages, pendingReasoning)
			pendingReasoning = ""
		case ResponsesInputTypeCustomToolCall:
			name := responsesCallName(item)
			if name == "" {
				return nil, fmt.Errorf("custom_tool_call item is missing name")
			}
			// The custom tool is declared as a function taking one string
			// argument, so its raw input is replayed in that shape.
			claudeRequest.Messages = appendClaudeToolUse(claudeRequest.Messages, dto.ClaudeMediaMessage{
				Type:  "tool_use",
				Id:    CallID(item),
				Name:  name,
				Input: map[string]any{convmeta.CustomToolInputArgument: responsesArgumentsString(item["input"])},
			})
			claudeRequest.Messages = appendPendingClaudeReasoning(claudeRequest.Messages, pendingReasoning)
			pendingReasoning = ""
		case ResponsesInputTypeFunctionCallOutput, ResponsesInputTypeCustomToolOutput:
			pendingReasoning = ""
			claudeRequest.Messages = appendClaudeToolResult(claudeRequest.Messages, dto.ClaudeMediaMessage{
				Type:      "tool_result",
				ToolUseId: CallID(item),
				Content:   responsesToolOutputToClaude(c, item["output"]),
			})
		default:
			sourceRole := strings.TrimSpace(kitutil.Interface2String(item["role"]))
			role := responsesClaudeRole(sourceRole)
			parts, err := responsesInputContentToClaudeMediaMessages(c, item["content"])
			if err != nil {
				return nil, err
			}
			if sourceRole == "" && len(parts) == 0 {
				continue
			}
			if role != "assistant" {
				pendingReasoning = ""
			}
			if role == "system" {
				for _, part := range parts {
					if part.Type == "text" {
						systemMessages = append(systemMessages, part)
					}
				}
				continue
			}
			if len(parts) == 0 {
				parts = []dto.ClaudeMediaMessage{
					{
						Type: "text",
						Text: kitutil.GetPointer("..."),
					},
				}
			}
			claudeRequest.Messages = append(claudeRequest.Messages, dto.ClaudeMessage{
				Role:    role,
				Content: parts,
			})
			if role == "assistant" {
				claudeRequest.Messages = appendPendingClaudeReasoning(claudeRequest.Messages, pendingReasoning)
				pendingReasoning = ""
			}
		}
	}
	claudeRequest.Messages = omitTrailingAssistantText(c, claudeRequest.Messages,
		func(message dto.ClaudeMessage) bool { return message.Role == "user" },
		func(message dto.ClaudeMessage) bool {
			return message.Role == "assistant" && !slices.ContainsFunc(claudeMessageContentParts(message.Content), func(part dto.ClaudeMediaMessage) bool { return part.Type == "tool_use" })
		})

	if len(systemMessages) > 0 {
		claudeRequest.System = systemMessages
	}
	if len(claudeRequest.Messages) > 0 || len(systemMessages) > 0 {
		claudeRequest.Messages = ensureClaudeMessagesStartWithUser(claudeRequest.Messages)
	}
	// Checked last so every injection path has had its chance to satisfy the
	// required field.
	if claudeRequest.MaxTokens == nil {
		return nil, sharedclaude.ErrMissingMaxTokens
	}
	return claudeRequest, nil
}

func appendPendingClaudeReasoning(messages []dto.ClaudeMessage, reasoning string) []dto.ClaudeMessage {
	if reasoning == "" || len(messages) == 0 {
		return messages
	}
	idx := len(messages) - 1
	if messages[idx].Role != "assistant" {
		return messages
	}
	parts := claudeMessageContentParts(messages[idx].Content)
	for i := range parts {
		if parts[i].Type == "thinking" && parts[i].Thinking != nil && *parts[i].Thinking != "" {
			return messages
		}
	}
	thinking := dto.ClaudeMediaMessage{
		Type:     "thinking",
		Thinking: kitutil.GetPointer(reasoning),
	}
	messages[idx].Content = append([]dto.ClaudeMediaMessage{thinking}, parts...)
	return messages
}

func responsesFunctionDeclarationsToClaudeTools(functions []dto.FunctionRequest) []any {
	tools := make([]any, 0, len(functions))
	for _, function := range functions {
		inputSchema, _, _ := sharedclaude.FunctionParametersToInputSchema(function.Parameters)
		tools = append(tools, &dto.Tool{
			Name:        function.Name,
			Description: function.Description,
			InputSchema: inputSchema,
		})
	}
	return tools
}

func responsesInputContentToClaudeMediaMessages(c context.Context, content any) ([]dto.ClaudeMediaMessage, error) {
	contentParts, err := ContentParts(content)
	if err != nil {
		return nil, err
	}

	parts := make([]dto.ClaudeMediaMessage, 0, len(contentParts))
	for _, contentPart := range contentParts {
		partType := strings.TrimSpace(kitutil.Interface2String(contentPart["type"]))
		switch partType {
		case "input_text", "output_text", "text":
			text := kitutil.Interface2String(contentPart["text"])
			if text != "" {
				parts = append(parts, dto.ClaudeMediaMessage{
					Type: "text",
					Text: kitutil.GetPointer(text),
				})
			}
		case "input_image", "input_file", "input_audio", "input_video":
			source := ContentPartToFileSource(contentPart)
			if source == nil {
				continue
			}
			// Claude content blocks carry images, PDF documents, and text
			// documents; audio and video have no Claude block.
			reason := fmt.Sprintf("Claude Messages cannot carry %s content", partType)
			var block dto.ClaudeMediaMessage
			if partType == "input_image" || partType == "input_file" {
				base64Data, mimeType, err := relaymedia.ResolveBase64Data(c, source, "formatting Responses input for Claude")
				if err != nil {
					return nil, fmt.Errorf("get file data failed: %s", err.Error())
				}
				block, reason = sharedclaude.MediaBlock(base64Data, mimeType, partType == "input_image")
			}
			if reason != "" {
				convdiag.Add(c, types.ConversionDiagnostic{
					Code:     "unsupported_media_type",
					Path:     "input.content",
					Message:  reason + "; the part was omitted",
					Severity: types.ConversionDiagnosticError,
				})
				continue
			}
			parts = append(parts, block)
		}
	}
	return parts, nil
}

func responsesFunctionCallItemToClaudeToolUse(item map[string]any) dto.ClaudeMediaMessage {
	return dto.ClaudeMediaMessage{
		Type:  "tool_use",
		Id:    CallID(item),
		Name:  responsesCallName(item),
... (+123 lines) [see remaining: rtk proxy git show :2:relaykit/relayconvert/internal/oai_responses/to_claude_messages_req.go | tail -n +238]
