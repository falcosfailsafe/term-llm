package core

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCodeModeMinimalProjectionRetainsLabelAndElapsed(t *testing.T) {
	output := ToolOutput{Content: `{"cell_id":"s3k9x","tool_call_id":"call-outer","label":"Check progress","elapsed_ms":1234,"status":"running","state_committed":false,"error":"` + strings.Repeat("x", 400) + `"}`}
	projected := ProjectCodeModeOutput(output, 250)
	var envelope CodeModeEnvelope
	if err := json.Unmarshal([]byte(projected.Content), &envelope); err != nil || envelope.Label != "Check progress" || envelope.ElapsedMS != 1234 || envelope.CellID != "s3k9x" || envelope.Error != "" {
		t.Fatalf("unexpected minimal projection %s: %v", projected.Content, err)
	}
}
