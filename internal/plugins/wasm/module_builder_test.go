package wasm_test

// Hand-assembled WASM modules for tests: no committed .wasm binaries and
// no WAT compiler dependency. Only the instruction subset the tests need.

type importSpec struct {
	module, field string
	typeIdx       byte
}

type funcSpec struct {
	typeIdx byte
	body    []byte // instructions, without locals/end (added by builder)
}

type moduleSpec struct {
	types   [][]byte // each: params..., 0x00 separator handled by caller via funcType
	imports []importSpec
	funcs   []funcSpec
	// memoryPages 0 = no memory; otherwise min pages, max = min (grow
	// past it must fail) unless memoryMax > 0.
	memoryPages uint32
	memoryMax   uint32
	exports     []exportSpec
	data        []dataSpec
	startFunc   *byte
}

type exportSpec struct {
	name string
	kind byte // 0 func, 2 memory
	idx  byte
}

type dataSpec struct {
	offset uint32
	bytes  []byte
}

// funcType encodes (params)->(results); types: 0x7f i32, 0x7e i64.
func funcType(params, results []byte) []byte {
	out := []byte{0x60, byte(len(params))}
	out = append(out, params...)
	out = append(out, byte(len(results)))
	out = append(out, results...)
	return out
}

const (
	i32 = 0x7f
	i64 = 0x7e
)

func uleb(n uint32) []byte {
	var out []byte
	for {
		b := byte(n & 0x7f)
		n >>= 7
		if n != 0 {
			out = append(out, b|0x80)
		} else {
			out = append(out, b)
			return out
		}
	}
}

func section(id byte, payload []byte) []byte {
	out := []byte{id}
	out = append(out, uleb(uint32(len(payload)))...)
	return append(out, payload...)
}

func name(s string) []byte {
	return append(uleb(uint32(len(s))), s...)
}

func buildModule(spec moduleSpec) []byte {
	out := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	if len(spec.types) > 0 {
		payload := uleb(uint32(len(spec.types)))
		for _, t := range spec.types {
			payload = append(payload, t...)
		}
		out = append(out, section(1, payload)...)
	}
	if len(spec.imports) > 0 {
		payload := uleb(uint32(len(spec.imports)))
		for _, imp := range spec.imports {
			payload = append(payload, name(imp.module)...)
			payload = append(payload, name(imp.field)...)
			payload = append(payload, 0x00, imp.typeIdx)
		}
		out = append(out, section(2, payload)...)
	}
	if len(spec.funcs) > 0 {
		payload := uleb(uint32(len(spec.funcs)))
		for _, f := range spec.funcs {
			payload = append(payload, f.typeIdx)
		}
		out = append(out, section(3, payload)...)
	}
	if spec.memoryPages > 0 {
		if spec.memoryMax == ^uint32(0) { // no declared max (typical guest)
			payload := []byte{0x01, 0x00}
			payload = append(payload, uleb(spec.memoryPages)...)
			out = append(out, section(5, payload)...)
		} else {
			max := spec.memoryMax
			if max == 0 {
				max = spec.memoryPages
			}
			payload := []byte{0x01, 0x01} // 1 memory, has max
			payload = append(payload, uleb(spec.memoryPages)...)
			payload = append(payload, uleb(max)...)
			out = append(out, section(5, payload)...)
		}
	}
	if len(spec.exports) > 0 {
		payload := uleb(uint32(len(spec.exports)))
		for _, e := range spec.exports {
			payload = append(payload, name(e.name)...)
			payload = append(payload, e.kind, e.idx)
		}
		out = append(out, section(7, payload)...)
	}
	if spec.startFunc != nil {
		out = append(out, section(8, []byte{*spec.startFunc})...)
	}
	if len(spec.funcs) > 0 {
		payload := uleb(uint32(len(spec.funcs)))
		for _, f := range spec.funcs {
			body := []byte{0x00} // no locals
			body = append(body, f.body...)
			body = append(body, 0x0b) // end
			payload = append(payload, uleb(uint32(len(body)))...)
			payload = append(payload, body...)
		}
		out = append(out, section(10, payload)...)
	}
	if len(spec.data) > 0 {
		payload := uleb(uint32(len(spec.data)))
		for _, d := range spec.data {
			payload = append(payload, 0x00, 0x41) // active, i32.const
			payload = append(payload, sleb(int32(d.offset))...)
			payload = append(payload, 0x0b)
			payload = append(payload, uleb(uint32(len(d.bytes)))...)
			payload = append(payload, d.bytes...)
		}
		out = append(out, section(11, payload)...)
	}
	return out
}

func sleb(n int32) []byte {
	var out []byte
	for {
		b := byte(n & 0x7f)
		n >>= 7
		if (n == 0 && b&0x40 == 0) || (n == -1 && b&0x40 != 0) {
			out = append(out, b)
			return out
		}
		out = append(out, b|0x80)
	}
}

// Instruction helpers.
func i32Const(n int32) []byte { return append([]byte{0x41}, sleb(n)...) }
func localGet(i byte) []byte  { return []byte{0x20, i} }
func call(i byte) []byte      { return []byte{0x10, i} }

var drop = []byte{0x1a}

// echoModule: imports domus.log + domus.publish_event; the event hook
// logs the received payload and publishes plugin.echo with "{}".
// Function indices: 0=log, 1=publish_event, 2=alloc, 3=free, 4=hook.
func echoModule() []byte {
	hook := []byte{}
	hook = append(hook, localGet(0)...)
	hook = append(hook, localGet(1)...)
	hook = append(hook, call(0)...) // log(ptr,len)
	hook = append(hook, drop...)
	hook = append(hook, i32Const(0)...)  // "plugin.echo" at 0
	hook = append(hook, i32Const(11)...) // len
	hook = append(hook, i32Const(64)...) // "{}" at 64
	hook = append(hook, i32Const(2)...)  // len
	hook = append(hook, call(1)...)      // publish_event(...)
	// return publish result (0 ok)
	return buildModule(moduleSpec{
		types: [][]byte{
			funcType([]byte{i32, i32}, []byte{i32}),           // 0 log/hook
			funcType([]byte{i32, i32, i32, i32}, []byte{i32}), // 1 publish
			funcType([]byte{i32}, []byte{i32}),                // 2 alloc
			funcType([]byte{i32, i32}, nil),                   // 3 free
		},
		imports: []importSpec{{"domus", "log", 0}, {"domus", "publish_event", 1}},
		funcs: []funcSpec{
			{2, i32Const(4096)}, // alloc: fixed scratch offset
			{3, nil},            // free: no-op
			{0, hook},           // domus_handle_event
		},
		memoryPages: 1,
		exports: []exportSpec{
			{"memory", 2, 0}, {"domus_alloc", 0, 2}, {"domus_free", 0, 3}, {"domus_handle_event", 0, 4},
		},
		data: []dataSpec{{0, []byte("plugin.echo")}, {64, []byte("{}")}},
	})
}

// loopModule: command hook spins forever (hostile CPU).
func loopModule() []byte {
	body := []byte{0x03, 0x40, 0x0c, 0x00, 0x0b} // loop { br 0 }
	body = append(body, i32Const(0)...)
	return buildModule(moduleSpec{
		types:       [][]byte{funcType([]byte{i32, i32}, []byte{i32}), funcType([]byte{i32}, []byte{i32})},
		funcs:       []funcSpec{{1, i32Const(4096)}, {0, body}},
		memoryPages: 1,
		exports:     []exportSpec{{"memory", 2, 0}, {"domus_alloc", 0, 0}, {"domus_handle_command", 0, 1}},
	})
}

// growModule: exported grow(pages)->i32 returns memory.grow result;
// store_oob traps writing far outside memory.
func growModule() []byte {
	grow := append(localGet(0), 0x40, 0x00) // memory.grow 0
	oob := append(i32Const(1<<24), i32Const(1)...)
	oob = append(oob, 0x36, 0x02, 0x00) // i32.store align=2 offset=0
	oob = append(oob, i32Const(0)...)
	return buildModule(moduleSpec{
		types:       [][]byte{funcType([]byte{i32}, []byte{i32}), funcType(nil, []byte{i32})},
		funcs:       []funcSpec{{0, grow}, {1, oob}},
		memoryPages: 1, memoryMax: ^uint32(0), // runtime cap (2 pages in test) binds
		exports: []exportSpec{{"memory", 2, 0}, {"grow", 0, 0}, {"store_oob", 0, 1}},
	})
}

func importModule(module, field string) []byte {
	return buildModule(moduleSpec{
		types:   [][]byte{funcType(nil, nil)},
		imports: []importSpec{{module, field, 0}},
	})
}
