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
	mu   sync.Mutex
	last *Opened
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
