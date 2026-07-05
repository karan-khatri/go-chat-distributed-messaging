package mqtt

import (
	"encoding/json"
	"os"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

// MQTTClient wraps the paho MQTT client with a standard event envelope.
type MQTTClient struct {
	client      mqtt.Client
	broker      string
	clientID    string
	username    string
	password    string
	serviceName string
	logger      *logrus.Logger
}

// MessageHandler is an alias for paho's MessageHandler.
type MessageHandler = mqtt.MessageHandler

// NewMQTTClient creates a new MQTT client.
// username and password are required when the broker has allow_anonymous false.
func NewMQTTClient(broker, clientID, serviceName, username, password string, logger *logrus.Logger) *MQTTClient {
	return &MQTTClient{
		broker:      broker,
		clientID:    clientID,
		serviceName: serviceName,
		username:    username,
		password:    password,
		logger:      logger,
	}
}

// Connect connects to the MQTT broker.
func (m *MQTTClient) Connect() error {
	opts := mqtt.NewClientOptions()
	opts.AddBroker(m.broker)
	host, _ := os.Hostname()
	opts.SetClientID(m.clientID + "-" + host)
	opts.SetAutoReconnect(true)
	opts.SetConnectRetry(true)
	opts.SetConnectRetryInterval(5 * time.Second)

	if m.username != "" {
		opts.SetUsername(m.username)
		opts.SetPassword(m.password)
	}

	opts.OnConnect = func(_ mqtt.Client) {
		m.logger.WithField("broker", m.broker).Info("[mqtt] Connected to broker")
	}
	opts.OnConnectionLost = func(_ mqtt.Client, err error) {
		m.logger.WithError(err).Warn("[mqtt] Connection lost")
	}

	m.client = mqtt.NewClient(opts)
	token := m.client.Connect()
	token.Wait()
	return token.Error()
}

// Disconnect gracefully disconnects from the broker.
func (m *MQTTClient) Disconnect() {
	m.client.Disconnect(250)
	m.logger.Info("[mqtt] Disconnected from broker")
}

// PublishEvent publishes a payload wrapped in the standard event envelope.
func (m *MQTTClient) PublishEvent(topic string, payload interface{}) error {
	event := map[string]interface{}{
		"event_id":   uuid.New().String(),
		"timestamp":  time.Now().UTC().Format(time.RFC3339),
		"service":    m.serviceName,
		"event_type": topic,
		"payload":    payload,
	}
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	token := m.client.Publish(topic, 1, false, data)
	token.Wait()
	if token.Error() != nil {
		m.logger.WithError(token.Error()).WithField("topic", topic).Warn("[mqtt] Publish failed")
		return token.Error()
	}
	return nil
}

// Subscribe subscribes to a topic with the given handler.
func (m *MQTTClient) Subscribe(topic string, callback mqtt.MessageHandler) error {
	token := m.client.Subscribe(topic, 1, callback)
	token.Wait()
	return token.Error()
}
