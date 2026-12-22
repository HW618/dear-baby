package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestBackupKeyDerivationSaltedByServerID(t *testing.T) {
	pass := "correct-horse-battery-staple-42"
	k1, err := deriveBackupEncryptionKey(pass, "srv_alpha")
	if err != nil {
		t.Fatal(err)
	}
	k1b, _ := deriveBackupEncryptionKey(pass, "srv_alpha")
	k2, _ := deriveBackupEncryptionKey(pass, "srv_beta")
	if string(k1) != string(k1b) {
		t.Fatal("same passphrase+server_id must derive the same key")
	}
	if string(k1) == string(k2) {
		t.Fatal("different server_id must derive a different key (salt)")
	}
	id1, _ := deriveBackupKeyID(pass, "srv_alpha")
	id2, _ := deriveBackupKeyID(pass, "srv_beta")
	if id1 == id2 {
		t.Fatal("KeyID must differ across server_id salts")
	}
	if !strings.HasPrefix(id1, "KID-") || len(id1) != len("KID-82C5-51066F19103D") {
		t.Fatalf("KeyID format unexpected: %q", id1)
	}
	// KeyID must not be a plain unsalted SHA-256 prefix of the passphrase.
	sum := sha256.Sum256([]byte(pass))
	raw := hex.EncodeToString(sum[:])
	if strings.Contains(raw, strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(id1, "KID-"), "-", ""))) {
		t.Fatal("KeyID leaks unsalted passphrase hash")
	}
}

func TestBackupContainerRoundTripAndWrongKey(t *testing.T) {
	pass := "backup-passphrase-for-roundtrip-1"
	key, _ := deriveBackupEncryptionKey(pass, "srv_roundtrip")
	keyID, _ := deriveBackupKeyID(pass, "srv_roundtrip")
	plaintext := append([]byte("hello dear-baby "), bytes.Repeat([]byte("x"), 1<<20+123)...)

	var buf bytes.Buffer
	header := backupContainerHeader{Version: 1, KeyID: keyID, ServerID: "srv_roundtrip", CreatedAt: "2026-12-21T03:00:00Z"}
	if err := writeEncryptedContainer(&buf, bytes.NewReader(plaintext), key, header); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(buf.Bytes(), []byte("hello dear-baby")) {
		t.Fatal("container leaks plaintext")
	}

	parsed, br, ok := readContainerHeader(bytes.NewReader(buf.Bytes()))
	if !ok {
		t.Fatal("header parse failed")
	}
	if parsed.KeyID != keyID || parsed.ServerID != "srv_roundtrip" {
		t.Fatalf("header mismatch: %+v", parsed)
	}
	var out bytes.Buffer
	if err := decryptContainer(br, parsed, key, &out); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), plaintext) {
		t.Fatal("roundtrip plaintext mismatch")
	}

	// Wrong key must fail authentication.
	_, br2, _ := readContainerHeader(bytes.NewReader(buf.Bytes()))
	wrongKey, _ := deriveBackupEncryptionKey("wrong-passphrase-wrong-passphrase", "srv_roundtrip")
	var discard bytes.Buffer
	if err := decryptContainer(br2, parsed, wrongKey, &discard); err == nil {
		t.Fatal("wrong key decrypted successfully")
	}

	// Tampered ciphertext must fail.
	tampered := append([]byte(nil), buf.Bytes()...)
	tampered[len(tampered)-5] ^= 0xff
	_, br3, _ := readContainerHeader(bytes.NewReader(tampered))
	var discard2 bytes.Buffer
	if err := decryptContainer(br3, parsed, key, &discard2); err == nil {
		t.Fatal("tampered container decrypted successfully")
	}
}
