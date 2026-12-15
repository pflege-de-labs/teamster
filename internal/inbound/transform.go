// Package inbound turns foreign webhook requests into universal payloads.
package inbound

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/itchyny/gojq"

	"github.com/pflege-de-labs/teamster/internal/models"
)

// ErrTransform marks a failure of the operator's jq program; handlers answer 422.
var ErrTransform = errors.New("transform")

// Input is the JSON document the jq program sees as `.`.
type Input struct {
	Body     any               `json:"body"`
	Headers  map[string]string `json:"headers"`
	Endpoint map[string]string `json:"endpoint"`
	Settings map[string]string `json:"settings"`
}

// Limits bound one Run; MaxOutput and MaxTotal are in bytes.
type Limits struct {
	Timeout    time.Duration
	MaxOutputs int
	MaxOutput  int
	MaxTotal   int
}

// Program is a compiled jq program, safe for concurrent use.
type Program struct{ code *gojq.Code }

// Compile refuses a program that does not parse or compile.
func Compile(src string) (*Program, error) {
	q, err := gojq.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("parse jq: %w", err)
	}
	identity := func(v any, _ []any) any { return v }
	// No module loader or input iterator: import, include, input and inputs fail.
	code, err := gojq.Compile(q,
		gojq.WithEnvironLoader(func() []string { return nil }),
		gojq.WithFunction("debug", 0, 1, identity),
		gojq.WithFunction("stderr", 0, 0, identity),
		gojq.WithFunction("input_filename", 0, 0, func(any, []any) any { return nil }),
	)
	if err != nil {
		return nil, fmt.Errorf("compile jq: %w", err)
	}
	return &Program{code: code}, nil
}

// Run returns the universal payloads. Errors wrap ErrTransform.
func (p *Program) Run(ctx context.Context, in Input, lim Limits) ([]models.UniversalWebhookPayload, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, fmt.Errorf("%w: encode input: %w", ErrTransform, err)
	}
	var doc any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // a float64 would round ids past 2^53; gojq takes json.Number as is
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("%w: decode input: %w", ErrTransform, err)
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(parent, lim.Timeout)
	defer cancel()

	var out []models.UniversalWebhookPayload
	total := 0
	iter := p.code.RunWithContext(ctx, doc)
	for {
		v, ok := iter.Next()
		if !ok {
			return out, nil
		}
		if err, isErr := v.(error); isErr {
			if perr := parent.Err(); perr != nil {
				return nil, perr // client went away: not the program's fault
			}
			return nil, fmt.Errorf("%w: %w", ErrTransform, err)
		}
		if len(out) >= lim.MaxOutputs {
			return nil, fmt.Errorf("%w: more than %d outputs", ErrTransform, lim.MaxOutputs)
		}
		// json.Marshal copies the whole value, so refuse oversized outputs before encoding.
		if !fits(v, min(lim.MaxOutput, lim.MaxTotal-total)) {
			return nil, fmt.Errorf("%w: output exceeds size limit", ErrTransform)
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("%w: encode output: %w", ErrTransform, err)
		}
		total += len(b)
		if len(b) > lim.MaxOutput || total > lim.MaxTotal {
			return nil, fmt.Errorf("%w: output exceeds size limit", ErrTransform)
		}
		pl, err := decodePayload(b)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrTransform, err)
		}
		out = append(out, pl)
	}
}

func decodePayload(b []byte) (models.UniversalWebhookPayload, error) {
	var pl models.UniversalWebhookPayload
	if !bytes.HasPrefix(b, []byte("{")) {
		return pl, errors.New("output is not an object")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&pl); err != nil {
		return pl, err
	}
	if len(pl.Recipients) > 0 {
		return pl, errors.New("recipients must not be set")
	}
	if pl.Broadcast {
		return pl, errors.New("broadcast must not be set")
	}
	if _, ok := pl.Labels["teamster_recipient"]; ok {
		return pl, errors.New("label teamster_recipient must not be set")
	}
	return pl, nil
}

// fits reports whether v's JSON encoding can stay within budget bytes; it
// counts a lower bound (string and key lengths) and stops at the first excess.
func fits(v any, budget int) bool {
	var walk func(any) bool
	walk = func(v any) bool {
		switch x := v.(type) {
		case string:
			budget -= len(x) + 2
		case json.Number:
			budget -= len(x)
		case []any:
			for _, e := range x {
				if !walk(e) {
					return false
				}
			}
		case map[string]any:
			for k, e := range x {
				budget -= len(k) + 3
				if !walk(e) {
					return false
				}
			}
		default:
			budget--
		}
		return budget >= 0
	}
	return walk(v)
}
