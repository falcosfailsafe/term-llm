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

func codeModeRoster(cells []CodeModeCellSummary) string {
	if len(cells) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<live_code_cells>\n")
	for _, a := range cells {
		fmt.Fprintf(&b, "%s %s live=%t more_output=%t unsettled=%d\n", a.CellID, a.Status, a.Live, a.HasMoreOutput, a.UnsettledCalls)
	}
	b.WriteString("</live_code_cells>\nUp to eight live scripts per session. Use wait_script/cancel_script with these handles. Collect session recall output this turn. Other cells survive turn end; human Stop cancels all. Never replay uncertain effects.")
	return b.String()
}

// CodeModeRosterMessage describes the supplied cells to the model without labels.
func CodeModeRosterMessage(cells []CodeModeCellSummary) []Message {
	roster := codeModeRoster(cells)
	if roster == "" {
		return nil
	}
	return []Message{{Role: RoleDeveloper, Parts: []Part{{Type: PartText, Text: roster}}}}
}
