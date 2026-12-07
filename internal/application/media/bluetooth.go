package media

import (
	"context"
	"errors"
	"strings"

	domainMedia "github.com/domus-hub/domus/internal/domain/media"
)

// BluetoothDevice describes a known BlueZ device. Only connected devices are
// returned in ConnectedDevices; paired status is included for each one.
type BluetoothDevice struct {
	Address   string `json:"address"`
	Name      string `json:"name"`
	Paired    bool   `json:"paired"`
	Connected bool   `json:"connected"`
}

// BluetoothStatus is a live snapshot of the local Bluetooth controller.
type BluetoothStatus struct {
	Powered             bool              `json:"powered"`
	Discoverable        bool              `json:"discoverable"`
	Discovering         bool              `json:"discovering"`
	Pairable            bool              `json:"pairable"`
	ConnectedDevices    []BluetoothDevice `json:"connected_devices"`
	AutoPowerOffMinutes int               `json:"auto_power_off_minutes"`
	IdleSeconds         int64             `json:"idle_seconds"`
}

// BluetoothControl is an optional extension implemented by the Bluetooth
// driver. Keeping it separate from Driver leaves other transports independent.
type BluetoothControl interface {
	BluetoothStatus(context.Context) (BluetoothStatus, error)
	SetBluetoothPower(context.Context, bool) error
	SetBluetoothDiscoverable(context.Context, bool) error
	PairBluetooth(context.Context, string) error
}

func (s *Service) bluetoothControl() (BluetoothControl, error) {
	driver := s.drivers[domainMedia.PlatformBluetooth]
	if driver == nil {
		return nil, ErrTransportUnavailable
	}
	control, ok := driver.(BluetoothControl)
	if !ok {
		return nil, ErrUnsupportedOperation
	}
	return control, nil
}

func (s *Service) GetBluetoothStatus(ctx context.Context) (BluetoothStatus, error) {
	control, err := s.bluetoothControl()
	if err != nil {
		return BluetoothStatus{}, err
	}
	return control.BluetoothStatus(ctx)
}

func (s *Service) SetBluetoothPower(ctx context.Context, powered bool) (BluetoothStatus, error) {
	control, err := s.bluetoothControl()
	if err != nil {
		return BluetoothStatus{}, err
	}
	if err := control.SetBluetoothPower(ctx, powered); err != nil {
		return BluetoothStatus{}, err
	}
	return control.BluetoothStatus(ctx)
}

func (s *Service) SetBluetoothDiscoverable(ctx context.Context, discoverable bool) (BluetoothStatus, error) {
	control, err := s.bluetoothControl()
	if err != nil {
		return BluetoothStatus{}, err
	}
	if err := control.SetBluetoothDiscoverable(ctx, discoverable); err != nil {
		return BluetoothStatus{}, err
	}
	return control.BluetoothStatus(ctx)
}

func (s *Service) PairBluetooth(ctx context.Context, address string) error {
	control, err := s.bluetoothControl()
	if err != nil {
		return err
	}
	address = strings.TrimSpace(address)
	if address == "" {
		return errors.New("Bluetooth device address is required")
	}
	return control.PairBluetooth(ctx, address)
}
