package skills

import (
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/term-llm/term-llm/internal/llm/core"
)

// SessionContext sends the instructions of active skills that the transcript
// doesn't have: skills loaded by mentioning them in a message, and ones whose
// activation result was shortened. They go before the latest user message and
// stay there afterwards, because providers process everything after a changed
// message again. The zero value is ready to use.
type SessionContext struct {
	records  func() core.SessionRecords
	mu       sync.Mutex
	sessions map[string]*activeSkills
}

type activeSkills struct {
	instructions map[string]string // by skill, for skills activated in this process
	sent         []sentInstructions
}

type sentInstructions struct {
	Text     string `json:"text"`
	UserTurn int    `json:"user_turn"` // number of the user message they precede
	Prompt   string `json:"prompt"`    // core.PromptID of that message
}

const sessionContextRecord = "skill-context.v1"

// SetRecords lets sent instructions survive a restart.
func (c *SessionContext) SetRecords(records func() core.SessionRecords) { c.records = records }

// Activated notes the instructions of a skill that is ready to use.
func (c *SessionContext) Activated(sessionID, skill, instructions string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sessionLocked(sessionID).instructions[skill] = instructions
}

func (c *SessionContext) active(sessionID, skill string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.sessionLocked(sessionID).instructions[skill]
	return ok
}

// Reset forgets a session after its transcript changed. Instructions sent
// before a message it still has return from its record.
func (c *SessionContext) Reset(sessionID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.sessions, sessionID)
}

func (c *SessionContext) sessionLocked(sessionID string) *activeSkills {
	session := c.sessions[sessionID]
	if session == nil {
		session = &activeSkills{instructions: make(map[string]string)}
		if c.records != nil {
			c.records().Load(sessionID, sessionContextRecord, &session.sent)
		}
		if c.sessions == nil {
			c.sessions = make(map[string]*activeSkills)
		}
		c.sessions[sessionID] = session
	}
	return session
}

// Insert returns messages with those instructions, after calling load for
// skills that the latest user message mentions and aren't active yet.
func (c *SessionContext) Insert(sessionID string, messages []core.Message, load func(skill string) (string, error)) []core.Message {
	if strings.TrimSpace(sessionID) == "" {
		c.Reset(sessionID)
	}
	names, transcript := InlineSkillContext(messages)
	for _, skill := range names {
		if !c.active(sessionID, skill) {
			if instructions, err := load(skill); err == nil {
				c.Activated(sessionID, skill, instructions)
			}
		}
	}
	var prompts []string
	for _, message := range messages {
		if message.Role == core.RoleUser {
			prompts = append(prompts, core.PromptID(message))
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	session := c.sessionLocked(sessionID)
	session.sent = slices.DeleteFunc(session.sent, func(s sentInstructions) bool {
		return s.UserTurn < 1 || s.UserTurn > len(prompts) || s.Prompt != prompts[s.UserTurn-1]
	})
	added := false
	for _, skill := range slices.Sorted(maps.Keys(session.instructions)) {
		text := session.instructions[skill]
		if len(prompts) == 0 || strings.Contains(transcript, text) ||
			slices.ContainsFunc(session.sent, func(s sentInstructions) bool { return s.Text == text }) {
			continue
		}
		session.sent = append(session.sent, sentInstructions{text, len(prompts), prompts[len(prompts)-1]})
		added = true
	}
	if added && c.records != nil {
		c.records().Save(sessionID, sessionContextRecord, session.sent)
	}
	for _, s := range session.sent {
		kept := slices.ContainsFunc(messages, func(message core.Message) bool {
			return message.Role == core.RoleDeveloper && strings.Contains(core.MessageText(message), s.Text)
		})
		if !kept {
			messages = core.InsertRequestContext(messages, core.DeveloperText(s.Text), s.UserTurn)
		}
	}
	return messages
}
