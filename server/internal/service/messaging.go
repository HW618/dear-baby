package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

func resolveSMTPCredentials(ctx context.Context, infra *repo.AdminInfraRepo, cfg config.Config) (repo.SMTPRuntimeConfig, string, error) {
	smtpCfg, err := infra.GetSMTPRuntimeConfig(ctx)
	if err != nil {
		return smtpCfg, "", err
	}
	password := strings.TrimSpace(cfg.SMTPPassword)
	if strings.TrimSpace(smtpCfg.PasswordEnc) != "" {
		dec, err := domain.DecryptString(cfg.TOTPEncKey, smtpCfg.PasswordEnc)
		if err != nil {
			return smtpCfg, "", fmt.Errorf("解密 SMTP 密码失败: %w", err)
		}
		password = strings.TrimSpace(dec)
	}
	return smtpCfg, password, nil
}

func resolveSMSCredentials(ctx context.Context, infra *repo.AdminInfraRepo, cfg config.Config) (repo.SMSRuntimeConfig, string, error) {
	smsCfg, err := infra.GetSMSRuntimeConfig(ctx)
	if err != nil {
		return smsCfg, "", err
	}
	secret := strings.TrimSpace(cfg.SMSAccessKey)
	if strings.TrimSpace(smsCfg.AccessKeySecretEnc) != "" {
		dec, err := domain.DecryptString(cfg.TOTPEncKey, smsCfg.AccessKeySecretEnc)
		if err != nil {
			return smsCfg, "", fmt.Errorf("解密短信密钥失败: %w", err)
		}
		secret = strings.TrimSpace(dec)
	}
	return smsCfg, secret, nil
}

func smsConfigured(smsCfg repo.SMSRuntimeConfig, secret string) bool {
	if strings.TrimSpace(smsCfg.SignName) == "" || strings.TrimSpace(smsCfg.TemplateCode) == "" {
		return false
	}
	if smsCfg.Provider == "custom_http" {
		return strings.TrimSpace(smsCfg.Endpoint) != ""
	}
	return strings.TrimSpace(smsCfg.AccessKeyID) != "" && strings.TrimSpace(secret) != ""
}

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

func sendSMSMessage(ctx context.Context, smsCfg repo.SMSRuntimeConfig, secret, phone, code, message string) (int, error) {
	start := time.Now()
	if !smsConfigured(smsCfg, secret) {
		return 0, fmt.Errorf("短信通道配置不完整")
	}
	client := &http.Client{Timeout: 8 * time.Second}

	switch smsCfg.Provider {
	case "custom_http":
		payload, _ := json.Marshal(map[string]string{
			"phone":         phone,
			"sign_name":     smsCfg.SignName,
			"template_code": smsCfg.TemplateCode,
			"code":          code,
			"message":       message,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(smsCfg.Endpoint), bytes.NewReader(payload))
		if err != nil {
			return elapsedMs(start), err
		}
		req.Header.Set("Content-Type", "application/json")
		if smsCfg.AccessKeyID != "" {
			req.Header.Set("X-Access-Key", smsCfg.AccessKeyID)
		}
		if secret != "" {
			req.Header.Set("Authorization", "Bearer "+secret)
		}
		resp, err := client.Do(req)
		if err != nil {
			return elapsedMs(start), fmt.Errorf("短信网关请求失败: %w", err)
		}
		defer resp.Body.Close()
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return elapsedMs(start), fmt.Errorf("短信网关返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
		}
		return elapsedMs(start), nil

	case "aliyun_sms":
		endpoint := strings.TrimSpace(smsCfg.Endpoint)
		if endpoint == "" {
			endpoint = "https://dysmsapi.aliyuncs.com/"
		}
		nonce, _ := domain.RandomURLToken(12)
		tplParam, _ := json.Marshal(map[string]string{"code": code})
		params := map[string]string{
			"AccessKeyId":      smsCfg.AccessKeyID,
			"Action":           "SendSms",
			"Format":           "JSON",
			"PhoneNumbers":     phone,
			"RegionId":         defaultIfEmpty(smsCfg.Region, "cn-hangzhou"),
			"SignName":         smsCfg.SignName,
			"SignatureMethod":  "HMAC-SHA1",
			"SignatureNonce":   nonce,
			"SignatureVersion": "1.0",
			"TemplateCode":     smsCfg.TemplateCode,
			"TemplateParam":    string(tplParam),
			"Timestamp":        time.Now().UTC().Format("2006-01-02T15:04:05Z"),
			"Version":          "2017-05-25",
		}
		keys := make([]string, 0, len(params))
		for k := range params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var qParts []string
		for _, k := range keys {
			qParts = append(qParts, percentEncode(k)+"="+percentEncode(params[k]))
		}
		canonicalQuery := strings.Join(qParts, "&")
		stringToSign := "POST&%2F&" + percentEncode(canonicalQuery)
		mac := hmac.New(sha1.New, []byte(secret+"&"))
		mac.Write([]byte(stringToSign))
		sig := base64.StdEncoding.EncodeToString(mac.Sum(nil))
		formStr := canonicalQuery + "&Signature=" + percentEncode(sig)

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(formStr))
		if err != nil {
			return elapsedMs(start), err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := client.Do(req)
		if err != nil {
			return elapsedMs(start), fmt.Errorf("阿里云短信请求失败: %w", err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		var parsed struct {
			Code    string `json:"Code"`
			Message string `json:"Message"`
		}
		_ = json.Unmarshal(raw, &parsed)
		if resp.StatusCode >= 300 || parsed.Code != "OK" {
			return elapsedMs(start), fmt.Errorf("阿里云短信错误 (%s): %s", parsed.Code, parsed.Message)
		}
		return elapsedMs(start), nil

	case "tencent_sms":
		endpoint := strings.TrimSpace(smsCfg.Endpoint)
		if endpoint == "" {
			endpoint = "https://sms.tencentcloudapi.com"
		}
		u, err := url.Parse(endpoint)
		if err != nil {
			return elapsedMs(start), err
		}
		now := time.Now().UTC()
		ts := fmt.Sprintf("%d", now.Unix())
		date := now.Format("2006-01-02")
		payloadBytes, _ := json.Marshal(map[string]any{
			"PhoneNumberSet":   []string{phone},
			"SmsSdkAppId":      smsCfg.SDKAppID,
			"SignName":         smsCfg.SignName,
			"TemplateId":       smsCfg.TemplateCode,
			"TemplateParamSet": []string{code},
		})
		payloadHash := sha256HexBytes(payloadBytes)
		canonicalHeaders := fmt.Sprintf("content-type:application/json; charset=utf-8\nhost:%s\nx-tc-action:sendsms\n", u.Host)
		signedHeaders := "content-type;host;x-tc-action"
		canonicalReq := "POST\n/\n\n" + canonicalHeaders + "\n" + signedHeaders + "\n" + payloadHash
		credScope := date + "/sms/tc3_request"
		stringToSign := "TC3-HMAC-SHA256\n" + ts + "\n" + credScope + "\n" + sha256HexBytes([]byte(canonicalReq))

		kDate := hmacSHA256([]byte("TC3"+secret), date)
		kService := hmacSHA256(kDate, "sms")
		kSigning := hmacSHA256(kService, "tc3_request")
		sig := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))
		authHeader := fmt.Sprintf("TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
			smsCfg.AccessKeyID, credScope, signedHeaders, sig)

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payloadBytes))
		if err != nil {
			return elapsedMs(start), err
		}
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		req.Header.Set("Host", u.Host)
		req.Header.Set("X-TC-Action", "SendSms")
		req.Header.Set("X-TC-Version", "2021-01-11")
		req.Header.Set("X-TC-Timestamp", ts)
		req.Header.Set("X-TC-Region", defaultIfEmpty(smsCfg.Region, "ap-guangzhou"))
		req.Header.Set("Authorization", authHeader)

		resp, err := client.Do(req)
		if err != nil {
			return elapsedMs(start), fmt.Errorf("腾讯云短信请求失败: %w", err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		var tcResp struct {
			Response struct {
				Error *struct {
					Code    string `json:"Code"`
					Message string `json:"Message"`
				} `json:"Error"`
			} `json:"Response"`
		}
		_ = json.Unmarshal(raw, &tcResp)
		if resp.StatusCode >= 300 || tcResp.Response.Error != nil {
			msg := string(raw)
			if tcResp.Response.Error != nil {
				msg = tcResp.Response.Error.Code + ": " + tcResp.Response.Error.Message
			}
			return elapsedMs(start), fmt.Errorf("腾讯云短信错误: %s", msg)
		}
		return elapsedMs(start), nil

	default:
		return elapsedMs(start), fmt.Errorf("不支持的短信通道类型: %s", smsCfg.Provider)
	}
}

func defaultIfEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}

func percentEncode(s string) string {
	esc := url.QueryEscape(s)
	esc = strings.ReplaceAll(esc, "+", "%20")
	esc = strings.ReplaceAll(esc, "*", "%2A")
	esc = strings.ReplaceAll(esc, "%7E", "~")
	return esc
}

func sha256HexBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}
