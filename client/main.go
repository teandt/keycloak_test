package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/oauth2"
)

type TokenCache struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresAt    int64  `json:"expires_at"`
	TokenType    string `json:"token_type"`
}

var (
	keycloakURL    string
	serverName     string
	realm          string
	clientID       string
	redirectURI    string
	callbackPort   string
	debug          bool
	tokenCachePath string
	oauth2Config   *oauth2.Config
	state          string
	codeVerifier   string
)

func init() {
	serverName = mustReadEnv("SERVER_NAME")
	keycloakURL = fmt.Sprintf("http://%s:8080", serverName)
	realm = "master"
	clientID = "client-app"
	redirectURI = fmt.Sprintf("http://%s:3000/callback", serverName)
	callbackPort = "3000"
	debug = false

	// Token cache path
	homeDir, _ := os.UserHomeDir()
	tokenCachePath = filepath.Join(homeDir, ".keycloak_test_token")

	// Initialize OAuth2 config
	oauth2Config = &oauth2.Config{
		ClientID:    clientID,
		RedirectURL: redirectURI,
		Endpoint: oauth2.Endpoint{
			AuthURL:  fmt.Sprintf("%s/realms/%s/protocol/openid-connect/auth", keycloakURL, realm),
			TokenURL: fmt.Sprintf("%s/realms/%s/protocol/openid-connect/token", keycloakURL, realm),
		},
		Scopes: []string{"openid", "profile", "email"},
	}
}

var rootCmd = &cobra.Command{
	Use:   "client",
	Short: "Keycloak OAuth2 test client",
	Long:  "A CLI client for testing OAuth2 Authorization Code Flow with PKCE against Keycloak",
}

var authCmd = &cobra.Command{
	Use:   "auth",
	Short: "Start authentication flow",
	Long:  "Initiates OAuth2 authorization code flow with PKCE",
	RunE:  cmdAuth,
}

var infoCmd = &cobra.Command{
	Use:   "info",
	Short: "Display cached token information",
	Long:  "Shows the currently cached access token and metadata",
	RunE:  cmdInfo,
}

var callAPICmd = &cobra.Command{
	Use:   "call-api",
	Short: "Call a protected API endpoint",
	Long:  "Makes an authenticated HTTP request to a server endpoint",
	RunE:  cmdCallAPI,
}

var refreshCmd = &cobra.Command{
	Use:   "refresh",
	Short: "Refresh access token",
	Long:  "Uses refresh token to obtain a new access token",
	RunE:  cmdRefresh,
}

var logoutCmd = &cobra.Command{
	Use:   "logout",
	Short: "Logout and clear cached token",
	Long:  "Clears the cached token from the system",
	RunE:  cmdLogout,
}

func main() {
	rootCmd.PersistentFlags().BoolVar(&debug, "debug", false, "Enable debug logging")
	rootCmd.PersistentFlags().StringVar(&keycloakURL, "keycloak-url", keycloakURL, "Keycloak server URL")
	rootCmd.PersistentFlags().StringVar(&realm, "realm", realm, "Keycloak realm name")
	rootCmd.PersistentFlags().StringVar(&clientID, "client-id", clientID, "OAuth2 client ID")
	rootCmd.PersistentFlags().StringVar(&redirectURI, "redirect-uri", redirectURI, "OAuth2 redirect URI")
	rootCmd.PersistentFlags().StringVar(&callbackPort, "callback-port", callbackPort, "Port for callback server")

	defaultServerURL := fmt.Sprintf("http://%s:8081", serverName)

	callAPICmd.Flags().StringP("endpoint", "e", "test", "API endpoint to call")
	callAPICmd.Flags().StringP("server-url", "s", defaultServerURL, "Server application URL")

	rootCmd.AddCommand(authCmd, infoCmd, callAPICmd, refreshCmd, logoutCmd)

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func cmdAuth(cmd *cobra.Command, args []string) error {
	if debug {
		log.Println("[DEBUG] Starting authentication flow")
	}

	// Generate PKCE parameters
	codeVerifier = generateCodeVerifier()
	codeChallenge := generateCodeChallenge(codeVerifier)
	state = generateState()

	if debug {
		log.Printf("[DEBUG] Code Verifier: %s\n", codeVerifier)
		log.Printf("[DEBUG] Code Challenge: %s\n", codeChallenge)
		log.Printf("[DEBUG] State: %s\n", state)
	}

	// Build authorization URL
	authURL := fmt.Sprintf(
		"%s/realms/%s/protocol/openid-connect/auth?client_id=%s&redirect_uri=%s&response_type=code&scope=openid+profile+email&state=%s&code_challenge=%s&code_challenge_method=S256",
		keycloakURL, realm, clientID, redirectURI, state, codeChallenge,
	)

	if debug {
		log.Printf("[DEBUG] Auth URL: %s\n", authURL)
	}

	// Start local callback server
	callbackChan := make(chan string, 1)
	errChan := make(chan error, 1)

	go runCallbackServer(callbackPort, callbackChan, errChan)
	time.Sleep(500 * time.Millisecond)

	// Open browser
	if err := openBrowser(authURL); err != nil {
		log.Printf("Warning: Could not open browser: %v\n", err)
		fmt.Printf("Please visit this URL to authorize:\n%s\n", authURL)
	} else {
		fmt.Println("Opening browser for authorization...")
	}

	// Wait for callback
	select {
	case code := <-callbackChan:
		if debug {
			log.Printf("[DEBUG] Received authorization code: %s\n", code)
		}
		if err := exchangeCodeForToken(code); err != nil {
			return fmt.Errorf("failed to exchange code for token: %w", err)
		}
		fmt.Println("Successfully authenticated!")
		return nil
	case err := <-errChan:
		return err
	case <-time.After(5 * time.Minute):
		return fmt.Errorf("authorization timeout")
	}
}

func cmdInfo(cmd *cobra.Command, args []string) error {
	token, err := loadTokenCache()
	if err != nil {
		return fmt.Errorf("no cached token found: %w", err)
	}

	fmt.Println("=== Cached Token Information ===")
	fmt.Printf("Access Token: %s...\n", token.AccessToken[:20])
	fmt.Printf("Token Type: %s\n", token.TokenType)
	fmt.Printf("Expires At: %s\n", time.Unix(token.ExpiresAt, 0))

	// Try to decode JWT
	parts := strings.Split(token.AccessToken, ".")
	if len(parts) == 3 {
		payload := parts[1]
		// Add padding if needed
		padding := len(payload) % 4
		if padding > 0 {
			payload += strings.Repeat("=", 4-padding)
		}
		decoded, err := base64.URLEncoding.DecodeString(payload)
		if err == nil {
			var claims map[string]interface{}
			if err := json.Unmarshal(decoded, &claims); err == nil {
				fmt.Println("\n=== Token Claims ===")
				for key, value := range claims {
					fmt.Printf("%s: %v\n", key, value)
				}
			}
		}
	}

	return nil
}

func cmdCallAPI(cmd *cobra.Command, args []string) error {
	endpoint, _ := cmd.Flags().GetString("endpoint")
	serverURL, _ := cmd.Flags().GetString("server-url")

	token, err := loadTokenCache()
	if err != nil {
		return fmt.Errorf("no cached token found: %w", err)
	}

	// Check if token is expired
	if time.Now().Unix() > token.ExpiresAt {
		fmt.Println("Token expired, attempting refresh...")
		if err := cmdRefresh(cmd, args); err != nil {
			return err
		}
		// Reload token after refresh
		token, err = loadTokenCache()
		if err != nil {
			return err
		}
	}

	url := fmt.Sprintf("%s/%s", serverURL, endpoint)
	if debug {
		log.Printf("[DEBUG] Calling API: %s\n", url)
	}

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token.AccessToken))

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	fmt.Printf("Status: %d\n", resp.StatusCode)
	fmt.Println("Response:")

	var jsonResp interface{}
	if err := json.Unmarshal(body, &jsonResp); err == nil {
		jsonBytes, _ := json.MarshalIndent(jsonResp, "", "  ")
		fmt.Println(string(jsonBytes))
	} else {
		fmt.Println(string(body))
	}

	return nil
}

func cmdRefresh(cmd *cobra.Command, args []string) error {
	token, err := loadTokenCache()
	if err != nil {
		return fmt.Errorf("no cached token found: %w", err)
	}

	if token.RefreshToken == "" {
		return fmt.Errorf("no refresh token available")
	}

	if debug {
		log.Println("[DEBUG] Attempting token refresh")
	}

	client := &http.Client{Timeout: 10 * time.Second}
	tokenURL := fmt.Sprintf("%s/realms/%s/protocol/openid-connect/token", keycloakURL, realm)

	data := strings.NewReader(fmt.Sprintf(
		"grant_type=refresh_token&refresh_token=%s&client_id=%s",
		token.RefreshToken, clientID,
	))

	req, err := http.NewRequest("POST", tokenURL, data)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("refresh request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("token refresh failed with status %d", resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return err
	}

	newToken := TokenCache{
		AccessToken:  result["access_token"].(string),
		RefreshToken: result["refresh_token"].(string),
		TokenType:    "Bearer",
		ExpiresAt:    int64(time.Now().Unix() + int64(result["expires_in"].(float64))),
	}

	if err := saveTokenCache(&newToken); err != nil {
		return err
	}

	fmt.Println("Token refreshed successfully!")
	return nil
}

func cmdLogout(cmd *cobra.Command, args []string) error {
	if err := os.Remove(tokenCachePath); err != nil && !os.IsNotExist(err) {
		return err
	}
	fmt.Println("Token cleared")
	return nil
}

func runCallbackServer(port string, callbackChan chan string, errChan chan error) {
	http.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		returnedState := r.URL.Query().Get("state")

		if code == "" {
			http.Error(w, "No authorization code", http.StatusBadRequest)
			errChan <- fmt.Errorf("no authorization code received")
			return
		}

		if returnedState != state {
			http.Error(w, "State mismatch", http.StatusBadRequest)
			errChan <- fmt.Errorf("state mismatch")
			return
		}

		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `
<!DOCTYPE html>
<html>
<head><title>Authorization Successful</title></head>
<body>
<h1>Authorization Successful!</h1>
<p>You can close this window and return to the CLI.</p>
</body>
</html>
`)
		callbackChan <- code
	})

	listener, err := net.Listen("tcp", fmt.Sprintf(":%s", port))
	if err != nil {
		errChan <- err
		return
	}

	if debug {
		log.Printf("[DEBUG] Callback server listening on port %s\n", port)
	}

	http.Serve(listener, nil)
}

func exchangeCodeForToken(code string) error {
	client := &http.Client{Timeout: 10 * time.Second}
	tokenURL := fmt.Sprintf("%s/realms/%s/protocol/openid-connect/token", keycloakURL, realm)

	data := strings.NewReader(fmt.Sprintf(
		"grant_type=authorization_code&code=%s&client_id=%s&redirect_uri=%s&code_verifier=%s",
		code, clientID, redirectURI, codeVerifier,
	))

	req, err := http.NewRequest("POST", tokenURL, data)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("token exchange failed: %s", string(body))
	}

	body, _ := io.ReadAll(resp.Body)
	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return err
	}

	token := TokenCache{
		AccessToken:  result["access_token"].(string),
		RefreshToken: result["refresh_token"].(string),
		TokenType:    "Bearer",
		ExpiresAt:    int64(time.Now().Unix() + int64(result["expires_in"].(float64))),
	}

	return saveTokenCache(&token)
}

func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("start", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}

func generateCodeVerifier() string {
	// RFC 7636: code_verifier = 43*128 unreserved characters
	length := 128
	charset := "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~"
	result := make([]byte, length)
	for i := range result {
		randomIndex := make([]byte, 1)
		rand.Read(randomIndex)
		result[i] = charset[int(randomIndex[0])%len(charset)]
	}
	return string(result)
}

func generateCodeChallenge(verifier string) string {
	// RFC 7636: S256 method
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

func generateState() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.URLEncoding.EncodeToString(b)
}

func saveTokenCache(token *TokenCache) error {
	data, err := json.MarshalIndent(token, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(tokenCachePath, data, 0600)
}

func loadTokenCache() (*TokenCache, error) {
	data, err := os.ReadFile(tokenCachePath)
	if err != nil {
		return nil, err
	}
	var token TokenCache
	if err := json.Unmarshal(data, &token); err != nil {
		return nil, err
	}
	return &token, nil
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
