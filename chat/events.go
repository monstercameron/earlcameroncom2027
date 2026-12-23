//go:build !js || !wasm

package chat

// Event says that something changed, so that open pages can catch up. Kind
// is list (the chats), shelf (projects, canvases, settings and so on), chat
// (the messages of Conv), start or end (a reply in Conv).
type Event struct {
	Kind, Conv  string
	Title, Text string // of a reply that ended
	Status      string
	Quiet       bool   // a task that had nothing new to tell
	Entry, Book string // what a reminder is for: an entry of the notebook, and its kind
}

// Listen returns every event from now on, until stop is called. A listener
// that falls far behind misses some; every page also reloads when it
// connects again.
func (c *Chat) Listen() (events <-chan Event, stop func()) {
	ch := make(chan Event, 128)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ears == nil {
		c.ears = map[chan Event]bool{}
	}
	c.ears[ch] = true
	return ch, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.ears, ch)
	}
}

// Tell sends an event to every open page.
func (c *Chat) Tell(e Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for ch := range c.ears {
		select {
		case ch <- e:
		default:
		}
	}
}
