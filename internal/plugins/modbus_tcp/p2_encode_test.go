package modbus_tcp

import (
	"context"
	"math"
	"net"
	"testing"
	"time"
)

// C24/C34: writes must not truncate, wrap, or turn NaN into register 0.
func TestEncodeRegisterValue(t *testing.T) {
	uint16Reg := RegisterMapping{EntityKey: "sensor.a", DataType: TypeUint16}
	int16Reg := RegisterMapping{EntityKey: "sensor.b", DataType: TypeInt16, Scale: 0.1}
	if v, err := encodeRegisterValue(uint16Reg, 1250); err != nil || v != 1250 {
		t.Fatalf("uint16 encode: %v %v", v, err)
	}
	if v, err := encodeRegisterValue(int16Reg, -12.5); err != nil || v != uint16(0xFF83) {
		t.Fatalf("int16 scaled encode: %#x %v", v, err)
	}
	for name, tc := range map[string]struct {
		reg RegisterMapping
		val float64
	}{
		"nan":          {uint16Reg, math.NaN()},
		"inf":          {uint16Reg, math.Inf(1)},
		"negative":     {uint16Reg, -1},
		"overflow":     {uint16Reg, 70000},
		"fractional":   {uint16Reg, 12.9},
		"int16 under":  {int16Reg, -4000},
		"float32 type": {RegisterMapping{EntityKey: "sensor.c", DataType: TypeFloat32}, 1.5},
		"uint32 type":  {RegisterMapping{EntityKey: "sensor.d", DataType: TypeUint32}, 70000},
		"bad scale":    {RegisterMapping{EntityKey: "sensor.e", DataType: TypeUint16, Scale: math.NaN()}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := encodeRegisterValue(tc.reg, tc.val); err == nil {
				t.Fatalf("expected error for %v", tc.val)
			}
		})
	}
}

// C24: a txID mismatch desynchronizes the stream; the client must close
// the connection so the next poll reconnects cleanly.
func TestTCPClient_TxMismatchClosesConnection(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer serverConn.Close()
	client := &TCPClient{addr: "pipe", timeout: 2 * time.Second, conn: clientConn, connected: true}
	go func() {
		buf := make([]byte, 12)
		_, _ = serverConn.Read(buf)
		// Respond with a different transaction id.
		resp := BuildWriteSingleRegister(999, 1, 0, 0)
		_, _ = serverConn.Write(resp)
	}()
	req := BuildWriteSingleRegister(7, 1, 0, 42)
	if _, err := client.RoundTrip(context.Background(), req); err == nil {
		t.Fatal("expected txID mismatch error")
	}
	if client.IsConnected() {
		t.Fatal("connection must be closed after framing mismatch")
	}
}
