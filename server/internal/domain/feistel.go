package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

const (
	feistelDomainSize = 900000 // 100000..999999 inclusive
	feistelHalfMask   = 0x3FF  // 10 bits
	feistelRounds     = 4
)

// GenerateFamilyCode maps a monotonic positive sequence (1..900000+) into a
// non-sequential, unique 6-digit family code ("100000"-"999999") using a 20-bit
// Feistel permutation with cycle walking.
func GenerateFamilyCode(seq int64, secretKey string) (string, error) {
	if seq < 1 {
		return "", fmt.Errorf("sequence must be >= 1, got %d", seq)
	}
	idx := uint32((seq - 1) % feistelDomainSize)
	key := []byte(secretKey)
	if len(key) == 0 {
		key = []byte("dear-baby-default-feistel-key")
	}

	// Cycle-walk inside [0, 2^20) until value lands in [0, 900000).
	val := idx
	for {
		val = feistel20(val, key)
		if val < feistelDomainSize {
			break
		}
	}
	return fmt.Sprintf("%06d", 100000+val), nil
}

func feistel20(v uint32, key []byte) uint32 {
	left := (v >> 10) & feistelHalfMask
	right := v & feistelHalfMask
	for round := 0; round < feistelRounds; round++ {
		f := roundFunc10(round, right, key)
		nextRight := left ^ f
		left = right
		right = nextRight
	}
	return ((left & feistelHalfMask) << 10) | (right & feistelHalfMask)
}

func roundFunc10(round int, right uint32, key []byte) uint32 {
	var msg [6]byte
	msg[0] = byte(round)
	binary.BigEndian.PutUint32(msg[1:5], right)
	mac := hmac.New(sha256.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	return binary.BigEndian.Uint32(sum[:4]) & feistelHalfMask
}
