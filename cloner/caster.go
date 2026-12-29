package cloner

import (
	"reflect"
	"sync"
)

// Field is one curated member a caster contributes.
type Field struct {
	// Name labels the member in the rendered output.
	Name string
	// Value is cloned like any other value (cycle detection intact).
	Value any
}

// Caster attaches curated fields to a value of a concrete type, replacing
// the default struct expansion. The returned values re-enter cloning, so
// cycle detection and caps keep applying.
type Caster func(v reflect.Value) []Field

// DebugInfo is the opt-in, per-type replacement a type implements to shape
// its own dump. godump calls exactly one method on user types: this one,
// panic-recovered.
type DebugInfo interface {
	DebugInfo() any
}

var (
	casterMu     sync.RWMutex
	typeCasters  = map[reflect.Type]Caster{}
	ifaceCasters = map[reflect.Type]Caster{}
)

// RegisterCaster registers a caster for an exact concrete type. The map is
// process-global, RWMutex-guarded, and intended for init()/startup — not
// mutated mid-flight.
func RegisterCaster(t reflect.Type, c Caster) {
	if t == nil || c == nil {
		return
	}
	casterMu.Lock()
	defer casterMu.Unlock()
	typeCasters[t] = c
}

// RegisterInterfaceCaster registers a caster for any type implementing the
// interface t. Concrete-type casters win over interface casters, and the
// most specific interface registered wins.
func RegisterInterfaceCaster(t reflect.Type, c Caster) {
	if t == nil || c == nil || t.Kind() != reflect.Interface {
		return
	}
	casterMu.Lock()
	defer casterMu.Unlock()
	ifaceCasters[t] = c
}

// casters returns a snapshot of the registered caster for typ, or nil.
func castersFor(typ reflect.Type) Caster {
	casterMu.RLock()
	defer casterMu.RUnlock()

	if c, ok := typeCasters[typ]; ok {
		return c
	}
	// Find the most specific interface implemented.
	var found Caster
	var foundType reflect.Type
	for it, c := range ifaceCasters {
		if typ.Implements(it) || (typ.Kind() != reflect.Interface &&
			reflect.PointerTo(typ).Implements(it)) {
			// More specific = the interface itself implements the other.
			if foundType == nil || (it != foundType && foundType.Implements(it)) {
				found = c
				foundType = it
			}
		}
	}
	return found
}

// applyCasters runs the registered caster for v's type, if any, wrapping the
// result in a Struct node with the caster's field names. Recursion guard:
// a caster that returns its own receiver's type re-enters cloning as a Ref.
func (st *state) applyCasters(v reflect.Value, depth int) (Node, bool) {
	typ := v.Type()

	// DebugInfo: an opt-in method call, panic-recovered, and only when the
	// value is interface-able.
	var caster Caster
	implemented := typ.Implements(debugInfoType)
	if !implemented && typ.Kind() != reflect.Interface {
		implemented = reflect.PointerTo(typ).Implements(debugInfoType)
	}

	if implemented {
		caster = func(v reflect.Value) []Field {
			var d any
			if v.CanInterface() {
				if di, ok := v.Interface().(DebugInfo); ok {
					d = di.DebugInfo()
				} else if di, ok := v.Addr().Interface().(DebugInfo); ok {
					d = di.DebugInfo()
					return []Field{{Name: "debugInfo", Value: d}}
				}
			} else if v.CanAddr() {
				if di, ok := v.Addr().Interface().(DebugInfo); ok {
					d = di.DebugInfo() // unreachable in practice, kept for clarity
				}
			}
			return []Field{{Name: "debugInfo", Value: d}}
		}
	}

	// panic recovery for the DebugInfo call itself
	defer func() {}() // replaced by the outer recovery in Clone

	if c := castersFor(typ); c != nil {
		caster = c
	}

	if caster == nil {
		return Node{}, false
	}

	// Guard: a caster already expanding this exact type must not re-run.
	if _, busy := st.active[typ]; busy {
		return Node{Kind: Ref, Ref: st.seenID(v), Type: typeName(typ)}, true
	}

	fields := safeCall(caster, v)
	if fields == nil {
		return Node{}, false
	}

	node := Node{Kind: Struct, Type: typeName(typ), Note: "cast"}
	children := make([]Node, 0, len(fields))
	for _, f := range fields {
		if st.budgetHit() {
			children = append(children, truncationMarker(len(fields), len(children), "max items"))
			break
		}
		child := st.clone(reflect.ValueOf(f.Value), depth+1)
		child.Field = f.Name
		children = append(children, child)
	}
	node.Children = children
	return node, true
}

func safeCall(c Caster, v reflect.Value) (fields []Field) {
	defer func() {
		if r := recover(); r != nil {
			fields = []Field{{Name: "error", Value: panicNote("caster", r)}}
		}
	}()
	return c(v)
}

var debugInfoType = reflect.TypeOf((*DebugInfo)(nil)).Elem()

func (st *state) seenID(v reflect.Value) uint {
	key := v.Pointer()
	if key == 0 {
		return 0
	}
	return st.seen[key]
}

// activeSet marks a type as being expanded by a caster.
func (st *state) activeSet(typ reflect.Type) func() {
	st.active[typ] = struct{}{}
	return func() { delete(st.active, typ) }
}

func castersForType(t reflect.Type) Caster { return castersFor(t) }
