package main

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestJWTValidatorValidateToken(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate test key: %v", err)
	}

	const keyID = "test-key"
	const realm = "test-realm"
	const audience = "server-app"

	server := newJWKSTestServer(t, keyID, &privateKey.PublicKey)
	validator := &JWTValidator{
		KeycloakURL: server.URL,
		Realm:       realm,
		Audience:    audience,
	}
	issuer := server.URL + "/realms/" + realm

	tests := []struct {
		name      string
		tokenFunc func() string
		wantErr   bool
	}{
		{
			name: "valid signed token",
			tokenFunc: func() string {
				return signedTestToken(t, privateKey, keyID, issuer, audience)
			},
		},
		{
			name: "tampered payload",
			tokenFunc: func() string {
				parts := strings.Split(signedTestToken(t, privateKey, keyID, issuer, audience), ".")
				payload, err := base64.RawURLEncoding.DecodeString(parts[1])
				if err != nil {
					t.Fatalf("failed to decode test payload: %v", err)
				}
				payload = []byte(strings.Replace(string(payload), "test-user", "attacker", 1))
				parts[1] = base64.RawURLEncoding.EncodeToString(payload)
				return strings.Join(parts, ".")
			},
			wantErr: true,
		},
		{
			name: "none algorithm",
			tokenFunc: func() string {
				claims := testClaims(issuer, audience)
				token := jwt.NewWithClaims(jwt.SigningMethodNone, claims)
				token.Header["kid"] = keyID
				value, err := token.SignedString(jwt.UnsafeAllowNoneSignatureType)
				if err != nil {
					t.Fatalf("failed to sign none token: %v", err)
				}
				return value
			},
			wantErr: true,
		},
		{
			name: "unknown key ID",
			tokenFunc: func() string {
				return signedTestToken(t, privateKey, "unknown-key", issuer, audience)
			},
			wantErr: true,
		},
		{
			name: "issuer mismatch",
			tokenFunc: func() string {
				return signedTestToken(t, privateKey, keyID, "https://wrong-issuer.example", audience)
			},
			wantErr: true,
		},
		{
			name: "audience mismatch",
			tokenFunc: func() string {
				return signedTestToken(t, privateKey, keyID, issuer, "wrong-audience")
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := validator.ValidateToken(tt.tokenFunc())
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateToken() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func newJWKSTestServer(t *testing.T, keyID string, publicKey *rsa.PublicKey) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/realms/test-realm/protocol/openid-connect/certs" {
			http.NotFound(w, r)
			return
		}

		response := JWKSResponse{Keys: []JWKSKey{{
			Kty: "RSA",
			Use: "sig",
			Alg: jwt.SigningMethodRS256.Alg(),
			Kid: keyID,
			N:   base64.RawURLEncoding.EncodeToString(publicKey.N.Bytes()),
			E:   base64.RawURLEncoding.EncodeToString([]byte{1, 0, 1}),
		}}}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Errorf("failed to encode JWKS: %v", err)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func signedTestToken(t *testing.T, privateKey *rsa.PrivateKey, keyID, issuer, audience string) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, testClaims(issuer, audience))
	token.Header["kid"] = keyID
	value, err := token.SignedString(privateKey)
	if err != nil {
		t.Fatalf("failed to sign test token: %v", err)
	}
	return value
}

func testClaims(issuer, audience string) jwt.MapClaims {
	return jwt.MapClaims{
		"sub":       "test-user",
		"iss":       issuer,
		"aud":       audience,
		"exp":       time.Now().Add(5 * time.Minute).Unix(),
		"token_use": "access",
	}
}
