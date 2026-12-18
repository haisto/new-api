package oaichat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/internal/convdiag"
	relaymedia "github.com/QuantumNous/new-api/relaykit/relayconvert/internal/media"
	kitutil "github.com/QuantumNous/new-api/relaykit/relayconvert/kitutil"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"github.com/samber/lo"
)

func normalizeChatImageURLToString(v any) any {
	switch vv := v.(type) {
	case string:
		return vv
	case map[string]any:
		if url := kitutil.Interface2String(vv["url"]); url != "" {
			return url
		}
		return v
	case dto.MessageImageUrl:
		if vv.Url != "" {
			return vv.Url
		}
		return v
	case *dto.MessageImageUrl:
		if vv != nil && vv.Url != "" {
			return vv.Url
		}
		return v
	default:
		return v
	}
}

func convertChatResponseFormatToResponsesText(reqFormat *dto.ResponseFormat) json.RawMessage {
	if reqFormat == nil || strings.TrimSpace(reqFormat.Type) == "" {
		return nil
	}

	format := map[string]any{
		"type": reqFormat.Type,
	}

	if reqFormat.Type == "json_schema" && len(reqFormat.JsonSchema) > 0 {
		// Members stay raw JSON: the model fills the schema properties in
		// their order, and a decoded map would sort them.
		var chatSchema map[string]json.RawMessage
		if err := kitutil.Unmarshal(reqFormat.JsonSchema, &chatSchema); err == nil {
			for key, value := range chatSchema {
				if key == "type" {
					continue
				}
				format[key] = value
			}

			var nested map[string]json.RawMessage
			if err := kitutil.Unmarshal(chatSchema["json_schema"], &nested); err == nil && nested != nil {
				for key, value := range nested {
					if _, exists := format[key]; !exists {
						format[key] = value
					}
				}
				delete(format, "json_schema")
			}
		} else {
			format["json_schema"] = reqFormat.JsonSchema
		}
	}

	textRaw, _ := kitutil.Marshal(map[string]any{
		"format": format,
	})
	return textRaw
}

func appendAssistantReasoningInputItem(inputItems []map[string]any, msg dto.Message, role string) []map[string]any {
	if role != "assistant" {
		return inputItems
	}
	reasoning := msg.GetReasoningContent()
	if reasoning == "" {
		return inputItems
	}
	return append(inputItems, map[string]any{
		"type": "reasoning",
		"content": []map[string]any{
			{
				"type": "reasoning_text",
				"text": reasoning,
			},
		},
	})
}

func ChatCompletionsRequestToResponsesRequest(ctx context.Context, req *dto.GeneralOpenAIRequest) (*dto.OpenAIResponsesRequest, error) {
	if req == nil {
		return nil, errors.New("request is nil")
	}
	if req.Model == "" {
		return nil, errors.New("model is required")
	}
	if lo.FromPtrOr(req.N, 1) > 1 {
		return nil, fmt.Errorf("n>1 is not supported in responses compatibility mode")
	}

	var instructionsParts []string
	inputItems := make([]map[string]any, 0, len(req.Messages))
	customCallIDs := make(map[string]struct{})

	for _, msg := range req.Messages {
		role := strings.TrimSpace(msg.Role)
		if role == "" {
			continue
		}

		if role == "tool" || role == "function" {
			callID := strings.TrimSpace(msg.ToolCallId)

			var output any
			if msg.Content == nil {
				output = ""
			} else if msg.IsStringContent() {
				output = msg.StringContent()
			} else {
				if b, err := kitutil.Marshal(msg.Content); err == nil {
					output = string(b)
				} else {
					output = fmt.Sprintf("%v", msg.Content)
				}
			}

			if callID == "" {
				inputItems = append(inputItems, map[string]any{
					"role":    "user",
					"content": fmt.Sprintf("[tool_output_missing_call_id] %v", output),
				})
				continue
			}

			outputType := "function_call_output"
			if _, ok := customCallIDs[callID]; ok {
				outputType = "custom_tool_call_output"
			}
			inputItems = append(inputItems, map[string]any{
				"type":    outputType,
				"call_id": callID,
				"output":  output,
			})
			continue
		}

		// Prefer mapping system/developer messages into `instructions`.
		if role == "system" || role == "developer" {
			if msg.Content == nil {
				continue
			}
			if msg.IsStringContent() {
				if s := strings.TrimSpace(msg.StringContent()); s != "" {
					instructionsParts = append(instructionsParts, s)
				}
				continue
			}
			parts := msg.ParseContent()
			var sb strings.Builder
			for _, part := range parts {
				if part.Type == dto.ContentTypeText && strings.TrimSpace(part.Text) != "" {
					if sb.Len() > 0 {
						sb.WriteString("\n")
					}
					sb.WriteString(part.Text)
				}
			}
			if s := strings.TrimSpace(sb.String()); s != "" {
				instructionsParts = append(instructionsParts, s)
			}
			continue
		}

		item := map[string]any{
			"role": role,
		}

		if msg.Content == nil {
			item["content"] = ""
		} else if msg.IsStringContent() {
			item["content"] = msg.StringContent()
		} else {
			parts := msg.ParseContent()
			contentParts := make([]map[string]any, 0, len(parts))
			for _, part := range parts {
				switch part.Type {
				case dto.ContentTypeText:
					textType := "input_text"
					if role == "assistant" {
						textType = "output_text"
					}
					contentParts = append(contentParts, map[string]any{
						"type": textType,
						"text": part.Text,
					})
				case dto.ContentTypeImageURL:
					var sourceDetail string
					if img := part.GetImageMedia(); img != nil {
						sourceDetail = img.Detail
					}
					contentParts = append(contentParts, map[string]any{
						"type":      "input_image",
						"image_url": normalizeChatImageURLToString(part.ImageUrl),
						"detail":    relaymedia.ResponsesImageDetail(sourceDetail),
					})
				case dto.ContentTypeInputAudio:
					contentParts = append(contentParts, map[string]any{
						"type":        "input_audio",
						"input_audio": part.InputAudio,
					})
				case dto.ContentTypeFile:
					// Responses carries the file fields on the input_file part itself.
					inputFile := map[string]any{"type": "input_file"}
					if file := part.GetFile(); file != nil {
						if file.FileName != "" {
							inputFile["filename"] = file.FileName
						}
						if file.FileData != "" {
							inputFile["file_data"] = file.FileData
						}
						if file.FileId != "" {
							inputFile["file_id"] = file.FileId
						}
					}
					contentParts = append(contentParts, inputFile)
				case dto.ContentTypeVideoUrl:
					contentParts = append(contentParts, map[string]any{
						"type":      "input_video",
						"video_url": part.VideoUrl,
					})
				default:
					contentParts = append(contentParts, map[string]any{
						"type": part.Type,
					})
				}
			}
			item["content"] = contentParts
		}
		inputItems = appendAssistantReasoningInputItem(inputItems, msg, role)
		inputItems = append(inputItems, item)

		if role == "assistant" {
			for _, tc := range msg.ParseToolCalls() {
				callID := strings.TrimSpace(tc.ID)
				if callID == "" {
					continue
				}
				if tc.Type == "" || tc.Type == "function" {
					name := strings.TrimSpace(tc.Function.Name)
					if name == "" {
						continue
					}
					inputItems = append(inputItems, map[string]any{
						"type":      "function_call",
						"call_id":   tc.ID,
						"name":      name,
						"arguments": tc.Function.Arguments,
					})
					continue
				}
				if tc.Type == dto.CustomType && len(tc.Custom) > 0 {
					var custom struct {
						Name  string `json:"name"`
						Input string `json:"input"`
					}
					if err := kitutil.Unmarshal(tc.Custom, &custom); err != nil {
						continue
					}
					name := strings.TrimSpace(custom.Name)
					if name == "" {
						continue
					}
					customCallIDs[callID] = struct{}{}
					inputItems = append(inputItems, map[string]any{
						"type":    "custom_tool_call",
						"call_id": tc.ID,
						"name":    name,
						"input":   custom.Input,
					})
				}
			}
		}
	}

	inputRaw, err := kitutil.Marshal(inputItems)
	if err != nil {
		return nil, err
	}

	var instructionsRaw json.RawMessage
	if len(instructionsParts) > 0 {
		instructions := strings.Join(instructionsParts, "\n\n")
		instructionsRaw, _ = kitutil.Marshal(instructions)
	}

	var toolsRaw json.RawMessage
	if req.Tools != nil {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, tool := range req.Tools {
			switch tool.Type {
			case "function":
				tools = append(tools, map[string]any{
					"type":        "function",
					"name":        tool.Function.Name,
					"description": tool.Function.Description,
					"parameters":  tool.Function.Parameters,
				})
			case dto.CustomType:
				if len(tool.Custom) > 0 {
					var custom map[string]any
					if err := kitutil.Unmarshal(tool.Custom, &custom); err == nil && len(custom) > 0 {
						m := make(map[string]any, len(custom)+1)
... (+170 lines) [see remaining: rtk proxy git show :2:relaykit/relayconvert/internal/oai_chat/to_oai_responses_req.go | tail -n +306]
