package studio

func loreTools() []CompletionTool {
	stringsArray := func(max int) map[string]any {
		return map[string]any{"type": "array", "maxItems": max, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 120}}
	}
	return []CompletionTool{
		{Type: "function", Function: ToolFunction{Name: "list_lore_items", Description: "Browse/search enabled lore in the current bound book. keywords match literal substrings of ID, name, keys or body. index returns names/keys; full requires keywords and returns body pages. Empty filters return a paginated catalog; continue using next_offset. Read before writing prose; all lookups share the turn call budget.", Parameters: map[string]any{
			"type": "object", "additionalProperties": false, "properties": map[string]any{
				"keywords": stringsArray(8), "match": map[string]any{"type": "string", "enum": []string{"any", "all"}}, "detail": map[string]any{"type": "string", "enum": []string{"index", "full"}},
				"offset": map[string]any{"type": "integer", "minimum": 0}, "limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 20},
			},
		}}},
		{Type: "function", Function: ToolFunction{Name: "read_lore_items", Description: "Read bodies by 1..5 catalog IDs OR unique exact names, never both. Disabled items are excluded; ambiguous names require IDs. offset/length count Unicode characters within each body; continue with an item's next_offset. A partial page is not complete canon. Read before writing prose.", Parameters: map[string]any{
			"type": "object", "additionalProperties": false, "properties": map[string]any{
				"ids": stringsArray(5), "names": stringsArray(5), "offset": map[string]any{"type": "integer", "minimum": 0}, "length": map[string]any{"type": "integer", "minimum": 1, "maximum": 6000},
			},
		}}},
	}
}

func turnTools(readable bool) []CompletionTool {
	tools := []CompletionTool{submissionTool()}
	if readable {
		tools = append(tools, loreTools()...)
	}
	return tools
}
