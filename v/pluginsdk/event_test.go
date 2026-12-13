package pluginsdk

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestEventEmitWireFormat(t *testing.T) {
	var buf bytes.Buffer
	h := &hostBridge{writer: bufio.NewWriter(&buf), pending: map[int64]chan *rpcMessage{}}

	if err := (bridgeEvent{h}).Emit("message.received", map[string]interface{}{"id": 1}); err != nil {
		t.Fatalf("Emit: %v", err)
	}

	line := strings.TrimSpace(buf.String())
	var msg rpcMessage
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		t.Fatalf("非法消息: %s", line)
	}
	if msg.Method != "eventEmit" {
		t.Fatalf("method = %q", msg.Method)
	}
	if msg.ID != 0 {
		t.Fatalf("事件通知不应带 id: %d", msg.ID)
	}
	var params struct {
		Name string                 `json:"name"`
		Data map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(msg.Params, &params); err != nil {
		t.Fatalf("非法 params: %s", msg.Params)
	}
	if params.Name != "message.received" {
		t.Fatalf("name = %q", params.Name)
	}
	if params.Data["id"] != float64(1) {
		t.Fatalf("data = %v", params.Data)
	}
}

func TestEventEmitEmptyName(t *testing.T) {
	var buf bytes.Buffer
	h := &hostBridge{writer: bufio.NewWriter(&buf), pending: map[int64]chan *rpcMessage{}}
	if err := (bridgeEvent{h}).Emit("", nil); err == nil {
		t.Fatal("空事件名应报错")
	}
	if buf.Len() != 0 {
		t.Fatalf("不应写出消息: %q", buf.String())
	}
}

func TestInjectBaseEvent(t *testing.T) {
	p := &struct{ Base }{}
	em := bridgeEvent{}
	injectBase(p, &PluginInfo{Key: "demo"}, bridgeCache{}, bridgePluginService{}, em, bridgeLog{})
	if p.Base.PluginInfo == nil || p.Base.Cache == nil || p.Base.PluginService == nil || p.Base.Event == nil || p.Base.Log == nil {
		t.Fatalf("Base 注入不完整: %+v", p.Base)
	}
}
