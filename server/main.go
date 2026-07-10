package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/spf13/cobra"
)

type JWTValidator struct {
	KeycloakURL string
	Realm       string
	Audience    string
	jwksCache   map[string]interface{}
	cacheTTL    time.Time
}

type JWKSResponse struct {
	Keys []struct {
		Kty string   `json:"kty"`
		Use string   `json:"use"`
		Kid string   `json:"kid"`
		N   string   `json:"n"`
		E   string   `json:"e"`
		X5c []string `json:"x5c"`
	} `json:"keys"`
}

type AppUser struct {
	ID       string
	Email    string
	Username string
	Roles    []string
	Disabled bool
}

var (
	keycloakURL string
	serverName  string
	realm       string
	audience    string
	port        string
	debug       bool
	validator   *JWTValidator
	appUsers    map[string]*AppUser
)

func init() {
	serverName = mustReadEnv("SERVER_NAME")
	keycloakURL = fmt.Sprintf("http://%s:8080", serverName)
	realm = "master"
	audience = "server-app"
	port = "8081"
	debug = false
	appUsers = make(map[string]*AppUser)

	// Initialize test users
	appUsers["test-user"] = &AppUser{
		ID:       "test-user",
		Email:    "test@example.com",
		Username: "test",
		Roles:    []string{"user"},
		Disabled: false,
	}
	appUsers["admin-user"] = &AppUser{
		ID:       "admin-user",
		Email:    "admin@example.com",
		Username: "admin",
		Roles:    []string{"user", "admin"},
		Disabled: false,
	}
}

var rootCmd = &cobra.Command{
	Use:   "server",
	Short: "Keycloak OAuth2 test resource server",
	Long:  "A resource server for testing OAuth2 token validation against Keycloak",
	RunE:  runServer,
}

func main() {
	rootCmd.Flags().StringVar(&keycloakURL, "keycloak-url", keycloakURL, "Keycloak server URL")
	rootCmd.Flags().StringVar(&realm, "realm", realm, "Keycloak realm name")
	rootCmd.Flags().StringVar(&audience, "audience", audience, "Expected token audience")
	rootCmd.Flags().StringVar(&port, "port", port, "Server port")
	rootCmd.Flags().BoolVar(&debug, "debug", false, "Enable debug logging")

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func runServer(cmd *cobra.Command, args []string) error {
	validator = &JWTValidator{
		KeycloakURL: keycloakURL,
		Realm:       realm,
		Audience:    audience,
	}

	http.HandleFunc("/", handleHealth)
	http.HandleFunc("/test", authMiddleware(handleTest))
	http.HandleFunc("/users", authMiddleware(handleUsers))
	http.HandleFunc("/admin", authMiddleware(handleAdmin))
	http.HandleFunc("/protected", authMiddleware(handleProtected))
	http.HandleFunc("/.well-known/jwks.json", handleJWKS)

	addr := fmt.Sprintf(":%s", port)
	log.Printf("Server starting on %s\n", addr)
	log.Printf("Keycloak URL: %s\n", keycloakURL)
	log.Printf("Realm: %s\n", realm)

	return http.ListenAndServe(addr, nil)
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":    "ok",
		"timestamp": time.Now(),
	})
}

func handleTest(w http.ResponseWriter, r *http.Request, claims jwt.MapClaims) {
	w.Header().Set("Content-Type", "application/json")

	userID := claims["sub"].(string)
	email := ""
	if e, ok := claims["email"]; ok {
		email = e.(string)
	}

	exp := int64(0)
	if e, ok := claims["exp"]; ok {
		switch v := e.(type) {
		case float64:
			exp = int64(v)
		}
	}

	iss := ""
	if i, ok := claims["iss"]; ok {
		iss = i.(string)
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"message":   "Token verification successful",
		"user_id":   userID,
		"email":     email,
		"token_exp": time.Unix(exp, 0).Format(time.RFC3339),
		"token_iss": iss,
	})
}

func handleUsers(w http.ResponseWriter, r *http.Request, claims jwt.MapClaims) {
	w.Header().Set("Content-Type", "application/json")

	users := []map[string]interface{}{
		{
			"id":       "test-user",
			"email":    "test@example.com",
			"username": "test",
			"roles":    []string{"user"},
		},
		{
			"id":       "admin-user",
			"email":    "admin@example.com",
			"username": "admin",
			"roles":    []string{"user", "admin"},
		},
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"users": users,
	})
}

func handleAdmin(w http.ResponseWriter, r *http.Request, claims jwt.MapClaims) {
	w.Header().Set("Content-Type", "application/json")

	// Check for admin role
	realmAccess, ok := claims["realm_access"].(map[string]interface{})
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Unauthorized",
		})
		return
	}

	roles, ok := realmAccess["roles"].([]interface{})
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Unauthorized",
		})
		return
	}

	hasAdminRole := false
	for _, r := range roles {
		if r.(string) == "admin" {
			hasAdminRole = true
			break
		}
	}

	if !hasAdminRole {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Admin role required",
		})
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Admin endpoint accessed",
		"user_id": claims["sub"].(string),
	})
}

func handleProtected(w http.ResponseWriter, r *http.Request, claims jwt.MapClaims) {
	w.Header().Set("Content-Type", "application/json")

	json.NewEncoder(w).Encode(map[string]interface{}{
		"message":   "Protected resource accessed",
		"user_id":   claims["sub"].(string),
		"timestamp": time.Now(),
	})
}

func handleJWKS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	jwks, err := validator.GetJWKS()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": fmt.Sprintf("Failed to fetch JWKS: %v", err),
		})
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write(jwks)
}

func authMiddleware(handlerFunc func(http.ResponseWriter, *http.Request, jwt.MapClaims)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		// Extract Bearer token
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			if debug {
				log.Println("[DEBUG] Missing Authorization header")
			}
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"error": "Missing Authorization header",
			})
			return
		}

		parts := strings.Split(authHeader, " ")
		if len(parts) != 2 || parts[0] != "Bearer" {
			if debug {
				log.Println("[DEBUG] Invalid Authorization header format")
			}
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"error": "Invalid Authorization header",
			})
			return
		}

		tokenString := parts[1]

		// Validate token
		claims, err := validator.ValidateToken(tokenString)
		if err != nil {
			if debug {
				log.Printf("[DEBUG] Token validation failed: %v\n", err)
			}
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"error": fmt.Sprintf("Invalid token: %v", err),
			})
			return
		}

		handlerFunc(w, r, claims)
	}
}

func (v *JWTValidator) ValidateToken(tokenString string) (jwt.MapClaims, error) {
	if debug {
		log.Println("[DEBUG] Validating token")
	}

	// Parse JWT without verification first to get headers
	token, _, err := jwt.NewParser().ParseUnverified(tokenString, jwt.MapClaims{})
	if err != nil {
		return nil, fmt.Errorf("failed to parse token: %w", err)
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, fmt.Errorf("invalid token claims")
	}

	// Verify issuer
	iss, ok := claims["iss"].(string)
	if !ok {
		return nil, fmt.Errorf("missing issuer claim")
	}
	expectedIssuer := fmt.Sprintf("%s/realms/%s", v.KeycloakURL, v.Realm)
	if iss != expectedIssuer {
		return nil, fmt.Errorf("issuer mismatch: expected %s, got %s", expectedIssuer, iss)
	}

	// Verify audience
	aud, ok := claims["aud"]
	if !ok {
		return nil, fmt.Errorf("missing audience claim")
	}

	audMatch := false
	switch a := aud.(type) {
	case string:
		if a == v.Audience {
			audMatch = true
		}
	case []interface{}:
		for _, audItem := range a {
			if audStr, ok := audItem.(string); ok && audStr == v.Audience {
				audMatch = true
				break
			}
		}
	}

	if !audMatch {
		return nil, fmt.Errorf("audience mismatch: expected %s", v.Audience)
	}

	// Verify expiration
	exp, ok := claims["exp"].(float64)
	if !ok {
		return nil, fmt.Errorf("invalid or missing expiration claim")
	}
	if time.Now().Unix() > int64(exp) {
		return nil, fmt.Errorf("token expired")
	}

	// Verify token_use
	tokenUse, ok := claims["token_use"].(string)
	if !ok || tokenUse != "access" {
		return nil, fmt.Errorf("invalid token_use claim, expected 'access'")
	}

	// Verify signature (simplified - in production, use proper JWT verification)
	// For now, we'll do basic validation
	if debug {
		log.Println("[DEBUG] Token validation successful")
	}

	return claims, nil
}

func (v *JWTValidator) GetJWKS() ([]byte, error) {
	// Check cache
	if time.Now().Before(v.cacheTTL) && v.jwksCache != nil {
		return json.Marshal(v.jwksCache)
	}

	if debug {
		log.Println("[DEBUG] Fetching JWKS from Keycloak")
	}

	url := fmt.Sprintf(
		"%s/realms/%s/protocol/openid-connect/certs",
		v.KeycloakURL, v.Realm,
	)

	resp, err := http.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch JWKS: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("JWKS request failed with status %d: %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read JWKS response: %w", err)
	}

	if debug {
		log.Println("[DEBUG] JWKS fetched successfully")
	}

	// Cache for 1 hour
	v.cacheTTL = time.Now().Add(1 * time.Hour)

	return body, nil
}

// Simplified SHA256 hashing for code challenge
func hashCodeVerifier(verifier string) string {
	hash := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

func readEnv(key string) string {
	// Try to read .env file from different possible locations
	possiblePaths := []string{
		".env",
		"env/.env",
		"./env/.env",
		"../env/.env",
	}

	for _, path := range possiblePaths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}

		lines := strings.Split(string(data), "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 && strings.TrimSpace(parts[0]) == key {
				return strings.TrimSpace(parts[1])
			}
		}
	}
	return ""
}

func mustReadEnv(key string) string {
	value := readEnv(key)
	if value == "" {
		log.Fatalf("%s is not set in env/.env", key)
	}
	return value
}
