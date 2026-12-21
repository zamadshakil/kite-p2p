package session

import (
	"context"
	_ "embed"
	"fmt"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"sync"
)

//go:embed kite_state.wasm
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

func InitEngine() error {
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
func Transition(b []byte, fast, tcp bool, shown, saved uint64) (uint64, error) {
	if len(b) > Head+MaxBody {
		return 0, Malformed
	}
	if e := InitEngine(); e != nil {
		return 0, e
	}
	engine.Lock()
	defer engine.Unlock()
	if !engine.module.Memory().Write(engine.at, b) {
		return 0, Malformed
	}
	out, e := engine.fn.Call(context.Background(), uint64(len(b)), bit(fast), bit(tcp), shown, saved)
	if e != nil {
		return 0, e
	}
	if out[0] > 3 {
		return 0, Malformed
	}
	return out[0], nil
}
func (rx *Receiver) Install(b []byte, r Record, fast, tcp bool) (bool, error) {
	return rx.install(context.Background(), b, r, fast, tcp)
}

func (rx *Receiver) install(ctx context.Context, b []byte, r Record, fast, tcp bool) (bool, error) {
	rx.mu.Lock()
	defer rx.mu.Unlock()
	result, e := Transition(b, fast, tcp, rx.v.Shown, rx.v.Confirmed)
	if e != nil {
		return false, e
	}
	if result == 0 {
		rx.v.Skipped++
		return false, nil
	}
	payload := string(r.Body)
	candidate := rx.v
	if result&1 != 0 {
		candidate.Shown = r.Seq
		candidate.Value = payload
	}
	if result&2 != 0 {
		candidate.Confirmed = r.Seq
		candidate.Saved = payload
	}
	if e := ctx.Err(); e != nil {
		return false, e
	}
	if rx.Accept != nil {
		if e := rx.Accept(candidate); e != nil {
			return false, fmt.Errorf("%w: %w", ErrRejected, e)
		}
	}
	if e := ctx.Err(); e != nil {
		return false, e
	}
	rx.v = candidate
	return true, nil
}
