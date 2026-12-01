package queue

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// fakeSender records what it was asked to send and returns a chosen error.
type fakeSender struct {
	err   error
	calls int
}

func (f *fakeSender) SendReturnConfirmation(ReturnConfirmationMessage) error {
	f.calls++
	return f.err
}

func TestHandle(t *testing.T) {
	good := `{"message_id":"m1","loan_id":1,"user_id":2,"email":"a@b.com"}`

	tests := []struct {
		name      string
		body      string
		sendErr   error
		want      Outcome
		wantCalls int
	}{
		{"valid message is acked", good, nil, OutcomeAck, 1},
		{"broken JSON is dead-lettered", `{not json`, nil, OutcomeDeadLetter, 0},
		{"missing email is dead-lettered", `{"loan_id":1,"user_id":2}`, nil, OutcomeDeadLetter, 0},
		{"zero loan id is dead-lettered", `{"loan_id":0,"user_id":2,"email":"a@b.com"}`, nil, OutcomeDeadLetter, 0},
		{"temporary send error is retried", good, errors.New("smtp timeout"), OutcomeRetry, 1},
		{"permanent send error is dead-lettered", good, fmt.Errorf("no such mailbox: %w", ErrPermanent), OutcomeDeadLetter, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sender := &fakeSender{err: tc.sendErr}
			if got := Handle([]byte(tc.body), sender); got != tc.want {
				t.Fatalf("outcome = %v, want %v", got, tc.want)
			}
			if sender.calls != tc.wantCalls {
				t.Fatalf("sender calls = %d, want %d", sender.calls, tc.wantCalls)
			}
		})
	}
}

func TestMessageJSONFieldNames(t *testing.T) {
	msg := ReturnConfirmationMessage{
		MessageID: "m1", LoanID: 5, UserID: 9, Email: "a@b.com",
		DaysLate: 2, FineAmount: 20000, ReturnedAt: time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC),
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"message_id"`, `"loan_id"`, `"user_id"`, `"email"`, `"days_late"`, `"fine_amount"`, `"returned_at"`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("JSON %s has no key %s", raw, key)
		}
	}
	var back ReturnConfirmationMessage
	if err := json.Unmarshal(raw, &back); err != nil || !back.ReturnedAt.Equal(msg.ReturnedAt) || back.LoanID != 5 {
		t.Fatalf("round trip failed: %+v, %v", back, err)
	}
}

func TestNewMessageID(t *testing.T) {
	a, b := NewMessageID(), NewMessageID()
	if len(a) != 32 || a == b {
		t.Fatalf("expected two different 32-character ids, got %q and %q", a, b)
	}
}

func TestNoopPublisher(t *testing.T) {
	var p Publisher = NoopPublisher{}
	if err := p.PublishReturnConfirmation(ReturnConfirmationMessage{}); err != nil {
		t.Fatal(err)
	}
}