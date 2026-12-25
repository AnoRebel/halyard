package links

import "sync"

// Opened is what the window gets for a link: the parsed link, or why it
// can't be used.
type Opened struct {
	Link  *Link  `json:"link,omitempty"`
	Error string `json:"error,omitempty"`
}

// Service keeps the latest link until the window takes it: a link that
// starts the app arrives before the page has loaded.
type Service struct {
	mu     sync.Mutex
	last   *Opened
	shared Shared
}

// Open parses raw and keeps the result for Pending.
func (s *Service) Open(raw string) Opened {
	o := Opened{}
	if l, err := Parse(raw); err != nil {
		o.Error = err.Error()
	} else {
		o.Link = &l
	}
	s.mu.Lock()
	s.last = &o
	s.mu.Unlock()
	return o
}

// Pending returns the link not yet taken, once.
func (s *Service) Pending() *Opened {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.last
	s.last = nil
	return o
}

// Shared is what another app gave Halyard to send: files (as Send takes
// them), or text. Quick alone opens quick send with nothing in it yet.
type Shared struct {
	Files []string `json:"files"`
	Text  string   `json:"text"`
	To    string   `json:"to"` // the paired device it was shared to, if one was chosen
	Quick bool     `json:"quick"`
}

// Share keeps sh for quick send, after what it hasn't taken yet.
func (s *Service) Share(sh Shared) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shared.Files = append(s.shared.Files, sh.Files...)
	if sh.Text != "" {
		s.shared.Text = sh.Text
	}
	s.shared.To, s.shared.Quick = sh.To, true
}

// TakeShared returns what was shared and not yet taken, once.
func (s *Service) TakeShared() Shared {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh := s.shared
	s.shared = Shared{}
	return sh
}
