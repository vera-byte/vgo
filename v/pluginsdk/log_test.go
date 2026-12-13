package pluginsdk

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestLogWireFormat(t *testing.T) {
	var buf bytes.Buffer
	h := &hostBridge{writer: bufio.NewWriter(&buf), pending: map[int64]chan *rpcMessage{}}
	l := bridgeLog{h}

	l.Debug("trace me")
	l.Debugf("step %d", 1)
	l.Info("started")
	l.Warnf("retry %d", 3)
	l.Errorf("boom: %s", "x")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("期望 5 行日志，实际 %d: %q", len(lines), buf.String())
	}
	want := []struct{ level, message string }{
		{"debug", "trace me"},
		{"debug", "step 1"},
		{"info", "started"},
		{"warn", "retry 3"},
		{"error", "boom: x"},
	}
	for i, line := range lines {
		var msg rpcMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("非法消息: %s", line)
		}
		if msg.Method != "log" {
			t.Fatalf("method = %q", msg.Method)
		}
		if msg.ID != 0 {
			t.Fatalf("日志通知不应带 id: %d", msg.ID)
		}
		var params struct {
			Level   string `json:"level"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			t.Fatalf("非法 params: %s", msg.Params)
		}
		if params.Level != want[i].level || params.Message != want[i].message {
			t.Fatalf("第 %d 条: got {%q %q} want {%q %q}", i, params.Level, params.Message, want[i].level, want[i].message)
		}
	}
}
