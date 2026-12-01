package service

import (
	"log"

	"github.com/matin-sp/-online-library-management-system/internal/queue"
)

// buildReturnMessage turns the result of a return into the queue message.
// It is a plain function (no database, no network) so it is easy to test.
func buildReturnMessage(result *ReturnResult, email string) queue.ReturnConfirmationMessage {
	msg := queue.ReturnConfirmationMessage{
		LoanID:     result.Loan.ID,
		UserID:     result.Loan.UserID,
		Email:      email,
		ReturnedAt: *result.Loan.ReturnedAt, // MarkReturned always fills it
	}
	if result.Fine != nil {
		msg.DaysLate = result.Fine.DaysLate
		msg.FineAmount = result.Fine.Amount
	}
	return msg
}

// announceReturn publishes the "book returned" message.
//
// It never returns an error and never fails the return: the book is already
// back and the fine is already saved, and the user must not get an error
// message because an email could not be queued. A failure is only logged.
//
// Known limit (a good thing to know for the mentor): if the application
// crashes, or RabbitMQ is down, between Commit and this publish, the email is
// lost. The fix for that is the "transactional outbox" pattern (the message is
// saved in a database table inside the same transaction and sent later).
func (s *LoanService) announceReturn(result *ReturnResult) {
	// A plain read, so it uses s.db: the transaction is already finished.
	email, err := s.users.EmailByID(s.db, result.Loan.UserID)
	if err != nil {
		log.Printf("return notification skipped for loan %d: cannot read the user's email: %v", result.Loan.ID, err)
		return
	}
	if err := s.publisher.PublishReturnConfirmation(buildReturnMessage(result, email)); err != nil {
		log.Printf("return notification NOT queued for loan %d: %v", result.Loan.ID, err)
	}
}