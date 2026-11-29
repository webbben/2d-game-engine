package datamanager

import (
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/utils"
)

// A Registry is a single store in the Datamanager. Meant to be flexible and reusable for any type we'd store in Datamanager.
type Registry[K comparable, V any] struct {
	name       string
	items      map[K]V
	keyOf      func(V) K
	beforeLoad func(V) error
}

func NewRegistry[K comparable, V any](
	name string,
	keyOf func(V) K,
	beforeLoad func(V) error,
) Registry[K, V] {
	utils.PanicAssert(name != "", "name was empty")
	utils.PanicAssert(keyOf != nil, "keyOf was nil")

	return Registry[K, V]{
		name:       name,
		items:      make(map[K]V),
		keyOf:      keyOf,
		beforeLoad: beforeLoad,
	}
}

func (r *Registry[K, V]) isZeroKey(k K) bool {
	var zero K
	return k == zero
}

func (r *Registry[K, V]) Load(v V) {
	key := r.keyOf(v)
	if r.isZeroKey(key) {
		logz.Panicln("Registry", r.name, "load had empty key")
	}

	if r.beforeLoad != nil {
		if err := r.beforeLoad(v); err != nil {
			logz.Panicln("Registry", r.name, "beforeLoad returned an error:", err)
		}
	}

	if _, exists := r.items[key]; exists {
		logz.Panicln("Registry", r.name, "duplicate key:", key)
	}

	r.items[key] = v
}

func (r *Registry[K, V]) Lookup(k K) (V, bool) {
	var zero V

	if r.isZeroKey(k) {
		return zero, false
	}

	v, exists := r.items[k]
	return v, exists
}

func (r *Registry[K, V]) Get(k K) V {
	v, exists := r.Lookup(k)
	if !exists {
		logz.Panicln("Registry", r.name, "key not found:", k)
	}
	return v
}

func (r *Registry[K, V]) Exists(k K) bool {
	_, exists := r.items[k]
	return exists
}

func (r *Registry[K, V]) Remove(k K) bool {
	if !r.Exists(k) {
		return false
	}

	delete(r.items, k)
	return true
}

func (r *Registry[K, V]) All() map[K]V {
	return r.items
}

func (r *Registry[K, V]) Len() int {
	return len(r.items)
}
