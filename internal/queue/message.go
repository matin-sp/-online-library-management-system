package queue

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)


// MessageID is unique for every message. RabbitMQ can deliver the same message
// twice in rare cases (at-least-once delivery), and the id lets a consumer
// notice a duplicate.
type ReturnConfirmationMessage struct {
	MessageID  string    `json:"message_id"`
	LoanID     int       `json:"loan_id"`
	UserID     int       `json:"user_id"`
	Email      string    `json:"email"`
	DaysLate   int       `json:"days_late"`   // 0 when the book was on time
	FineAmount int64     `json:"fine_amount"` // in rial, 0 when there is no fine
	ReturnedAt time.Time `json:"returned_at"`
}


func (m ReturnConfirmationMessage) Validate() error {
	if m.LoanID < 1 || m.UserID < 1 {
		return errors.New("loan_id and user_id must be positive")
	}
	if !strings.Contains(m.Email, "@") {
		return errors.New("email is missing or invalid")
	}
	return nil
}

// NewMessageID returns 32 random hex characters (16 random bytes).
func NewMessageID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failing means the operating system is broken.
		panic("queue: cannot read random bytes: " + err.Error())
	}
	return hex.EncodeToString(b)
}