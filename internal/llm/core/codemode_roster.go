package core

import (
	"fmt"
	"sort"
	"strings"
)

// SortCodeModeCells orders roster entries by start time, then ID.
func SortCodeModeCells(result []CodeModeCellSummary) {
	sort.Slice(result, func(i, j int) bool {
		if result[i].StartedAt == result[j].StartedAt {
			return result[i].CellID < result[j].CellID
		}
		return result[i].StartedAt < result[j].StartedAt
	})
}

const (
	codeModeRosterOpen  = "<live_code_cells>\n"
	codeModeRosterClose = "</live_code_cells>\nStatus as of the next message; later script results and lists replace it. Up to eight live scripts per session. Use wait_script/cancel_script with these handles. Collect session recall output this turn. Other cells survive turn end; human Stop cancels all. Never replay uncertain effects."

	// emptyCodeModeRoster replaces an earlier roster once its cells are gone.
	emptyCodeModeRoster = codeModeRosterOpen + "none\n" + codeModeRosterClose
)

// CodeModeRoster describes the supplied cells to the model without labels. It
// returns nothing without cells.
func CodeModeRoster(cells []CodeModeCellSummary) string {
	if len(cells) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(codeModeRosterOpen)
	for _, a := range cells {
		fmt.Fprintf(&b, "%s %s live=%t more_output=%t unsettled=%d\n", a.CellID, a.Status, a.Live, a.HasMoreOutput, a.UnsettledCalls)
	}
	b.WriteString(codeModeRosterClose)
	return b.String()
}
