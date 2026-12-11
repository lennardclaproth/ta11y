package account

import "errors"

var (
	// ErrAccountNotFound indicates that the requested account does not exist.
	ErrAccountNotFound = errors.New("account not found")
	// ErrAccountAlreadyExists indicates that an account with the same unique key already exists.
	ErrAccountAlreadyExists = errors.New("account already exists")
	// ErrAccountNameRequired indicates that account name validation failed.
	ErrAccountNameRequired = errors.New("account name is required")
	// ErrAccountEmailRequired indicates that an email was expected but not supplied.
	ErrAccountEmailRequired = errors.New("account email is required")
	// ErrCannotDeleteOwnAccount guards an administrator against erasing the account they are
	// signed in with, which would end their own session mid-request.
	ErrCannotDeleteOwnAccount = errors.New("cannot delete the account you are signed in with")
	// ErrDeletionNotAnnounced means the account was erased but account.deleted could not be
	// published, so its open websockets and unfinished uploads are left to their timeouts
	// and to an operator.
	ErrDeletionNotAnnounced = errors.New("account deleted, but its deletion could not be announced")
)
