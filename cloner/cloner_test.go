package cloner_test

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jojomak13/godump/cloner"
)

// find returns the first node whose Field matches, anywhere in the tree.
func find(t *testing.T, n cloner.Node, field string) cloner.Node {
	t.Helper()
	if n.Field == field {
		return n
	}
	for _, c := range n.Children {
		if got := find(t, c, field); got.Kind != cloner.Invalid || got.Field == field {
			return got
		}
	}
	return cloner.Node{}
}

func TestScalars(t *testing.T) {
	tests := []struct {
		name  string
		value any
		kind  cloner.Kind
		text  string
	}{
		{"nil", nil, cloner.Nil, ""},
		{"bool true", true, cloner.Bool, "true"},
		{"bool false", false, cloner.Bool, "false"},
		{"int", 42, cloner.Int, "42"},
		{"negative int", -7, cloner.Int, "-7"},
		{"uint", uint(7), cloner.Uint, "7"},
		{"float", 3.14, cloner.Float, "3.14"},
		{"float inf", inf(), cloner.Float, "+Inf"},
		{"float nan", nan(), cloner.Float, "NaN"},
		{"string", "hello", cloner.String, "hello"},
		{"empty string", "", cloner.String, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := cloner.Clone(tt.value, cloner.Limits{}, nil)
			if n.Kind != tt.kind {
				t.Fatalf("kind = %v, want %v", n.Kind, tt.kind)
			}
			if n.Value != tt.text {
				t.Fatalf("value = %q, want %q", n.Value, tt.text)
			}
		})
	}
}

func inf() float64 { return math.Inf(1) }
func nan() float64 { return math.NaN() }

func TestUnexportedFieldsShown(t *testing.T) {
	type withHidden struct {
		Public  string
		hidden  string
		nested  struct{ Inner string }
		private map[string]int
	}
	v := withHidden{Public: "p", hidden: "h"}
	v.private = map[string]int{"one": 1}

	n := cloner.Clone(v, cloner.Limits{}, nil)
	if n.Kind != cloner.Struct {
		t.Fatalf("kind = %v, want struct", n.Kind)
	}
	var sawHidden, sawPrivate, sawPublic bool
	for _, c := range n.Children {
		switch c.Field {
		case "Public":
			sawPublic = true
		case "hidden":
			sawHidden = c.Value == "h"
		case "private":
			sawPrivate = c.Kind == cloner.Map
		}
	}
	if !sawPublic || !sawHidden || !sawPrivate {
		t.Fatalf("missing fields: public=%v hidden=%v private=%v", sawPublic, sawHidden, sawPrivate)
	}
}

type selfRef struct {
	Val  int
	Next *selfRef
}

func TestCyclesTerminate(t *testing.T) {
	a := &selfRef{Val: 1}
	b := &selfRef{Val: 2}
	a.Next = b
	b.Next = a

	done := make(chan cloner.Node, 1)
	go func() { done <- cloner.Clone(a, cloner.Limits{}, nil) }()

	select {
	case n := <-done:
		// The cycle must surface as a Ref, not an infinite tree.
		if !containsRef(n, 1) {
			t.Fatalf("expected a ref back to id 1")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("clone did not terminate: cycle not detected")
	}
}

func containsRef(n cloner.Node, id uint) bool {
	if n.Kind == cloner.Ref && n.Ref == id {
		return true
	}
	for _, c := range n.Children {
		if containsRef(c, id) {
			return true
		}
	}
	return false
}

func TestMapCycle(t *testing.T) {
	m := map[string]any{}
	m["self"] = m

	done := make(chan cloner.Node, 1)
	go func() { done <- cloner.Clone(m, cloner.Limits{}, nil) }()
	select {
	case n := <-done:
		if n.Kind != cloner.Map || n.ID == 0 {
			t.Fatalf("map cycle root: kind=%v id=%d", n.Kind, n.ID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("map cycle not detected")
	}
}

func TestSliceCycle(t *testing.T) {
	s := make([]any, 1)
	s[0] = s

	done := make(chan cloner.Node, 1)
	go func() { done <- cloner.Clone(s, cloner.Limits{}, nil) }()
	select {
	case n := <-done:
		if !containsRef(n, n.ID) && n.ID == 0 {
			t.Fatalf("slice cycle: expected identity")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("slice cycle not detected")
	}
}

func TestDeterministicMapOrder(t *testing.T) {
	m := map[int]string{}
	for i := 0; i < 100; i++ {
		m[i] = fmt.Sprintf("v%d", i)
	}

	first := cloner.Clone(m, cloner.Limits{}, nil)
	keys1 := childKeys(first)
	for i := 0; i < 5; i++ {
		next := cloner.Clone(m, cloner.Limits{}, nil)
		keys2 := childKeys(next)
		if !reflect.DeepEqual(keys1, keys2) {
			t.Fatalf("map order not deterministic:\n first=%v\n next =%v", keys1, keys2)
		}
	}
	// and sorted numerically
	for i := 1; i < len(keys1); i++ {
		if keys1[i-1]+", " >= keys1[i]+", " && keys1[i-1] != keys1[i] {
			if len(keys1[i-1]) > len(keys1[i]) || (len(keys1[i-1]) == len(keys1[i]) && keys1[i-1] > keys1[i]) {
				t.Fatalf("numeric keys not in numeric order: %v then %v", keys1[i-1], keys1[i])
			}
		}
	}
}

func childKeys(n cloner.Node) []string {
	out := make([]string, len(n.Children))
	for i, c := range n.Children {
		out[i] = c.Key
	}
	return out
}

func TestCapsFireAndReport(t *testing.T) {
	long := strings.Repeat("x", 100)

	n := cloner.Clone(long, cloner.Limits{MaxString: 10}, nil)
	if !n.Truncated {
		t.Fatal("string cap did not fire")
	}
	if n.Len != 100 {
		t.Fatalf("real length not reported: %d", n.Len)
	}

	big := make([]int, 50)
	n = cloner.Clone(big, cloner.Limits{MaxItems: 5}, nil)
	if n.Len != 50 {
		t.Fatalf("real slice length not reported: %d", n.Len)
	}
	if !containsTruncated(n) {
		t.Fatal("items cap did not fire on slice")
	}

	deep := &selfRef{}
	cur := deep
	for i := 0; i < 20; i++ {
		cur.Next = &selfRef{Val: i}
		cur = cur.Next
	}
	n = cloner.Clone(deep, cloner.Limits{MaxDepth: 3}, nil)
	if !containsTruncated(n) {
		t.Fatal("depth cap did not fire")
	}
}

func containsTruncated(n cloner.Node) bool {
	if n.Truncated {
		return true
	}
	for _, c := range n.Children {
		if containsTruncated(c) {
			return true
		}
	}
	return false
}

func TestRedaction(t *testing.T) {
	type creds struct {
		Password string
		Token    string
		Username string
	}
	n := cloner.Clone(creds{Password: "hunter2", Token: "abc", Username: "sara"},
		cloner.Limits{}, cloner.FromStrings("password", "token"))

	for _, c := range n.Children {
		switch c.Field {
		case "Password", "Token":
			if c.Value != "****" {
				t.Errorf("%s leaked: %q", c.Field, c.Value)
			}
		case "Username":
			if c.Value != "sara" {
				t.Errorf("Username wrong: %q", c.Value)
			}
		}
	}
}

func TestCasterErrorChain(t *testing.T) {
	var err error = fmt.Errorf("outer: %w", fmt.Errorf("inner"))
	n := cloner.Clone(err, cloner.Limits{}, nil)

	if n.Kind != cloner.Struct {
		t.Fatalf("caster did not replace: kind=%v", n.Kind)
	}
	var sawOuter, sawInner bool
	for _, c := range n.Children {
		if strings.Contains(c.Value, "outer: inner") {
			sawOuter = true
		}
		if strings.Contains(c.Value, "inner") && !strings.Contains(c.Value, "outer") {
			sawInner = true
		}
	}
	if !sawOuter || !sawInner {
		t.Fatalf("chain not unwrapped: outer=%v inner=%v children=%d", sawOuter, sawInner, len(n.Children))
	}
}

type panickyStringer struct{}

func (panickyStringer) String() string { panic("boom") }

func TestPanicInKeyRenderingIsRecovered(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panic escaped: %v", r)
		}
	}()
	m := map[[2]any]string{
		{panickyStringer{}, "x"}: "v",
	}
	_ = cloner.Clone(m, cloner.Limits{}, nil)
}

func TestCasterForExactType(t *testing.T) {
	t.Skip("covered by TestCasterErrorChain")
}

type debugOrder struct {
	ID    int
	Items []string
}

func (d debugOrder) DebugInfo() any {
	return map[string]any{"id": d.ID, "count": len(d.Items)}
}

func TestDebugInfoReplacement(t *testing.T) {
	n := cloner.Clone(debugOrder{ID: 7, Items: []string{"a", "b"}}, cloner.Limits{}, nil)
	if n.Kind != cloner.Struct {
		t.Fatalf("kind = %v", n.Kind)
	}
	// The caster wraps DebugInfo's return in a single field; the map's
	// entries are its children.
	var debug cloner.Node
	for _, c := range n.Children {
		if c.Field == "debugInfo" {
			debug = c
		}
		if c.Field == "Items" {
			t.Fatalf("struct field leaked through DebugInfo")
		}
	}
	if debug.Kind != cloner.Map {
		t.Fatalf("debugInfo field missing or not a map: %+v", n.Children)
	}
	sawID := false
	for _, c := range debug.Children {
		if c.Key == "id" {
			// map values arrive wrapped in an interface node
			if len(c.Children) == 1 && c.Children[0].Value == "7" {
				sawID = true
			}
			if c.Value == "7" {
				sawID = true
			}
		}
	}
	if !sawID {
		t.Fatalf("DebugInfo map fields missing: %+v", debug.Children)
	}
}

func TestTimeCaster(t *testing.T) {
	ts := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	n := cloner.Clone(ts, cloner.Limits{}, nil)
	if n.Kind != cloner.Struct {
		t.Fatalf("time.Time caster did not fire: kind=%v", n.Kind)
	}
	var sawRFC bool
	for _, c := range n.Children {
		if c.Field == "time" && strings.HasPrefix(c.Value, "2026-12-29") {
			sawRFC = true
		}
	}
	if !sawRFC {
		t.Fatalf("time field missing: %+v", n.Children)
	}
}

func TestNodeJSONRoundTripX(t *testing.T) {
	tree := cloner.Clone(map[string]any{
		"cycle": nil,
		"nums":  []int{1, 2, 3},
	}, cloner.Limits{}, nil)

	b, err := json.Marshal(tree)
	if err != nil {
		t.Fatal(err)
	}
	var back cloner.Node
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Kind != cloner.Map || back.Len != 2 {
		t.Fatalf("round trip lost shape: %+v", back)
	}
}

func TestBytesPreview(t *testing.T) {
	printable := []byte("hello world")
	n := cloner.Clone(printable, cloner.Limits{}, nil)
	if n.Kind != cloner.Bytes || n.Value != "hello world" {
		t.Fatalf("printable bytes: %+v", n)
	}

	binary := []byte{0x00, 0x01, 0xff, 0x80}
	n = cloner.Clone(binary, cloner.Limits{}, nil)
	if n.Kind != cloner.Bytes {
		t.Fatalf("kind = %v", n.Kind)
	}
	if !strings.Contains(n.Value, "ff") {
		t.Fatalf("hex not shown: %q", n.Value)
	}
}

func TestConcurrentClones(t *testing.T) {
	u := &selfRef{Val: 1}
	u.Next = u

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n := cloner.Clone(u, cloner.Limits{}, nil)
			if n.Kind != cloner.Struct && n.Kind != cloner.Ptr {
				t.Error("bad kind")
			}
		}()
	}
	wg.Wait()
}

func TestCloneDeepSharedPointers(t *testing.T) {
	shared := &selfRef{Val: 9}
	a := map[string]*selfRef{"one": shared, "two": shared}

	n := cloner.Clone(a, cloner.Limits{}, nil)
	if len(n.Children) != 2 {
		t.Fatalf("children = %d", len(n.Children))
	}
	// Second occurrence must be a Ref to the first's id.
	if n.Children[1].Kind != cloner.Ref {
		t.Fatalf("shared pointer not a ref: %+v", n.Children[1])
	}
	if n.Children[1].Ref == 0 || n.Children[1].Ref == n.Children[0].ID && n.Children[0].ID == 0 {
		t.Fatalf("bad ref ids: %+v -> %+v", n.Children[0], n.Children[1])
	}
}

func TestZeroValues(t *testing.T) {
	n := cloner.Clone(struct{}{}, cloner.Limits{}, nil)
	if n.Kind != cloner.Struct || len(n.Children) != 0 {
		t.Fatalf("empty struct: %+v", n)
	}

	var nilMap map[string]int
	n = cloner.Clone(nilMap, cloner.Limits{}, nil)
	if n.Kind != cloner.Map || n.Len != 0 || n.ID != 0 {
		t.Fatalf("nil map: %+v", n)
	}

	var nilPtr *selfRef
	n = cloner.Clone(nilPtr, cloner.Limits{}, nil)
	if n.Kind != cloner.Ptr {
		t.Fatalf("nil ptr: %+v", n)
	}
}
