// Package cloner turns any Go value into a tree of Nodes: a bounded,
// deterministic, renderer-agnostic snapshot that renderers and the dump
// server consume. Cloning is read-only — no user method is invoked except
// an opt-in DebugInfo, no channel is received from, no value is mutated.
package cloner

import (
	"fmt"
	"math"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// Limits bound one clone. The zero value falls back to the defaults.
type Limits struct {
	// MaxDepth caps struct/slice/map/interface nesting. 0 = DefaultMaxDepth.
	MaxDepth int
	// MaxItems caps total nodes emitted in one clone. 0 = DefaultMaxItems.
	MaxItems int
	// MaxString caps string content and byte previews, in bytes.
	// 0 = DefaultMaxString.
	MaxString int
}

const (
	// DefaultMaxDepth is the default nesting cap.
	DefaultMaxDepth = 7
	// DefaultMaxItems is the default total-node cap.
	DefaultMaxItems = 2500
	// DefaultMaxString is the default string/preview cap, in bytes.
	DefaultMaxString = 8192
)

func (l Limits) depth() int {
	if l.MaxDepth <= 0 {
		return DefaultMaxDepth
	}
	return l.MaxDepth
}

func (l Limits) items() int {
	if l.MaxItems <= 0 {
		return DefaultMaxItems
	}
	return l.MaxItems
}

func (l Limits) str() int {
	if l.MaxString <= 0 {
		return DefaultMaxString
	}
	return l.MaxString
}

// Redaction masks fields whose names appear in the set (case-insensitive,
// exact match). A nil Redaction masks nothing.
type Redaction map[string]struct{}

// IsRedacted reports whether a field name is masked.
func (r Redaction) IsRedacted(field string) bool {
	if r == nil {
		return false
	}
	_, ok := r[strings.ToLower(field)]
	return ok
}

// FromStrings builds a Redaction from field names.
func FromStrings(fields ...string) Redaction {
	if len(fields) == 0 {
		return nil
	}
	r := make(Redaction, len(fields))
	for _, f := range fields {
		r[strings.ToLower(f)] = struct{}{}
	}
	return r
}

// state is one clone's working set: the identity map, limits, and the set
// of casters currently expanding (guards against a caster that returns its
// own receiver).
type state struct {
	limits       Limits
	redact       Redaction
	seen         map[uintptr]uint // pointer identity → id
	nextID       uint
	emittedCount int
	// active holds the types whose casters are currently being expanded.
	active map[reflect.Type]struct{}
}

// Clone walks v and returns its Node tree. Panics raised while cloning
// (user casters, DebugInfo, key formatting) are captured as notes, never
// propagated: a dump must not crash the caller.
func Clone(v any, limits Limits, redact Redaction) (n Node) {
	defer func() {
		if r := recover(); r != nil {
			n = Node{Kind: Invalid, Note: panicNote("clone", r)}
		}
	}()

	st := &state{
		limits: limits,
		redact: redact,
		seen:   make(map[uintptr]uint),
		active: make(map[reflect.Type]struct{}),
	}
	return st.clone(reflect.ValueOf(v), 0)
}

func panicNote(where string, r any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s panic: %v", where, r)
	return b.String()
}

// clone dispatches on v's kind. depth is the current nesting level.
func (st *state) clone(v reflect.Value, depth int) Node {
	if !v.IsValid() {
		return Node{Kind: Nil}
	}
	st.countNode()

	typ := v.Type()

	// Casters run first: they replace the whole expansion.
	if node, ok := st.applyCasters(v, depth); ok {
		return node
	}

	if depth >= st.limits.depth() {
		return Node{Kind: Invalid, Type: typeName(typ), Truncated: true,
			Note: fmt.Sprintf("max depth %d reached", st.limits.depth())}
	}

	switch v.Kind() {
	case reflect.Invalid:
		return Node{Kind: Nil}

	case reflect.Pointer:
		if v.IsNil() {
			return Node{Kind: Ptr, Type: typeName(typ)}
		}
		id, ref, seen := st.identity(v)
		if seen {
			return Node{Kind: Ref, Ref: ref, Type: typeName(typ)}
		}
		if id != 0 {
			node := Node{Kind: Ptr, Type: typeName(typ), ID: id}
			node.Children = []Node{st.clone(v.Elem(), depth+1)}
			return node
		}
		// Unaddressable/untracked pointer (should not happen): expand anyway.
		node := Node{Kind: Ptr, Type: typeName(typ)}
		node.Children = []Node{st.clone(v.Elem(), depth+1)}
		return node

	case reflect.Interface:
		if v.IsNil() {
			return Node{Kind: Interface, Type: typeName(typ)}
		}
		node := Node{Kind: Interface, Type: typeName(typ)}
		node.Children = []Node{st.clone(v.Elem(), depth+1)}
		return node

	case reflect.Map:
		if v.IsNil() {
			return Node{Kind: Map, Type: typeName(typ)}
		}
		id, ref, seen := st.identity(v)
		if seen {
			return Node{Kind: Ref, Ref: ref, Type: typeName(typ)}
		}
		node := Node{Kind: Map, Type: typeName(typ), ID: id, Len: v.Len()}
		node.Children = st.mapChildren(v, depth)
		return node

	case reflect.Slice:
		if v.IsNil() {
			return Node{Kind: Slice, Type: typeName(typ)}
		}
		if bytes, ok := byteSlice(v); ok {
			return st.bytesNode(Node{Kind: Slice, Type: typeName(typ),
				ID: st.track(v), Len: v.Len(), Cap: v.Cap()}, bytes)
		}
		id, ref, seen := st.identity(v)
		if seen {
			return Node{Kind: Ref, Ref: ref, Type: typeName(typ)}
		}
		node := Node{Kind: Slice, Type: typeName(typ), ID: id, Len: v.Len(), Cap: v.Cap()}
		node.Children = st.seqChildren(v, depth)
		return node

	case reflect.Array:
		if bytes, ok := byteArray(v); ok {
			return st.bytesNode(Node{Kind: Array, Type: typeName(typ),
				Len: v.Len()}, bytes)
		}
		node := Node{Kind: Array, Type: typeName(typ), Len: v.Len()}
		node.Children = st.seqChildren(v, depth)
		return node

	case reflect.Struct:
		node := Node{Kind: Struct, Type: typeName(typ)}
		node.Children = st.structChildren(v, depth)
		return node

	case reflect.Func:
		if v.IsNil() {
			return Node{Kind: Func, Type: typeName(typ)}
		}
		return Node{Kind: Func, Type: typeName(typ), ID: st.track(v),
			Value: funcDesc(v)}

	case reflect.Chan:
		if v.IsNil() {
			return Node{Kind: Chan, Type: typeName(typ)}
		}
		return Node{Kind: Chan, Type: typeName(typ), ID: st.track(v),
			Value: fmt.Sprintf("len %d, cap %d", v.Len(), v.Cap()),
			Len:   v.Len(),
			Cap:   v.Cap()}

	case reflect.String:
		return st.stringNode(v, typ)

	case reflect.Bool:
		return Node{Kind: Bool, Value: strconv.FormatBool(v.Bool())}

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return Node{Kind: Int, Type: typeName(typ), Value: strconv.FormatInt(v.Int(), 10)}

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32,
		reflect.Uint64, reflect.Uintptr:
		return Node{Kind: Uint, Type: typeName(typ), Value: strconv.FormatUint(v.Uint(), 10)}

	case reflect.Float32, reflect.Float64:
		return Node{Kind: Float, Type: typeName(typ), Value: formatFloat(v.Float())}

	case reflect.Complex64, reflect.Complex128:
		c := v.Complex()
		return Node{Kind: Float, Type: typeName(typ),
			Value: fmt.Sprintf("(%g+%gi)", real(c), imag(c))}
	}

	return Node{Kind: Invalid, Note: "unhandled kind: " + v.Kind().String()}
}

// count tracks emitted nodes; the budget check lives in budgetHit so every
// path shares it.
func (st *state) count() int {
	return st.emittedCount
}

func (st *state) budgetHit() bool {
	return st.emittedCount >= st.limits.items()
}

// countNode records one emitted node.
func (st *state) countNode() {
	st.emittedCount++
}

// identity reports the id of a reference-like value, or that it was already
// seen (ref holds the earlier id).
func (st *state) identity(v reflect.Value) (id, ref uint, seen bool) {
	key := v.Pointer()
	if key == 0 {
		return 0, 0, false
	}
	if prior, ok := st.seen[key]; ok {
		return 0, prior, true
	}
	st.nextID++
	st.seen[key] = st.nextID
	return st.nextID, 0, false
}

// track registers a func or chan value and returns its id, without a
// seen check (funcs and chans never re-expand).
func (st *state) track(v reflect.Value) uint {
	key := v.Pointer()
	if key == 0 {
		return 0
	}
	if prior, ok := st.seen[key]; ok {
		return prior
	}
	st.nextID++
	st.seen[key] = st.nextID
	return st.nextID
}

func typeName(t reflect.Type) string {
	if t == nil {
		return ""
	}
	return t.String()
}

func formatFloat(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return "+Inf"
	case math.IsInf(f, -1):
		return "-Inf"
	case math.IsNaN(f):
		return "NaN"
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}

func funcDesc(v reflect.Value) string {
	if fn := runtime.FuncForPC(v.Pointer()); fn != nil {
		return fn.Name()
	}
	return "func"
}

func (st *state) stringNode(v reflect.Value, typ reflect.Type) Node {
	s := v.String()
	max := st.limits.str()
	node := Node{Kind: String, Type: typeName(typ), Len: len(s)}
	if len(s) <= max {
		node.Value = s
		return node
	}
	node.Value = s[:max]
	node.Truncated = true
	node.Note = fmt.Sprintf("… %d more bytes", len(s)-max)
	return node
}

func (st *state) bytesNode(node Node, bytes []byte) Node {
	node.Kind = Bytes
	node.Len = len(bytes)
	max := st.limits.str()
	node.Value = previewBytes(bytes, max)
	if len(bytes) > max {
		node.Truncated = true
		node.Note = fmt.Sprintf("… %d more bytes", len(bytes)-max)
	}
	return node
}

func (st *state) seqChildren(v reflect.Value, depth int) []Node {
	n := v.Len()
	children := make([]Node, 0, min(n, 32))
	for i := 0; i < n; i++ {
		if st.budgetHit() {
			children = append(children, truncationMarker(n, len(children), "max items"))
			return children
		}
		children = append(children, st.clone(v.Index(i), depth+1))
	}
	return children
}

func (st *state) mapChildren(v reflect.Value, depth int) []Node {
	keys := make([]reflect.Value, 0, v.Len())
	iter := v.MapRange()
	for iter.Next() {
		keys = append(keys, iter.Key())
	}
	st.sortKeys(keys)

	n := len(keys)
	children := make([]Node, 0, min(n, 32))
	for _, k := range keys {
		if st.budgetHit() {
			children = append(children, truncationMarker(n, len(children), "max items"))
			return children
		}
		child := st.clone(v.MapIndex(k), depth+1)
		child.Key = st.keyText(k)
		children = append(children, child)
	}
	return children
}

// keyText renders a map key as one line of text, recovering from any panic
// a hostile key (an unexported-derived value or a panicking Stringer) raises.
func (st *state) keyText(k reflect.Value) (text string) {
	defer func() {
		if r := recover(); r != nil {
			text = panicNote("key", r)
		}
	}()
	return renderKey(k)
}

func renderKey(k reflect.Value) string {
	switch k.Kind() {
	case reflect.String:
		return k.String()
	case reflect.Bool:
		return strconv.FormatBool(k.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(k.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32,
		reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(k.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		return formatFloat(k.Float())
	case reflect.Invalid:
		return "<nil>"
	}
	// Struct/array/slice/interface keys: compact fmt form. fmt handles
	// reflect.Value operands without requiring interface-ability.
	s := fmt.Sprintf("%v", k)
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 128 {
		s = s[:128] + "…"
	}
	return s
}

// sortKeys orders map keys deterministically: by their rendered text, then
// by kind so numeric keys stay numeric ("10" after "2" among ints — text
// order keeps it stable and predictable).
func (st *state) sortKeys(keys []reflect.Value) {
	if len(keys) < 2 {
		return
	}
	type keyed struct {
		v  reflect.Value
		k  string
		kn int64
	}
	items := make([]keyed, len(keys))
	for i, k := range keys {
		items[i] = keyed{v: k, k: renderKey(k)}
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		// Numeric keys of the same class sort numerically.
		if isNumericKind(a.v.Kind()) && isNumericKind(b.v.Kind()) {
			an, aok := numericKey(a.v)
			bn, bok := numericKey(b.v)
			if aok && bok {
				return an < bn
			}
		}
		return a.k < b.k
	})
	for i := range items {
		keys[i] = items[i].v
	}
}

func isNumericKind(k reflect.Kind) bool {
	switch k {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32,
		reflect.Uint64, reflect.Uintptr, reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

func numericKey(v reflect.Value) (float64, bool) {
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(v.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32,
		reflect.Uint64, reflect.Uintptr:
		return float64(v.Uint()), true
	case reflect.Float32, reflect.Float64:
		return v.Float(), true
	}
	return 0, false
}

func (st *state) structChildren(v reflect.Value, depth int) []Node {
	typ := v.Type()
	n := typ.NumField()
	children := make([]Node, 0, min(n, 32))
	for i := 0; i < n; i++ {
		sf := typ.Field(i)
		if st.budgetHit() {
			children = append(children, truncationMarker(n, len(children), "max items"))
			return children
		}
		if st.redact.IsRedacted(sf.Name) {
			children = append(children, Node{Kind: String, Field: sf.Name,
				Value: "****", Note: "redacted"})
			continue
		}
		child := st.clone(v.Field(i), depth+1)
		child.Field = sf.Name
		children = append(children, child)
	}
	return children
}

// truncationMarker is the synthetic "… N more" child.
func truncationMarker(total, shown int, why string) Node {
	return Node{
		Kind:      String,
		Value:     fmt.Sprintf("… %d more", total-shown),
		Truncated: true,
		Note:      why,
	}
}

func byteSlice(v reflect.Value) ([]byte, bool) {
	if v.Type().Elem().Kind() == reflect.Uint8 {
		// Share the backing array read-only; the cloner never mutates.
		return v.Bytes(), true
	}
	return nil, false
}

func byteArray(v reflect.Value) ([]byte, bool) {
	if v.Type().Elem().Kind() != reflect.Uint8 {
		return nil, false
	}
	b := make([]byte, v.Len())
	reflect.Copy(reflect.ValueOf(b), v)
	return b, true
}

// previewBytes renders up to max bytes: the string itself when every rune is
// printable, hex otherwise.
func previewBytes(b []byte, max int) string {
	if len(b) > max {
		b = b[:max]
	}
	if printable(b) {
		return string(b)
	}
	const per = 16
	var sb strings.Builder
	for i := 0; i < len(b); i++ {
		if i > 0 {
			if i%per == 0 {
				sb.WriteByte('\n')
			} else {
				sb.WriteByte(' ')
			}
		}
		sb.WriteString(hexByte(b[i]))
	}
	return sb.String()
}

func hexByte(v byte) string {
	const hexdigits = "0123456789abcdef"
	return string([]byte{hexdigits[v>>4], hexdigits[v&0xf]})
}

func printable(b []byte) bool {
	for len(b) > 0 {
		r, size := decodeRune(b)
		if r < 0x20 && r != '\n' && r != '\t' {
			return false
		}
		if r == 0x7f {
			return false
		}
		b = b[size:]
	}
	return true
}

func decodeRune(b []byte) (rune, int) {
	r := rune(b[0])
	if r < 0x80 {
		return r, 1
	}
	if len(b) >= 4 && b[0]&0xF8 == 0xF0 {
		r = rune(b[0]&0x07)<<18 | rune(b[1]&0x3F)<<12 | rune(b[2]&0x3F)<<6 | rune(b[3]&0x3F)
		return r, 4
	}
	if len(b) >= 3 && b[0]&0xF0 == 0xE0 {
		r = rune(b[0]&0x0F)<<12 | rune(b[1]&0x3F)<<6 | rune(b[2]&0x3F)
		return r, 3
	}
	if len(b) >= 2 && b[0]&0xE0 == 0xC0 {
		r = rune(b[0]&0x1F)<<6 | rune(b[1]&0x3F)
		return r, 2
	}
	return utf8RuneError, 1
}

const utf8RuneError = '\uFFFD'

// min is the builtin where available (Go 1.21+); keep a local name for clarity.
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
