package mqtt

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
)

// Regression tests for audit C13: subscriptions must be re-established on
// reconnect, without adapters re-subscribing.

type fakeToken struct{ done chan struct{} }

func newFakeToken() *fakeToken                      { t := &fakeToken{done: make(chan struct{})}; close(t.done); return t }
func (t *fakeToken) Wait() bool                     { <-t.done; return true }
func (t *fakeToken) WaitTimeout(time.Duration) bool { <-t.done; return true }
func (t *fakeToken) Done() <-chan struct{}          { return t.done }
func (t *fakeToken) Error() error                   { return nil }

type fakePaho struct {
	mu         sync.Mutex
	connected  bool
	subscribes []string
	handlers   map[string]paho.MessageHandler
}

func (f *fakePaho) IsConnected() bool      { f.mu.Lock(); defer f.mu.Unlock(); return f.connected }
func (f *fakePaho) IsConnectionOpen() bool { return f.IsConnected() }
func (f *fakePaho) Connect() paho.Token {
	f.mu.Lock()
	f.connected = true
	f.mu.Unlock()
	return newFakeToken()
}
func (f *fakePaho) Disconnect(uint)                                    { f.mu.Lock(); f.connected = false; f.mu.Unlock() }
func (f *fakePaho) Publish(string, byte, bool, interface{}) paho.Token { return newFakeToken() }
func (f *fakePaho) Subscribe(topic string, qos byte, handler paho.MessageHandler) paho.Token {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subscribes = append(f.subscribes, topic)
	if f.handlers == nil {
		f.handlers = map[string]paho.MessageHandler{}
	}
	f.handlers[topic] = handler
	return newFakeToken()
}
func (f *fakePaho) SubscribeMultiple(filters map[string]byte, handler paho.MessageHandler) paho.Token {
	return newFakeToken()
}
func (f *fakePaho) Unsubscribe(topics ...string) paho.Token {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range topics {
		delete(f.handlers, t)
	}
	return newFakeToken()
}
func (f *fakePaho) AddRoute(topic string, handler paho.MessageHandler) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.handlers == nil {
		f.handlers = map[string]paho.MessageHandler{}
	}
	f.handlers[topic] = handler
}
func (f *fakePaho) DeleteRoute(topic string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.handlers, topic)
}
func (f *fakePaho) OptionsReader() paho.ClientOptionsReader { return paho.ClientOptionsReader{} }

func (f *fakePaho) subscribeCount(topic string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, t := range f.subscribes {
		if t == topic {
			n++
		}
	}
	return n
}

func TestPahoClient_ResubscribesOnReconnect(t *testing.T) {
	fake := &fakePaho{connected: true}
	c := &PahoClient{client: fake, subscriptions: map[string]*subscription{}}
	ctx := context.Background()

	received := make(chan string, 4)
	if err := c.Subscribe(ctx, "zigbee2mqtt/+", 1, func(topic string, payload []byte) {
		received <- topic + "=" + string(payload)
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.Subscribe(ctx, "esphome/+/state", 0, func(string, []byte) {}); err != nil {
		t.Fatal(err)
	}
	if fake.subscribeCount("zigbee2mqtt/+") != 1 {
		t.Fatalf("initial subscribe missing: %v", fake.subscribes)
	}

	// Broker restart: connection drops, Paho auto-reconnects and fires
	// OnConnect. Adapters do not re-subscribe; the registry must.
	fake.mu.Lock()
	fake.connected = false
	fake.handlers = map[string]paho.MessageHandler{} // broker forgot us (clean session)
	fake.mu.Unlock()
	fake.Connect()
	c.onConnect()

	if fake.subscribeCount("zigbee2mqtt/+") != 2 || fake.subscribeCount("esphome/+/state") != 2 {
		t.Fatalf("resubscribe on reconnect missing: %v", fake.subscribes)
	}
	// Delivery works again through the re-registered handler.
	fake.mu.Lock()
	h := fake.handlers["zigbee2mqtt/+"]
	fake.mu.Unlock()
	if h == nil {
		t.Fatal("no wire handler after reconnect")
	}
	h(fake, &fakeMessage{topic: "zigbee2mqtt/lamp", payload: []byte("ON")})
	select {
	case got := <-received:
		if got != "zigbee2mqtt/lamp=ON" {
			t.Fatalf("received %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("handler not called after reconnect")
	}

	// Unsubscribe removes the registration: reconnect must not resurrect it.
	if err := c.Unsubscribe(ctx, "esphome/+/state"); err != nil {
		t.Fatal(err)
	}
	c.onConnect()
	if fake.subscribeCount("esphome/+/state") != 2 {
		t.Fatalf("unsubscribed topic resurrected: %v", fake.subscribes)
	}
}

func TestPahoClient_SubscribeWhileDisconnectedRegistersForConnect(t *testing.T) {
	fake := &fakePaho{connected: false}
	c := &PahoClient{client: fake, subscriptions: map[string]*subscription{}}
	if err := c.Subscribe(context.Background(), "domus/+/state", 0, func(string, []byte) {}); err != nil {
		t.Fatal(err)
	}
	if len(fake.subscribes) != 0 {
		t.Fatalf("wire subscribe while disconnected: %v", fake.subscribes)
	}
	fake.Connect()
	c.onConnect()
	if fake.subscribeCount("domus/+/state") != 1 {
		t.Fatalf("queued subscription not established on connect: %v", fake.subscribes)
	}
}

func TestPahoClient_PublishContextExpiryIsOutcomeUnknown(t *testing.T) {
	fake := &fakePaho{connected: true}
	c := &PahoClient{client: fake, subscriptions: map[string]*subscription{}}
	// fake Publish returns an already-done token; use a cancelled context
	// and a blocking token via a wrapper client instead.
	blocking := &blockingPublishPaho{fakePaho: fake}
	c.client = blocking
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := c.Publish(ctx, "domus/x/set", 1, false, []byte("ON"))
	if !errors.Is(err, ErrPublishOutcomeUnknown) {
		t.Fatalf("err=%v, want ErrPublishOutcomeUnknown", err)
	}
}

type blockingPublishPaho struct{ *fakePaho }

func (b *blockingPublishPaho) Publish(string, byte, bool, interface{}) paho.Token {
	return &fakeToken{done: make(chan struct{})} // never completes
}

type fakeMessage struct {
	topic   string
	payload []byte
}

func (m *fakeMessage) Duplicate() bool   { return false }
func (m *fakeMessage) Qos() byte         { return 0 }
func (m *fakeMessage) Retained() bool    { return false }
func (m *fakeMessage) Topic() string     { return m.topic }
func (m *fakeMessage) MessageID() uint16 { return 1 }
func (m *fakeMessage) Payload() []byte   { return m.payload }
func (m *fakeMessage) Ack()              {}
