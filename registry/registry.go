package registry

import (
	"sync"

	"github.com/matthewmueller/pogo/types"
)

func New() *Registry {
	return &Registry{
		byKey: make(map[string]types.Type),
		refs:  make(map[string]*types.Ref),
	}
}

type Registry struct {
	mu    sync.Mutex
	byKey map[string]types.Type
	refs  map[string]*types.Ref
}

// Get a shared Ref for name (always the same pointer). These are for
// user-defined types that will be resolved later.
func (r *Registry) Get(schema, name string) *types.Ref {
	r.mu.Lock()
	defer r.mu.Unlock()
	fullName := schema + "." + name
	if t, ok := r.byKey[fullName]; ok {
		ref := &types.Ref{Schema: schema, Name: name}
		ref.Resolve(t)
		return ref
	}
	if ref, ok := r.refs[fullName]; ok {
		return ref
	}
	ref := &types.Ref{Schema: schema, Name: name}
	r.refs[fullName] = ref
	return ref
}

// Publish a real type and resolve any waiting refs.
func (r *Registry) Put(schema, name string, t types.Type) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fullName := schema + "." + name
	r.byKey[fullName] = t
	if ref, ok := r.refs[fullName]; ok {
		ref.Resolve(t)
	}
}

// Unresolved returns an error if any refs are not resolved.
func (r *Registry) Unresolved() (unresolved []*types.Ref) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ref := range r.refs {
		if !ref.Resolved() {
			unresolved = append(unresolved, ref)
		}
	}
	return unresolved
}
