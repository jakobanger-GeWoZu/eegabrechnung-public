package transport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/eda/edaversion"
	"github.com/lutzerb/eegabrechnung/internal/eda/types"
	"github.com/lutzerb/eegabrechnung/internal/mailutil"
)

// MailConfig holds IMAP and SMTP configuration.
type MailConfig struct {
	IMAPHost     string
	IMAPUser     string
	IMAPPassword string
	IMAPPlain    bool // use plain (non-TLS) IMAP — for test servers like Mailpit
	SMTPHost     string
	SMTPUser     string
	SMTPPassword string
	SMTPFrom     string
	SMTPInsecure bool // skip SMTP auth — for test servers like Mailpit (no auth required)
}

// MailTransport implements types.Transport using IMAP (receive) and SMTP (send).
type MailTransport struct {
	cfg MailConfig
	log *slog.Logger

	// Receipts of the last Poll: the IMAP UID of every message handed to the
	// caller, and the UIDVALIDITY they belong to. MarkSeen needs both. A
	// MailTransport is used by one goroutine at a time (the worker creates one
	// per mailbox and poll cycle), so there is no lock.
	polledUIDs        map[*types.Message]imap.UID
	polledUIDValidity uint32
}

// NewMailTransport creates a new MailTransport. Returns an error if required
// credentials are missing, but the caller may decide to log and continue.
// maxMailBytes caps how much of a single inbound mail part is read into memory.
const maxMailBytes = 32 << 20

func NewMailTransport(cfg MailConfig, log *slog.Logger) (*MailTransport, error) {
	if cfg.IMAPHost == "" || cfg.IMAPUser == "" || cfg.IMAPPassword == "" {
		return nil, fmt.Errorf("IMAP credentials not configured (EDA_IMAP_HOST, EDA_IMAP_USER, EDA_IMAP_PASSWORD)")
	}
	if cfg.SMTPInsecure {
		// Insecure mode (test servers): only SMTPHost and SMTPFrom are required.
		if cfg.SMTPHost == "" || cfg.SMTPFrom == "" {
			return nil, fmt.Errorf("SMTP host/from not configured (EDA_SMTP_HOST, EDA_SMTP_FROM)")
		}
	} else {
		if cfg.SMTPHost == "" || cfg.SMTPUser == "" || cfg.SMTPPassword == "" || cfg.SMTPFrom == "" {
			return nil, fmt.Errorf("SMTP credentials not configured (EDA_SMTP_HOST, EDA_SMTP_USER, EDA_SMTP_PASSWORD, EDA_SMTP_FROM)")
		}
	}
	return &MailTransport{cfg: cfg, log: log}, nil
}

// smtpTimeout is the total timeout for a single SMTP send operation.
const smtpTimeout = 30 * time.Second

// edanetProzessIDHistory maps internal EDA process codes to the Prozess-Id
// string required in the edanet.at email Subject header:
// [<Prozess-Id> MessageId=<MessageId>]
// See: https://www.ebutilities.at/ for the full process list.
//
// Each process has a history of values because edanet republishes the
// "Marktprozesse" interface list periodically with new Prozess-Id versions,
// effective from a fixed date — see api/internal/eda/edaversion. To add a
// future update, append a new edaversion.Entry (do not replace the old one).
var edanetProzessIDHistory = map[string][]edaversion.Entry[string]{
	"EC_PRTFACT_CHG": {
		{Value: "EC_PRTFACT_CHANGE_01.00"},
		{From: edaversion.Cutover2026_10_05, Value: "EC_PRTFACT_CHANGE_01.10"},
	},
	"EC_REQ_ONL": {
		{Value: "EC_REQ_ONL_02.30"},
		{From: edaversion.Cutover2026_10_05, Value: "EC_REQ_ONL_02.40"},
	},
	"CR_REQ_PT": {
		{Value: "CR_REQ_PT_04.10"},
		{From: edaversion.Cutover2026_10_05, Value: "CR_REQ_PT_04.30"},
	},
	"EC_PODLIST": {
		{Value: "EC_PODLIST_01.00"},
		{From: edaversion.Cutover2026_10_05, Value: "EC_PODLIST_02.10"},
	},
	"CM_REV_SP": {
		{Value: "CM_REV_SP_01.00"},
		{From: edaversion.Cutover2026_10_05, Value: "CM_REV_SP_01.30"},
	},
}

// resolveProzessID returns the Prozess-Id subject value for process that is
// effective at now.
func resolveProzessID(process string, now time.Time) string {
	return edaversion.Resolve(edanetProzessIDHistory[process], now)
}

// edanetAddress appends @edanet.at to a bare Marktpartner-ID.
// Full addresses (containing @) are returned unchanged.
func edanetAddress(id string) string {
	if strings.Contains(id, "@") {
		return id
	}
	return id + "@edanet.at"
}

// Send sends an EDA message via SMTP.
// The email format follows the edanet.at gateway specification:
//   - To: <ATCode>@edanet.at
//   - Subject: [<Prozess-Id> MessageId=<MessageId>]
//   - Body: XML payload as attachment
func (t *MailTransport) Send(ctx context.Context, msg *types.Message) error {
	prozessID := resolveProzessID(msg.Process, time.Now())
	if prozessID == "" {
		prozessID = msg.Process
	}
	// Use the caller's stable ID (sendJob passes the job's UUID) so retries of the
	// same job reuse the same MessageId instead of minting a new one each attempt.
	msgID := msg.ID
	if _, err := uuid.Parse(msgID); err != nil {
		msgID = uuid.NewString()
	}
	subject := fmt.Sprintf("[%s MessageId=%s]", prozessID, msgID)
	to := edanetAddress(msg.To)
	body := buildMIMEMessage(t.cfg.SMTPFrom, to, subject, msg.XMLPayload)

	if err := t.smtpSend(ctx, to, body); err != nil {
		return fmt.Errorf("smtp send: %w", err)
	}
	// Write the actual email subject back so callers can store it.
	msg.Subject = subject
	t.log.Info("EDA message sent via SMTP",
		"process", msg.Process,
		"to", to,
		"subject", subject,
		"gemeinschaft_id", msg.GemeinschaftID,
	)
	return nil
}

// smtpSend delivers a pre-built MIME body to a single recipient.
// It supports both implicit TLS (port 465, SMTPS) and STARTTLS (port 587/25).
// A 30-second context deadline is applied so the call never blocks indefinitely.
func (t *MailTransport) smtpSend(ctx context.Context, to string, body []byte) error {
	host, port, err := net.SplitHostPort(t.cfg.SMTPHost)
	if err != nil {
		return fmt.Errorf("invalid SMTP host %q: %w", t.cfg.SMTPHost, err)
	}

	ctx, cancel := context.WithTimeout(ctx, smtpTimeout)
	defer cancel()

	var conn net.Conn
	dialer := &net.Dialer{}
	if port == "465" {
		// SMTPS: implicit TLS from the start.
		tlsDialer := &tls.Dialer{
			NetDialer: dialer,
			Config:    &tls.Config{ServerName: host},
		}
		conn, err = tlsDialer.DialContext(ctx, "tcp", t.cfg.SMTPHost)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", t.cfg.SMTPHost)
	}
	if err != nil {
		return fmt.Errorf("smtp dial: %w", err)
	}
	defer conn.Close()

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("smtp new client: %w", err)
	}
	defer client.Close()

	if port != "465" {
		// STARTTLS for submission ports (587, 25).
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: host}); err != nil {
				return fmt.Errorf("smtp starttls: %w", err)
			}
		}
	}

	if !t.cfg.SMTPInsecure {
		if err := client.Auth(smtp.PlainAuth("", t.cfg.SMTPUser, t.cfg.SMTPPassword, host)); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}

	if err := client.Mail(t.cfg.SMTPFrom); err != nil {
		return fmt.Errorf("smtp MAIL FROM: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("smtp RCPT TO: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp DATA: %w", err)
	}
	if _, err := w.Write(body); err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp close data: %w", err)
	}
	return client.Quit()
}

// imapTimeout is the total time budget for a single IMAP poll cycle.
const imapTimeout = 90 * time.Second

// connectInbox dials the IMAP server, logs in and selects INBOX. ctx bounds the
// whole session: when it ends, the connection is closed, which also unblocks any
// pending command (go-imap v2 Wait() calls do not observe the context themselves).
// The caller must Logout the returned client.
func (t *MailTransport) connectInbox(ctx context.Context) (*imapclient.Client, *imap.SelectData, error) {
	var c *imapclient.Client

	if t.cfg.IMAPPlain {
		// Plain (non-TLS) IMAP — for test servers like Mailpit.
		var err error
		c, err = imapclient.DialInsecure(t.cfg.IMAPHost, nil)
		if err != nil {
			return nil, nil, fmt.Errorf("imap dial: %w", err)
		}
	} else {
		// imapclient.DialTLS has no context parameter and blocks forever if the
		// server is slow. Wrap it in a goroutine and use select to enforce the
		// context timeout over the entire dial + IMAP greeting phase.
		type dialResult struct {
			c   *imapclient.Client
			err error
		}
		ch := make(chan dialResult, 1)
		go func() {
			opts := &imapclient.Options{
				TLSConfig: &tls.Config{ServerName: imapHostname(t.cfg.IMAPHost)},
			}
			rc, rerr := imapclient.DialTLS(t.cfg.IMAPHost, opts)
			ch <- dialResult{rc, rerr}
		}()
		select {
		case r := <-ch:
			if r.err != nil {
				return nil, nil, fmt.Errorf("imap dial: %w", r.err)
			}
			c = r.c
		case <-ctx.Done():
			return nil, nil, fmt.Errorf("imap dial timeout: %w", ctx.Err())
		}
	}

	// Close the connection when the context is cancelled (or times out).
	go func() {
		<-ctx.Done()
		c.Close()
	}()

	if err := c.Login(t.cfg.IMAPUser, t.cfg.IMAPPassword).Wait(); err != nil {
		c.Logout()
		return nil, nil, fmt.Errorf("imap login: %w", err)
	}

	selected, err := c.Select("INBOX", nil).Wait()
	if err != nil {
		c.Logout()
		return nil, nil, fmt.Errorf("imap select INBOX: %w", err)
	}
	return c, selected, nil
}

// fallbackMessageID builds the ID of a mail that carries no Message-ID header.
// It is derived from the mailbox and the IMAP UID, so the same mail gets the
// same ID every time it is fetched and the worker's duplicate check still
// recognises it when it is delivered again (a random ID would store it twice).
func (t *MailTransport) fallbackMessageID(uidValidity uint32, uid imap.UID) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%d", t.cfg.IMAPHost, t.cfg.IMAPUser, uidValidity, uid)))
	return "no-message-id-" + hex.EncodeToString(sum[:12])
}

// Poll connects to IMAP, fetches the unseen messages and returns them parsed.
// Parsing errors are logged but not fatal.
//
// Poll does NOT mark the messages as \Seen. The caller stores them first and then
// passes the ones that are safely stored to MarkSeen. A message that is never
// passed to MarkSeen stays unread and is returned again by the next Poll, so a
// worker that stops between fetching and storing loses nothing.
func (t *MailTransport) Poll(ctx context.Context) ([]*types.Message, error) {
	ctx, cancel := context.WithTimeout(ctx, imapTimeout)
	defer cancel()

	t.polledUIDs = nil
	t.polledUIDValidity = 0

	c, selected, err := t.connectInbox(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Logout()

	// Search for unseen messages. UIDs, not sequence numbers: MarkSeen runs on a
	// later connection, and sequence numbers are only valid within one.
	searchData, err := c.UIDSearch(&imap.SearchCriteria{
		NotFlag: []imap.Flag{imap.FlagSeen},
	}, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("imap search: %w", err)
	}

	unseen := searchData.AllUIDs()
	if len(unseen) == 0 {
		t.log.Info("IMAP poll complete", "messages_received", 0)
		return nil, nil
	}

	fetchOptions := &imap.FetchOptions{
		UID:      true,
		Flags:    true,
		Envelope: true,
		// Use PEEK so the server does NOT auto-mark messages as \Seen on fetch.
		// They are marked explicitly by MarkSeen, after the caller has stored them.
		BodySection: []*imap.FetchItemBodySection{{Peek: true}},
	}

	fetchCmd := c.Fetch(imap.UIDSetNum(unseen...), fetchOptions)
	defer fetchCmd.Close()

	var msgs []*types.Message
	polled := make(map[*types.Message]imap.UID, len(unseen))
	// add hands a message to the caller and remembers its UID for MarkSeen.
	add := func(uid imap.UID, msg *types.Message) {
		msgs = append(msgs, msg)
		if uid != 0 {
			polled[msg] = uid
		}
	}

	for {
		fetchMsg := fetchCmd.Next()
		if fetchMsg == nil {
			break
		}

		var uid imap.UID
		var rawBody []byte
		var messageID, emailSubject string

		for {
			item := fetchMsg.Next()
			if item == nil {
				break
			}
			switch it := item.(type) {
			case imapclient.FetchItemDataUID:
				uid = it.UID
			case imapclient.FetchItemDataBodySection:
				data, readErr := io.ReadAll(io.LimitReader(it.Literal, maxMailBytes))
				if readErr == nil {
					rawBody = data
				}
			case imapclient.FetchItemDataEnvelope:
				if it.Envelope != nil {
					messageID = it.Envelope.MessageID
					emailSubject = it.Envelope.Subject
				}
			}
		}

		if uid == 0 {
			// Should not happen (UID is requested). Without it the message cannot
			// be marked later; it is still handed on and will be fetched again.
			t.log.Warn("IMAP message without UID — cannot be marked as seen", "message_id", messageID)
		}

		if messageID == "" {
			messageID = t.fallbackMessageID(selected.UIDValidity, uid)
		}

		if len(rawBody) == 0 {
			t.log.Warn("IMAP message has empty body — storing as parse error", "message_id", messageID)
			add(uid, &types.Message{
				ID:         messageID,
				Process:    types.ProcessParseError,
				Direction:  types.DirectionInbound,
				Subject:    emailSubject,
				XMLPayload: "(empty IMAP message body)",
				CreatedAt:  time.Now().UTC(),
			})
			continue
		}

		xmlBody, emailBody := extractPartsFromMIME(rawBody)
		if xmlBody == "" {
			t.log.Warn("no XML body found in IMAP message — storing as parse error", "message_id", messageID)
			add(uid, &types.Message{
				ID:         messageID,
				Process:    types.ProcessParseError,
				Direction:  types.DirectionInbound,
				Subject:    emailSubject,
				EmailBody:  emailBody,
				XMLPayload: string(rawBody),
				CreatedAt:  time.Now().UTC(),
			})
			continue
		}

		add(uid, classifyInbound(t.log, messageID, emailSubject, emailBody, xmlBody))
	}

	if err := fetchCmd.Close(); err != nil {
		t.log.Warn("imap fetch close error", "error", err)
	}

	t.polledUIDs = polled
	t.polledUIDValidity = selected.UIDValidity

	t.log.Info("IMAP poll complete", "messages_received", len(msgs))
	return msgs, nil
}

// MarkSeen marks messages returned by the last Poll as \Seen. The caller passes
// only messages it has stored; everything else stays unread and is returned
// again by the next Poll. Messages that did not come from the last Poll are
// ignored. With nothing to mark, no connection is opened.
//
// If MarkSeen fails, nothing is lost: the messages are fetched again and the
// caller's duplicate check (by message ID) skips them.
func (t *MailTransport) MarkSeen(ctx context.Context, msgs []*types.Message) error {
	var uids []imap.UID
	for _, m := range msgs {
		if uid, ok := t.polledUIDs[m]; ok {
			uids = append(uids, uid)
		}
	}
	if len(uids) == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, imapTimeout)
	defer cancel()

	c, selected, err := t.connectInbox(ctx)
	if err != nil {
		return err
	}
	defer c.Logout()

	// UIDs are only meaningful within one UIDVALIDITY. If the server changed it
	// since Poll, the numbers may now name other messages: mark nothing.
	if selected.UIDValidity != t.polledUIDValidity {
		return fmt.Errorf("imap UIDVALIDITY changed since poll (%d -> %d), nothing marked", t.polledUIDValidity, selected.UIDValidity)
	}

	storeFlags := imap.StoreFlags{
		Op:     imap.StoreFlagsAdd,
		Flags:  []imap.Flag{imap.FlagSeen},
		Silent: true,
	}
	if err := c.Store(imap.UIDSetNum(uids...), &storeFlags, nil).Close(); err != nil {
		return fmt.Errorf("imap store \\Seen: %w", err)
	}
	for _, m := range msgs {
		delete(t.polledUIDs, m)
	}
	t.log.Info("IMAP messages marked as seen", "count", len(uids))
	return nil
}

// SendAck sends an ebMS 2.0 acknowledgement back to the message sender via SMTP.
// The Ack references the MessageID of the original inbound message.
func (t *MailTransport) SendAck(ctx context.Context, originalMsgID, from, to string) error {
	ackMsgID := uuid.NewString()
	subject := fmt.Sprintf("[ebutilites3.00 MessageId=%s]", ackMsgID)
	toAddr := edanetAddress(to)
	ackXML := buildAckXML(originalMsgID, t.cfg.SMTPFrom, to)
	body := buildMIMEMessage(t.cfg.SMTPFrom, toAddr, subject, ackXML)
	if err := t.smtpSend(ctx, toAddr, body); err != nil {
		return fmt.Errorf("smtp send ack: %w", err)
	}
	t.log.Info("EDA Ack sent", "original_msg_id", originalMsgID, "to", toAddr)
	return nil
}

// buildAckXML builds a minimal ebMS 2.0 acknowledgement XML referencing the original MessageID.
func buildAckXML(originalMsgID, from, to string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<Acknowledgement xmlns="http://www.ebutilities.at/schemata/customerprocesses/acknowledgement/01p00">` + "\n" +
		`  <RefToMessageId>` + originalMsgID + `</RefToMessageId>` + "\n" +
		`  <From>` + from + `</From>` + "\n" +
		`  <To>` + to + `</To>` + "\n" +
		`  <Timestamp>` + time.Now().UTC().Format(time.RFC3339) + `</Timestamp>` + "\n" +
		`</Acknowledgement>`
}

// buildMIMEMessage constructs a multipart/mixed MIME email with the XML as an
// attachment. The edanet.at gateway requires a proper MIME attachment — sending
// the XML as the message body causes "kein Anhang gefunden" errors.
func buildMIMEMessage(from, to, subject, xmlBody string) []byte {
	boundary := "edaboundary-" + uuid.NewString()
	var buf bytes.Buffer
	buf.WriteString("From: " + mailutil.SanitizeHeaderValue(from) + "\r\n")
	buf.WriteString("To: " + mailutil.SanitizeHeaderValue(to) + "\r\n")
	buf.WriteString("Subject: " + mailutil.SanitizeHeaderValue(subject) + "\r\n")
	buf.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	buf.WriteString("MIME-Version: 1.0\r\n")
	buf.WriteString("Content-Type: multipart/mixed; boundary=\"" + boundary + "\"\r\n")
	buf.WriteString("\r\n")
	// XML attachment part
	buf.WriteString("--" + boundary + "\r\n")
	buf.WriteString("Content-Type: application/xml; charset=UTF-8\r\n")
	buf.WriteString("Content-Disposition: attachment; filename=\"mako.xml\"\r\n")
	buf.WriteString("\r\n")
	buf.WriteString(xmlBody)
	buf.WriteString("\r\n--" + boundary + "--\r\n")
	return buf.Bytes()
}

// extractPartsFromMIME parses a raw RFC822 MIME email and returns the first XML
// body/attachment and the plain-text body (if any), properly decoding
// Content-Transfer-Encoding for each part.
func extractPartsFromMIME(raw []byte) (xmlPart, textPart string) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		// Fallback: naive byte search for non-MIME messages.
		return xmlSearchString(string(raw)), ""
	}

	ct := msg.Header.Get("Content-Type")
	if ct == "" {
		ct = "text/plain"
	}
	mediaType, params, err := mime.ParseMediaType(ct)
	if err != nil {
		body, _ := io.ReadAll(io.LimitReader(msg.Body, maxMailBytes))
		decoded := string(decodeMIMEPart(body, msg.Header.Get("Content-Transfer-Encoding")))
		return xmlSearchString(decoded), ""
	}

	if strings.HasPrefix(mediaType, "multipart/") {
		mr := multipart.NewReader(msg.Body, params["boundary"])
		for {
			part, partErr := mr.NextRawPart()
			if partErr != nil {
				break
			}
			partCT := part.Header.Get("Content-Type")
			partMediaType, _, _ := mime.ParseMediaType(partCT)
			data, _ := io.ReadAll(io.LimitReader(part, maxMailBytes))
			decoded := string(decodeMIMEPart(data, part.Header.Get("Content-Transfer-Encoding")))
			if xml := xmlSearchString(decoded); xml != "" && xmlPart == "" {
				xmlPart = xml
			} else if partMediaType == "text/plain" && textPart == "" {
				textPart = strings.TrimSpace(decoded)
			}
		}
		return xmlPart, textPart
	}

	body, _ := io.ReadAll(io.LimitReader(msg.Body, maxMailBytes))
	decoded := string(decodeMIMEPart(body, msg.Header.Get("Content-Transfer-Encoding")))
	if strings.HasPrefix(mediaType, "text/plain") {
		return xmlSearchString(decoded), strings.TrimSpace(decoded)
	}
	return xmlSearchString(decoded), ""
}

// decodeMIMEPart decodes a MIME body part according to its Content-Transfer-Encoding.
func decodeMIMEPart(data []byte, cte string) []byte {
	switch strings.ToLower(strings.TrimSpace(cte)) {
	case "base64":
		// Strip whitespace (line breaks within base64 blocks).
		clean := bytes.ReplaceAll(data, []byte("\r\n"), []byte{})
		clean = bytes.ReplaceAll(clean, []byte("\n"), []byte{})
		decoded, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, bytes.NewReader(clean)))
		if err != nil {
			// Try without padding.
			decoded, _ = io.ReadAll(base64.NewDecoder(base64.RawStdEncoding, bytes.NewReader(clean)))
		}
		return decoded
	case "quoted-printable":
		decoded, _ := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(data)))
		return decoded
	default:
		return data
	}
}

// xmlSearchString looks for a known XML root marker in s and returns from that point on.
func xmlSearchString(s string) string {
	for _, marker := range []string{
		"<?xml",
		"<cr:ConsumptionRecord",
		"<ConsumptionRecord",
		"<req:Anforderung",
		"<Anforderung",
		"<CPNotification",
		"<cp:CMRevoke",
		"<CMRevoke",
	} {
		if idx := strings.Index(s, marker); idx >= 0 {
			return strings.TrimSpace(s[idx:])
		}
	}
	return ""
}

// imapHostname extracts the hostname from host:port.
func imapHostname(hostport string) string {
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		return hostport
	}
	return h
}
