package matter

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMatter_ManualCodeParserFailsClosedUntilControllerExists(t *testing.T) {
	_, err := ParseManualCode("34970112332")
	require.ErrorIs(t, err, ErrMatterStackUnavailable)
	_, err = ParseManualCode("12345")
	require.Error(t, err)
	_, err = ParseManualCode("1234567890a")
	require.Error(t, err)
}

func TestMatter_QRCodeParserFailsClosedUntilRealDecoderExists(t *testing.T) {
	_, err := ParseQRCode("MT:Y.K9042C00KA0648G00")
	require.ErrorIs(t, err, ErrMatterStackUnavailable)
	_, err = ParseQRCode("INVALID:QR")
	require.Error(t, err)
}

func TestMatter_TLVEncoding(t *testing.T) {
	require.Equal(t, []byte{byte(TLVTypeBooleanTrue)}, EncodeTLVBool(true))
	require.Equal(t, []byte{byte(TLVTypeBooleanFalse)}, EncodeTLVBool(false))
	require.Len(t, EncodeTLVUInt32(0x12345678), 5)
}

func TestMatterAdapterFailsClosedWithoutController(t *testing.T) {
	adapter := NewAdapter("matter", nil).WithCommandRunner(
		func(string) (string, error) { return "", errors.New("chip-tool is not installed in this test") },
		nil,
	)
	ctx := context.Background()
	require.ErrorIs(t, adapter.Start(ctx), ErrMatterStackUnavailable)
	require.ErrorIs(t, adapter.HealthCheck(ctx), ErrMatterStackUnavailable)
	node, err := adapter.CommissionDevice(ctx, "MT:Y.K9042C00KA0648G00", "Luce")
	require.ErrorIs(t, err, ErrMatterStackUnavailable)
	require.Nil(t, node)
	require.Empty(t, adapter.ListNodes())
	require.NoError(t, adapter.Stop(ctx))
}

func TestMatterAdapter_InvokesRealChipToolWithoutShell(t *testing.T) {
	adapter := NewAdapter("matter", nil)
	var invokedPath string
	var invokedArgs []string
	adapter.WithCommandRunner(
		func(name string) (string, error) {
			if name != "chip-tool" { t.Fatalf("unexpected executable lookup: %q", name) }
			return "/usr/local/bin/chip-tool", nil
		},
		func(ctx context.Context, path string, args ...string) error {
			invokedPath = path
			invokedArgs = append([]string(nil), args...)
			return nil
		},
	)
	require.NoError(t, adapter.Start(context.Background()))
	node, err := adapter.CommissionDevice(context.Background(), "34970112332", "Luce salotto")
	require.NoError(t, err)
	require.NotNil(t, node)
	require.Equal(t, "Luce salotto", node.Name)
	require.True(t, node.Online)
	require.Equal(t, "/usr/local/bin/chip-tool", invokedPath)
	require.Len(t, invokedArgs, 4)
	require.Equal(t, "pairing", invokedArgs[0])
	require.Equal(t, "code", invokedArgs[1])
	require.Equal(t, "34970112332", invokedArgs[3])
	require.NotEmpty(t, adapter.ListNodes())
}

func TestMatterAdapter_DoesNotInvokeChipToolForInvalidPayload(t *testing.T) {
	adapter := NewAdapter("matter", nil)
	called := false
	adapter.WithCommandRunner(
		func(string) (string, error) { return "/usr/bin/chip-tool", nil },
		func(context.Context, string, ...string) error { called = true; return nil },
	)
	_, err := adapter.CommissionDevice(context.Background(), "not-a-pairing-code", "")
	require.Error(t, err)
	require.False(t, called)
}

func TestMatterAdapter_PropagatesChipToolFailure(t *testing.T) {
	adapter := NewAdapter("matter", nil)
	adapter.WithCommandRunner(
		func(string) (string, error) { return "/usr/bin/chip-tool", nil },
		func(context.Context, string, ...string) error { return errors.New("device timed out") },
	)
	node, err := adapter.CommissionDevice(context.Background(), "34970112332", "")
	require.Error(t, err)
	require.Nil(t, node)
}
