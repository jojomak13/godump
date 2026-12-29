package cloner

// Kind is the shape of one cloned value.
type Kind uint8

const (
	Invalid Kind = iota
	Nil
	Bool
	Int
	Uint
	Float
	String
	Bytes
	Slice
	Array
	Map
	Struct
	Func
	Chan
	Ptr
	Interface
	Ref
)

var kindNames = [...]string{
	Invalid:   "invalid",
	Nil:       "nil",
	Bool:      "bool",
	Int:       "int",
	Uint:      "uint",
	Float:     "float",
	String:    "string",
	Bytes:     "bytes",
	Slice:     "slice",
	Array:     "array",
	Map:       "map",
	Struct:    "struct",
	Func:      "func",
	Chan:      "chan",
	Ptr:       "ptr",
	Interface: "interface",
	Ref:       "ref",
}

// String implements fmt.Stringer.
func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return "unknown"
}

// MarshalJSON encodes the kind by name, keeping wire payloads readable.
func (k Kind) MarshalJSON() ([]byte, error) {
	return []byte(`"` + k.String() + `"`), nil
}

// UnmarshalJSON decodes a kind by name.
func (k *Kind) UnmarshalJSON(b []byte) error {
	s := string(b)
	if len(s) >= 2 && s[0] == '"' {
		s = s[1 : len(s)-1]
	}
	for i, name := range kindNames {
		if name == s {
			*k = Kind(i)
			return nil
		}
	}
	return &unknownKindError{s: s}
}

type unknownKindError struct{ s string }

func (e unknownKindError) Error() string {
	return "cloner: unknown node kind: " + e.s
}

// Node is one cloned value: a self-contained, renderer-agnostic snapshot.
// Trees of Nodes are the only thing renderers and the dump server ever see.
//
// A tree is safe for concurrent reads and JSON round-trips: the same struct
// is the wire payload of the dump server.
type Node struct {
	// Kind is the value's shape; see the Kind constants.
	Kind Kind `json:"kind,omitempty"`

	// Type names the value's type, e.g. "*orders.Cart" or
	// "map[string][]byte". Empty for nil and for Ref nodes.
	Type string `json:"type,omitempty"`

	// Value holds pre-formatted scalars: the bool, the number, the string
	// content, the func or chan description. Empty on composites.
	Value string `json:"value,omitempty"`

	// Children carries composite members: struct fields, map entries,
	// slice items, the pointed-to value, the dynamic value of an
	// interface. Struct and map children carry Field and Key.
	Children []Node `json:"children,omitempty"`

	// Field names the struct field a child came from.
	Field string `json:"field,omitempty"`

	// Key holds a map entry's key, rendered as text.
	Key string `json:"key,omitempty"`

	// ID is the identity handle of a first occurrence of a pointer, map,
	// slice, func, or chan value. 0 means the node carries no identity.
	ID uint `json:"id,omitempty"`

	// Ref points at an ID seen earlier in the same clone; a renderer
	// shows "&… #ID" and never re-walks the subtree.
	Ref uint `json:"ref,omitempty"`

	// Len is the real length of a slice, map, string, or chan; the buffer
	// capacity for bytes. It carries the full length even when children
	// were truncated, so a renderer can report "… 12,431 more".
	Len int `json:"len,omitempty"`

	// Cap is the capacity of a slice or the buffer of a bytes value.
	Cap int `json:"cap,omitempty"`

	// Truncated marks a node whose children or content were cut by a cap.
	Truncated bool `json:"truncated,omitempty"`

	// Note carries a caster annotation, a panic message captured while
	// cloning, or a truncation summary line.
	Note string `json:"note,omitempty"`
}
