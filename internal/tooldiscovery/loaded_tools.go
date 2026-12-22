package tooldiscovery

import (
	"cmp"
	"slices"
	"strings"

	"github.com/term-llm/term-llm/internal/mcp"
)

// loadedToolsRecord is the core.SessionRecords entry with the tools a session
// loaded through tool_search, least recently used first. Without it a restart
// unloads them: that changes the tool list the provider cached the conversation
// with, and the model has to search again. Native discovery doesn't need it,
// because the transcript has the tools it loaded.
const loadedToolsRecord = "loaded-tools.v1"

// loadedBefore returns the tools an earlier engine loaded for a session that
// this planner doesn't know yet.
func (p *Planner) loadedBefore(sessionID, key string) []string {
	p.mu.Lock()
	known := p.sessions[key] != nil
	p.mu.Unlock()
	engine := p.currentEngine()
	if known || engine == nil {
		return nil
	}
	var names []string
	engine.SessionRecords().Load(sessionID, loadedToolsRecord, &names)
	return p.latest(names)
}

func (p *Planner) latest(names []string) []string {
	return names[max(0, len(names)-p.maxActiveTools):]
}

// reloadToolsLocked loads those tools again. Ones whose server is still
// starting follow when it is ready.
func (p *Planner) reloadToolsLocked(state *sessionState, authorized map[string]mcp.CatalogTool) {
	room := p.maxActiveTools
	for _, tool := range state.active {
		if !tool.Pinned {
			room--
		}
	}
	state.reload = slices.DeleteFunc(state.reload, func(name string) bool {
		tool, ok := authorized[name]
		if !ok {
			return false
		}
		if _, active := state.active[name]; !active && room > 0 {
			room--
			state.lastUsed++
			state.active[name] = activeToolState{
				SchemaHash:  tool.SchemaHash,
				ActivatedBy: activationReason(searchInput{ToolNames: []string{name}}),
				ActivatedAt: timeNowUTC(),
				LastUsed:    state.lastUsed,
			}
		}
		return true
	})
}

// saveLoadedTools updates the record for a run's session. Only a search calls
// it: tools also disappear when their server stops, as it does on every exit.
func (p *Planner) saveLoadedTools(runID string) {
	p.mu.Lock()
	sessionID, saved := strings.CutPrefix(p.runs[runID], "session:")
	state := p.sessions[p.runs[runID]]
	engine := p.currentEngine()
	if !saved || state == nil || engine == nil {
		p.mu.Unlock()
		return
	}
	var loaded []string
	for name, tool := range state.active {
		if isDynamicActivation(tool.ActivatedBy) {
			loaded = append(loaded, name)
		}
	}
	slices.SortFunc(loaded, func(a, b string) int {
		return cmp.Or(cmp.Compare(state.active[a].LastUsed, state.active[b].LastUsed), strings.Compare(a, b))
	})
	names := slices.Concat(state.reload, loaded)
	p.mu.Unlock()
	engine.SessionRecords().Save(sessionID, loadedToolsRecord, p.latest(names))
}
