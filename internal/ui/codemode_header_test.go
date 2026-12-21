package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/term-llm/term-llm/internal/llm/core"
)

func TestScriptHeaderSamples(t *testing.T) {
	const (
		label   = "Check volume transfer progress"
		source  = "const r = await tools.read_file({path:'go.mod'}); text(r.text)"
		pending = "● ▸ "
	)
	for _, tt := range []struct {
		name, tool, label, content string
		status                     ToolStatus
		width                      int
		want                       string
	}{
		{"labelled spawn", "spawn_script", label, `{"cell_id":"s3k9x","status":"yielded","elapsed_ms":1200}`, ToolSuccess, 100, "◌ ▸ " + label + "  spawn_script · s3k9x · running at 1s"},
		{"unlabelled spawn", "spawn_script", "", `{"cell_id":"s3k9x","status":"completed","elapsed_ms":1200}`, ToolSuccess, 93, "● ▸ spawn_script · s3k9x · const r = await tools.read_file({path:'go.mod'})… · completed · 1s"},
		{"labelled pending spawn", "spawn_script", label, "", ToolPending, 100, pending + label + "  spawn_script"},
		{"unlabelled pending spawn", "spawn_script", "", "", ToolPending, 100, pending + "spawn_script · " + source},
		{"labelled failed spawn", "spawn_script", label, `{"status":"failed","error_code":"cell_id_unavailable"}`, ToolError, 100, "● ▸ " + label + "  spawn_script"},
		{"unlabelled failed spawn", "spawn_script", "", `{"status":"failed","error_code":"cell_id_unavailable"}`, ToolError, 100, "● ▸ spawn_script · " + source},
		{"labelled wait", "wait_script", label, `{"cell_id":"s3k9x","status":"completed","elapsed_ms":279800}`, ToolSuccess, 100, "● ▸ wait_script (" + label + ") · s3k9x · completed · 4m40s"},
		{"unlabelled wait", "wait_script", "", `{"cell_id":"s3k9x","status":"completed","elapsed_ms":4200}`, ToolSuccess, 100, "● ▸ wait_script · s3k9x · completed · 4s"},
		{"labelled cancel", "cancel_script", label, `{"cell_id":"s3k9x","status":"cancelling","elapsed_ms":4200}`, ToolSuccess, 100, "◌ ▸ cancel_script (" + label + ") · s3k9x · cancelling at 4s"},
		{"cancel without elapsed", "cancel_script", "", `{"cell_id":"s3k9x","status":"cancelling"}`, ToolSuccess, 100, "◌ ▸ cancel_script · s3k9x · cancelling when checked"},
		{"unlabelled cancel", "cancel_script", "", `{"cell_id":"s3k9x","status":"cancelled","elapsed_ms":4200}`, ToolSuccess, 100, "■ ▸ cancel_script · s3k9x · cancelled · 4s"},
		{"narrow wait", "wait_script", label, `{"cell_id":"s3k9x","status":"yielded","elapsed_ms":140606}`, ToolSuccess, 55, "◌ ▸ wait_script (Check vol…) · s3k9x · running at 2m21s"},
		{"narrow unlabelled spawn", "spawn_script", "", `{"cell_id":"s3k9x","status":"completed","elapsed_ms":1200}`, ToolSuccess, 55, "● ▸ spawn_script · s3k9x · const r = … · completed · 1s"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			args, _ := json.Marshal(map[string]string{"cell_id": "s3k9x", "code": source, "label": tt.label})
			call := &core.ToolCall{Name: tt.tool, Arguments: args}
			var result *core.ToolResult
			if tt.content != "" {
				result = &core.ToolResult{Content: tt.content}
			}
			got, _ := RenderCodeModeToolCall(call, result, tt.width, false, tt.status, CodeModeRenderOptions{Label: tt.label})
			header, _, _ := strings.Cut(got, "\n")
			plain := StripANSI(header)
			t.Log(plain)
			if plain != tt.want || ansi.StringWidth(header) > tt.width {
				t.Errorf("header = %q, want %q within %d columns", plain, tt.want, tt.width)
			}
			if tt.status != ToolPending && tt.label != "" && !strings.Contains(header, "\x1b[1m") {
				t.Errorf("label not styled bold: %q", header)
			}
		})
	}
}

func TestScriptHeaderWidthAndUntrustedLabels(t *testing.T) {
	const label = "Check 界界界 appended text"
	for _, id := range []string{"s3k9x", "cm_call_ABCDEFGHIJKLMNOPQRSTUVWXYZ"} {
		call := scriptTestCall("wait_script", "", id)
		receipt, _ := json.Marshal(map[string]any{"cell_id": id, "label": label, "status": "completed", "elapsed_ms": 2199})
		for width := 1; width <= 70; width++ {
			rendered, _ := RenderCodeModeToolCall(call, &core.ToolResult{Content: string(receipt)}, width, false, ToolSuccess, CodeModeRenderOptions{})
			end := ansi.StringWidth(rendered)
			if end > width || strings.ContainsAny(rendered, "\n\r") {
				t.Fatalf("width %d, ID %q: %q spans %d columns", width, id, rendered, end)
			}
			start, column, ok := ScriptHeaderSpan(rendered, width)
			if width >= 4 && (!ok || start != 0 || column != end) || width < 4 && ok {
				t.Fatalf("width %d: bad click span (%d, %d, %v) for %q", width, start, column, ok, rendered)
			}
			if width >= 46 {
				plain := StripANSI(rendered)
				if !strings.Contains(plain, "completed · 2s") || id == "s3k9x" && !strings.Contains(plain, id) {
					t.Fatalf("width %d lost reserved metadata: %q", width, plain)
				}
			}
		}
	}
	call := scriptTestCall("wait_script", "", "s3k9x")
	result := &core.ToolResult{Content: `{"cell_id":"s3k9x","status":"completed","label":"Unsafe\u001b[31m bold\nwrap\u202e"}`}
	rendered, _ := RenderCodeModeToolCall(call, result, 100, false, ToolSuccess, CodeModeRenderOptions{})
	plain := StripANSI(rendered)
	if strings.ContainsAny(rendered, "\n\r\u202e") || strings.Contains(rendered, "\x1b[31m") || strings.Contains(plain, `\x1b`) || !strings.Contains(plain, `wrap\u202e`) {
		t.Fatalf("label escaped into styling or layout: %q", rendered)
	}
}

func TestScriptObservationVocabularyInTextMode(t *testing.T) {
	for _, tt := range []struct{ status, elapsed, want string }{
		{"yielded", "", "◌ ▸ wait_script · s3k9x · running when checked"},
		{"running", `,"elapsed_ms":48298`, "◌ ▸ wait_script · s3k9x · running at 48s"},
		{"cancelling", `,"elapsed_ms":1350`, "◌ ▸ wait_script · s3k9x · cancelling at 1s"},
		{"cancelling", "", "◌ ▸ wait_script · s3k9x · cancelling when checked"},
		{"completed", "", "● ▸ wait_script · s3k9x · completed"},
		{"unknown", "", "● ▸ wait_script · s3k9x · unknown"},
	} {
		t.Run(tt.status+tt.elapsed, func(t *testing.T) {
			tracker := NewToolTracker()
			tracker.TextMode = true
			tracker.SetExpandHintShown(true)
			tracker.HandleToolStart("wait", "wait_script", "", json.RawMessage(`{"cell_id":"s3k9x"}`))
			if pending := RenderToolSegment(&tracker.Segments[0], 1, 80, false); !strings.HasPrefix(pending, WorkingCircle()) {
				t.Fatalf("expected orange working dot while the invocation is pending: %q", pending)
			}
			content := `{"cell_id":"s3k9x","status":"` + tt.status + `"` + tt.elapsed + `,"calls":[{"status":"completed"}],"has_more_output":true}`
			tracker.HandleToolEndWithResult("wait", true, "", content, nil)
			got := strings.TrimSpace(StripANSI(tracker.RenderUnflushed(80, nil, false)))
			if got != tt.want {
				t.Fatalf("collapsed: got %q, want %q", got, tt.want)
			}
			expanded := StripANSI(RenderToolSegment(&tracker.Segments[0], 1, 80, true))
			header, body, _ := strings.Cut(expanded, "\n")
			_, observation, _ := strings.Cut(header, "s3k9x · ")
			status, _, _ := strings.Cut(observation, " · ")
			if !strings.Contains(body, "1 call · more output available") || strings.Contains(body, status) || strings.Contains(header, "observed") {
				t.Fatalf("missing or repeated expanded summary: %q", expanded)
			}
		})
	}
}

func TestScriptTrackerKeepsFiveIndependentRowsInOrder(t *testing.T) {
	tracker := NewToolTracker()
	tracker.SetExpandHintShown(true)
	tracker.HandleToolStart("spawn", "spawn_script", "", json.RawMessage(`{"code":"return 1","label":"Check volume transfer progress"}`))
	tracker.HandleToolEndWithResult("spawn", true, "", `{"cell_id":"s3k9x","status":"yielded","elapsed_ms":1000}`, nil)
	initial := RenderToolSegment(&tracker.Segments[0], -1, 100, false)
	tracker.AddPreRenderedTextSegment("The transfer started.")
	for i, result := range []string{
		`{"cell_id":"s3k9x","status":"yielded","elapsed_ms":48298}`,
		`{"cell_id":"s3k9x","status":"yielded","elapsed_ms":140606}`,
		`{"cell_id":"s3k9x","status":"yielded","elapsed_ms":232837}`,
		`{"cell_id":"s3k9x","status":"completed","elapsed_ms":280000}`,
	} {
		callID := string(rune('a' + i))
		tracker.HandleToolStart(callID, "wait_script", "", json.RawMessage(`{"cell_id":"s3k9x"}`))
		tracker.HandleToolEndWithResult(callID, true, "", result, nil)
		if i == 0 {
			tracker.AddReasoningSegment("Checking again later", ReasoningSegment{})
		}
	}
	var hits []ScriptHeaderHit
	got := StripANSI(tracker.RenderUnflushedWithImageRendererAndScripts(100, nil, false, nil, &ScriptRenderOptions{Width: 100, Hits: &hits}))
	if len(hits) != 5 || initial != RenderToolSegment(&tracker.Segments[0], -1, 100, false) {
		t.Fatalf("later results rewrote, folded or hid a row: %q (hits: %+v)", got, hits)
	}
	for _, want := range []string{"◌ ▸ Check volume transfer progress  spawn_script · s3k9x · running at 1s", "The transfer started.", "◌ ▸ wait_script (Check volume transfer progress) · s3k9x · running at 48s", "Checking again later", "◌ ▸ wait_script (Check volume transfer progress) · s3k9x · running at 2m21s", "◌ ▸ wait_script (Check volume transfer progress) · s3k9x · running at 3m53s", "● ▸ wait_script (Check volume transfer progress) · s3k9x · completed · 4m40s"} {
		_, tail, ok := strings.Cut(got, want)
		if !ok {
			t.Fatalf("missing or reordered %q in %q", want, got)
		}
		got = tail
	}
}

func TestScriptTrackerLabelEvidence(t *testing.T) {
	tracker := NewToolTracker()
	tracker.SetExpandHintShown(true)
	tracker.SetScriptLabels(ScriptLabels{}, func() []core.CodeModeCellSummary {
		return []core.CodeModeCellSummary{
			{CellID: "s3k9x", Label: "Roster label"}, {CellID: "s4k9x", Label: "Forbidden fallback"},
		}
	})
	start := func(callID, tool, args string) { tracker.HandleToolStart(callID, tool, "", json.RawMessage(args)) }
	end := func(callID, result string) { tracker.HandleToolEndWithResult(callID, true, "", result, nil) }
	check := func(callID, want string) {
		t.Helper()
		seg := FindSegmentByCallID(tracker, callID)
		if got := StripANSI(RenderToolSegment(seg, -1, 100, false)); !strings.Contains(got, want) {
			t.Fatalf("%s: got %q, want %q", callID, got, want)
		}
	}
	start("early-wait", "wait_script", `{"cell_id":"s3k9x"}`)
	check("early-wait", "wait_script (Roster label) · s3k9x")
	start("later-spawn", "spawn_script", `{"label":"Same label"}`)
	end("later-spawn", `{"cell_id":"s3k9x","status":"yielded"}`)
	end("early-wait", `{"cell_id":"s3k9x","status":"unknown"}`)
	check("early-wait", "wait_script · s3k9x · unknown")
	start("other-spawn", "spawn_script", `{"label":"Same label"}`)
	end("other-spawn", `{"cell_id":"s9k9x","status":"completed"}`)
	check("later-spawn", "Same label  spawn_script · s3k9x")
	check("other-spawn", "Same label  spawn_script · s9k9x")
	start("later-wait", "wait_script", `{"cell_id":"s3k9x"}`)
	check("later-wait", "wait_script (Same label) · s3k9x")
	end("later-wait", `{"cell_id":"s3k9x","status":"completed","label":"Own receipt"}`)
	check("later-wait", "wait_script (Own receipt) · s3k9x · completed")
	start("unnamed-spawn", "spawn_script", `{"label":"bad\nargument"}`)
	end("unnamed-spawn", `{"cell_id":"s4k9x","status":"yielded"}`)
	start("unnamed-cancel", "cancel_script", `{"cell_id":"s4k9x"}`)
	check("unnamed-cancel", "cancel_script · s4k9x")
	end("unnamed-cancel", `{"cell_id":"s4k9x","status":"cancelled"}`)
	check("unnamed-cancel", "cancel_script · s4k9x · cancelled")
}

func TestPendingScriptLabelWaveKeepsVisualWidth(t *testing.T) {
	seg := &Segment{ToolName: "spawn_script", ToolStatus: ToolPending, ToolArgs: json.RawMessage(`{"label":"🇦🇺🇬🇧 Check progress"}`)}
	for width := 17; width <= 34; width++ {
		for wave := 0; wave < 8; wave++ {
			got := RenderToolSegment(seg, wave, width, false)
			if ansi.StringWidth(got) > width {
				t.Fatalf("wave %d width %d overflows: %q", wave, width, got)
			}
		}
	}
}
