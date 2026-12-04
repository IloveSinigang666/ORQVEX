// Real SMTP delivery for the smtp-email connector's live mode. Base URL on
// the integration row is "host[:port]" (587/STARTTLS by default, 465 = implicit
// TLS). The vault credential is "username:password"; the username doubles as
// the From address unless the email node carries an explicit "from".
package integrations

import (
	"context"
	"crypto/tls"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strings"
)

func sendSMTP(ctx context.Context, baseURL, secret string, p map[string]any) (map[string]any, error) {
	if strings.TrimSpace(baseURL) == "" {
		return nil, fmt.Errorf("smtp: no base URL set - configure host[:port] on the integration")
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(baseURL))
	if err != nil {
		host, port = strings.TrimSpace(baseURL), "587"
	}
	user, pass, ok := strings.Cut(secret, ":")
	if !ok || user == "" {
		return nil, fmt.Errorf("smtp credential must be username:password")
	}

	var tos []string
	for _, t := range strings.FieldsFunc(paramString(p, "to"), func(r rune) bool { return r == ',' || r == ';' }) {
		if t = strings.TrimSpace(t); t != "" {
			tos = append(tos, t)
		}
	}
	if len(tos) == 0 {
		return nil, fmt.Errorf("smtp: no recipient")
	}
	from := strings.TrimSpace(paramString(p, "from"))
	if from == "" {
		from = user
	}
	if !strings.Contains(from, "@") {
		return nil, fmt.Errorf("smtp: from address required (set From on the email node or use an email address as the credential username)")
	}

	subject := paramString(p, "subject")
	body := paramString(p, "body")

	dialer := &net.Dialer{}
	addr := net.JoinHostPort(host, port)
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("smtp connect %s: %w", addr, err)
	}
	if port == "465" {
		conn = tls.Client(conn, &tls.Config{ServerName: host})
	}

	sendErr := func() error {
		c, err := smtp.NewClient(conn, host)
		if err != nil {
			return err
		}
		defer c.Close()
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
				return fmt.Errorf("starttls: %w", err)
			}
		}
		if ok, _ := c.Extension("AUTH"); ok {
			if err := c.Auth(smtp.PlainAuth("", user, pass, host)); err != nil {
				return fmt.Errorf("auth: %w", err)
			}
		}
		if err := c.Mail(from); err != nil {
			return fmt.Errorf("mail from: %w", err)
		}
		for _, t := range tos {
			if err := c.Rcpt(t); err != nil {
				return fmt.Errorf("rcpt to %s: %w", t, err)
			}
		}
		w, err := c.Data()
		if err != nil {
			return err
		}
		if _, err := w.Write(buildMessage(from, tos, subject, body)); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
		return c.Quit()
	}()
	if sendErr != nil {
		return nil, fmt.Errorf("smtp send: %w", sendErr)
	}
	return map[string]any{"delivered": true, "to": strings.Join(tos, ", "), "from": from, "host": addr, "source": "smtp (live)"}, nil
}

// paramString reads an optional param without the nil -> "<nil>" trap.
func paramString(p map[string]any, key string) string {
	if v, ok := p[key]; ok && v != nil {
		return strings.TrimSpace(fmt.Sprintf("%v", v))
	}
	return ""
}

func buildMessage(from string, tos []string, subject, body string) []byte {
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + strings.Join(tos, ", ") + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n\r\n")
	b.WriteString(strings.ReplaceAll(body, "\r\n", "\n") + "\r\n")
	return []byte(b.String())
}
