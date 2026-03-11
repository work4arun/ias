package plugins

import (
	"context"
	"fmt"
	"sync"
)

// Registry is the global plugin registry.
// Plugins self-register during application startup using RegisterActivity,
// RegisterBlock, or RegisterQuestionType.
type Registry struct {
	mu            sync.RWMutex
	activities    map[string]ActivityPlugin
	blocks        map[string]BlockPlugin
	questionTypes map[string]QuestionTypePlugin
	subscribers   map[EventType][]EventSubscriber
}

// NewRegistry creates and returns an empty plugin registry.
func NewRegistry() *Registry {
	return &Registry{
		activities:    make(map[string]ActivityPlugin),
		blocks:        make(map[string]BlockPlugin),
		questionTypes: make(map[string]QuestionTypePlugin),
		subscribers:   make(map[EventType][]EventSubscriber),
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Registration
// ─────────────────────────────────────────────────────────────────────────────

// RegisterActivity adds an ActivityPlugin to the registry.
func (r *Registry) RegisterActivity(p ActivityPlugin) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	name := p.Meta().Name
	if _, exists := r.activities[name]; exists {
		return fmt.Errorf("plugins: activity %q already registered", name)
	}
	r.activities[name] = p

	// Auto-subscribe to events if the plugin supports it
	if sub, ok := p.(EventSubscriber); ok {
		r.subscribeNoLock(sub)
	}
	return nil
}

// RegisterBlock adds a BlockPlugin to the registry.
func (r *Registry) RegisterBlock(p BlockPlugin) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	name := p.Meta().Name
	if _, exists := r.blocks[name]; exists {
		return fmt.Errorf("plugins: block %q already registered", name)
	}
	r.blocks[name] = p
	if sub, ok := p.(EventSubscriber); ok {
		r.subscribeNoLock(sub)
	}
	return nil
}

// RegisterQuestionType adds a QuestionTypePlugin to the registry.
func (r *Registry) RegisterQuestionType(p QuestionTypePlugin) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	name := p.Meta().Name
	if _, exists := r.questionTypes[name]; exists {
		return fmt.Errorf("plugins: question type %q already registered", name)
	}
	r.questionTypes[name] = p
	if sub, ok := p.(EventSubscriber); ok {
		r.subscribeNoLock(sub)
	}
	return nil
}

func (r *Registry) subscribeNoLock(sub EventSubscriber) {
	for _, et := range sub.SubscribedEvents() {
		r.subscribers[et] = append(r.subscribers[et], sub)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Lookup
// ─────────────────────────────────────────────────────────────────────────────

// GetActivity returns a registered ActivityPlugin by name.
func (r *Registry) GetActivity(name string) (ActivityPlugin, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.activities[name]
	if !ok {
		return nil, fmt.Errorf("plugins: activity %q not found", name)
	}
	return p, nil
}

// GetBlock returns a registered BlockPlugin by name.
func (r *Registry) GetBlock(name string) (BlockPlugin, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.blocks[name]
	if !ok {
		return nil, fmt.Errorf("plugins: block %q not found", name)
	}
	return p, nil
}

// GetQuestionType returns a registered QuestionTypePlugin by name.
func (r *Registry) GetQuestionType(name string) (QuestionTypePlugin, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.questionTypes[name]
	if !ok {
		return nil, fmt.Errorf("plugins: question type %q not found", name)
	}
	return p, nil
}

// ListActivities returns metadata for all registered activity plugins.
func (r *Registry) ListActivities() []Metadata {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Metadata, 0, len(r.activities))
	for _, p := range r.activities {
		out = append(out, p.Meta())
	}
	return out
}

// ─────────────────────────────────────────────────────────────────────────────
// Event Bus
// ─────────────────────────────────────────────────────────────────────────────

// Publish dispatches an event to all registered subscribers (synchronously).
// For high-throughput scenarios, replace with async queue (Redis Streams, NATS).
func (r *Registry) Publish(ctx context.Context, event Event) {
	r.mu.RLock()
	subs := r.subscribers[event.Type]
	r.mu.RUnlock()

	for _, sub := range subs {
		// Each subscriber gets its own goroutine; errors are currently ignored.
		// TODO: wire in structured logging and error reporting.
		go func(s EventSubscriber) {
			_ = s.OnEvent(ctx, event)
		}(sub)
	}
}
