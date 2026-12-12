package account

import "github.com/google/uuid"

const (
	// TopicCreated is the eventbus topic published after an account is created.
	TopicCreated = "account.created"
	// TopicDeleted is the eventbus topic published after an account is erased.
	TopicDeleted = "account.deleted"
)

// Created notifies consumers that a new account was created. It is published
// through the eventbus.Bus and fans out to the per-feature account projections.
type Created struct {
	AccID uuid.UUID
}

// Deleted notifies consumers that an account and everything held for it was erased, so
// whatever they keep for it in memory, such as open websocket connections, can go too.
type Deleted struct {
	AccID uuid.UUID
	// Uploads are the stored files of imports that had not finished; their records went
	// with the account, so the importer removes the files.
	Uploads []string
}
