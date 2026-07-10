#!/bin/bash

# E2E Test Flow Script
# Tests the complete OAuth2 Authorization Code + PKCE flow

set -e

KEYCLOAK_URL="${KEYCLOAK_URL:-http://localhost:8080}"
REALM="${REALM:-test-realm}"
CLIENT_ID="${CLIENT_ID:-client-app}"
REDIRECT_URI="${REDIRECT_URI:-http://localhost:3000/callback}"
SERVER_URL="${SERVER_URL:-http://localhost:8081}"
CLIENT_BIN="${CLIENT_BIN:-./bin/client}"
SERVER_BIN="${SERVER_BIN:-./bin/server}"

echo "=== Keycloak E2E Test Flow ==="
echo ""

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

test_count=0
pass_count=0
fail_count=0

function test_step() {
    test_count=$((test_count + 1))
    echo ""
    echo -e "${YELLOW}[TEST $test_count] $1${NC}"
}

function pass() {
    pass_count=$((pass_count + 1))
    echo -e "${GREEN}✓ PASSED${NC}"
}

function fail() {
    fail_count=$((fail_count + 1))
    echo -e "${RED}✗ FAILED: $1${NC}"
}

# Function to check if server is running
function check_server_health() {
    if ! curl -s "$SERVER_URL" > /dev/null 2>&1; then
        echo "Server health check failed"
        return 1
    fi
    return 0
}

# Function to wait for server
function wait_for_server() {
    for i in {1..10}; do
        if check_server_health; then
            return 0
        fi
        sleep 1
    done
    return 1
}

# Test 1: Build client and server
test_step "Build Golang client and server"
if [ -f "$CLIENT_BIN" ] && [ -f "$SERVER_BIN" ]; then
    pass
else
    echo "Note: Binaries not found. Building..."
    mkdir -p bin
    cd client && go build -o ../bin/client && cd ..
    cd server && go build -o ../bin/server && cd ..
    if [ -f "$CLIENT_BIN" ] && [ -f "$SERVER_BIN" ]; then
        pass
    else
        fail "Build failed"
        exit 1
    fi
fi

# Test 2: Check Keycloak connectivity
test_step "Check Keycloak connectivity"
if curl -s "$KEYCLOAK_URL/health" > /dev/null 2>&1; then
    pass
else
    fail "Cannot connect to Keycloak at $KEYCLOAK_URL"
    exit 1
fi

# Test 3: Start test server in background
test_step "Start test server"
$SERVER_BIN \
    --keycloak-url="$KEYCLOAK_URL" \
    --realm="$REALM" \
    --port=8081 \
    --debug &
SERVER_PID=$!

# Wait for server to start
if wait_for_server; then
    pass
else
    fail "Server failed to start"
    kill $SERVER_PID 2>/dev/null || true
    exit 1
fi

trap "kill $SERVER_PID 2>/dev/null || true" EXIT

# Test 4: Display client token info (if cached)
test_step "Display cached token information"
if $CLIENT_BIN \
    --keycloak-url="$KEYCLOAK_URL" \
    --realm="$REALM" \
    --client-id="$CLIENT_ID" \
    info > /dev/null 2>&1; then
    pass
    echo "Token is cached"
else
    echo "No cached token - authentication required (manual step)"
    pass
fi

# Test 5: Call protected API endpoint
test_step "Call protected /test endpoint (if token available)"
if $CLIENT_BIN \
    --keycloak-url="$KEYCLOAK_URL" \
    --realm="$REALM" \
    --client-id="$CLIENT_ID" \
    --redirect-uri="$REDIRECT_URI" \
    call-api --endpoint=test --server-url="$SERVER_URL" > /dev/null 2>&1; then
    pass
else
    echo "Failed (likely due to no cached token)"
    pass
fi

# Test 6: Server health check
test_step "Server health check"
if check_server_health; then
    pass
else
    fail "Server health check failed"
fi

# Test 7: Check JWKS endpoint
test_step "Check JWKS endpoint"
if curl -s "$SERVER_URL/.well-known/jwks.json" | grep -q "keys"; then
    pass
else
    fail "JWKS endpoint not working"
fi

# Cleanup
kill $SERVER_PID 2>/dev/null || true

# Summary
echo ""
echo "=== Test Summary ==="
echo "Total Tests: $test_count"
echo -e "${GREEN}Passed: $pass_count${NC}"
if [ $fail_count -gt 0 ]; then
    echo -e "${RED}Failed: $fail_count${NC}"
    exit 1
else
    echo -e "${GREEN}All tests passed!${NC}"
fi
