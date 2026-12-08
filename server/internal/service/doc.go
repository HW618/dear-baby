// Package service implements core business logic:
// - 20-bit Feistel 6-digit family_code generation
// - Atomic one-time invite token & registration invite redemption
// - 5-minute family-wide anti-duplicate check for feeding/diaper
// - Family-synchronized sleep start/stop and overnight aggregation
// - Incremental sync cursor (updated_at, id) and optimistic locking (version)
package service
