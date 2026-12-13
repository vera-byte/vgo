package v

import (
	"context"
	"sync"
	"testing"
	"time"
)

// waitDone 等待 n 个回调完成（超时判失败）
func waitDone(t *testing.T, done chan struct{}, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("回调超时: 期望 %d 个，收到 %d 个", n, i+1)
		}
	}
}

func TestListenToEventMultipleHandlers(t *testing.T) {
	bus := newPluginEventBus()
	var got []string
	var mu sync.Mutex
	done := make(chan struct{}, 3)

	for _, name := range []string{"a", "b", "c"} {
		name := name
		if err := bus.listen(context.Background(), "wkim", "message.received", func(data interface{}) {
			mu.Lock()
			got = append(got, name)
			mu.Unlock()
			done <- struct{}{}
		}); err != nil {
			t.Fatalf("注册失败: %v", err)
		}
	}

	bus.dispatch(context.Background(), "wkim", "message.received", map[string]interface{}{"id": 1})
	waitDone(t, done, 3)

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 3 {
		t.Fatalf("期望 3 个回调，实际 %d: %v", len(got), got)
	}
	// 按注册顺序执行
	for i, want := range []string{"a", "b", "c"} {
		if got[i] != want {
			t.Fatalf("执行顺序错误: %v", got)
		}
	}
}

func TestListenToEventData(t *testing.T) {
	bus := newPluginEventBus()
	done := make(chan interface{}, 1)
	_ = bus.listen(context.Background(), "wkim", "order.paid", func(data interface{}) {
		done <- data
	})

	payload := map[string]interface{}{"orderNo": "A100", "amount": 99}
	bus.dispatch(context.Background(), "wkim", "order.paid", payload)

	select {
	case data := <-done:
		m, ok := data.(map[string]interface{})
		if !ok {
			t.Fatalf("数据类型错误: %T", data)
		}
		if m["orderNo"] != "A100" {
			t.Fatalf("数据内容错误: %v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("回调超时")
	}
}

func TestListenToEventIsolationByKeyAndName(t *testing.T) {
	bus := newPluginEventBus()
	done := make(chan struct{}, 1)
	_ = bus.listen(context.Background(), "wkim", "message.received", func(data interface{}) {
		done <- struct{}{}
	})

	// 同 key 不同事件名
	bus.dispatch(context.Background(), "wkim", "other.event", nil)
	// 同事件名不同 key
	bus.dispatch(context.Background(), "other", "message.received", nil)

	select {
	case <-done:
		t.Fatal("隔离失败: 不同 key/事件名不应触发回调")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestListenToEventCtxUnsubscribe(t *testing.T) {
	bus := newPluginEventBus()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{}, 1)
	_ = bus.listen(ctx, "wkim", "message.received", func(data interface{}) {
		done <- struct{}{}
	})

	cancel()
	// 等待 AfterFunc 退订生效
	time.Sleep(50 * time.Millisecond)
	bus.dispatch(context.Background(), "wkim", "message.received", nil)

	select {
	case <-done:
		t.Fatal("ctx 取消后不应再收到事件")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestListenToEventPanicIsolation(t *testing.T) {
	bus := newPluginEventBus()
	done := make(chan struct{}, 1)
	_ = bus.listen(context.Background(), "wkim", "message.received", func(data interface{}) {
		panic("boom")
	})
	_ = bus.listen(context.Background(), "wkim", "message.received", func(data interface{}) {
		done <- struct{}{}
	})

	bus.dispatch(context.Background(), "wkim", "message.received", nil)
	// panic 的回调不应影响后续回调
	waitDone(t, done, 1)
}

func TestListenToEventValidation(t *testing.T) {
	bus := newPluginEventBus()
	if err := bus.listen(context.Background(), "", "e", func(interface{}) {}); err == nil {
		t.Fatal("空 key 应报错")
	}
	if err := bus.listen(context.Background(), "k", "", func(interface{}) {}); err == nil {
		t.Fatal("空事件名应报错")
	}
	if err := bus.listen(context.Background(), "k", "e", nil); err == nil {
		t.Fatal("空回调应报错")
	}
}

func TestDispatchWithoutListener(t *testing.T) {
	bus := newPluginEventBus()
	// 无订阅者不应阻塞或 panic
	bus.dispatch(context.Background(), "wkim", "no.listener", nil)
}

func TestListenToEventOrderAcrossEvents(t *testing.T) {
	bus := newPluginEventBus()
	var got []int
	var mu sync.Mutex
	done := make(chan struct{}, 5)

	_ = bus.listen(context.Background(), "wkim", "seq", func(data interface{}) {
		mu.Lock()
		got = append(got, data.(int))
		mu.Unlock()
		done <- struct{}{}
	})

	for i := 1; i <= 5; i++ {
		bus.dispatch(context.Background(), "wkim", "seq", i)
	}
	waitDone(t, done, 5)

	mu.Lock()
	defer mu.Unlock()
	for i := 0; i < 5; i++ {
		if got[i] != i+1 {
			t.Fatalf("事件到达顺序错误: %v", got)
		}
	}
}
