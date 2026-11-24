// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package testutils

import (
	"bufio"
	"fmt"
	"io"
	"log"
	"mime/quotedprintable"
	"net"
	"net/url"
	"regexp"
	"strings"
	"sync"
)

// MockSMTPServer is a minimal TCP SMTP server for capturing outbound emails in tests.
// It speaks enough of the SMTP protocol to accept emails from Go's net/smtp client
// without TLS or authentication.
type MockSMTPServer struct {
	listener net.Listener
	emails   []EmailMessage
	mutex    sync.RWMutex
	port     int
	done     chan struct{}
	// rejecting makes the server refuse every session in its greeting, so no email is delivered.
	rejecting bool
}

// EmailMessage holds the captured content of a single SMTP email.
type EmailMessage struct {
	From string
	To   []string
	Body string
}

// NewMockSMTPServer creates a new MockSMTPServer listening on the given port.
func NewMockSMTPServer(port int) *MockSMTPServer {
	return &MockSMTPServer{
		port:   port,
		emails: make([]EmailMessage, 0),
		done:   make(chan struct{}),
	}
}

// NewRejectingMockSMTPServer creates a MockSMTPServer listening on the given port that refuses every
// session, so a sender naming it fails while the port stays held.
func NewRejectingMockSMTPServer(port int) *MockSMTPServer {
	m := NewMockSMTPServer(port)
	m.rejecting = true
	return m
}

// Accept makes a rejecting server deliver from now on.
func (m *MockSMTPServer) Accept() {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.rejecting = false
}

// Start begins accepting SMTP connections in a background goroutine.
func (m *MockSMTPServer) Start() error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", m.port))
	if err != nil {
		return fmt.Errorf("failed to start mock SMTP server on port %d: %w", m.port, err)
	}
	m.listener = ln
	m.port = ln.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				select {
				case <-m.done:
					return
				default:
					log.Printf("Mock SMTP server accept error: %v", err)
					return
				}
			}
			go m.handleConnection(conn)
		}
	}()

	log.Printf("Mock SMTP server started on port %d", m.port)
	return nil
}

// Stop shuts down the SMTP server.
func (m *MockSMTPServer) Stop() error {
	select {
	case <-m.done:
		// already closed
	default:
		close(m.done)
	}
	if m.listener != nil {
		return m.listener.Close()
	}
	return nil
}

// GetPort returns the port the server is listening on.
func (m *MockSMTPServer) GetPort() int {
	return m.port
}

// ClearEmails removes all captured emails.
func (m *MockSMTPServer) ClearEmails() {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.emails = make([]EmailMessage, 0)
}

// GetLastEmail returns and removes the most recently captured email, or nil if none.
func (m *MockSMTPServer) GetLastEmail() *EmailMessage {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if len(m.emails) == 0 {
		return nil
	}
	last := m.emails[len(m.emails)-1]
	m.emails = m.emails[:len(m.emails)-1]
	return &last
}

// GetEmails returns every captured email, oldest first, without consuming them.
func (m *MockSMTPServer) GetEmails() []EmailMessage {
	m.mutex.RLock()
	defer m.mutex.RUnlock()
	emails := make([]EmailMessage, len(m.emails))
	copy(emails, m.emails)
	return emails
}

// handleConnection processes a single SMTP client connection.
func (m *MockSMTPServer) handleConnection(conn net.Conn) {
	defer conn.Close()

	w := bufio.NewWriter(conn)
	r := bufio.NewReader(conn)

	writeLine := func(s string) {
		fmt.Fprintf(w, "%s\r\n", s)
		w.Flush()
	}

	m.mutex.RLock()
	rejecting := m.rejecting
	m.mutex.RUnlock()
	if rejecting {
		writeLine("554 localhost Mock SMTP Server rejects all mail")
		return
	}

	// SMTP greeting
	writeLine("220 localhost Mock SMTP Server ready")

	var email EmailMessage
	var inData bool
	var bodyBuilder strings.Builder

	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")

		if inData {
			// SMTP dot-stuffing: a lone "." ends the message
			if line == "." {
				inData = false
				email.Body = decodeQuotedPrintableBody(bodyBuilder.String())
				m.mutex.Lock()
				m.emails = append(m.emails, email)
				m.mutex.Unlock()
				log.Printf("Mock SMTP: captured email to %v", email.To)
				email = EmailMessage{}
				bodyBuilder.Reset()
				writeLine("250 OK")
			} else {
				// Un-stuff leading dots
				if strings.HasPrefix(line, "..") {
					line = line[1:]
				}
				bodyBuilder.WriteString(line + "\n")
			}
			continue
		}

		upper := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(upper, "EHLO") || strings.HasPrefix(upper, "HELO"):
			writeLine("250-localhost")
			writeLine("250 OK")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			email.From = extractSMTPAngle(line[10:])
			writeLine("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			email.To = append(email.To, extractSMTPAngle(line[8:]))
			writeLine("250 OK")
		case upper == "DATA":
			inData = true
			writeLine("354 End data with <CR><LF>.<CR><LF>")
		case upper == "QUIT":
			writeLine("221 Bye")
			return
		case strings.HasPrefix(upper, "RSET"):
			email = EmailMessage{}
			bodyBuilder.Reset()
			writeLine("250 OK")
		default:
			writeLine("250 OK")
		}
	}
}

// extractSMTPAngle strips angle brackets and whitespace from an SMTP address field.
func extractSMTPAngle(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "<")
	s = strings.TrimSuffix(s, ">")
	return strings.TrimSpace(s)
}

// decodeQuotedPrintableBody undoes a quoted-printable transfer encoding, as a mail client would,
// so the extractors see the body the template rendered. The headers are kept as captured.
func decodeQuotedPrintableBody(raw string) string {
	headers, body, found := strings.Cut(raw, "\n\n")
	if !found || !strings.Contains(strings.ToLower(headers), "content-transfer-encoding: quoted-printable") {
		return raw
	}
	decoded, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(body)))
	if err != nil {
		return raw
	}
	return headers + "\n\n" + string(decoded)
}

// otpCellPattern matches the OTP the email template renders inside its own table cell.
var otpCellPattern = regexp.MustCompile(`>\s*([A-Za-z0-9]{4,10})\s*</td>`)

// ExtractOTP returns the one time code carried by an OTP email, which the template renders as the
// sole contents of a table cell. Returns "" if no code is found.
func (e *EmailMessage) ExtractOTP() string {
	// Undo quoted-printable soft line breaks, which can split the code across lines.
	body := strings.ReplaceAll(e.Body, "=\r\n", "")
	body = strings.ReplaceAll(body, "=\n", "")

	if match := otpCellPattern.FindStringSubmatch(body); match != nil {
		return match[1]
	}
	return ""
}

// ExtractRecoveryLink searches the email body for a URL containing "inviteToken"
// and returns the first match. Returns "" if none is found.
func (e *EmailMessage) ExtractRecoveryLink() string {
	for _, word := range strings.Fields(e.Body) {
		// Strip surrounding HTML punctuation that may appear in href="..." values
		word = strings.Trim(word, `"'<>`)
		if strings.HasPrefix(word, "http") && strings.Contains(word, "inviteToken") {
			return word
		}
	}
	// Fallback: scan character-by-character for href values
	body := e.Body
	for {
		idx := strings.Index(body, "inviteToken")
		if idx == -1 {
			break
		}
		// Walk back to find the start of the URL
		start := idx
		for start > 0 && body[start-1] != '"' && body[start-1] != '\'' && body[start-1] != ' ' {
			start--
		}
		// Walk forward to find the end of the URL
		end := idx
		for end < len(body) && body[end] != '"' && body[end] != '\'' && body[end] != ' ' && body[end] != '\n' {
			end++
		}
		candidate := body[start:end]
		if strings.HasPrefix(candidate, "http") {
			return candidate
		}
		body = body[idx+len("inviteToken"):]
	}
	return ""
}

// ExtractQueryParam extracts a query parameter value from a raw URL string.
func ExtractQueryParam(rawURL, param string) string {
	// Try proper URL parsing first
	u, err := url.Parse(rawURL)
	if err == nil {
		if v := u.Query().Get(param); v != "" {
			return v
		}
	}
	// Fallback: string search
	key := param + "="
	idx := strings.Index(rawURL, key)
	if idx == -1 {
		return ""
	}
	rest := rawURL[idx+len(key):]
	end := strings.IndexAny(rest, "&\"'<> \t\n\r")
	if end == -1 {
		return rest
	}
	return rest[:end]
}
