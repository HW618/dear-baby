package service

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// V1.5 encrypted archive container (design §4.1.5 / §11.3).
//
// File layout:
//
//	"DEARB0001\n" | uint32BE(headerLen) | headerJSON | chunks...
//	each chunk: uint32BE(cipherLen) | AES-256-GCM ciphertext (incl. 16B tag)
//
// The header is plaintext metadata (format version, KeyID, server_id,
// created_at, base nonce, chunk size) so offline restore can identify which
// key generation is required before asking for the passphrase. Chunk nonces
// derive from the base nonce XORed with the chunk index, which keeps every
// (key, nonce) pair unique without storing per-chunk nonces. A wrong key
// fails authentication on the first chunk and nothing is written out.

const (
	backupContainerMagic     = "DEARB0001\n"
	backupContainerChunkSize = 1 << 20
	backupKeySaltPrefix      = "dearbaby-backup-v15:"
)

type backupContainerHeader struct {
	Version   int    `json:"version"`
	KeyID     string `json:"key_id"`
	ServerID  string `json:"server_id"`
	CreatedAt string `json:"created_at"`
	ChunkSize int    `json:"chunk_size"`
	BaseNonce string `json:"nonce_b64"`
}

// deriveBackupEncryptionKey derives the 32-byte archive key from the
// administrator passphrase with HKDF-SHA256 salted by server_id (§4.1.5).
func deriveBackupEncryptionKey(passphrase, serverID string) ([]byte, error) {
	return hkdf.Key(sha256.New, []byte(passphrase), []byte(backupKeySaltPrefix+serverID), "db-config-encryption", 32)
}

// deriveBackupKeyID produces the irreversible KeyID recorded in archive
// headers: 8 HKDF bytes rendered as KID-XXXX-XXXX. It is never a raw
// unsalted SHA-256 of the passphrase.
func deriveBackupKeyID(passphrase, serverID string) (string, error) {
	raw, err := hkdf.Key(sha256.New, []byte(passphrase), []byte(backupKeySaltPrefix+serverID), "key-id", 8)
	if err != nil {
		return "", err
	}
	h := strings.ToUpper(hex.EncodeToString(raw))
	return "KID-" + h[:4] + "-" + h[4:], nil
}

// wrapKeyKEK derives the at-rest wrapping key from the deployment media
// signing secret (already server-only material) salted by server_id.
func (s *AdminService) wrapKeyKEK() ([]byte, error) {
	secret := strings.TrimSpace(s.cfg.MediaSigningSecret)
	if secret == "" {
		secret = strings.TrimSpace(s.cfg.JWTAdminSecret)
	}
	if secret == "" {
		return nil, fmt.Errorf("server secret material is unavailable for backup key wrapping")
	}
	return hkdf.Key(sha256.New, []byte(secret), []byte(backupKeySaltPrefix+s.serverID()), "backup-key-wrap", 32)
}

// wrapBackupKey encrypts the derived backup key for storage in
// backup_key_state. The plaintext passphrase itself is never persisted.
func (s *AdminService) wrapBackupKey(derived []byte) (string, error) {
	kek, err := s.wrapKeyKEK()
	if err != nil {
		return "", err
	}
	gcm, err := newGCM(kek)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nil, nonce, derived, []byte("dearbaby-backup-key-v15"))
	return base64.RawStdEncoding.EncodeToString(append(nonce, ct...)), nil
}

func (s *AdminService) unwrapBackupKey(wrapped string) ([]byte, error) {
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(wrapped))
	if err != nil {
		return nil, err
	}
	kek, err := s.wrapKeyKEK()
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(kek)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize() {
		return nil, fmt.Errorf("wrapped backup key is malformed")
	}
	return gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte("dearbaby-backup-key-v15"))
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func chunkNonce(base []byte, idx uint32) []byte {
	nonce := make([]byte, len(base))
	copy(nonce, base)
	var ctr [4]byte
	binary.BigEndian.PutUint32(ctr[:], idx)
	for i := 0; i < 4; i++ {
		nonce[len(nonce)-4+i] ^= ctr[i]
	}
	return nonce
}

// writeEncryptedContainer streams plaintext from r into w as a V1.5
// container under the given derived key.
func writeEncryptedContainer(w io.Writer, plaintext io.Reader, key []byte, header backupContainerHeader) error {
	gcm, err := newGCM(key)
	if err != nil {
		return err
	}
	baseNonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(baseNonce); err != nil {
		return err
	}
	if header.ChunkSize <= 0 {
		header.ChunkSize = backupContainerChunkSize
	}
	header.BaseNonce = base64.RawStdEncoding.EncodeToString(baseNonce)
	headerJSON, err := json.Marshal(header)
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(w)
	if _, err := bw.WriteString(backupContainerMagic); err != nil {
		return err
	}
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(headerJSON)))
	if _, err := bw.Write(lenBuf[:]); err != nil {
		return err
	}
	if _, err := bw.Write(headerJSON); err != nil {
		return err
	}
	buf := make([]byte, header.ChunkSize)
	var idx uint32
	for {
		n, readErr := io.ReadFull(plaintext, buf)
		if n > 0 {
			ct := gcm.Seal(nil, chunkNonce(baseNonce, idx), buf[:n], []byte(header.KeyID))
			binary.BigEndian.PutUint32(lenBuf[:], uint32(len(ct)))
			if _, err := bw.Write(lenBuf[:]); err != nil {
				return err
			}
			if _, err := bw.Write(ct); err != nil {
				return err
			}
			idx++
			if err := bw.Flush(); err != nil {
				return err
			}
		}
		if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	return bw.Flush()
}

// readContainerHeader parses the plaintext container header without
// decrypting. ok=false means the input is not a V1.5 container.
func readContainerHeader(r io.Reader) (backupContainerHeader, *bufio.Reader, bool) {
	br := bufio.NewReader(r)
	magic := make([]byte, len(backupContainerMagic))
	if _, err := io.ReadFull(br, magic); err != nil || string(magic) != backupContainerMagic {
		return backupContainerHeader{}, br, false
	}
	var lenBuf [4]byte
	if _, err := io.ReadFull(br, lenBuf[:]); err != nil {
		return backupContainerHeader{}, br, false
	}
	headerLen := binary.BigEndian.Uint32(lenBuf[:])
	if headerLen == 0 || headerLen > 1<<16 {
		return backupContainerHeader{}, br, false
	}
	raw := make([]byte, headerLen)
	if _, err := io.ReadFull(br, raw); err != nil {
		return backupContainerHeader{}, br, false
	}
	var header backupContainerHeader
	if err := json.Unmarshal(raw, &header); err != nil {
		return backupContainerHeader{}, br, false
	}
	return header, br, true
}

// decryptContainer streams decrypted plaintext to w. Authentication failure
// (wrong key or corruption) is reported before any later chunk is emitted;
// callers must stage output to a temp file and only commit on success.
func decryptContainer(br *bufio.Reader, header backupContainerHeader, key []byte, w io.Writer) error {
	gcm, err := newGCM(key)
	if err != nil {
		return err
	}
	baseNonce, err := base64.RawStdEncoding.DecodeString(header.BaseNonce)
	if err != nil {
		return fmt.Errorf("invalid container nonce: %w", err)
	}
	chunkSize := header.ChunkSize
	if chunkSize <= 0 {
		chunkSize = backupContainerChunkSize
	}
	var idx uint32
	for {
		var lenBuf [4]byte
		if _, err := io.ReadFull(br, lenBuf[:]); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		ctLen := binary.BigEndian.Uint32(lenBuf[:])
		if ctLen == 0 || ctLen > uint32(chunkSize+64) {
			return fmt.Errorf("invalid chunk size in encrypted container")
		}
		ct := make([]byte, ctLen)
		if _, err := io.ReadFull(br, ct); err != nil {
			return err
		}
		pt, err := gcm.Open(nil, chunkNonce(baseNonce, idx), ct, []byte(header.KeyID))
		if err != nil {
			return fmt.Errorf("decryption failed (wrong backup key or corrupted archive): %w", err)
		}
		if _, err := w.Write(pt); err != nil {
			return err
		}
		idx++
	}
}

// sealCatalogBytes encrypts a small in-memory payload (export catalog) with
// the multipart container writer over a bytes reader.
func sealCatalogBytes(payload []byte, key []byte, header backupContainerHeader) ([]byte, error) {
	var buf strings.Builder
	buf.Grow(len(payload) * 2)
	w := &stringWriter{&buf}
	if err := writeEncryptedContainer(w, strings.NewReader(string(payload)), key, header); err != nil {
		return nil, err
	}
	return []byte(buf.String()), nil
}

type stringWriter struct{ b *strings.Builder }

func (w *stringWriter) Write(p []byte) (int, error) { return w.b.Write(p) }
