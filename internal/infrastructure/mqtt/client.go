// Package mqtt provides the MQTT client interface, Paho wrapper, and testing mock.
package mqtt

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
)

var (
	ErrNotConnected = errors.New("mqtt: client is not connected")
	// ErrPublishOutcomeUnknown wraps a publish whose context expired before
	// the broker ack: the message may or may not have been delivered, so a
	// blind retry can duplicate a physical command (audit C13).
	ErrPublishOutcomeUnknown = errors.New("mqtt: publish outcome unknown (context expired before broker ack)")
)

// MessageHandler is the signature for functions receiving incoming MQTT payloads.
type MessageHandler func(topic string, payload []byte)

// Client is the interface used by adapters to interact with an MQTT broker.
type Client interface {
	Connect(ctx context.Context) error
	Disconnect(quiesceMs uint)
	IsConnected() bool
	Publish(ctx context.Context, topic string, qos byte, retained bool, payload []byte) error
	Subscribe(ctx context.Context, topic string, qos byte, handler MessageHandler) error
	Unsubscribe(ctx context.Context, topics ...string) error
}

// Config defines connection parameters for an MQTT broker.
type Config struct {
	BrokerURL    string
	ClientID     string
	Username     string
	Password     string
	CleanSession bool
	KeepAlive    time.Duration
	TLSConfig    *tls.Config
}

type subscription struct {
	qos      byte
	handlers []MessageHandler
	// mu serializes dispatch for this topic pattern so a slow handler
	// (e.g. synchronous DB work in zigbee2mqtt) blocks only its own topic,
	// not every MQTT delivery, while per-topic order is preserved.
	mu sync.Mutex
}

// PahoClient implements Client using eclipse/paho.mqtt.golang.
//
// Subscriptions are kept in a registry and re-established from the
// OnConnect handler on every (re)connect (audit C13): adapters subscribe
// once in Start and survive broker restarts / network drops without
// becoming silently mute. Subscribe while disconnected registers the
// subscription for the next connect instead of failing.
type PahoClient struct {
	client paho.Client

	mu            sync.Mutex
	subscriptions map[string]*subscription
	connects      int
}

// NewPahoClient creates a new PahoClient configured with the given options.
func NewPahoClient(cfg Config) *PahoClient {
	opts := paho.NewClientOptions()
	opts.AddBroker(cfg.BrokerURL)
	opts.SetClientID(cfg.ClientID)
	opts.SetCleanSession(cfg.CleanSession)
	if cfg.Username != "" {
		opts.SetUsername(cfg.Username)
		opts.SetPassword(cfg.Password)
	}
	if cfg.KeepAlive > 0 {
		opts.SetKeepAlive(cfg.KeepAlive)
	}
	if cfg.TLSConfig != nil {
		opts.SetTLSConfig(cfg.TLSConfig)
	}
	opts.SetAutoReconnect(true)
	opts.SetMaxReconnectInterval(30 * time.Second)
	opts.SetConnectRetry(true)
	opts.SetConnectRetryInterval(5 * time.Second)
	// ResumeSubs asks Paho to also restore subscriptions itself; our
	// registry resubscribe below is the authoritative mechanism and works
	// with clean sessions too.
	opts.SetResumeSubs(true)
	// Handlers run in our per-topic dispatch, not Paho's ordered loop.
	opts.SetOrderMatters(false)

	c := &PahoClient{subscriptions: make(map[string]*subscription)}
	opts.SetOnConnectHandler(func(_ paho.Client) { c.onConnect() })
	opts.SetConnectionLostHandler(func(_ paho.Client, err error) {
		slog.Warn("mqtt: connection lost; subscriptions will be re-established on reconnect", "error", err)
	})
	c.client = paho.NewClient(opts)
	return c
}

// onConnect (re)subscribes every registered topic. It runs on first connect
// and on every auto-reconnect.
func (c *PahoClient) onConnect() {
	c.mu.Lock()
	c.connects++
	connects := c.connects
	topics := make(map[string]byte, len(c.subscriptions))
	for topic, sub := range c.subscriptions {
		topics[topic] = sub.qos
	}
	c.mu.Unlock()

	for topic, qos := range topics {
		if err := c.subscribeWire(topic, qos); err != nil {
			slog.Error("mqtt: resubscribe failed", "topic", topic, "error", err)
		}
	}
	if len(topics) > 0 {
		slog.Info("mqtt: connected, subscriptions (re)established", "connect_number", connects, "topics", len(topics))
	}
}

// subscribeWire performs the actual broker SUBSCRIBE for a registered topic.
func (c *PahoClient) subscribeWire(topic string, qos byte) error {
	handler := func(_ paho.Client, msg paho.Message) {
		c.dispatch(topic, msg.Topic(), msg.Payload())
	}
	token := c.client.Subscribe(topic, qos, handler)
	if !token.WaitTimeout(10 * time.Second) {
		return fmt.Errorf("mqtt: subscribe %s timed out", topic)
	}
	return token.Error()
}

func (c *PahoClient) dispatch(pattern, topic string, payload []byte) {
	c.mu.Lock()
	sub := c.subscriptions[pattern]
	c.mu.Unlock()
	if sub == nil {
		return
	}
	sub.mu.Lock()
	defer sub.mu.Unlock()
	c.mu.Lock()
	handlers := append([]MessageHandler(nil), sub.handlers...)
	c.mu.Unlock()
	for _, h := range handlers {
		func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("mqtt: handler panic recovered", "topic", topic, "panic", fmt.Sprintf("%v", r))
				}
			}()
			h(topic, payload)
		}()
	}
}

// SubscriptionCount reports how many topic patterns are registered
// (diagnostics/tests).
func (c *PahoClient) SubscriptionCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.subscriptions)
}

// Connect initiates connection to the MQTT broker.
func (c *PahoClient) Connect(ctx context.Context) error {
	token := c.client.Connect()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-token.Done():
		return token.Error()
	}
}

// Disconnect gracefully terminates the broker connection.
func (c *PahoClient) Disconnect(quiesceMs uint) {
	c.client.Disconnect(quiesceMs)
}

// IsConnected returns whether the client is currently connected.
func (c *PahoClient) IsConnected() bool {
	return c.client.IsConnected()
}

// Publish sends a payload to the given topic.
func (c *PahoClient) Publish(ctx context.Context, topic string, qos byte, retained bool, payload []byte) error {
	if !c.IsConnected() {
		return ErrNotConnected
	}
	token := c.client.Publish(topic, qos, retained, payload)
	select {
	case <-ctx.Done():
		return fmt.Errorf("%w: %v", ErrPublishOutcomeUnknown, ctx.Err())
	case <-token.Done():
		return token.Error()
	}
}

// Subscribe registers handler for topic and, when connected, subscribes on
// the broker. The registration survives reconnects (see onConnect); when
// disconnected it takes effect on the next connect.
func (c *PahoClient) Subscribe(ctx context.Context, topic string, qos byte, handler MessageHandler) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	sub, exists := c.subscriptions[topic]
	if !exists {
		sub = &subscription{qos: qos}
		c.subscriptions[topic] = sub
	}
	sub.qos = qos
	sub.handlers = append(sub.handlers, handler)
	c.mu.Unlock()

	if c.client != nil && c.client.IsConnected() {
		if err := c.subscribeWire(topic, qos); err != nil {
			// Keep the registration: onConnect will retry it. Surface the
			// wire failure so Start can log/decide.
			return err
		}
	}
	return nil
}

// Unsubscribe removes the registration (so it is not resurrected on
// reconnect) and unsubscribes on the broker when connected.
func (c *PahoClient) Unsubscribe(ctx context.Context, topics ...string) error {
	c.mu.Lock()
	for _, t := range topics {
		delete(c.subscriptions, t)
	}
	c.mu.Unlock()
	if c.client == nil || !c.client.IsConnected() {
		return nil
	}
	token := c.client.Unsubscribe(topics...)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-token.Done():
		return token.Error()
	}
}

// MockClient is an in-memory Client implementation for unit and integration testing.
type MockClient struct {
	mu          sync.RWMutex
	connected   bool
	subscribers map[string][]MessageHandler
	published   []PublishedMessage
}

// PublishedMessage records an outbound publish call on the mock.
type PublishedMessage struct {
	Topic    string
	QoS      byte
	Retained bool
	Payload  []byte
}

// NewMockClient constructs a MockClient.
func NewMockClient() *MockClient {
	return &MockClient{
		connected:   true,
		subscribers: make(map[string][]MessageHandler),
	}
}

func (m *MockClient) Connect(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.connected = true
	return nil
}

func (m *MockClient) Disconnect(quiesceMs uint) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.connected = false
}

func (m *MockClient) IsConnected() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.connected
}

func (m *MockClient) Publish(ctx context.Context, topic string, qos byte, retained bool, payload []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.connected {
		return ErrNotConnected
	}
	m.published = append(m.published, PublishedMessage{
		Topic:    topic,
		QoS:      qos,
		Retained: retained,
		Payload:  payload,
	})

	// Dispatch to subscribers
	for pattern, handlers := range m.subscribers {
		if matchTopic(pattern, topic) {
			for _, h := range handlers {
				go h(topic, payload)
			}
		}
	}
	return nil
}

func (m *MockClient) Subscribe(ctx context.Context, topic string, qos byte, handler MessageHandler) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.subscribers[topic] = append(m.subscribers[topic], handler)
	return nil
}

func (m *MockClient) Unsubscribe(ctx context.Context, topics ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range topics {
		delete(m.subscribers, t)
	}
	return nil
}

// GetPublished returns a copy of messages published to the mock.
func (m *MockClient) GetPublished() []PublishedMessage {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]PublishedMessage, len(m.published))
	copy(out, m.published)
	return out
}

// SimulateIncoming dispatches an incoming MQTT message to matching handlers.
func (m *MockClient) SimulateIncoming(topic string, payload []byte) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for pattern, handlers := range m.subscribers {
		if matchTopic(pattern, topic) {
			for _, h := range handlers {
				h(topic, payload)
			}
		}
	}
}

func matchTopic(pattern, topic string) bool {
	if pattern == "#" || pattern == topic {
		return true
	}
	pParts := splitTopic(pattern)
	tParts := splitTopic(topic)

	for i := 0; i < len(pParts); i++ {
		if pParts[i] == "#" {
			return true
		}
		if i >= len(tParts) {
			return false
		}
		if pParts[i] != "+" && pParts[i] != tParts[i] {
			return false
		}
	}
	return len(pParts) == len(tParts)
}

func splitTopic(t string) []string {
	var parts []string
	curr := ""
	for i := 0; i < len(t); i++ {
		if t[i] == '/' {
			parts = append(parts, curr)
			curr = ""
		} else {
			curr += string(t[i])
		}
	}
	parts = append(parts, curr)
	return parts
}
