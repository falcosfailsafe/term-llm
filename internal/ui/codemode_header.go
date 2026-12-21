package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
	"github.com/term-llm/term-llm/internal/tools"
)

const (
	codeModeObservedIndicator = "\033[38;5;245m◌\033[0m"
	scriptHeaderSeparator     = " · "
	scriptExpandHint          = " (CTRL+e to expand)"
)

// All parts are plain until after fit has reserved space for the tool, ID and
// observation. In particular, ellipsizing an already styled title would escape
// its ANSI and corrupt the width of the header and its click target.
type scriptHeader struct {
	name, label, id, preview, status, inFlight string
	hint                                       bool
}

func newScriptHeader(seg *Segment, args codeModeArguments, target string) scriptHeader {
	h := scriptHeader{name: seg.ToolName, label: seg.scriptLabel(args), id: codeModePlain(target)}
	if seg.ToolName == tools.CodeExecToolName {
		if h.label == "" {
			h.preview = ansi.Truncate(codeModePlain(args.source), 120, "…")
		}
	} else if h.label == "" {
		h.label = codeModePlain(seg.LifecycleTargetInfo)
	}
	if r := seg.CodeMode; r != nil && r.Structured && (h.id != "" || seg.ToolName != tools.CodeExecToolName) {
		h.status = codeModeObservation(r)
		if r.InFlightCalls > 0 {
			h.inFlight = fmt.Sprintf("%d running", r.InFlightCalls)
		}
	} else if r == nil && seg.ToolStatus != ToolPending {
		h.status = "no receipt"
	}
	return h
}

func codeModePlain(s string) string {
	return strings.Join(strings.Fields(codeModeSafe(s)), " ")
}

func codeModeObservation(r *CodeModeReceipt) string {
	elapsed := codeModeElapsed(r.ElapsedMS)
	status := codeModePlain(r.Status)
	if codeModeLiveObservation(r.Status) {
		if status == "yielded" {
			status = "running"
		}
		if elapsed == "" {
			status += " when checked"
		} else {
			status += " at " + elapsed
		}
		return status
	}
	return codeModeJoin(status, elapsed)
}

func codeModeElapsed(ms *int64) string {
	if ms == nil || *ms < 0 || *ms > math.MaxInt64/int64(time.Millisecond) {
		return ""
	}
	return formatElapsed(time.Duration(*ms) * time.Millisecond)
}

func (h scriptHeader) rowParts() (before, focus, after string) {
	tail := scriptMetadata(h.status) + scriptMetadata(h.inFlight)
	meta := h.name + scriptMetadata(h.id) + scriptMetadata(h.preview) + tail
	if h.label != "" {
		if h.name == tools.CodeExecToolName {
			return "", h.label, "  " + meta
		}
		return h.name + " (", h.label, ")" + strings.TrimPrefix(meta, h.name)
	}
	if h.preview != "" {
		return h.name + scriptMetadata(h.id) + scriptHeaderSeparator, h.preview, tail
	}
	return meta, "", ""
}

func scriptMetadata(s string) string {
	if s == "" {
		return ""
	}
	return scriptHeaderSeparator + s
}

func (h scriptHeader) fit(width int, hint bool) scriptHeader {
	fixed := ansi.StringWidth(h.name + scriptMetadata(h.status))
	if fixed+ansi.StringWidth(scriptMetadata(h.id)+scriptMetadata(h.inFlight)) > width {
		h.inFlight = ""
	}
	before, focus, after := h.rowParts()
	fullWidth := ansi.StringWidth(before + focus + after)
	if fullWidth <= width {
		h.hint = hint && fullWidth+len(scriptExpandHint) <= width
		return h
	}
	room := width - ansi.StringWidth(before+after)
	h.label = truncateScriptPart(h.label, room)
	h.preview = truncateScriptPart(h.preview, room)
	// If even the fixed parts do not fit, shorten an opaque (usually legacy)
	// ID before clipping the entire line. The tool name remains recognizable.
	if ansi.StringWidth(h.id) > 5 && fixed+ansi.StringWidth(scriptMetadata(h.id)) > width {
		h.id = truncateScriptPart(h.id, width-fixed-ansi.StringWidth(scriptHeaderSeparator))
	}
	return h
}

func truncateScriptPart(s string, width int) string {
	if width < 1 {
		return ""
	}
	return ansi.Truncate(s, width, "…")
}

func codeModeMainRow(seg *Segment, args codeModeArguments, target string, width int, expanded bool, wavePos int) string {
	prefix := codeModeIndicator(seg)
	if width == 1 || width == 2 {
		return prefix
	}
	header := newScriptHeader(seg, args, target)
	if width == codeModeDisclosureWidth-1 {
		return prefix + " " + paramStyle.Render("…")
	}
	disclosure := "▸"
	if expanded {
		disclosure = "▾"
	}
	prefix += " " + paramStyle.Render(disclosure) + " "
	if width == codeModeDisclosureWidth {
		return prefix
	}
	room := codeModeInlineBytes
	if width > 0 {
		room = width - codeModeDisclosureWidth
	}
	header = header.fit(room, !expanded && seg.ToolExpandHint)
	return prefix + header.render(room, seg.ToolStatus == ToolPending, wavePos)
}

func (h scriptHeader) render(width int, pending bool, wavePos int) string {
	before, focus, after := h.rowParts()
	if ansi.StringWidth(before+focus+after) > width {
		return paramStyle.Render(ansi.Truncate(before+focus+after, width, "…"))
	}
	if h.hint {
		after += scriptExpandHint
	}
	switch {
	case pending && focus != "":
		focus = renderScriptWave(focus, wavePos)
	case pending:
		return RenderWaveText(h.name, wavePos) + paramStyle.Render(strings.TrimPrefix(before, h.name)+after)
	case h.label != "":
		focus = spawnLabelStyle.Render(focus)
	default:
		focus = paramStyle.Render(focus)
	}
	return paramStyle.Render(before) + focus + paramStyle.Render(after)
}

// Inserting style escapes inside a grapheme (e.g. a flag) can increase the
// rendered width after fitting. Move the highlight across whole clusters.
func renderScriptWave(text string, wavePos int) string {
	if wavePos < 0 {
		return RenderWaveText(text, -1)
	}
	iter := uniseg.NewGraphemes(text)
	for i := 0; iter.Next(); i++ {
		if i != wavePos {
			continue
		}
		start, end := iter.Positions()
		if iter.Next() {
			_, end = iter.Positions()
		}
		return RenderWaveText(text[:start], -1) + spawnLabelStyle.Render(text[start:end]) + RenderWaveText(text[end:], -1)
	}
	return RenderWaveText(text, -1)
}
