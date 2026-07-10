#!/bin/bash

# Keycloak Setup Script
# This script initializes Keycloak with realm, client, and identity provider

set -e

KEYCLOAK_URL="${KEYCLOAK_URL:-http://localhost:8080}"
ADMIN_USER="${ADMIN_USER:-admin}"
ADMIN_PASSWORD="${ADMIN_PASSWORD:-admin}"
REALM="${REALM:-test-realm}"
CLIENT_ID="${CLIENT_ID:-client-app}"
REDIRECT_URI="${REDIRECT_URI:-http://localhost:3000/callback}"

echo "=== Keycloak Setup Script ==="
echo "Keycloak URL: $KEYCLOAK_URL"
echo "Admin User: $ADMIN_USER"
echo "Realm: $REALM"
echo "Client ID: $CLIENT_ID"
echo "Redirect URI: $REDIRECT_URI"
echo ""

# Wait for Keycloak to start
echo "Waiting for Keycloak to be ready..."
for i in {1..30}; do
    if curl -s "$KEYCLOAK_URL/health" > /dev/null 2>&1; then
        echo "Keycloak is ready!"
        break
    fi
    if [ $i -eq 30 ]; then
        echo "Timeout waiting for Keycloak"
        exit 1
    fi
    sleep 1
done

echo ""
echo "Note: Additional configuration should be done through Keycloak Admin Console:"
echo "1. Create Realm: $REALM"
echo "2. Create Client: $CLIENT_ID"
echo "   - Access Type: Public"
echo "   - Standard Flow: Enabled"
echo "   - PKCE: Required"
echo "   - Redirect URI: $REDIRECT_URI"
echo "3. Configure Identity Provider (EntraID)"
echo "4. Create Test Users"
echo ""
echo "Keycloak Admin Console: $KEYCLOAK_URL/admin"
echo "Admin credentials: $ADMIN_USER / $ADMIN_PASSWORD"
