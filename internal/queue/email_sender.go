package queue

import (
	"fmt"
	"log"
)

// LogEmailSender is a stand-in for a real email service: it only writes the
// needs only the same one method, so nothing else has to change.
type LogEmailSender struct{}

func (LogEmailSender) SendReturnConfirmation(msg ReturnConfirmationMessage) error {
	text := fmt.Sprintf("Your loan #%d was returned. Thank you!", msg.LoanID)
	if msg.DaysLate > 0 {
		text += fmt.Sprintf(" The book was %d day(s) late, so a fine of %d rial was added.", msg.DaysLate, msg.FineAmount)
	}
	log.Printf("[email] to=%s message_id=%s | %s", msg.Email, msg.MessageID, text)
	return nil
}