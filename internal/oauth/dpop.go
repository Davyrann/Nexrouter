package oauth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"strings"
)

// DPoPJWK holds an ES256 P-256 keypair in JWK format for RFC 9449 DPoP proofs.
type DPoPJWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
	D   string `json:"d,omitempty"`
}

// GenerateDPoPKey creates a new P-256 ECDSA keypair exported as a JWK.
func GenerateDPoPKey() (DPoPJWK, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return DPoPJWK{}, err
	}
	var xb, yb, db [32]byte
	priv.X.FillBytes(xb[:])
	priv.Y.FillBytes(yb[:])
	priv.D.FillBytes(db[:])
	return DPoPJWK{
		Kty: "EC",
		Crv: "P-256",
		X:   base64.RawURLEncoding.EncodeToString(xb[:]),
		Y:   base64.RawURLEncoding.EncodeToString(yb[:]),
		D:   base64.RawURLEncoding.EncodeToString(db[:]),
	}, nil
}

// IsDPoPPrivateJWK parses a JWK struct or map[string]any and validates that it has P-256 private key fields.
func IsDPoPPrivateJWK(v any) (DPoPJWK, bool) {
	switch k := v.(type) {
	case DPoPJWK:
		if k.Kty == "EC" && k.Crv == "P-256" && k.X != "" && k.Y != "" && k.D != "" {
			return k, true
		}
	case *DPoPJWK:
		if k != nil && k.Kty == "EC" && k.Crv == "P-256" && k.X != "" && k.Y != "" && k.D != "" {
			return *k, true
		}
	case map[string]any:
		kty := strVal(k["kty"])
		crv := strVal(k["crv"])
		x := strVal(k["x"])
		y := strVal(k["y"])
		d := strVal(k["d"])
		if kty == "EC" && crv == "P-256" && x != "" && y != "" && d != "" {
			return DPoPJWK{Kty: kty, Crv: crv, X: x, Y: y, D: d}, true
		}
	}
	return DPoPJWK{}, false
}

// ToMap converts the JWK into a JSON-friendly map for ProviderSpecificData persistence.
func (k DPoPJWK) ToMap() map[string]any {
	return map[string]any{
		"kty": k.Kty,
		"crv": k.Crv,
		"x":   k.X,
		"y":   k.Y,
		"d":   k.D,
	}
}

// SHA256Base64URL returns base64url(sha256(text)).
func SHA256Base64URL(text string) string {
	sum := sha256.Sum256([]byte(text))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// RandomJTI returns a 24-byte random base64url token identifier for DPoP proofs.
func RandomJTI() string {
	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

// SignDPoPProof signs an RFC 9449 DPoP JWT proof for a POST to targetURL using ES256 (raw R||S).
func SignDPoPProof(key DPoPJWK, targetURL, jti string, iat int64, nonce string) (string, error) {
	if key.Kty != "EC" || key.Crv != "P-256" || key.X == "" || key.Y == "" || key.D == "" {
		return "", fmt.Errorf("invalid DPoP P-256 private JWK")
	}
	xb, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(key.X, "="))
	if err != nil {
		return "", fmt.Errorf("decode DPoP x: %w", err)
	}
	yb, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(key.Y, "="))
	if err != nil {
		return "", fmt.Errorf("decode DPoP y: %w", err)
	}
	db, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(key.D, "="))
	if err != nil {
		return "", fmt.Errorf("decode DPoP d: %w", err)
	}
	priv := &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{
			Curve: elliptic.P256(),
			X:     new(big.Int).SetBytes(xb),
			Y:     new(big.Int).SetBytes(yb),
		},
		D: new(big.Int).SetBytes(db),
	}

	u, err := url.Parse(targetURL)
	if err != nil {
		return "", fmt.Errorf("parse DPoP target url: %w", err)
	}
	htu := u.Scheme + "://" + u.Host + u.Path

	hdr := map[string]any{
		"typ": "dpop+jwt",
		"alg": "ES256",
		"jwk": map[string]any{
			"kty": key.Kty,
			"crv": key.Crv,
			"x":   key.X,
			"y":   key.Y,
		},
	}
	claims := map[string]any{
		"jti": jti,
		"htm": "POST",
		"htu": htu,
		"iat": iat,
	}
	if strings.TrimSpace(nonce) != "" {
		claims["nonce"] = strings.TrimSpace(nonce)
	}

	hdrBytes, _ := json.Marshal(hdr)
	claimsBytes, _ := json.Marshal(claims)
	signingInput := base64.RawURLEncoding.EncodeToString(hdrBytes) + "." + base64.RawURLEncoding.EncodeToString(claimsBytes)

	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign DPoP proof: %w", err)
	}
	var sig [64]byte
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:64])
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig[:]), nil
}
