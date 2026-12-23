package jsonlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestMinimumLevel(t *testing.T) {
	var b bytes.Buffer
	l := New(&b, LevelError)
	l.PrintInfo("skip", nil)
	l.PrintError(errors.New("unavailable"), map[string]string{"id": "1"})
	var record struct{ Level, Message, Trace string }
	if json.Unmarshal(b.Bytes(), &record) != nil || record.Level != "ERROR" || record.Message != "unavailable" || record.Trace == "" {
		t.Fatal("expected a single error with stack trace")
	}
}
