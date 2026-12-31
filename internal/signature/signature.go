// Package signature verifies HMAC-SHA256 signatures of incoming webhooks.
//
// The provider sends a header like
//
//	X-Signature: t=1767225600,v1=5257a869e7ecebeda32affa62cdca3fa51cad7e77a0e56ff536d0ce8e108d8bd
//
// where t is the Unix time of signing and v1 is the hex-encoded
// HMAC-SHA256 of "<t>.<raw request body>" with the provider's shared secret.
// Signing the timestamp together with the body means an attacker cannot
// replay an old request with a fresh timestamp.
package signature

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"time"
)

// DefaultTolerance is how far the signing time may differ from the
// server clock, in either direction.
const DefaultTolerance = 5 * time.Minute

var (
	ErrMissingHeader       = errors.New("signature: missing header")
	ErrMalformedHeader     = errors.New("signature: malformed header")
	ErrMismatch            = errors.New("signature: mismatch")
	ErrTimestampOutOfRange = errors.New("signature: timestamp outside tolerance")
)

// Sign returns a header value for body signed at ts. The demo client and
// the tests use it to produce valid requests.
func Sign(secret, body []byte, ts time.Time) string {
	t := strconv.FormatInt(ts.Unix(), 10)
	return "t=" + t + ",v1=" + hex.EncodeToString(compute(secret, t, body))
}

// compute returns HMAC-SHA256(secret, "<t>.<body>").
func compute(secret []byte, t string, body []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(t))
	mac.Write([]byte{'.'})
	mac.Write(body)
	return mac.Sum(nil)
}

// Verify checks that header is a valid signature of body.
//
// It returns nil for a valid signature and one of the Err* values otherwise
// (callers compare with errors.Is). Rules:
//   - empty header → ErrMissingHeader;
//   - the header is a comma-separated list of key=value pairs; spaces around
//     pairs are allowed and unknown keys are ignored; it must contain t (an
//     integer) and v1 (hex) — otherwise ErrMalformedHeader;
//   - the HMAC must match, compared in constant time → else ErrMismatch;
//   - |now − t| must not exceed tolerance → else ErrTimestampOutOfRange.
func Verify(secret, body []byte, header string, now time.Time, tolerance time.Duration) error {
	// TODO(step 1): implement Verify. The doc comment above is the contract;
	// signature_test.go shows every case it must handle.
	return errors.New("TODO(step 1): Verify is not implemented")
}
