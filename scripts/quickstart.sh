#!/bin/bash

# Quick Start Guide
# Sets up and runs the test environment

set -e

echo "=== Keycloak OAuth2 Test Suite - Quick Start ==="
echo ""

# Check Docker
if ! command -v docker &> /dev/null; then
    echo "Error: Docker is not installed"
    exit 1
fi

# Check Docker Compose
if ! command -v docker-compose &> /dev/null; then
    echo "Error: Docker Compose is not installed"
    exit 1
fi

# Check Go
if ! command -v go &> /dev/null; then
    echo "Error: Go is not installed"
    exit 1
fi

echo "✓ Docker"
echo "✓ Docker Compose"
echo "✓ Go"
echo ""

# Create bin directory
mkdir -p bin

# Start Keycloak
echo "Step 1: Starting Keycloak..."
docker-compose up -d
echo "✓ Keycloak started"
echo "  Admin Console: http://localhost:8080/admin"
echo "  Username: admin"
echo "  Password: admin"
echo ""

# Build client
echo "Step 2: Building Golang client..."
cd client
go mod tidy
go build -o ../bin/client
cd ..
echo "✓ Client built: ./bin/client"
echo ""

# Build server
echo "Step 3: Building Golang server..."
cd server
go mod tidy
go build -o ../bin/server
cd ..
echo "✓ Server built: ./bin/server"
echo ""

# Wait for Keycloak to be ready
echo "Step 4: Waiting for Keycloak to be ready..."
sleep 3
for i in {1..30}; do
    if curl -s http://localhost:8080/health > /dev/null 2>&1; then
        echo "✓ Keycloak is ready"
        break
    fi
    if [ $i -eq 30 ]; then
        echo "✗ Timeout waiting for Keycloak"
        exit 1
    fi
    sleep 1
done
echo ""

# Manual setup notice
echo "=== Next Steps ==="
echo "1. Open Keycloak Admin Console:"
echo "   http://localhost:8080/admin"
echo ""
echo "2. Create a new Realm:"
echo "   - Name: test-realm"
echo ""
echo "3. Create a new Client:"
echo "   - Client ID: client-app"
echo "   - Access Type: Public"
echo "   - Standard Flow: Enabled"
echo "   - PKCE: Required"
echo "   - Redirect URI: http://localhost:3000/callback"
echo ""
echo "4. Configure Identity Provider (EntraID):"
echo "   - Add as External IDP"
echo "   - Configure first broker login"
echo ""
echo "5. Run the client:"
echo "   ./bin/client auth"
echo ""
echo "6. Run the server (in another terminal):"
echo "   ./bin/server --keycloak-url=http://localhost:8080 --realm=test-realm"
echo ""
echo "7. Test API call:"
echo "   ./bin/client call-api --endpoint=test"
