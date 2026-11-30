package queue

import (
	"fmt"

	amqp091 "github.com/rabbitmq/amqp091-go"
)

// DefaultQueueName is used when RABBITMQ_QUEUE is not set in .env.
const DefaultQueueName = "email_queue"

// DeadLetterQueueName is the queue where messages that can never be processed
// are parked (instead of being lost, or retried forever).
func DeadLetterQueueName(queueName string) string {
	return queueName + ".dead"
}

// declareQueues creates the main queue and its dead-letter queue if they do
// not exist yet. The publisher and the consumer both call it, so whoever
// starts first creates them. Declaring is idempotent ONLY when the settings are
// identical, which is why the settings live in this one function.
func declareQueues(ch *amqp091.Channel, queueName string) error {
	dead := DeadLetterQueueName(queueName)

	// durable=true (the queue survives a broker restart), autoDelete=false,
	// exclusive=false, noWait=false.
	if _, err := ch.QueueDeclare(dead, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare queue %s failed: %w", dead, err)
	}

	// A message that is rejected (Reject with requeue=false) goes to the
	// default exchange ("") with the routing key = the dead-letter queue name.
	args := amqp091.Table{
		"x-dead-letter-exchange":    "",
		"x-dead-letter-routing-key": dead,
	}
	if _, err := ch.QueueDeclare(queueName, true, false, false, false, args); err != nil {
		return fmt.Errorf("declare queue %s failed: %w", queueName, err)
	}
	return nil
}