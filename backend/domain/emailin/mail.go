package emailin

import (
	"context"
	"time"
)

// Envelope is an unread mail in the mailbox, before it is fetched.
type Envelope struct {
	UID  uint32
	Size int64
}

// Message is what a mail holds.
type Message struct {
	MessageID string
	From      string
	Subject   string
	Date      time.Time
	// Text is the mail's own text, plain or taken from its HTML.
	Text  string
	Files []File
}

// File is a document attached to a mail.
type File struct {
	Name        string
	ContentType string
	Data        []byte
}

// Connection is what reaching a mailbox takes, password in clear.
type Connection struct {
	Host     string
	Port     int
	Security Security
	Username string
	Password string
	Folder   string
}

// Box is an open mailbox.
type Box interface {
	// Unread lists up to max unread mails, oldest first.
	Unread(ctx context.Context, max int) ([]Envelope, error)
	// Fetch reads a mail without marking it read.
	Fetch(ctx context.Context, uid uint32) ([]byte, error)
	// Done marks a mail read and, when folder is set, moves it there.
	Done(ctx context.Context, uid uint32, folder string) error
	Close() error
}

// Dialer opens a mailbox. Its errors are ErrConnectFailed, ErrLoginFailed
// or ErrFolderMissing, wrapped.
type Dialer interface {
	Dial(ctx context.Context, c Connection) (Box, error)
}
