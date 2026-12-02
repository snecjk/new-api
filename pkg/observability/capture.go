package observability

import (
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// appendText walks only known text blocks. It never descends into tool arguments,
// URLs, reasoning, metadata or arbitrary nested objects.
func appendText(dst *TextCapture, content any) (skipped bool) {
	if dst == nil {
		return false
	}
	switch v := content.(type) {
	case string:
		dst.Append(v)
	case *string:
		if v != nil {
			dst.Append(*v)
		}
	case []any:
		for _, item := range v {
			block, ok := item.(map[string]any)
			if !ok {
				skipped = true
				continue
			}
			kind, _ := block["type"].(string)
			if kind == "text" || kind == "input_text" || kind == "output_text" {
				if text, ok := block["text"].(string); ok {
					dst.Append(text)
				}
			} else {
				skipped = true
			}
		}
	case []dto.MediaContent:
		for _, block := range v {
			if block.Type == dto.ContentTypeText {
				dst.Append(block.Text)
			} else {
				skipped = true
			}
		}
	case []dto.ClaudeMediaMessage:
		for _, block := range v {
			if block.Type == dto.ContentTypeText {
				dst.Append(block.GetText())
			} else {
				skipped = true
			}
		}
	case nil:
	default:
		skipped = true
	}
	return skipped
}

// appendRequest captures accepted client request text into dst. Unsupported roles
// and content kinds are skipped and reflected in capture_status.
func appendRequest(dst *TextCapture, request any) (skipped bool) {
	switch r := request.(type) {
	case *dto.GeneralOpenAIRequest:
		for _, m := range r.Messages {
			if m.Role == "user" || m.Role == "system" || m.Role == "developer" || m.Role == "assistant" {
				if appendText(dst, m.Content) {
					skipped = true
				}
				dst.Append("\n")
			} else {
				skipped = true
			}
		}
	case *dto.ClaudeRequest:
		if appendText(dst, r.System) {
			skipped = true
		}
		for _, m := range r.Messages {
			if m.Role == "user" || m.Role == "assistant" {
				if appendText(dst, m.Content) {
					skipped = true
				}
				dst.Append("\n")
			} else {
				skipped = true
			}
		}
	case *dto.GeminiChatRequest:
		if r.SystemInstructions != nil {
			if s, _, _ := appendGeminiParts(dst, r.SystemInstructions.Parts, false, false); s {
				skipped = true
			}
		}
		for _, m := range r.Contents {
			if s, _, _ := appendGeminiParts(dst, m.Parts, false, false); s {
				skipped = true
			}
		}
	case *dto.OpenAIResponsesCompactionRequest:
		dst.appendJSONText(r.Instructions)
		if appendResponsesInputRaw(dst, r.Input) {
			skipped = true
		}
	case *dto.OpenAIResponsesRequest:
		dst.appendJSONText(r.Instructions)
		if appendResponsesInputRaw(dst, r.Input) {
			skipped = true
		}
	default:
		skipped = true
	}
	return skipped
}

func appendGeminiParts(dst *TextCapture, parts []dto.GeminiPart, captureTool, captureReasoning bool) (skipped, tool, reasoning bool) {
	if dst == nil {
		return
	}
	for _, part := range parts {
		switch {
		case part.Thought:
			reasoning = true
			if captureReasoning {
				dst.Append("\n[reasoning]\n" + part.Text + "\n")
			} else {
				skipped = true
			}
		case part.FunctionCall != nil:
			tool = true
			if captureTool {
				arguments := ""
				if encoded, err := common.Marshal(part.FunctionCall.Arguments); err == nil {
					arguments = string(encoded)
				}
				dst.Append("\n[tool_call " + part.FunctionCall.FunctionName + "]\n" + arguments)
			} else {
				skipped = true
			}
		case part.FunctionResponse != nil:
			tool = true
			skipped = true
		case part.InlineData != nil || part.FileData != nil || part.ExecutableCode != nil || part.CodeExecutionResult != nil:
			skipped = true
		default:
			dst.Append(part.Text)
		}
	}
	return
}

func (a *Attempt) captureText(dst *TextCapture, content any) {
	if appendText(dst, content) {
		a.skipped = true
	}
}

func (a *Attempt) captureRequest(request any) {
	if appendRequest(a.input, request) {
		a.skipped = true
	}
}

func (a *Attempt) captureGeminiParts(dst *TextCapture, parts []dto.GeminiPart) {
	skipped, tool, reasoning := appendGeminiParts(dst, parts, a.captureToolCallsEnabled(), a.captureReasoningEnabled())
	a.skipped = a.skipped || skipped
	a.toolCalls = a.toolCalls || tool
	a.reasoning = a.reasoning || reasoning
}

func (a *Attempt) captureToolCallsEnabled() bool {
	return a.root != nil && a.root.start.CaptureContent && a.root.start.CaptureToolCalls
}

func (a *Attempt) captureReasoningEnabled() bool {
	return a.root != nil && a.root.start.CaptureContent && a.root.start.CaptureReasoning
}

func (a *Attempt) markToolCall() {
	a.toolCalls = true
	if !a.captureToolCallsEnabled() {
		a.skipped = true
	}
}

func (a *Attempt) captureToolCall(name, arguments string) {
	a.markToolCall()
	if !a.captureToolCallsEnabled() {
		return
	}
	if name != "" {
		a.output.Append("\n[tool_call " + name + "]\n")
	}
	a.output.Append(arguments)
}

func (a *Attempt) captureToolArguments(arguments string) {
	a.markToolCall()
	if a.captureToolCallsEnabled() {
		a.output.Append(arguments)
	}
}

func (a *Attempt) captureReasoningText(text string) {
	a.reasoning = true
	if !a.captureReasoningEnabled() {
		a.skipped = true
		return
	}
	if text == "" {
		return
	}
	a.output.Append("\n[reasoning]\n" + text + "\n")
}

func claudeThinkingText(block *dto.ClaudeMediaMessage) string {
	if block == nil {
		return ""
	}
	if block.Thinking != nil {
		return *block.Thinking
	}
	return block.GetText()
}

// CaptureRequest records request text on the root as soon as the request has been
// parsed, so requests rejected before an upstream attempt still carry input.
func (r *RootSpan) CaptureRequest(request any) {
	if r == nil || r.input == nil {
		return
	}
	if appendRequest(r.input, request) {
		r.inputSkipped = true
	}
}

func (a *Attempt) captureResponsesItem(itemType, name, arguments string) {
	switch itemType {
	case "function_call", "custom_tool_call", "computer_call", "local_shell_call", "mcp_call", "file_search_call", "web_search_call":
		a.captureToolCall(name, arguments)
	case "reasoning":
		a.reasoning = true
		if !a.captureReasoningEnabled() {
			a.skipped = true
		}
	default:
		a.skipped = true
	}
}

// ObserveResponse is fed parsed objects before any response conversion. Protocol
// completion is tracked even when content capture is disabled.
func (a *Attempt) ObserveResponse(response any) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ended {
		return
	}
	switch r := response.(type) {
	case *dto.ClaudeResponse:
		if r.Type == "ping" {
			return
		}
	case *dto.ChatCompletionsStreamResponse:
		if len(r.Choices) == 0 && r.Usage == nil {
			return
		}
	case *dto.ResponsesStreamResponse:
		if r.Type == "ping" {
			return
		}
	case *dto.GeminiChatResponse:
		if len(r.Candidates) == 0 && !dto.HasGeminiUsageMetadataTokens(r.GetUsageMetadata()) {
			return
		}
	}
	if a.first.IsZero() {
		a.first = time.Now()
	}
	a.observed = true
	switch r := response.(type) {
	case *dto.OpenAITextResponse:
		a.reportedUsage = r.Usage.TotalTokens > 0 || r.Usage.PromptTokens > 0 || r.Usage.CompletionTokens > 0
		a.reportedInput = r.Usage.PromptTokens
		a.reportedOutput = r.Usage.CompletionTokens
		for _, c := range r.Choices {
			a.captureText(a.output, c.Message.Content)
			for _, toolCall := range c.Message.ParseToolCalls() {
				a.captureToolCall(toolCall.Function.Name, toolCall.Function.Arguments)
			}
			a.captureReasoningText(c.Message.GetReasoningContent())
		}
		a.completed = true
	case *dto.ChatCompletionsStreamResponse:
		if r.Usage != nil && (r.Usage.PromptTokens > 0 || r.Usage.CompletionTokens > 0 || r.Usage.TotalTokens > 0) {
			a.reportedUsage = true
			a.reportedInput = r.Usage.PromptTokens
			a.reportedOutput = r.Usage.CompletionTokens
		}
		for _, c := range r.Choices {
			a.captureText(a.output, c.Delta.Content)
			for _, toolCall := range c.Delta.ToolCalls {
				a.captureToolCall(toolCall.Function.Name, toolCall.Function.Arguments)
			}
			a.captureReasoningText(c.Delta.GetReasoningContent())
			if c.FinishReason != nil && *c.FinishReason != "" {
				a.completed = true
			}
		}
	case *dto.OpenAIResponsesResponse:
		a.reportedUsage = r.Usage != nil
		if r.Usage != nil {
			a.reportedInput = r.Usage.InputTokens
			a.reportedOutput = r.Usage.OutputTokens
		}
		for _, item := range r.Output {
			if item.Type != "message" {
				a.captureResponsesItem(item.Type, item.Name, item.ArgumentsString())
				continue
			}
			for _, c := range item.Content {
				if c.Type == "output_text" {
					a.output.Append(c.Text)
				} else {
					if c.Type == "reasoning_text" {
						a.captureReasoningText(c.Text)
					} else {
						a.skipped = true
					}
				}
			}
		}
		var status string
		_ = common.Unmarshal(r.Status, &status)
		a.completed = status == "completed"
		a.protocolError = status == "failed" || status == "incomplete" || status == "cancelled" || status == "canceled"
	case *dto.ResponsesStreamResponse:
		if r.Response != nil && r.Response.Usage != nil {
			a.reportedUsage = true
			a.reportedInput = r.Response.Usage.InputTokens
			a.reportedOutput = r.Response.Usage.OutputTokens
		}
		switch r.Type {
		case "response.output_text.delta":
			a.output.Append(r.Delta)
		case "response.function_call_arguments.delta", "response.custom_tool_call_input.delta", "response.mcp_call_arguments.delta":
			a.captureToolArguments(r.Delta)
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			a.captureReasoningText(r.Delta)
		case "response.completed", "response.done":
			a.completed = true
			if r.Response != nil {
				var status string
				_ = common.Unmarshal(r.Response.Status, &status)
				if status == "failed" || status == "incomplete" || status == "cancelled" || status == "canceled" {
					a.protocolError = true
				}
			}
		case "error", "response.error", "response.failed", "response.incomplete", "response.cancelled", "response.canceled":
			a.protocolError = true
		}
	case *dto.ClaudeResponse:
		if r.Usage != nil {
			a.reportedUsage = true
			if r.Usage.InputTokens > 0 {
				a.reportedInput = r.Usage.InputTokens
			}
			if r.Usage.OutputTokens > 0 {
				a.reportedOutput = r.Usage.OutputTokens
			}
		}
		if r.Message != nil && r.Message.Usage != nil {
			a.reportedUsage = true
			a.reportedInput = r.Message.Usage.InputTokens
			a.reportedOutput = r.Message.Usage.OutputTokens
		}
		if r.Type == "message_stop" {
			a.completed = true
		}
		if r.Type == "error" {
			a.protocolError = true
		}
		if r.Type == "content_block_delta" && r.Delta != nil {
			switch r.Delta.Type {
			case "thinking_delta":
				a.captureReasoningText(claudeThinkingText(r.Delta))
			case "input_json_delta":
				arguments := ""
				if r.Delta.PartialJson != nil {
					arguments = *r.Delta.PartialJson
				}
				a.captureToolArguments(arguments)
			case "text_delta":
				a.output.Append(r.Delta.GetText())
			}
		}
		if r.Type == "content_block_start" && r.ContentBlock != nil {
			switch r.ContentBlock.Type {
			case "text":
				a.output.Append(r.ContentBlock.GetText())
			case "thinking":
				a.captureReasoningText(claudeThinkingText(r.ContentBlock))
			case "tool_use":
				arguments := ""
				if r.ContentBlock.Input != nil {
					if encoded, err := common.Marshal(r.ContentBlock.Input); err == nil {
						arguments = string(encoded)
					}
				}
				a.captureToolCall(r.ContentBlock.Name, arguments)
			}
		}
		if r.Type == "message" || r.Type == "" {
			for _, block := range r.Content {
				if block.Type == "text" {
					a.output.Append(block.GetText())
					continue
				}
				switch block.Type {
				case "thinking":
					a.captureReasoningText(claudeThinkingText(&block))
				case "tool_use":
					arguments := ""
					if block.Input != nil {
						if encoded, err := common.Marshal(block.Input); err == nil {
							arguments = string(encoded)
						}
					}
					a.captureToolCall(block.Name, arguments)
				default:
					a.skipped = true
				}
			}
			a.completed = true
		}
	case *dto.GeminiChatResponse:
		if metadata := r.GetUsageMetadata(); dto.HasGeminiUsageMetadataTokens(metadata) {
			a.reportedUsage = true
			a.reportedInput = metadata.PromptTokenCount
			a.reportedOutput = metadata.CandidatesTokenCount + metadata.ThoughtsTokenCount
		}
		for _, c := range r.Candidates {
			a.captureGeminiParts(a.output, c.Content.Parts)
			if c.FinishReason != nil && *c.FinishReason != "" {
				a.completed = true
			}
		}
	default:
		a.observed = false
		a.skipped = true
	}
}
