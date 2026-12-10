package transport

import (
	"context"
	"io"
	"log"
	"log/slog"
	"net"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/lutzerb/eegabrechnung/internal/eda/types"
)

// literal is an in-memory imap.LiteralReader for appending test mails.
type literal struct{ *strings.Reader }

func (l literal) Size() int64 { return l.Reader.Size() }

// startIMAP runs an in-memory IMAP server with one user and an INBOX holding the
// given raw mails, and returns a MailTransport factory pointing at it.
func startIMAP(t *testing.T, mails ...string) func() *MailTransport {
	t.Helper()

	user := imapmemserver.NewUser("rc000001", "secret")
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatalf("create INBOX: %v", err)
	}
	for _, m := range mails {
		raw := strings.ReplaceAll(m, "\n", "\r\n")
		if _, err := user.Append("INBOX", literal{strings.NewReader(raw)}, &imap.AppendOptions{}); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	mem := imapmemserver.New()
	mem.AddUser(user)

	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps:         imap.CapSet{imap.CapIMAP4rev1: {}},
		InsecureAuth: true,
		Logger:       log.New(io.Discard, "", 0),
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go srv.Serve(ln) //nolint:errcheck
	t.Cleanup(func() { srv.Close() })

	return func() *MailTransport {
		mt, err := NewMailTransport(MailConfig{
			IMAPHost:     ln.Addr().String(),
			IMAPUser:     "rc000001",
			IMAPPassword: "secret",
			IMAPPlain:    true,
			SMTPHost:     "127.0.0.1:1",
			SMTPFrom:     "rc000001@example.test",
			SMTPInsecure: true,
		}, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatalf("NewMailTransport: %v", err)
		}
		return mt
	}
}

func testMail(messageID, subject string) string {
	head := "From: netz@example.test\nTo: rc000001@example.test\nSubject: " + subject + "\n"
	if messageID != "" {
		head += "Message-ID: <" + messageID + ">\n"
	}
	return head + "Content-Type: text/plain\n\nkein XML\n"
}

func ids(msgs []*types.Message) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, m.ID)
	}
	return out
}

func find(t *testing.T, msgs []*types.Message, subject string) *types.Message {
	t.Helper()
	for _, m := range msgs {
		if m.Subject == subject {
			return m
		}
	}
	t.Fatalf("no message with subject %q in %v", subject, ids(msgs))
	return nil
}

// Poll must leave the messages unread: a worker that stops between fetching and
// storing gets them again from the next Poll.
func TestMailPollDoesNotMarkSeen(t *testing.T) {
	newTransport := startIMAP(t, testMail("a@example.test", "eins"), testMail("b@example.test", "zwei"))

	first, err := newTransport().Poll(context.Background())
	if err != nil {
		t.Fatalf("first poll: %v", err)
	}
	if len(first) != 2 {
		t.Fatalf("first poll: got %d messages, want 2", len(first))
	}

	// A new transport stands for the worker after a restart.
	again, err := newTransport().Poll(context.Background())
	if err != nil {
		t.Fatalf("second poll: %v", err)
	}
	if len(again) != 2 {
		t.Fatalf("second poll after an unacknowledged first one: got %d messages, want 2", len(again))
	}
}

// Only the messages passed to MarkSeen are marked; the rest comes back.
func TestMailMarkSeenMarksOnlyStoredMessages(t *testing.T) {
	newTransport := startIMAP(t,
		testMail("a@example.test", "eins"),
		testMail("b@example.test", "zwei"),
		testMail("c@example.test", "drei"),
	)

	mt := newTransport()
	msgs, err := mt.Poll(context.Background())
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("poll: got %d messages, want 3", len(msgs))
	}
	stored := []*types.Message{find(t, msgs, "eins"), find(t, msgs, "drei")}
	if err := mt.MarkSeen(context.Background(), stored); err != nil {
		t.Fatalf("MarkSeen: %v", err)
	}

	rest, err := newTransport().Poll(context.Background())
	if err != nil {
		t.Fatalf("poll after MarkSeen: %v", err)
	}
	if len(rest) != 1 || rest[0].Subject != "zwei" {
		t.Fatalf("after marking eins and drei: got %v, want only the message 'zwei'", ids(rest))
	}

	// Marking the last one empties the mailbox view.
	mt2 := newTransport()
	last, err := mt2.Poll(context.Background())
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if err := mt2.MarkSeen(context.Background(), last); err != nil {
		t.Fatalf("MarkSeen: %v", err)
	}
	none, err := newTransport().Poll(context.Background())
	if err != nil {
		t.Fatalf("final poll: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("final poll: got %v, want no unseen messages", ids(none))
	}
}

// With nothing to mark, MarkSeen must not open a connection, and messages that
// did not come from the last Poll are ignored.
func TestMailMarkSeenWithoutReceipts(t *testing.T) {
	mt, err := NewMailTransport(MailConfig{
		IMAPHost: "127.0.0.1:1", IMAPUser: "u", IMAPPassword: "p", IMAPPlain: true,
		SMTPHost: "127.0.0.1:1", SMTPFrom: "u@example.test", SMTPInsecure: true,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("NewMailTransport: %v", err)
	}
	if err := mt.MarkSeen(context.Background(), nil); err != nil {
		t.Fatalf("MarkSeen(nil): %v", err)
	}
	if err := mt.MarkSeen(context.Background(), []*types.Message{{ID: "foreign"}}); err != nil {
		t.Fatalf("MarkSeen(foreign message): %v", err)
	}
}

// A mail without Message-ID must get the same ID every time it is fetched;
// otherwise the worker's duplicate check cannot recognise a redelivery.
func TestMailFallbackMessageIDIsStable(t *testing.T) {
	newTransport := startIMAP(t, testMail("", "ohne id"), testMail("", "auch ohne id"))

	first, err := newTransport().Poll(context.Background())
	if err != nil {
		t.Fatalf("first poll: %v", err)
	}
	second, err := newTransport().Poll(context.Background())
	if err != nil {
		t.Fatalf("second poll: %v", err)
	}
	if len(first) != 2 || len(second) != 2 {
		t.Fatalf("got %d and %d messages, want 2 and 2", len(first), len(second))
	}
	a1, a2 := find(t, first, "ohne id"), find(t, second, "ohne id")
	b1 := find(t, first, "auch ohne id")
	if a1.ID == "" || !strings.HasPrefix(a1.ID, "no-message-id-") {
		t.Fatalf("fallback ID = %q, want prefix no-message-id-", a1.ID)
	}
	if a1.ID != a2.ID {
		t.Fatalf("fallback ID changed between polls: %q then %q", a1.ID, a2.ID)
	}
	if a1.ID == b1.ID {
		t.Fatalf("two different mails share the fallback ID %q", a1.ID)
	}
}
