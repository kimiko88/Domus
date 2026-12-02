package tuya_local

import (
	"errors"
	"testing"
)

func TestDecodePacketRejectsTrailingBytes(t *testing.T) {
	frame, err := EncodePacket(7, CmdHeartbeat, nil, nil, "3.3")
	if err != nil { t.Fatalf("encode packet: %v", err) }
	frame = append(frame, 0x00)
	if _, err := DecodePacket(frame, nil); !errors.Is(err, ErrInvalidFrameLength) {
		t.Fatalf("DecodePacket error = %v, want ErrInvalidFrameLength", err)
	}
}
