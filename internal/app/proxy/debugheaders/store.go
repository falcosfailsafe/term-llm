package debugheaders

import (
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/term-llm/term-llm/internal/fileprivacy"
)

// ErrNotSaved reports a storage failure; the previous patterns stay active.
var ErrNotSaved = errors.New("Could not save hidden header patterns; settings unchanged")

// NameStore keeps the active patterns and persists edits, one per line. No
// file means the defaults, so unedited installs follow default changes.
type NameStore struct {
	path   string
	mu     sync.Mutex // orders saves
	active atomic.Pointer[NameFilter]
}

// NameSettings is the editable list and the defaults offered for restoring it.
type NameSettings struct {
	HiddenHeaders        []string `json:"hidden_headers"`
	DefaultHiddenHeaders []string `json:"default_hidden_headers"`
}

// OpenNames never fails startup. An unusable file hides every value rather than
// falling back to defaults that may expose more than the operator chose.
func OpenNames(path string) *NameStore {
	patterns := DefaultNamePatterns()
	data, err := os.ReadFile(path)
	if err == nil {
		patterns = strings.Split(string(data), "\n")
	} else if os.IsNotExist(err) {
		err = nil
	}
	var names *NameFilter
	if err == nil {
		names, err = CompileNames(patterns)
	}
	if err != nil {
		log.Print("proxy: hidden header patterns are unusable; debug captures hide all header values until they are saved again")
		names, _ = CompileNames([]string{"."})
	}
	s := &NameStore{path: path}
	s.active.Store(names)
	return s
}

// Active returns the filter for a new capture.
func (s *NameStore) Active() *NameFilter { return s.active.Load() }

func (s *NameStore) Settings() NameSettings {
	return NameSettings{HiddenHeaders: s.Active().Patterns(), DefaultHiddenHeaders: DefaultNamePatterns()}
}

// Save validates, persists, then activates patterns.
func (s *NameStore) Save(patterns []string) error {
	names, err := CompileNames(patterns)
	if err != nil {
		return fmt.Errorf("Invalid %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Equal(names.patterns, defaultNamePatterns) {
		if err = os.Remove(s.path); os.IsNotExist(err) {
			err = nil
		}
	} else {
		err = fileprivacy.WriteFileAtomic(s.path, []byte(strings.Join(names.patterns, "\n")))
	}
	if err != nil {
		log.Printf("proxy: save hidden header patterns: %v", err)
		return ErrNotSaved
	}
	s.active.Store(names)
	return nil
}
