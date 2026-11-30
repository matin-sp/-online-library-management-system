package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	amqp091 "github.com/rabbitmq/amqp091-go"
)

const (
	dialTimeout    = 3 * time.Second // how long we wait to reach the broker
	publishTimeout = 5 * time.Second // how long we wait for the broker's "I stored it"
)

// Publisher is what the rest of the application knows about the queue.
// The service depends on this interface, not on RabbitMQ, so a test can pass a
// fake and a developer without RabbitMQ can pass NoopPublisher.
type Publisher interface {
	PublishReturnConfirmation(msg ReturnConfirmationMessage) error
	Close() error
}

// RabbitMQPublisher sends messages to one durable queue.
//
// It connects lazily and reconnects by itself: if the broker restarts, the
// next publish opens a new connection. One mutex protects the connection,
// because an AMQP channel must not be used by two goroutines at the same time
// and Gin runs every request in its own goroutine.
type RabbitMQPublisher struct {
	url       string
	queueName string

	mu      sync.Mutex // protects conn and channel
	conn    *amqp091.Connection
	channel *amqp091.Channel
}

// NewRabbitMQPublisher only stores the settings. It does not touch the network;
// call Connect to check the broker at startup.
func NewRabbitMQPublisher(url, queueName string) *RabbitMQPublisher {
	return &RabbitMQPublisher{url: url, queueName: queueName}
}

// Connect opens the connection now (used once at startup, to print a warning
// if the broker is down). PublishReturnConfirmation also connects when needed.
func (p *RabbitMQPublisher) Connect() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ensureLocked()
}

// ensureLocked makes sure there is a working connection and channel.
// The caller must hold p.mu.
func (p *RabbitMQPublisher) ensureLocked() error {
	if p.conn != nil && !p.conn.IsClosed() && p.channel != nil && !p.channel.IsClosed() {
		return nil
	}
	p.closeLocked() // throw away a half-dead connection, if any

	conn, err := amqp091.DialConfig(p.url, amqp091.Config{
		Heartbeat: 10 * time.Second,
		Locale:    "en_US",
		Dial:      amqp091.DefaultDial(dialTimeout),
	})
	if err != nil {
		return fmt.Errorf("connect to RabbitMQ failed: %w", err)
	}

	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("open RabbitMQ channel failed: %w", err)
	}

	// Publisher confirms: from now on the broker answers every publish with
	// "ack" (I have it) or "nack" (I could not take it).
	if err := ch.Confirm(false); err != nil {
		_ = conn.Close()
		return fmt.Errorf("enable publisher confirms failed: %w", err)
	}

	if err := declareQueues(ch, p.queueName); err != nil {
		_ = conn.Close()
		return err
	}

	p.conn, p.channel = conn, ch
	return nil
}

// closeLocked closes and forgets the connection. The caller must hold p.mu.
func (p *RabbitMQPublisher) closeLocked() {
	if p.channel != nil {
		_ = p.channel.Close()
	}
	if p.conn != nil {
		_ = p.conn.Close()
	}
	p.conn, p.channel = nil, nil
}

// PublishReturnConfirmation puts one message into the queue and waits until the
// broker confirms it has taken it. A nil result means the broker has the
// message; an error means we do not know, or the broker refused.
func (p *RabbitMQPublisher) PublishReturnConfirmation(msg ReturnConfirmationMessage) error {
	if msg.MessageID == "" {
		msg.MessageID = NewMessageID()
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal message to JSON failed: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), publishTimeout)
	defer cancel()

	p.mu.Lock()
	defer p.mu.Unlock()

	if err := p.ensureLocked(); err != nil {
		return err
	}

	// "" is the default exchange: it delivers the message to the queue whose
	// name equals the routing key.
	confirmation, err := p.channel.PublishWithDeferredConfirmWithContext(ctx,
		"",          // exchange
		p.queueName, // routing key
		false,       // mandatory
		false,       // immediate (not supported by RabbitMQ, always false)
		amqp091.Publishing{
			ContentType: "application/json",
			MessageId:   msg.MessageID,
			Timestamp:   time.Now(),
			Type:        "return_confirmation",
			Body:        body,
			// Persistent: RabbitMQ writes the message to disk. Together with
			// a durable queue it survives a broker restart.
			DeliveryMode: amqp091.Persistent,
		},
	)
	if err != nil {
		p.closeLocked() // the next publish starts with a fresh connection
		return fmt.Errorf("publish message to queue failed: %w", err)
	}

	acked, err := confirmation.WaitContext(ctx)
	if err != nil {
		p.closeLocked()
		return fmt.Errorf("waiting for broker confirmation failed: %w", err)
	}
	if !acked {
		return errors.New("broker refused the message (nack)")
	}
	return nil
}

// Close closes the connection. It is safe to call it more than once.
func (p *RabbitMQPublisher) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closeLocked()
	return nil
}

// NoopPublisher does nothing. main.go uses it when RABBITMQ_URL is empty, so
// the application also runs on a computer without RabbitMQ.
type NoopPublisher struct{}

func (NoopPublisher) PublishReturnConfirmation(ReturnConfirmationMessage) error { return nil }
func (NoopPublisher) Close() error                                              { return nil }