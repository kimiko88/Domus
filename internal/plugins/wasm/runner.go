// Package wasm runs WebAssembly plugin modules for Domus in a wazero
// sandbox (see runtime.go) and inspects module binaries before install.
//
// The sandbox exposes no WASI, filesystem, network, environment or clock
// access by default: the only imports a guest may declare are the
// capability-gated "domus" host functions in runtime.go. A module is only
// accepted with a pinned SHA-256 or a valid Ed25519 signature.
package wasm

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

var (
	ErrInvalidWasmMagic   = errors.New("wasm: invalid binary magic number")
	ErrInvalidWasmVer     = errors.New("wasm: unsupported wasm version")
	ErrExecutionDenied    = errors.New("wasm: capability violation")
	ErrRuntimeUnavailable = errors.New("wasm: sandbox runtime is not started")
)

// WasmMagic is the 4-byte header of all WebAssembly binaries ("\x00asm").
var WasmMagic = []byte{0x00, 0x61, 0x73, 0x6D}

// WasmVersion1 is WebAssembly version 1 ("\x01\x00\x00\x00").
var WasmVersion1 = []byte{0x01, 0x00, 0x00, 0x00}

// Section IDs in WebAssembly binary specification
const (
	SecCustom   byte = 0
	SecType     byte = 1
	SecImport   byte = 2
	SecFunction byte = 3
	SecTable    byte = 4
	SecMemory   byte = 5
	SecGlobal   byte = 6
	SecExport   byte = 7
	SecStart    byte = 8
	SecElement  byte = 9
	SecCode     byte = 10
	SecData     byte = 11
)

// ExportedSymbol represents a function or memory exported by a WASM module.
type ExportedSymbol struct {
	Name string
	Kind byte // 0x00 = func, 0x01 = table, 0x02 = mem, 0x03 = global
}

// ImportedSymbol represents a function, table, memory, or global required by a WASM module.
type ImportedSymbol struct {
	Module string
	Field  string
	Kind   byte // 0x00 = func, 0x01 = table, 0x02 = mem, 0x03 = global
}

// ModuleHeader contains parsed structure and security properties of a WASM plugin.
type ModuleHeader struct {
	Version      uint32
	Exports      []ExportedSymbol
	Imports      []ImportedSymbol
	IsWASI       bool
	WasiFeatures []string
	MemoryPages  uint32
	HasEventHook bool
	HasCmdHook   bool
}

// MaxModuleBytes caps a plugin module accepted for parsing/install.
// A larger artifact is rejected before any allocation proportional to a
// length field inside it.
const MaxModuleBytes = 16 << 20

// ParseWasmBinary inspects and validates a WebAssembly module binary.
// It is a structural pre-check only; wazero compilation in runtime.go is
// the authoritative validation before execution.
func ParseWasmBinary(data []byte) (*ModuleHeader, error) {
	if len(data) > MaxModuleBytes {
		return nil, fmt.Errorf("wasm: module exceeds %d bytes", MaxModuleBytes)
	}
	if len(data) < 8 {
		return nil, io.ErrUnexpectedEOF
	}
	if !bytes.Equal(data[:4], WasmMagic) {
		return nil, ErrInvalidWasmMagic
	}
	ver := binary.LittleEndian.Uint32(data[4:8])
	if ver != 1 {
		return nil, fmt.Errorf("%w: version %d", ErrInvalidWasmVer, ver)
	}
	hdr := &ModuleHeader{Version: ver}
	r := bytes.NewReader(data[8:])
	for r.Len() > 0 {
		secID, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		secSize, err := readVarUint32(r)
		if err != nil {
			return nil, fmt.Errorf("wasm: section %d size: %w", secID, err)
		}
		if uint64(secSize) > uint64(r.Len()) {
			return nil, fmt.Errorf("wasm: section %d size %d exceeds remaining %d bytes", secID, secSize, r.Len())
		}
		secBytes := make([]byte, secSize)
		if _, err := io.ReadFull(r, secBytes); err != nil {
			return nil, err
		}
		switch secID {
		case SecImport:
			imports, err := parseImportSection(secBytes)
			if err != nil {
				return nil, err
			}
			hdr.Imports = imports
			for _, imp := range imports {
				if imp.Module == "wasi_snapshot_preview1" || imp.Module == "wasi_unstable" || strings.HasPrefix(imp.Module, "wasi:") {
					hdr.IsWASI = true
					hdr.WasiFeatures = append(hdr.WasiFeatures, imp.Field)
				}
			}
		case SecExport:
			exports, err := parseExportSection(secBytes)
			if err != nil {
				return nil, err
			}
			hdr.Exports = exports
			for _, exp := range exports {
				switch exp.Name {
				case "domus_handle_event":
					hdr.HasEventHook = true
				case "domus_handle_command":
					hdr.HasCmdHook = true
				}
			}
		case SecMemory:
			pages, err := parseMemorySection(secBytes)
			if err != nil {
				return nil, err
			}
			hdr.MemoryPages = pages
		}
	}
	return hdr, nil
}

func readVarUint32(r io.ByteReader) (uint32, error) {
	var result uint64
	var shift uint
	for i := 0; ; i++ {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		if i == 4 && b > 0x0f {
			return 0, errors.New("wasm: varuint32 overflow")
		}
		result |= uint64(b&0x7f) << shift
		if (b & 0x80) == 0 {
			break
		}
		shift += 7
		if shift >= 35 {
			return 0, errors.New("wasm: varuint32 overflow")
		}
	}
	return uint32(result), nil
}

func readName(r *bytes.Reader) (string, error) {
	n, err := readVarUint32(r)
	if err != nil {
		return "", err
	}
	if uint64(n) > uint64(r.Len()) || n > 4096 {
		return "", errors.New("wasm: name length out of bounds")
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", err
	}
	return string(buf), nil
}

func parseImportSection(data []byte) ([]ImportedSymbol, error) {
	r := bytes.NewReader(data)
	count, err := readVarUint32(r)
	if err != nil {
		return nil, err
	}
	if count > 1024 {
		return nil, errors.New("wasm: too many imports")
	}
	imports := make([]ImportedSymbol, 0, count)
	for i := uint32(0); i < count; i++ {
		mod, err := readName(r)
		if err != nil {
			return nil, err
		}
		field, err := readName(r)
		if err != nil {
			return nil, err
		}
		kind, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		switch kind {
		case 0x00: // func
			if _, err := readVarUint32(r); err != nil {
				return nil, err
			}
		case 0x01: // table
			if _, err := r.ReadByte(); err != nil {
				return nil, err
			}
			flags, err := r.ReadByte()
			if err != nil {
				return nil, err
			}
			if _, err := readVarUint32(r); err != nil {
				return nil, err
			}
			if flags&0x01 != 0 {
				if _, err := readVarUint32(r); err != nil {
					return nil, err
				}
			}
		case 0x02: // memory
			flags, err := r.ReadByte()
			if err != nil {
				return nil, err
			}
			if _, err := readVarUint32(r); err != nil {
				return nil, err
			}
			if flags&0x01 != 0 {
				if _, err := readVarUint32(r); err != nil {
					return nil, err
				}
			}
		case 0x03: // global
			if _, err := r.ReadByte(); err != nil {
				return nil, err
			}
			if _, err := r.ReadByte(); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("wasm: unknown import kind %d", kind)
		}
		imports = append(imports, ImportedSymbol{Module: mod, Field: field, Kind: kind})
	}
	return imports, nil
}

func parseExportSection(data []byte) ([]ExportedSymbol, error) {
	r := bytes.NewReader(data)
	count, err := readVarUint32(r)
	if err != nil {
		return nil, err
	}
	if count > 1024 {
		return nil, errors.New("wasm: too many exports")
	}
	exports := make([]ExportedSymbol, 0, count)
	for i := uint32(0); i < count; i++ {
		name, err := readName(r)
		if err != nil {
			return nil, err
		}
		kind, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		if _, err := readVarUint32(r); err != nil {
			return nil, err
		}
		exports = append(exports, ExportedSymbol{Name: name, Kind: kind})
	}
	return exports, nil
}

func parseMemorySection(data []byte) (uint32, error) {
	r := bytes.NewReader(data)
	count, err := readVarUint32(r)
	if err != nil {
		return 0, err
	}
	if count > 1 {
		return 0, errors.New("wasm: multiple memories are not supported")
	}
	if count == 0 {
		return 0, nil
	}
	flags, err := r.ReadByte()
	if err != nil {
		return 0, err
	}
	initial, err := readVarUint32(r)
	if err != nil {
		return 0, err
	}
	if flags&0x01 != 0 {
		if _, err := readVarUint32(r); err != nil {
			return 0, err
		}
	}
	return initial, nil
}
