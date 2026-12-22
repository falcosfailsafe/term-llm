// Package excerpt shortens conversation history to a size budget without a model.
package excerpt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/mediatype"
)

// ToolCallSummary describes a tool call in one short line.
func ToolCallSummary(call *core.ToolCall) string {
	if call == nil {
		return ""
	}
	name := strings.TrimSpace(call.Name)
	if name == "" {
		name = "tool"
	}
	var details []string
	if info := SingleLine(call.ToolInfo); info != "" {
		details = append(details, Truncate(info, 160))
	}
	if args := compactToolArgs(call.Arguments); args != "" {
		details = append(details, args)
	}
	if len(details) == 0 {
		return name
	}
	return name + " " + strings.Join(details, " ")
}

func compactToolArgs(raw json.RawMessage) string {
	rawText := strings.TrimSpace(string(raw))
	if rawText == "" || rawText == "{}" || rawText == "null" {
		return ""
	}

	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err == nil && len(obj) > 0 {
		parts := prioritizedToolArgParts(obj)
		if len(parts) > 0 {
			return strings.Join(parts, " ")
		}
	}

	var compacted bytes.Buffer
	if err := json.Compact(&compacted, raw); err == nil {
		rawText = compacted.String()
	}
	return "args=" + Truncate(SingleLine(rawText), 240)
}

func prioritizedToolArgParts(obj map[string]any) []string {
	priorityKeys := []string{"path", "file", "filename", "directory", "cwd", "working_dir", "pattern", "query", "url", "command", "cmd", "description"}
	seen := make(map[string]bool, len(priorityKeys))
	parts := make([]string, 0, 4)
	appendKey := func(key string) {
		value, ok := obj[key]
		if !ok || seen[key] || len(parts) >= 4 {
			return
		}
		if brief := briefToolArgValue(key, value); brief != "" {
			parts = append(parts, key+"="+brief)
			seen[key] = true
		}
	}
	for _, key := range priorityKeys {
		appendKey(key)
	}
	if len(parts) >= 2 {
		return parts
	}
	keys := make([]string, 0, len(obj))
	for key := range obj {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if isVerboseToolArgKey(key) {
			continue
		}
		appendKey(key)
	}
	return parts
}

func briefToolArgValue(key string, value any) string {
	switch v := value.(type) {
	case string:
		v = SingleLine(v)
		if v == "" {
			return ""
		}
		if isVerboseToolArgKey(key) && utf8.RuneCountInString(v) > 80 {
			return fmt.Sprintf("%d chars", utf8.RuneCountInString(v))
		}
		return Truncate(v, 160)
	case float64, bool:
		return fmt.Sprintf("%v", v)
	case []any:
		if len(v) == 0 {
			return ""
		}
		return fmt.Sprintf("%d items", len(v))
	case map[string]any:
		if len(v) == 0 {
			return ""
		}
		buf, _ := json.Marshal(v)
		return Truncate(SingleLine(string(buf)), 160)
	default:
		buf, _ := json.Marshal(v)
		return Truncate(SingleLine(string(buf)), 160)
	}
}

func isVerboseToolArgKey(key string) bool {
	key = strings.ToLower(strings.TrimSpace(key))
	return key == "content" || key == "text" || key == "old_text" || key == "new_text" || strings.Contains(key, "body")
}

// Normalize unifies line endings and trims trailing whitespace.
func Normalize(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// Truncate keeps the start and end of text within maxChars, marking the cut.
func Truncate(text string, maxChars int) string {
	if maxChars <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= maxChars {
		return text
	}
	marker := "...[truncated]"
	markerRunes := []rune(marker)
	if maxChars <= len(markerRunes)+2 {
		return string(runes[:maxChars])
	}
	available := maxChars - len(markerRunes)
	head := available / 2
	tail := available - head
	return string(runes[:head]) + marker + string(runes[len(runes)-tail:])
}

// SingleLine folds text onto one line.
func SingleLine(text string) string {
	text = Normalize(text)
	text = strings.ReplaceAll(text, "\n", " ")
	for strings.Contains(text, "  ") {
		text = strings.ReplaceAll(text, "  ", " ")
	}
	return strings.TrimSpace(text)
}

// MediaSummary counts media by kind, such as "2 image(s)".
func MediaSummary(media []core.MediaArtifact) []string {
	counts := map[string]int{}
	for _, item := range media {
		mime := strings.ToLower(item.MediaType)
		switch mime {
		case "text/html":
			counts["HTML preview"]++
		case mediatype.MarkdownMIME, mediatype.PlainTextMIME:
			counts["text document"]++
		default:
			kind, _, _ := strings.Cut(mime, "/")
			counts[kind]++
		}
	}
	var details []string
	for _, kind := range []string{"image", "video", "audio", "HTML preview", "text document"} {
		if counts[kind] > 0 {
			details = append(details, fmt.Sprintf("%d %s(s)", counts[kind], kind))
		}
	}
	return details
}
