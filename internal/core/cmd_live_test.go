package core

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type missingBackend struct{}

func (missingBackend) LiveCommand(context.Context, string, Args) (any, error) {
	return nil, errors.New("no audio daemon")
}
func TestOptionalAudioProbe(t *testing.T) {
	e := newEngine(t)
	e.Live = missingBackend{}
	if r := e.Exec(context.Background(), Request{Command: "audio.devices"}); r.OK {
		t.Fatal("explicit enumeration must fail")
	}
	r := ex(t, e, "audio.devices", Args{"optional": true, "capture": true})
	if len(r.Result.([]any)) != 0 || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "no audio daemon") {
		t.Fatal(r)
	}
}
