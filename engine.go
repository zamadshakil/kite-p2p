package kite

import (
	"context"
	_ "embed"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"sync"
)

//go:embed lab/kite_state.wasm
var moduleBytes []byte

// The fixed instance is a pure transition function with a single scratch page.
// It stores no session state across calls. The mutex protects the scratch bytes.
// Each session independently owns its two frontiers and two snapshot buffers.
var engine struct {
	sync.Mutex
	once    sync.Once
	runtime wazero.Runtime
	module  api.Module
	fn      api.Function
	at      uint32
	err     error
}

func initEngine() error {
	engine.once.Do(func() {
		ctx := context.Background()
		engine.runtime = wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithMemoryLimitPages(32))
		m, e := engine.runtime.Instantiate(ctx, moduleBytes)
		if e != nil {
			engine.err = e
			return
		}
		engine.module = m
		engine.fn = m.ExportedFunction("decide")
		pos, e := m.ExportedFunction("input_ptr").Call(ctx)
		if e != nil {
			engine.err = e
			return
		}
		engine.at = uint32(pos[0])
	})
	return engine.err
}
func bit(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}
func transition(b []byte, fast, tcp bool, shown, saved uint64) (uint64, error) {
	if len(b) > head+maxBody {
		return 0, malformed
	}
	if e := initEngine(); e != nil {
		return 0, e
	}
	engine.Lock()
	defer engine.Unlock()
	if !engine.module.Memory().Write(engine.at, b) {
		return 0, malformed
	}
	out, e := engine.fn.Call(context.Background(), uint64(len(b)), bit(fast), bit(tcp), shown, saved)
	if e != nil {
		return 0, e
	}
	if out[0] > 3 {
		return 0, malformed
	}
	return out[0], nil
}
func (rx *receiver) install(b []byte, r record, fast, tcp bool) (bool, error) {
	rx.mu.Lock()
	defer rx.mu.Unlock()
	result, e := transition(b, fast, tcp, rx.v.Shown, rx.v.Confirmed)
	if e != nil {
		return false, e
	}
	if result == 0 {
		rx.v.Skipped++
		return false, nil
	}
	payload := string(r.Body)
	if result&1 != 0 {
		rx.v.Shown = r.Seq
		rx.v.Value = payload
	}
	if result&2 != 0 {
		rx.v.Confirmed = r.Seq
		rx.v.Saved = payload
	}
	return true, nil
}
