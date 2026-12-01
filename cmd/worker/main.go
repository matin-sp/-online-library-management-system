package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/matin-sp/-online-library-management-system/internal/queue"
)

// The worker is a SECOND program, next to the API (cmd/api). It has no HTTP
// server and no database: it only reads messages from RabbitMQ and "sends"
// the emails. Run it in its own terminal:  go run ./cmd/worker
func main() {
	// .env is optional here: in production the variables come from the system.
	_ = godotenv.Load()

	url := os.Getenv("RABBITMQ_URL")
	if url == "" {
		log.Fatal("RABBITMQ_URL is missing in .env file")
	}
	queueName := os.Getenv("RABBITMQ_QUEUE")
	if queueName == "" {
		queueName = queue.DefaultQueueName
	}

	// ctx is cancelled when you press Ctrl+C (or the system sends SIGTERM), so
	// the worker can finish its current message and stop cleanly.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	consumer := queue.NewConsumer(url, queueName, queue.LogEmailSender{})

	// If the connection is lost (for example RabbitMQ restarts), wait a little
	// and connect again, until the user stops the worker.
	for {
		err := consumer.Run(ctx)
		if ctx.Err() != nil {
			log.Println("worker stopped")
			return
		}
		log.Println("worker: consumer stopped, connecting again in 3 seconds:", err)
		select {
		case <-ctx.Done():
			log.Println("worker stopped")
			return
		case <-time.After(3 * time.Second):
		}
	}
}