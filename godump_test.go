package godump_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/jojomak13/godump"
	"github.com/jojomak13/godump/render/text"
)

func TestSdumpScalars(t *testing.T) {
	got := godump.Sdump(42, "hi", true, nil)
	for _, want := range []string{`42`, `"hi"`, `true`, `nil`} {
		if !strings.Contains(got, want) {
			t.Errorf("Sdump(%q) missing %q", got, want)
		}
	}
}

func TestSdumpStruct(t *testing.T) {
	type user struct {
		Name string
		Age  int
	}
	got := godump.Sdump(user{Name: "Sara", Age: 32})
	if !strings.Contains(got, "Name: \"Sara\"") {
		t.Errorf("field missing: %s", got)
	}
	if !strings.Contains(got, "Age: 32") {
		t.Errorf("field missing: %s", got)
	}
}

func TestFdump(t *testing.T) {
	var buf bytes.Buffer
	godump.Fdump(&buf, "x")
	if !strings.Contains(buf.String(), `"x"`) {
		t.Errorf("Fdump output: %q", buf.String())
	}
}

func TestCollectorRoundTrip(t *testing.T) {
	ctx := context.Background()
	c := godump.NewCollector(nil)
	ctx = godump.WithCollector(ctx, c)

	godump.Dump(ctx, "first")
	godump.Dump(ctx, "second", 3)

	if c.Len() != 2 {
		t.Fatalf("Len = %d, want 2", c.Len())
	}
	entries := c.Entries()
	if len(entries) != 2 {
		t.Fatalf("Entries = %d", len(entries))
	}
	if len(entries[0].Nodes) != 1 || len(entries[1].Nodes) != 2 {
		t.Fatalf("node counts: %d, %d", len(entries[0].Nodes), len(entries[1].Nodes))
	}
	for _, e := range entries {
		if e.Source.File == "" {
			t.Errorf("source file empty: %+v", e.Source)
		}
		if !strings.Contains(e.Source.Fn, "TestCollectorRoundTrip") {
			t.Errorf("source fn wrong: %q", e.Source.Fn)
		}
	}
}

func TestRedactionViaConfig(t *testing.T) {
	type secret struct {
		Password string
		Name     string
	}
	cfg := &godump.Config{RedactFields: []string{"password"}}
	c := godump.NewCollector(cfg)
	ctx := godump.WithCollector(context.Background(), c)

	godump.Dump(ctx, secret{Password: "hunter2", Name: "sara"})

	entries := c.Entries()
	var buf bytes.Buffer
	r := text.New(text.Options{})
	for _, n := range entries[0].Nodes {
		r.Render(&buf, n)
	}
	out := buf.String()
	if strings.Contains(out, "hunter2") {
		t.Errorf("password leaked: %s", out)
	}
	if !strings.Contains(out, "****") {
		t.Errorf("mask missing: %s", out)
	}
	if !strings.Contains(out, `"sara"`) {
		t.Errorf("name missing: %s", out)
	}
}

func TestDumpNilCtx(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("nil ctx panicked: %v", r)
		}
	}()
	// Dump with nil ctx: no collector, defaults, stderr — must not panic.
	godump.Dump(nil, "fine")
}

func TestDDWithoutCollectorExits(t *testing.T) {
	if os.Getenv("GODUMP_DD_TEST") == "1" {
		godump.DD(context.Background(), "bye")
		return
	}
	// The child process exits 1; the parent asserts the exit code.
	cmd := exec.Command(os.Args[0], "-test.run=TestDDWithoutCollectorExits")
	cmd.Env = append(os.Environ(), "GODUMP_DD_TEST=1")
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		if ee.ExitCode() != 1 {
			t.Fatalf("exit code = %d, want 1", ee.ExitCode())
		}
		return
	}
	if err == nil {
		t.Fatal("DD did not exit")
	}
	t.Fatal(err)
}

func TestConfigLimits(t *testing.T) {
	cfg := &godump.Config{MaxItems: 5}
	c := godump.NewCollector(cfg)
	ctx := godump.WithCollector(context.Background(), c)
	godump.Dump(ctx, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10})

	// The truncation marker must appear.
	entries := c.Entries()
	var buf strings.Builder
	r := text.New(text.Options{})
	for _, n := range entries[0].Nodes {
		r.Render(&buf, n)
	}
	out := buf.String()
	if !strings.Contains(out, "more") {
		t.Errorf("truncation not visible: %s", out)
	}
}
