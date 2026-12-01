package repository

import (
	"database/sql"
	"errors"
)

// EmailByID returns the email address of one user.
// It takes a Queryer, like the other methods in user_tx.go, so it works both
// inside a transaction and on the plain database.
func (r *UserRepository) EmailByID(q Queryer, id int) (string, error) {
	var email string
	err := q.QueryRow("SELECT email FROM users WHERE id = $1", id).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrUserNotFound
	}
	return email, err
}