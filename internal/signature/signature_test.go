package signature

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestVerify(t *testing.T) {
	secret := []byte("s3cr3t")
	body := []byte(`{"event_id":"evt_1","type":"payment.created"}`)
	now := time.Unix(1_767_225_600, 0)
	valid := Sign(secret, body, now)
	_, validV1, _ := strings.Cut(valid, ",v1=")

	tests := []struct {
		name   string
		secret []byte
		body   []byte
		header string
		now    time.Time
		want   error
	}{
		{name: "valid", header: valid, want: nil},
		{name: "valid with spaces and unknown keys", header: "v0=abc, " + strings.Replace(valid, ",", " , ", 1), want: nil},
		{name: "signed 4 minutes ago", header: Sign(secret, body, now.Add(-4*time.Minute)), want: nil},
		{name: "empty header", header: "", want: ErrMissingHeader},
		{name: "no timestamp", header: "v1=" + validV1, want: ErrMalformedHeader},
		{name: "no v1", header: "t=1767225600", want: ErrMalformedHeader},
		{name: "pair without equals sign", header: valid + ",garbage", want: ErrMalformedHeader},
		{name: "timestamp is not a number", header: "t=yesterday,v1=" + validV1, want: ErrMalformedHeader},
		{name: "v1 is not hex", header: "t=1767225600,v1=zz", want: ErrMalformedHeader},
		{name: "wrong secret", header: valid, secret: []byte("other"), want: ErrMismatch},
		{name: "tampered body", header: valid, body: []byte(`{"event_id":"evt_2"}`), want: ErrMismatch},
		{name: "timestamp swapped", header: "t=1767225601,v1=" + validV1, want: ErrMismatch},
		{name: "signed 6 minutes ago", header: Sign(secret, body, now.Add(-6*time.Minute)), want: ErrTimestampOutOfRange},
		{name: "signed 6 minutes in the future", header: Sign(secret, body, now.Add(6*time.Minute)), want: ErrTimestampOutOfRange},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, b, n := secret, body, now
			if tt.secret != nil {
				s = tt.secret
			}
			if tt.body != nil {
				b = tt.body
			}
			if !tt.now.IsZero() {
				n = tt.now
			}
			err := Verify(s, b, tt.header, n, DefaultTolerance)
			if !errors.Is(err, tt.want) {
				t.Fatalf("Verify() = %v, want %v", err, tt.want)
			}
		})
	}
}
