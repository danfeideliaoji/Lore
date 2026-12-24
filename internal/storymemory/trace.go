package storymemory

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

const MaxTraceBytes = 4 * 1024 * 1024

// TurnTrace is a bounded observation of public API traffic, never story context.
type TurnTrace struct {
	Version            int         `json:"version"`
	Model              string      `json:"model"`
	PlanningEnabled    bool        `json:"planning_enabled"`
	LoreQuery          string      `json:"lore_query"`
	LoreQueryTruncated bool        `json:"lore_query_truncated,omitempty"`
	EntriesScanned     int         `json:"entries_scanned"`
	Calls              []TraceCall `json:"calls"`
}
type TraceCall struct {
	Kind              string      `json:"kind"`
	Index             int         `json:"index"`
	Request           string      `json:"request"`
	RequestTruncated  bool        `json:"request_truncated,omitempty"`
	Thinking          string      `json:"thinking"`
	ThinkingTruncated bool        `json:"thinking_truncated,omitempty"`
	Response          string      `json:"response"`
	ResponseTruncated bool        `json:"response_truncated,omitempty"`
	Outcome           string      `json:"outcome"`
	Tools             []TraceTool `json:"tools,omitempty"`
}
type TraceTool struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Arguments          string `json:"arguments"`
	ArgumentsTruncated bool   `json:"arguments_truncated,omitempty"`
	Result             string `json:"result"`
	ResultTruncated    bool   `json:"result_truncated,omitempty"`
}

func validateTrace(trace *TurnTrace, execution *TurnExecution) error {
	if trace == nil {
		return nil
	}
	if trace.Version != 1 || execution == nil || trace.EntriesScanned < 0 || len(trace.Calls) < 1 || len(trace.Calls) > 13 || !utf8.ValidString(trace.Model) || len(trace.Model) > 512 || !utf8.ValidString(trace.LoreQuery) || len(trace.LoreQuery) > 32*1024 {
		return fmt.Errorf("invalid turn trace")
	}
	var requestBytes, thinkingBytes, responseBytes, argumentBytes, resultBytes, turns int
	for i, call := range trace.Calls {
		if call.Kind == "summary" {
			if i != 0 || call.Index != 0 || len(call.Tools) != 0 {
				return fmt.Errorf("invalid summary trace")
			}
		} else {
			turns++
			if call.Kind != "turn" || call.Index != turns {
				return fmt.Errorf("invalid trace call order")
			}
		}
		for _, value := range []string{call.Request, call.Thinking, call.Response, call.Outcome} {
			if !utf8.ValidString(value) {
				return fmt.Errorf("invalid trace text")
			}
		}
		if len(call.Outcome) > 128 || len(call.Tools) > 1 {
			return fmt.Errorf("invalid trace response")
		}
		requestBytes += len(call.Request)
		thinkingBytes += len(call.Thinking)
		responseBytes += len(call.Response)
		for _, tool := range call.Tools {
			if !validText(tool.ID, 128) || !validText(tool.Name, 128) {
				return fmt.Errorf("invalid trace tool")
			}
			for _, value := range []string{tool.Arguments, tool.Result} {
				if !utf8.ValidString(value) {
					return fmt.Errorf("invalid trace tool text")
				}
			}
			argumentBytes += len(tool.Arguments)
			resultBytes += len(tool.Result)
		}
	}
	if turns != execution.ModelCalls || requestBytes > 256*1024 || thinkingBytes > 64*1024 || responseBytes > 32*1024 || argumentBytes > 64*1024 || resultBytes > 16*1024 {
		return fmt.Errorf("turn trace exceeds capacity")
	}
	data, err := json.Marshal(trace)
	if err != nil || len(data) > MaxTraceBytes {
		return fmt.Errorf("turn trace exceeds capacity")
	}
	return nil
}
