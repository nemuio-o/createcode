package webpush

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"math/big"
)

type VAPIDKeys struct {
	priv *ecdsa.PrivateKey
}

func GenerateVAPID() (*VAPIDKeys, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return &VAPIDKeys{priv: priv}, nil
}

func ParseVAPIDPrivate(b64url string) (*VAPIDKeys, error) {
	raw, err := base64.RawURLEncoding.DecodeString(b64url)
	if err != nil {
		return nil, errors.New("webpush: invalid VAPID private key encoding")
	}
	if len(raw) != 32 {
		return nil, errors.New("webpush: VAPID private key must be 32 bytes")
	}
	curve := elliptic.P256()
	n := curve.Params().N
	d := new(big.Int).SetBytes(raw)
	if d.Sign() <= 0 || d.Cmp(n) >= 0 {
		return nil, errors.New("webpush: VAPID private key scalar is out of range")
	}
	x, y := curve.ScalarBaseMult(raw)
	return &VAPIDKeys{priv: &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{Curve: curve, X: x, Y: y},
		D:         d,
	}}, nil
}

func (k *VAPIDKeys) PrivateString() string {
	return base64.RawURLEncoding.EncodeToString(k.rawPrivate())
}

func (k *VAPIDKeys) PublicKey() string {
	return base64.RawURLEncoding.EncodeToString(k.rawPublic())
}

func (k *VAPIDKeys) rawPrivate() []byte {
	out := make([]byte, 32)
	k.priv.D.FillBytes(out)
	return out
}

func (k *VAPIDKeys) rawPublic() []byte {
	return elliptic.Marshal(k.priv.Curve, k.priv.PublicKey.X, k.priv.PublicKey.Y)
}
