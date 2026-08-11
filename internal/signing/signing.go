package signing

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	Version               = "v1"
	HeaderSignature       = "X-StreamForge-Signature"
	HeaderTimestamp       = "X-StreamForge-Timestamp"
	HeaderKeyID           = "X-StreamForge-Key-Id"
	minimumSecretBytes    = 32
	maximumSecretBytes    = 4096
	maximumKeyIDBytes     = 128
	defaultMaxAge         = 5 * time.Minute
	defaultMaxFutureSkew  = 30 * time.Second
	redactedSecretDisplay = "[REDACTED]"
)

var (
	ErrSecretTooShort     = fmt.Errorf("signing secret must contain at least %d bytes", minimumSecretBytes)
	ErrSecretTooLong      = fmt.Errorf("signing secret must contain at most %d bytes", maximumSecretBytes)
	ErrInvalidKeyID       = errors.New("signing key id must use 1-128 ASCII letters, digits, dot, underscore, or hyphen")
	ErrMissingEventID     = errors.New("event id is required for signing")
	ErrZeroTimestamp      = errors.New("signature timestamp must not be zero")
	ErrMissingSignature   = errors.New("signature header is required")
	ErrInvalidSignature   = errors.New("signature is invalid")
	ErrUnsupportedVersion = errors.New("signature version is not supported")
	ErrMissingTimestamp   = errors.New("signature timestamp header is required")
	ErrInvalidTimestamp   = errors.New("signature timestamp is invalid")
	ErrTimestampExpired   = errors.New("signature timestamp has expired")
	ErrTimestampInFuture  = errors.New("signature timestamp is too far in the future")
	ErrUnexpectedKeyID    = errors.New("signature key id does not match")
)

// Secret stores key material without exposing it through common formatting or
// structured logging paths. Copies returned inside this package are deliberate;
// callers never receive the backing byte slice.
type Secret struct {
	material *secretMaterial
}

type secretMaterial struct {
	value []byte
}

func ParseSecret(raw string) (Secret, error) {
	size := len(raw)
	if size < minimumSecretBytes {
		return Secret{}, ErrSecretTooShort
	}
	if size > maximumSecretBytes {
		return Secret{}, ErrSecretTooLong
	}
	return Secret{material: &secretMaterial{value: append([]byte(nil), raw...)}}, nil
}

func (s Secret) IsZero() bool {
	return s.material == nil || len(s.material.value) == 0
}

func (s Secret) String() string {
	return redactedSecretDisplay
}

func (s Secret) GoString() string {
	return redactedSecretDisplay
}

func (s Secret) LogValue() slog.Value {
	return slog.StringValue(redactedSecretDisplay)
}

func (s Secret) clone() []byte {
	if s.material == nil {
		return nil
	}
	return append([]byte(nil), s.material.value...)
}

type Headers struct {
	Signature string
	Timestamp string
	KeyID     string
}

func HeadersFromHTTP(header http.Header) Headers {
	return Headers{
		Signature: header.Get(HeaderSignature),
		Timestamp: header.Get(HeaderTimestamp),
		KeyID:     header.Get(HeaderKeyID),
	}
}

func (h Headers) Apply(header http.Header) {
	header.Set(HeaderSignature, h.Signature)
	header.Set(HeaderTimestamp, h.Timestamp)
	header.Set(HeaderKeyID, h.KeyID)
}

type Signer struct {
	secret []byte
	keyID  string
}

func NewSigner(secret Secret, keyID string) (*Signer, error) {
	if secret.IsZero() {
		return nil, ErrSecretTooShort
	}
	if err := ValidateKeyID(keyID); err != nil {
		return nil, err
	}
	return &Signer{secret: secret.clone(), keyID: keyID}, nil
}

func (s *Signer) Sign(eventID string, payload []byte, timestamp time.Time) (Headers, error) {
	if s == nil || len(s.secret) == 0 {
		return Headers{}, ErrSecretTooShort
	}
	if eventID == "" {
		return Headers{}, ErrMissingEventID
	}
	if timestamp.IsZero() {
		return Headers{}, ErrZeroTimestamp
	}

	unixTimestamp := strconv.FormatInt(timestamp.UTC().Unix(), 10)
	digest := compute(s.secret, s.keyID, unixTimestamp, eventID, payload)
	return Headers{
		Signature: Version + "=" + hex.EncodeToString(digest),
		Timestamp: unixTimestamp,
		KeyID:     s.keyID,
	}, nil
}

type VerificationPolicy struct {
	MaxAge        time.Duration
	MaxFutureSkew time.Duration
}

func (p VerificationPolicy) normalized() VerificationPolicy {
	if p.MaxAge <= 0 {
		p.MaxAge = defaultMaxAge
	}
	if p.MaxFutureSkew <= 0 {
		p.MaxFutureSkew = defaultMaxFutureSkew
	}
	return p
}

func Verify(
	secret Secret,
	expectedKeyID string,
	eventID string,
	payload []byte,
	headers Headers,
	now time.Time,
	policy VerificationPolicy,
) error {
	if secret.IsZero() {
		return ErrSecretTooShort
	}
	if eventID == "" {
		return ErrMissingEventID
	}
	if err := ValidateKeyID(expectedKeyID); err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(headers.KeyID), []byte(expectedKeyID)) != 1 {
		return ErrUnexpectedKeyID
	}

	timestamp, err := parseTimestamp(headers.Timestamp)
	if err != nil {
		return err
	}
	policy = policy.normalized()
	if timestamp.After(now.UTC().Add(policy.MaxFutureSkew)) {
		return ErrTimestampInFuture
	}
	if now.UTC().Sub(timestamp) > policy.MaxAge {
		return ErrTimestampExpired
	}

	provided, err := parseSignature(headers.Signature)
	if err != nil {
		return err
	}
	expected := compute(secret.material.value, headers.KeyID, headers.Timestamp, eventID, payload)
	if !hmac.Equal(provided, expected) {
		return ErrInvalidSignature
	}
	return nil
}

func ValidateKeyID(keyID string) error {
	if len(keyID) == 0 || len(keyID) > maximumKeyIDBytes {
		return ErrInvalidKeyID
	}
	for i := 0; i < len(keyID); i++ {
		value := keyID[i]
		if value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9' {
			continue
		}
		switch value {
		case '.', '_', '-':
			continue
		default:
			return ErrInvalidKeyID
		}
	}
	return nil
}

func compute(secret []byte, keyID, timestamp, eventID string, payload []byte) []byte {
	digest := hmac.New(sha256.New, secret)
	_, _ = digest.Write([]byte(Version))
	_, _ = digest.Write([]byte{'\n'})
	_, _ = digest.Write([]byte(keyID))
	_, _ = digest.Write([]byte{'\n'})
	_, _ = digest.Write([]byte(timestamp))
	_, _ = digest.Write([]byte{'\n'})
	_, _ = digest.Write([]byte(eventID))
	_, _ = digest.Write([]byte{'\n'})
	_, _ = digest.Write(payload)
	return digest.Sum(nil)
}

func parseTimestamp(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, ErrMissingTimestamp
	}
	seconds, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || seconds < 0 {
		return time.Time{}, ErrInvalidTimestamp
	}
	return time.Unix(seconds, 0).UTC(), nil
}

func parseSignature(raw string) ([]byte, error) {
	if raw == "" {
		return nil, ErrMissingSignature
	}
	version, encoded, found := strings.Cut(raw, "=")
	if !found || encoded == "" {
		return nil, ErrInvalidSignature
	}
	if version != Version {
		return nil, ErrUnsupportedVersion
	}
	decoded, err := hex.DecodeString(encoded)
	if err != nil || len(decoded) != sha256.Size {
		return nil, ErrInvalidSignature
	}
	return decoded, nil
}
