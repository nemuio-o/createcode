package webpush

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
)

const (
	// recordSize is the RFC 8188 record size used for a single record.
	recordSize = 4096
	// maxPlaintext leaves room for the padding delimiter and the GCM tag.
	maxPlaintext = 3993
)

// Encrypt produces an RFC 8291 aes128gcm body for one subscription. p256dh and
// auth are the base64url values from the PushSubscription object. rand supplies
// the 32-byte ephemeral scalar followed by the 16-byte salt.
func Encrypt(plaintext []byte, p256dh, auth string, rand io.Reader) ([]byte, error) {
	if len(plaintext) > maxPlaintext {
		return nil, errors.New("webpush: payload is too large")
	}
	uaPublicBytes, err := base64.RawURLEncoding.DecodeString(p256dh)
	if err != nil {
		return nil, errors.New("webpush: invalid p256dh")
	}
	curve := ecdh.P256()
	uaPublic, err := curve.NewPublicKey(uaPublicBytes)
	if err != nil {
		return nil, errors.New("webpush: invalid p256dh point")
	}
	authSecret, err := base64.RawURLEncoding.DecodeString(auth)
	if err != nil || len(authSecret) != 16 {
		return nil, errors.New("webpush: invalid auth secret")
	}

	// A random 32-byte string is a valid P-256 scalar except with negligible
	// probability (zero or not below the group order); draw again in that case.
	var asPrivate *ecdh.PrivateKey
	for attempt := 0; attempt < 4 && asPrivate == nil; attempt++ {
		ephemeralScalar := make([]byte, 32)
		if _, err := io.ReadFull(rand, ephemeralScalar); err != nil {
			return nil, err
		}
		asPrivate, _ = curve.NewPrivateKey(ephemeralScalar)
	}
	if asPrivate == nil {
		return nil, errors.New("webpush: invalid ephemeral key")
	}
	asPublic := asPrivate.PublicKey().Bytes()
	shared, err := asPrivate.ECDH(uaPublic)
	if err != nil {
		return nil, err
	}

	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand, salt); err != nil {
		return nil, err
	}

	info := make([]byte, 0, len("WebPush: info\x00")+len(uaPublicBytes)+len(asPublic))
	info = append(info, []byte("WebPush: info\x00")...)
	info = append(info, uaPublicBytes...)
	info = append(info, asPublic...)
	ikm, err := hkdf.Key(sha256.New, shared, authSecret, string(info), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	record := make([]byte, 0, len(plaintext)+1)
	record = append(record, plaintext...)
	record = append(record, 0x02)
	ciphertext := gcm.Seal(nil, nonce, record, nil)

	header := make([]byte, 0, 16+4+1+len(asPublic))
	header = append(header, salt...)
	var rs [4]byte
	binary.BigEndian.PutUint32(rs[:], recordSize)
	header = append(header, rs[:]...)
	header = append(header, byte(len(asPublic)))
	header = append(header, asPublic...)
	return append(header, ciphertext...), nil
}
