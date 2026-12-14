package inbound

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func limits(mod func(*Limits)) Limits {
	l := Limits{Timeout: time.Second, MaxOutputs: 20, MaxOutput: 256 << 10, MaxTotal: 1 << 20}
	if mod != nil {
		mod(&l)
	}
	return l
}

func TestRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		prog    string
		body    any
		limits  Limits
		want    int
		errPart string // non-empty: expect ErrTransform containing it
		wantIs  error
	}{
		{name: "label", prog: `{labels: {event: .body.type}}`, body: map[string]any{"type": "x"}, limits: limits(nil), want: 1},
		{name: "empty", prog: `empty`, limits: limits(nil)},
		{name: "fan out", prog: `.body.items[] | {labels: {n: .}}`, body: map[string]any{"items": []any{"a", "b", "c"}}, limits: limits(nil), want: 3},
		{name: "too many outputs", prog: `range(21) | {}`, limits: limits(nil), errPart: "outputs"},
		{name: "number label", prog: `{labels: {n: 1}}`, limits: limits(nil), errPart: "labels"},
		{name: "recipients", prog: `{recipients: ["a@b"]}`, limits: limits(nil), errPart: "recipients"},
		{name: "broadcast", prog: `{broadcast: true}`, limits: limits(nil), errPart: "broadcast"},
		{name: "recipient label", prog: `{labels: {teamster_recipient: "a"}}`, limits: limits(nil), errPart: "teamster_recipient"},
		{name: "unknown field", prog: `{unknown: 1}`, limits: limits(nil), errPart: "unknown"},
		{name: "not an object", prog: `"a string"`, limits: limits(nil), errPart: "object"},
		{name: "output limit", prog: `{text: ("x" * 300000)}`, limits: limits(nil), errPart: "limit"},
		{name: "total limit", prog: `range(5) | {text: ("x" * 250000)}`, limits: limits(func(l *Limits) { l.MaxTotal = 600 << 10 }), errPart: "limit"},
		{name: "timeout", prog: `def f: f; f`, limits: limits(func(l *Limits) { l.Timeout = 50 * time.Millisecond }), errPart: "transform", wantIs: context.DeadlineExceeded},
		{name: "object label", prog: `{labels: {n: {}}}`, limits: limits(nil), errPart: "labels"},
		{name: "debug with message", prog: `debug("msg") | {text: "ok"}`, limits: limits(nil), want: 1},
		{name: "exact output limit", prog: `{text: ("x" * 100)}`, limits: limits(func(l *Limits) { l.MaxOutput = 50 }), errPart: "limit"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, err := Compile(tc.prog)
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			got, err := p.Run(context.Background(), Input{Body: tc.body}, tc.limits)
			if time.Since(start) > time.Second {
				t.Errorf("took %v", time.Since(start))
			}
			if tc.errPart != "" {
				if !errors.Is(err, ErrTransform) || !strings.Contains(err.Error(), tc.errPart) {
					t.Fatalf("err = %v, want ErrTransform containing %q", err, tc.errPart)
				}
				if tc.wantIs != nil && !errors.Is(err, tc.wantIs) {
					t.Errorf("err = %v, want %v", err, tc.wantIs)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != tc.want {
				t.Fatalf("got %d payloads, want %d", len(got), tc.want)
			}
			if tc.name == "label" && got[0].Labels["event"] != "x" {
				t.Errorf("labels = %v", got[0].Labels)
			}
		})
	}
}

func TestCompileRejects(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"syntax": `{`, "import": `import "x" as x; .`, "include": `include "x"; .`,
		"input": `input`, "inputs": `[inputs]`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := Compile(src); err == nil {
				t.Errorf("Compile(%q) succeeded", src)
			}
		})
	}
}

func TestRunParentCancelled(t *testing.T) {
	t.Parallel()
	p, err := Compile(`def f: f; f`)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = p.Run(ctx, Input{}, limits(nil))
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrTransform) {
		t.Errorf("err = %v, want bare context.Canceled", err)
	}
}

func TestFits(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("x", 1000)
	if fits(map[string]any{"a": []any{big}}, 500) {
		t.Error("oversized value fits")
	}
	if !fits(map[string]any{"a": "b"}, 500) {
		t.Error("small value does not fit")
	}
	if fits(map[string]any{"a": json.Number(strings.Repeat("9", 1000))}, 500) {
		t.Error("oversized number fits")
	}
}

// Numbers reach jq as written: a float64 would round an id past 2^53.
func TestRunKeepsNumbers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		prog string
		want string
	}{
		{name: "beyond float64", prog: `{text: "x", key: (.body.id|tostring)}`, want: "9007199254740993"},
		{name: "arithmetic", prog: `{text: "x", key: (.body.n + 1|tostring)}`, want: "3"},
		{name: "comparison", prog: `{text: "x", key: (.body.n > 1|tostring)}`, want: "true"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, err := Compile(tc.prog)
			if err != nil {
				t.Fatal(err)
			}
			got, err := p.Run(context.Background(), Input{Body: json.RawMessage(`{"id": 9007199254740993, "n": 2}`)}, limits(nil))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].Key != tc.want {
				t.Errorf("payloads = %+v, want key %q", got, tc.want)
			}
		})
	}
}

// Not parallel: t.Setenv and swapping os.Stderr are process-wide.
func TestProgramCannotReachTheProcess(t *testing.T) {
	t.Setenv("TEAMSTER_SECRET_PROBE", "leak")
	run := func(src string) (string, error) {
		p, err := Compile(src)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.Run(context.Background(), Input{}, limits(nil))
		if err != nil {
			return "", err
		}
		if len(got) != 1 {
			t.Fatalf("%s: %d payloads", src, len(got))
		}
		return got[0].Text, nil
	}
	for _, src := range []string{
		`{text: ($ENV.TEAMSTER_SECRET_PROBE // "null")}`,
		`{text: (env.TEAMSTER_SECRET_PROBE // "null")}`,
	} {
		if got, err := run(src); err != nil || got != "null" {
			t.Errorf("%s = %q, %v", src, got, err)
		}
	}
	// gojq refuses input at compile time when no input iterator is set.
	if _, err := Compile(`input`); err == nil {
		t.Error("input compiled")
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stderr
	t.Cleanup(func() { os.Stderr = orig })
	os.Stderr = w
	got, rerr := run(`debug | debug("m") | stderr | {text: (input_filename // "none")}`)
	os.Stderr = orig
	_ = w.Close()
	out, _ := io.ReadAll(r)
	if rerr != nil || got != "none" {
		t.Errorf("debug/stderr = %q, %v", got, rerr)
	}
	if len(out) != 0 {
		t.Errorf("wrote to stderr: %q", out)
	}
}
