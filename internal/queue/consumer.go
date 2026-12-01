package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	amqp091 "github.com/rabbitmq/amqp091-go"
)

// ErrPermanent is wrapped by a sender when retrying can never help (for
// example: the email address does not exist).
var ErrPermanent = errors.New("permanent error")

// retryDelay is how long the consumer waits before it puts a failed message
// back. Without it, a broken email server would be hit thousands of times per
// second by the same message.
const retryDelay = 5 * time.Second

// EmailSender sends the confirmation email. The consumer only knows this
// interface, so tests use a fake and production can use a real provider.
type EmailSender interface {
	SendReturnConfirmation(msg ReturnConfirmationMessage) error
}

// Outcome tells the consumer what to do with a message after Handle.
type Outcome int

const (
	OutcomeAck        Outcome = iota // done: remove it from the queue
	OutcomeDeadLetter                // can never work: move it to the dead-letter queue
	OutcomeRetry                     // temporary problem: put it back in the queue
)

// Handle processes ONE message body. It does not touch RabbitMQ, so it can be
// tested without a broker.
func Handle(body []byte, sender EmailSender) Outcome {
	var msg ReturnConfirmationMessage
	if err := json.Unmarshal(body, &msg); err != nil {
		log.Println("worker: message is not valid JSON, dead-lettering:", err)
		return OutcomeDeadLetter
	}
	if err := msg.Validate(); err != nil {
		log.Printf("worker: message %q is invalid, dead-lettering: %v", msg.MessageID, err)
		return OutcomeDeadLetter
	}

	if err := sender.SendReturnConfirmation(msg); err != nil {
		if errors.Is(err, ErrPermanent) {
			log.Printf("worker: message %q cannot be sent, dead-lettering: %v", msg.MessageID, err)
			return OutcomeDeadLetter
		}
		log.Printf("worker: message %q failed, will retry: %v", msg.MessageID, err)
		return OutcomeRetry
	}
	return OutcomeAck
}

// Consumer reads messages from the queue and gives them to Handle.
type Consumer struct {
	url       string
	queueName string
	sender    EmailSender
}

func NewConsumer(url, queueName string, sender EmailSender) *Consumer {
	return &Consumer{url: url, queueName: queueName, sender: sender}
}

// Run connects and processes messages one at a time. It returns nil when ctx is
// cancelled (a normal shutdown) and an error when the connection is lost; the
// caller decides whether to start it again.
func (c *Consumer) Run(ctx context.Context) error {
	conn, err := amqp091.DialConfig(c.url, amqp091.Config{
		Heartbeat: 10 * time.Second,
		Locale:    "en_US",
		Dial:      amqp091.DefaultDial(dialTimeout),
	})
	if err != nil {
		return fmt.Errorf("connect to RabbitMQ failed: %w", err)
	}
	defer conn.Close() // messages we did not ack go back to the queue

	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("open RabbitMQ channel failed: %w", err)
	}
	if err := declareQueues(ch, c.queueName); err != nil {
		return err
	}

	// Prefetch 1: the broker gives us only one unacknowledged message at a
	// time. Otherwise it would pour the whole queue into this worker, and the
	// other workers (if you start more) would sit idle.
	if err := ch.Qos(1, 0, false); err != nil {
		return fmt.Errorf("set prefetch failed: %w", err)
	}

	// autoAck=false: we tell the broker ourselves when a message is DONE.
	// If the worker crashes before that, the message is not lost.
	deliveries, err := ch.Consume(c.queueName, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("start consuming failed: %w", err)
	}
	log.Printf("worker: waiting for messages on %q", c.queueName)

	for {
		select {
		case <-ctx.Done():
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return errors.New("RabbitMQ closed the delivery channel")
			}
			if err := c.finish(ctx, d); err != nil {
				return err
			}
		}
	}
}

// finish handles one delivery and answers the broker (ack / reject / nack).
func (c *Consumer) finish(ctx context.Context, d amqp091.Delivery) error {
	switch Handle(d.Body, c.sender) {
	case OutcomeAck:
		return d.Ack(false)
	case OutcomeDeadLetter:
		return d.Reject(false) // requeue=false: the queue's dead-letter rule moves it
	default: // OutcomeRetry
		select {
		case <-ctx.Done():
			// Shutting down: no answer is needed, the broker puts the message
			// back when our connection closes.
			return nil
		case <-time.After(retryDelay):
		}
		return d.Nack(false, true) // requeue=true: back into the queue
	}
}