package service

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/repo"
)

func sendSMTPEmail(ctx context.Context, cfg repo.SMTPRuntimeConfig, password, to, subject, body string) (int, error) {
	start := time.Now()
	host := strings.TrimSpace(cfg.Host)
	if host == "" || cfg.Port <= 0 || strings.TrimSpace(cfg.SenderEmail) == "" {
		return 0, fmt.Errorf("SMTP 配置不完整")
	}
	if strings.TrimSpace(password) == "" {
		return 0, fmt.Errorf("SMTP_PASSWORD 未配置")
	}

	addr := net.JoinHostPort(host, fmt.Sprintf("%d", cfg.Port))
	dialer := &net.Dialer{Timeout: 8 * time.Second}

	var conn net.Conn
	var err error
	enc := strings.ToLower(strings.TrimSpace(cfg.Encryption))
	if enc == "ssl_tls" || (enc == "" && cfg.Port == 465) {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
		})
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return elapsedMs(start), fmt.Errorf("连接 SMTP 服务器失败: %w", err)
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return elapsedMs(start), fmt.Errorf("初始化 SMTP 客户端失败: %w", err)
	}
	defer func() { _ = client.Close() }()

	if enc == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return elapsedMs(start), fmt.Errorf("SMTP 服务器不支持 STARTTLS")
		}
		if err := client.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return elapsedMs(start), fmt.Errorf("STARTTLS 握手失败: %w", err)
		}
	}

	authUser := strings.TrimSpace(cfg.Username)
	if authUser == "" {
		authUser = strings.TrimSpace(cfg.SenderEmail)
	}
	if ok, _ := client.Extension("AUTH"); ok && authUser != "" {
		auth := smtp.PlainAuth("", authUser, password, host)
		if err := client.Auth(auth); err != nil {
			return elapsedMs(start), fmt.Errorf("SMTP 认证失败: %w", err)
		}
	}

	if err := client.Mail(cfg.SenderEmail); err != nil {
		return elapsedMs(start), fmt.Errorf("SMTP MAIL FROM 失败: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return elapsedMs(start), fmt.Errorf("SMTP RCPT TO 失败: %w", err)
	}
	wc, err := client.Data()
	if err != nil {
		return elapsedMs(start), fmt.Errorf("SMTP DATA 失败: %w", err)
	}

	senderName := strings.TrimSpace(cfg.SenderName)
	fromHeader := cfg.SenderEmail
	if senderName != "" {
		fromHeader = fmt.Sprintf("=?UTF-8?B?%s?= <%s>", base64.StdEncoding.EncodeToString([]byte(senderName)), cfg.SenderEmail)
	}
	encodedSubj := fmt.Sprintf("=?UTF-8?B?%s?=", base64.StdEncoding.EncodeToString([]byte(subject)))
	msg := strings.Join([]string{
		"From: " + fromHeader,
		"To: " + to,
		"Subject: " + encodedSubj,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		body,
	}, "\r\n")

	if _, err := wc.Write([]byte(msg)); err != nil {
		_ = wc.Close()
		return elapsedMs(start), fmt.Errorf("写入邮件内容失败: %w", err)
	}
	if err := wc.Close(); err != nil {
		return elapsedMs(start), fmt.Errorf("提交邮件失败: %w", err)
	}
	_ = client.Quit()
	return elapsedMs(start), nil
}

func elapsedMs(start time.Time) int {
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		return 1
	}
	return ms
}

func truncateErrSummary(err error) *string {
	if err == nil {
		return nil
	}
	r := []rune(strings.TrimSpace(err.Error()))
	if len(r) > 200 {
		r = r[:200]
	}
	s := string(r)
	return &s
}
