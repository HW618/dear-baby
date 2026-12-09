package domain

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/big"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"
	"golang.org/x/crypto/argon2"
)

const (
	argonMemory = 64 * 1024
	argonTime   = 3
	argonThread = 2
	argonKeyLen = 32
	argonSaltLn = 16
)

// HashPassword hashes a plaintext password with Argon2id in PHC string format.
func HashPassword(plain string) (string, error) {
	salt := make([]byte, argonSaltLn)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(plain), salt, argonTime, argonMemory, argonThread, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThread,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerifyPassword verifies a plaintext password against a PHC Argon2id hash.
func VerifyPassword(encoded, plain string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var mem, iter uint32
	var par uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &iter, &par); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(plain), salt, iter, mem, par, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// SHA256Hex computes lowercase hex SHA-256 of s.
func SHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// RandomURLToken returns a URL-safe random token string.
func RandomURLToken(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// RandomDigits returns an n-digit numeric code (e.g. 6-digit initial password or OTP).
func RandomDigits(n int) (string, error) {
	if n <= 0 {
		return "", fmt.Errorf("length must be positive")
	}
	var sb strings.Builder
	sb.Grow(n)
	ten := big.NewInt(10)
	for i := 0; i < n; i++ {
		num, err := rand.Int(rand.Reader, ten)
		if err != nil {
			return "", err
		}
		sb.WriteByte('0' + byte(num.Int64()))
	}
	return sb.String(), nil
}

// RandomAlphaNumCode generates a readable uppercase alphanumeric code without ambiguous chars.
func RandomAlphaNumCode(n int) (string, error) {
	const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	max := big.NewInt(int64(len(alphabet)))
	var sb strings.Builder
	sb.Grow(n)
	for i := 0; i < n; i++ {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		sb.WriteByte(alphabet[idx.Int64()])
	}
	return sb.String(), nil
}

// RandomStrongPassword generates a 16-char temporary password with mixed character classes.
func RandomStrongPassword(n int) (string, error) {
	if n < 8 {
		n = 16
	}
	const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz!@#%*"
	max := big.NewInt(int64(len(alphabet)))
	var sb strings.Builder
	sb.Grow(n)
	for i := 0; i < n; i++ {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		sb.WriteByte(alphabet[idx.Int64()])
	}
	return sb.String(), nil
}

// FormatTokenPreview returns a masked token preview suitable for audit/list display.
func FormatTokenPreview(token string) string {
	t := strings.TrimSpace(token)
	if len(t) <= 8 {
		return t
	}
	return t[:4] + "****" + t[len(t)-4:]
}

var inviteTokenPathRe = regexp.MustCompile(`(?i)(?:/invite/|/join/|/reset/|口令[:：\s]*)([A-Za-z0-9_-]{6,128})`)

// ExtractTokenFromInput extracts the raw invite token or code from a full URL,
// WeChat copy-paste text, or bare token/code string.
func ExtractTokenFromInput(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if u, err := url.Parse(trimmed); err == nil && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "dearbaby") {
		if tok := strings.TrimSpace(u.Query().Get("token")); tok != "" {
			return tok
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) > 0 && parts[len(parts)-1] != "" {
			return parts[len(parts)-1]
		}
	}
	if m := inviteTokenPathRe.FindStringSubmatch(trimmed); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	// If multiline/space-separated text, pick the longest token-like word
	fields := strings.Fields(trimmed)
	if len(fields) == 1 {
		return fields[0]
	}
	for _, f := range fields {
		clean := strings.Trim(f, ".,;!?()[]{}<>\"'，。；！？【】")
		if strings.HasPrefix(clean, "INV-") || len(clean) >= 16 {
			return clean
		}
	}
	return trimmed
}

// MaskRecipient masks email addresses or phone numbers for messaging_logs.
func MaskRecipient(channel, target string) string {
	t := strings.TrimSpace(target)
	if channel == "email" || strings.Contains(t, "@") {
		at := strings.IndexByte(t, '@')
		if at <= 0 {
			return "***"
		}
		local := t[:at]
		domain := t[at:]
		if len(local) <= 2 {
			return local[:1] + "***" + domain
		}
		return local[:2] + "***" + domain
	}
	if len(t) >= 7 {
		return t[:3] + "****" + t[len(t)-4:]
	}
	if len(t) > 2 {
		return t[:1] + "***" + t[len(t)-1:]
	}
	return "***"
}

// EncryptString encrypts plaintext with AES-256-GCM (key derived via SHA-256 of secret).
func EncryptString(secret, plaintext string) (string, error) {
	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// DecryptString decrypts AES-256-GCM base64 payload encrypted by EncryptString.
func DecryptString(secret, encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", fmt.Errorf("ciphertext too short")
	}
	nonce := raw[:gcm.NonceSize()]
	plain, err := gcm.Open(nil, nonce, raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// GenerateTOTPSecret generates a 20-byte Base32 secret (no padding) and otpauth:// URI.
func GenerateTOTPSecret(issuer, accountEmail string) (secret, otpauthURL string, err error) {
	raw := make([]byte, 20)
	if _, err = rand.Read(raw); err != nil {
		return "", "", err
	}
	secret = base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
	label := url.PathEscape(issuer + ":" + accountEmail)
	otpauthURL = fmt.Sprintf("otpauth://totp/%s?secret=%s&issuer=%s&algorithm=SHA1&digits=6&period=30",
		label, secret, url.QueryEscape(issuer))
	return secret, otpauthURL, nil
}

// VerifyTOTP validates a 6-digit RFC 6238 TOTP code with +-1 step skew tolerance.
func VerifyTOTP(secret, code string, now time.Time) bool {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return false
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return false
	}
	step := now.Unix() / 30
	for offset := int64(-1); offset <= 1; offset++ {
		if totpCodeAt(key, step+offset) == code {
			return true
		}
	}
	return false
}

func totpCodeAt(key []byte, counter int64) string {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(counter))
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	bin := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	return fmt.Sprintf("%06d", bin%1000000)
}

// GenerateSVGCaptcha creates a 4-character alphanumeric SVG captcha data URL.
func GenerateSVGCaptcha() (code string, dataURL string, err error) {
	const chars = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	max := big.NewInt(int64(len(chars)))
	var sb strings.Builder
	for i := 0; i < 4; i++ {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", "", err
		}
		sb.WriteByte(chars[idx.Int64()])
	}
	code = sb.String()

	palette := []string{"#3E2C23", "#E9895B", "#5F7546", "#8A5A3B"}
	var svg strings.Builder
	svg.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="120" height="42" viewBox="0 0 120 42">`)
	svg.WriteString(`<rect width="120" height="42" rx="10" fill="#FDF4E8"/>`)
	// Subtle interference lines
	svg.WriteString(`<path d="M6 12 Q40 32 76 14 T114 26" fill="none" stroke="#E9895B" stroke-width="1.4" opacity="0.45"/>`)
	svg.WriteString(`<path d="M10 31 Q52 8 112 20" fill="none" stroke="#9CB380" stroke-width="1.4" opacity="0.5"/>`)
	for i := 0; i < 4; i++ {
		x := 16 + i*24
		rot := (i%2*2 - 1) * (6 + i*2)
		color := palette[i%len(palette)]
		svg.WriteString(fmt.Sprintf(
			`<text x="%d" y="29" font-family="monospace,sans-serif" font-size="22" font-weight="700" fill="%s" transform="rotate(%d %d 24)">%c</text>`,
			x, color, rot, x+6, code[i],
		))
	}
	svg.WriteString(`</svg>`)

	dataURL = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg.String()))
	return code, dataURL, nil
}

var captchaBitmapGlyphs = map[byte][7]uint8{
	'2': {0x0E, 0x11, 0x01, 0x06, 0x08, 0x10, 0x1F},
	'3': {0x0E, 0x11, 0x01, 0x06, 0x01, 0x11, 0x0E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E},
	'6': {0x06, 0x08, 0x10, 0x1E, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x02, 0x0C},
	'A': {0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'B': {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'D': {0x1E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x1E},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'G': {0x0E, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0E},
	'H': {0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'J': {0x07, 0x02, 0x02, 0x02, 0x02, 0x12, 0x0C},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'M': {0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N': {0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'Q': {0x0E, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0D},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U': {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'V': {0x11, 0x11, 0x11, 0x11, 0x11, 0x0A, 0x04},
	'W': {0x11, 0x11, 0x11, 0x15, 0x15, 0x1B, 0x11},
	'X': {0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11},
	'Y': {0x11, 0x11, 0x0A, 0x04, 0x04, 0x04, 0x04},
	'Z': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1F},
}

// GeneratePNGCaptcha creates a 4-character alphanumeric PNG captcha data URL for native mobile clients.
func GeneratePNGCaptcha() (code string, dataURL string, err error) {
	const chars = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	max := big.NewInt(int64(len(chars)))
	var sb strings.Builder
	for i := 0; i < 4; i++ {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", "", err
		}
		sb.WriteByte(chars[idx.Int64()])
	}
	code = sb.String()

	const w, h = 120, 42
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{0xFD, 0xF4, 0xE8, 0xFF}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, bg)
		}
	}

	lineColors := []color.RGBA{
		{0xE9, 0x89, 0x5B, 0xFF},
		{0x9C, 0xB3, 0x80, 0xFF},
	}
	for i, lc := range lineColors {
		yBase := 13 + i*16
		for x := 4; x < w-4; x++ {
			dy := ((x + i*17) % 9) - 4
			y := yBase + dy/2
			if y >= 1 && y < h-1 {
				img.SetRGBA(x, y, lc)
			}
		}
	}

	inkColors := []color.RGBA{
		{0x3E, 0x2C, 0x23, 0xFF},
		{0xE9, 0x89, 0x5B, 0xFF},
		{0x5F, 0x75, 0x46, 0xFF},
		{0x8A, 0x5A, 0x3B, 0xFF},
	}
	const scale = 3
	for i := 0; i < 4; i++ {
		glyph, ok := captchaBitmapGlyphs[code[i]]
		if !ok {
			continue
		}
		jitter, _ := rand.Int(rand.Reader, big.NewInt(5))
		ox := 12 + i*25
		oy := 8 + int(jitter.Int64())
		c := inkColors[i%len(inkColors)]
		for row := 0; row < 7; row++ {
			bits := glyph[row]
			for col := 0; col < 5; col++ {
				if (bits>>(4-col))&1 == 0 {
					continue
				}
				px := ox + col*scale
				py := oy + row*scale
				for sy := 0; sy < scale; sy++ {
					for sx := 0; sx < scale; sx++ {
						if px+sx < w && py+sy < h {
							img.SetRGBA(px+sx, py+sy, c)
						}
					}
				}
			}
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", "", err
	}
	dataURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	return code, dataURL, nil
}

// GenerateQRCodeDataURL encodes content into a PNG QR code Data URL.
func GenerateQRCodeDataURL(content string, size int) (string, error) {
	if size <= 0 {
		size = 240
	}
	pngBytes, err := qrcode.Encode(content, qrcode.Medium, size)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes), nil
}

// MaskAccessKey masks access keys / identifiers while keeping short prefix/suffix readable.
func MaskAccessKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= 4 {
		return strings.Repeat("*", len(r))
	}
	if len(r) <= 8 {
		return string(r[:2]) + "****" + string(r[len(r)-2:])
	}
	return string(r[:4]) + "****" + string(r[len(r)-4:])
}
