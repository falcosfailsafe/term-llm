package core

import (
	"cmp"
	"slices"
	"sync"
)

// TurnContext is request-only context: what the model should know when a user
// message arrives, but the durable transcript must not store.
type TurnContext struct {
	Discovery string `json:"discovery,omitempty"` // the MCP servers tool_search can load tools from, or empty without any
	Scripts   string `json:"scripts,omitempty"`   // CodeModeRoster of the session's scripts, or empty without any
	Recall    string `json:"recall,omitempty"`    // how to search earlier messages, or empty when it can't
}

// noToolDiscovery replaces an earlier TurnContext.Discovery.
const noToolDiscovery = "tool_search is no longer available. Ignore earlier lists of the MCP servers it covered."

// Messages returns the context as developer messages.
func (c TurnContext) Messages() []Message {
	var out []Message
	for _, text := range []string{c.Discovery, c.Scripts, c.Recall} {
		if text != "" {
			out = append(out, DeveloperText(text))
		}
	}
	return out
}

func (c TurnContext) updated(news TurnContext) TurnContext {
	return TurnContext{cmp.Or(news.Discovery, c.Discovery), cmp.Or(news.Scripts, c.Scripts), cmp.Or(news.Recall, c.Recall)}
}

// SentTurnContext keeps each session's turn context where it was first sent.
// Providers cache requests by prefix: moving or updating it would make them
// process everything after it again, at cache-write prices, and makes newer
// Claude models drop their later thinking. News is therefore added at the end:
// after the latest tool result or before the next user message, whichever
// comes first. Scripts always wait for the message: until then, script results
// tell the model what changed. The zero value is ready to use.
type SentTurnContext struct {
	Records SessionRecords // lets the session's next engine repeat it too

	mu       sync.Mutex
	sessions map[string]turnContextLog
}

const turnContextRecord = "turn-context.v1"

// Insert returns messages with the context sent earlier, plus whatever in
// current the model hasn't been told. A preview leaves no trace: it doesn't
// count as sent.
func (s *SentTurnContext) Insert(sessionID string, messages []Message, current TurnContext, preview bool) []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	var prompts []string
	for _, message := range messages {
		if message.Role == RoleUser {
			prompts = append(prompts, PromptID(message))
		}
	}
	known := s.sessions[sessionID]
	if seen := known.seen(prompts); seen < len(prompts) {
		// Another engine may have sent more: before a restart, or in between.
		var saved turnContextLog
		if s.Records.Load(sessionID, turnContextRecord, &saved) && saved.seen(prompts) > seen {
			known = saved
		}
	}
	log := known.next(messages, prompts, current, preview)
	if !preview {
		if s.sessions == nil {
			s.sessions = make(map[string]turnContextLog)
		}
		s.sessions[sessionID] = log
		if !log.equal(known) {
			s.Records.Save(sessionID, turnContextRecord, log)
		}
	}
	if len(log) == 0 {
		// Without a user message there is nothing to keep the context next to.
		return WithTurnContext(messages, current.Messages())
	}
	return log.insert(messages)
}

// Reset forgets what every session was sent, except for their records.
func (s *SentTurnContext) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions = nil
}

// turnContextLog is what one session was sent, by user message.
type turnContextLog []sentTurn

type sentTurn struct {
	Prompt  string        `json:"prompt"`           // PromptID of the user message
	Context TurnContext   `json:"context,omitzero"` // sent before it
	Late    []lateContext `json:"late,omitempty"`   // sent during the turn
}

// lateContext is news sent after a tool result.
type lateContext struct {
	ToolCallID string      `json:"tool_call_id"`
	Context    TurnContext `json:"context"`
}

// seen returns how many of the prompts l has turns for.
func (l turnContextLog) seen(prompts []string) int {
	n := 0
	for n < min(len(l), len(prompts)) && l[n].Prompt == prompts[n] {
		n++
	}
	return n
}

func (l turnContextLog) equal(other turnContextLog) bool {
	return slices.EqualFunc(l, other, func(a, b sentTurn) bool {
		return a.Prompt == b.Prompt && a.Context == b.Context && slices.Equal(a.Late, b.Late)
	})
}

// told returns what the model was told last.
func (l turnContextLog) told() TurnContext {
	var told TurnContext
	for _, turn := range l {
		told = told.updated(turn.Context)
		for _, late := range turn.Late {
			told = told.updated(late.Context)
		}
	}
	return told
}

func (l turnContextLog) next(messages []Message, prompts []string, current TurnContext, preview bool) turnContextLog {
	if told := l.told(); told.Recall != "" && told.Recall != current.Recall {
		l = nil // Never leave a hint about tools that were withdrawn.
	}
	results := make(map[string]bool)
	latestResult := "" // the tool call answered since the latest prompt or reply
	for _, message := range messages {
		switch message.Role {
		case RoleUser, RoleAssistant:
			latestResult = ""
		case RoleTool:
			for _, part := range message.Parts {
				if part.ToolResult != nil && part.ToolResult.ID != "" {
					latestResult = part.ToolResult.ID
					results[latestResult] = true
				}
			}
		}
	}
	seen := l.seen(prompts)
	if !preview && seen > 0 && seen == len(prompts) && messages[len(messages)-1].Role == RoleUser {
		seen-- // The turn starts over: the script results it had are gone.
	}
	out := slices.Clone(l[:seen])
	for i, turn := range out {
		out[i].Late = slices.DeleteFunc(slices.Clone(turn.Late), func(late lateContext) bool { return !results[late.ToolCallID] })
	}
	news := current.since(out.told())
	for _, prompt := range prompts[seen:] {
		out = append(out, sentTurn{Prompt: prompt})
	}
	if seen < len(prompts) {
		// Not before earlier prompts without a turn: they were sent without this.
		out[len(out)-1].Context = news
	} else if news.Scripts = ""; seen > 0 && latestResult != "" && news != (TurnContext{}) {
		out[seen-1].Late = append(out[seen-1].Late, lateContext{latestResult, news})
	}
	return out
}

// since returns the parts of c that a model told something else must know.
func (c TurnContext) since(told TurnContext) TurnContext {
	news := func(current, told, withdrawn string) string {
		if current == "" && told != "" {
			current = withdrawn
		}
		if current == told {
			return ""
		}
		return current
	}
	return TurnContext{
		Discovery: news(c.Discovery, told.Discovery, noToolDiscovery),
		Scripts:   news(c.Scripts, told.Scripts, emptyCodeModeRoster),
		Recall:    news(c.Recall, told.Recall, ""),
	}
}

func (l turnContextLog) insert(messages []Message) []Message {
	out := make([]Message, 0, len(messages)+2)
	turn := -1
	for _, message := range messages {
		if message.Role == RoleUser {
			turn++
			out = append(out, l[turn].Context.Messages()...)
		}
		out = append(out, message)
		if message.Role != RoleTool || turn < 0 {
			continue
		}
		for _, late := range l[turn].Late {
			if slices.ContainsFunc(message.Parts, func(p Part) bool { return p.ToolResult != nil && p.ToolResult.ID == late.ToolCallID }) {
				out = append(out, late.Context.Messages()...)
			}
		}
	}
	return out
}
