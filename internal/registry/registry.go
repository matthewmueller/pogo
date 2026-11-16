package registry

import (
	"github.com/matthewmueller/pogo/types"
)

func New() *Registry {
	return &Registry{
		byKey: make(map[string]types.Type),
		refs:  make(map[string]*types.Ref),
	}
}

type Registry struct {
	byKey map[string]types.Type
	refs  map[string]*types.Ref
}

// Get a Ref for the user-defined type. Before the type is published, it's the
// same Ref for every call, so publishing it resolves them all.
func (r *Registry) Get(schema, name string) *types.Ref {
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
	fullName := schema + "." + name
	r.byKey[fullName] = t
	if ref, ok := r.refs[fullName]; ok {
		ref.Resolve(t)
	}
}

// Unresolved are the refs whose types were never published
func (r *Registry) Unresolved() (unresolved []*types.Ref) {
	for _, ref := range r.refs {
		if !ref.Resolved() {
			unresolved = append(unresolved, ref)
		}
	}
	return unresolved
}
