package v

import (
	"context"
	"sync"

	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/frame/g"
)

// PluginInvoker 插件调用实现，由 plugin 模块注册（见 RegisterPluginInvoker）
type PluginInvoker interface {
	// Invoke 调用指定插件方法（key 插件标识，method 方法名）
	Invoke(ctx context.Context, key string, method string, params ...interface{}) (interface{}, error)
}

var pluginInvoker PluginInvoker

// RegisterPluginInvoker 注册插件调用实现（plugin 模块初始化时调用）
func RegisterPluginInvoker(p PluginInvoker) {
	pluginInvoker = p
}

// PluginEventHandler 插件事件回调：data 为插件推送的事件数据（JSON 反序列化结果，
// 对象为 map[string]interface{} / []interface{} / 标量）。
// 回调应尽快返回；同一事件的多个回调按注册顺序执行，单个回调 panic 不影响其余回调。
type PluginEventHandler func(data interface{})

// eventSub 一条事件订阅
type eventSub struct {
	id      int64
	handler PluginEventHandler
}

// eventJob 待派发事件（入队时快照订阅列表）
type eventJob struct {
	ctx   context.Context
	key   string
	event string
	data  interface{}
	subs  []eventSub
}

// pluginEventBus 事件总线：插件方 Emit 的事件按到达顺序派发给业务端订阅者；
// 同一 (插件key, 事件名) 可订阅多个回调，按注册顺序执行。
type pluginEventBus struct {
	mu     sync.RWMutex
	subs   map[string][]eventSub // 键：插件key + "\x00" + 事件名
	lastID int64

	qmu   sync.Mutex
	queue []eventJob
	wake  chan struct{} // 容量 1 的唤醒信号（信号与队列分离，避免回调中再派发时死锁）
}

func newPluginEventBus() *pluginEventBus {
	b := &pluginEventBus{
		subs: map[string][]eventSub{},
		wake: make(chan struct{}, 1),
	}
	go b.run()
	return b
}

// run 单协程按序派发：保证事件到达顺序，且不阻塞插件 RPC 读写
func (b *pluginEventBus) run() {
	for range b.wake {
		for {
			b.qmu.Lock()
			if len(b.queue) == 0 {
				b.qmu.Unlock()
				break
			}
			job := b.queue[0]
			b.queue = b.queue[1:]
			b.qmu.Unlock()
			for _, s := range job.subs {
				func(s eventSub) {
					defer func() {
						if r := recover(); r != nil {
							g.Log().Errorf(job.ctx, "插件事件回调[%s.%s]执行失败: %v", job.key, job.event, r)
						}
					}()
					s.handler(job.data)
				}(s)
			}
		}
	}
}

func eventKey(key, event string) string { return key + "\x00" + event }

// listen 订阅事件：同一 (key, event) 可多次注册；ctx 取消时自动退订
func (b *pluginEventBus) listen(ctx context.Context, key, event string, handler PluginEventHandler) error {
	if key == "" || event == "" {
		return gerror.New("插件事件订阅: 插件key与事件名不能为空")
	}
	if handler == nil {
		return gerror.New("插件事件订阅: 回调不能为空")
	}
	k := eventKey(key, event)
	b.mu.Lock()
	b.lastID++
	sub := eventSub{id: b.lastID, handler: handler}
	b.subs[k] = append(b.subs[k], sub)
	b.mu.Unlock()

	if ctx != nil && ctx.Done() != nil {
		context.AfterFunc(ctx, func() { b.remove(k, sub.id) })
	}
	return nil
}

func (b *pluginEventBus) remove(k string, id int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	list := b.subs[k]
	for i, s := range list {
		if s.id == id {
			b.subs[k] = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(b.subs[k]) == 0 {
		delete(b.subs, k)
	}
}

// dispatch 派发事件：快照订阅后入队，由 run 协程顺序回调（不阻塞调用方）
func (b *pluginEventBus) dispatch(ctx context.Context, key, event string, data interface{}) {
	if ctx == nil {
		ctx = context.Background()
	}
	k := eventKey(key, event)
	b.mu.RLock()
	list := b.subs[k]
	subs := make([]eventSub, len(list))
	copy(subs, list)
	b.mu.RUnlock()
	if len(subs) == 0 {
		return
	}
	b.qmu.Lock()
	b.queue = append(b.queue, eventJob{ctx: ctx, key: key, event: event, data: data, subs: subs})
	b.qmu.Unlock()
	select {
	case b.wake <- struct{}{}:
	default: // 已有待处理唤醒，run 会取完队列
	}
}

var pluginEvents = newPluginEventBus()

type pluginFacade struct{}

// Plugin 插件调用入口
var Plugin pluginFacade

// Invoke 调用指定插件方法；未注册实现（未引入 plugin 模块）时返回错误
func (pluginFacade) Invoke(ctx context.Context, key string, method string, params ...interface{}) (interface{}, error) {
	if pluginInvoker == nil {
		return nil, gerror.New("插件调用未注册（未引入 plugin 模块）")
	}
	return pluginInvoker.Invoke(ctx, key, method, params...)
}

// ListenToEvent 订阅插件事件（事件由插件方 Emit 提供）。
// 同一 (key, 事件名) 可多次注册，事件触发时按注册顺序全部执行；
// ctx 取消时自动退订。key 为插件标识（plugin.json 的 key）。
//
//	v.Plugin.ListenToEvent(ctx, "wkim", "message.received", func(data interface{}) {
//	    // 处理事件数据
//	})
func (pluginFacade) ListenToEvent(ctx context.Context, key string, event string, handler PluginEventHandler) error {
	return pluginEvents.listen(ctx, key, event, handler)
}

// DispatchPluginEvent 分发插件事件到业务端订阅者（由 plugin 模块在收到插件事件推送时调用）。
// 无订阅者时忽略；回调异步执行，不阻塞调用方。
func DispatchPluginEvent(ctx context.Context, key string, event string, data interface{}) {
	pluginEvents.dispatch(ctx, key, event, data)
}
