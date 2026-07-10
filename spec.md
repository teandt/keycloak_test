# Keycloak認証テストツール 仕様書

## 1. 概要

EntraIDとKeycloakを組み合わせた認証・認可フローを検証するためのテストツールセット。
Win32アプリ相当のGolangクライアント、Golangサーバアプリ、docker-composeで構築したKeycloak環境で動作確認を行う。

## 2. アーキテクチャ

```
┌──────────────────────────────────────────────────────┐
│                  EntraID (IDaaS)                      │
│              ユーザ管理・本人認証・MFA                │
└──────────────┬───────────────────────────────────────┘
               │ OIDC/SAML
               ↓
┌──────────────────────────────────────────────────────┐
│              Keycloak (docker-compose)                │
│         認証ブローカー・OIDC化・トークン発行         │
│                 - SSO セッション管理                  │
│                 - Identity Brokering                 │
└──────────────┬───────────────────────────────────────┘
               │ OIDC (Authorization Code + PKCE)
     ┌─────────┴──────────┐
     ↓                    ↓
┌──────────────┐    ┌──────────────┐
│  Golang      │    │   Golang     │
│  クライアント │    │  サーバアプリ│
│  (Public)    │    │(Resource Srv)│
└──────┬───────┘    └──────┬───────┘
       │ Bearer Token       │
       └─────────────────────┘
       
クライアント: Authorization Code + PKCE でトークン取得
サーバ: JWT署名検証 + アプリ内認可判定
```

## 3. 各コンポーネントの役割

### 3.1 Keycloak (docker-compose)

**機能:**
- EntraIDとの統合 (Identity Provider Brokering)
- OIDC Provider として振る舞う
- Public Client (Win32アプリ相当) 向けに Authorization Code Flow + PKCE をサポート
- Access Token / Refresh Token / ID Token 発行
- SSO セッション管理
- トークン検証用の JWKS エンドポイント提供

**構成:**
- Docker Compose で単一コンテナ起動
- ローカル DB (H2 またはPostgres)
- HTTPS (自己署名証明書 or localhost)
- ポート: 8080 (HTTP) / 8443 (HTTPS)

**設定項目:**
- Realm: `test-realm` (または `app`)
- Client:
  - `client-app` (Public Client, PKCE必須)
    - Access Type: Public
    - Standard Flow Enabled: true
    - PKCE: Required
    - Redirect URI: `http://localhost:3000/callback` (クライアント)
    - Direct Access Grants: Disabled
  - `server-app` (Confidential Client, optional)
    - Access Type: Confidential
    - 用途: Token Introspection (将来拡張)

### 3.2 Golang クライアント

**機能:**
- Win32アプリケーション相当の認証クライアント
- Public Client として Keycloak と連携
- Authorization Code Flow + PKCE で Access Token 取得
- ローカルサーバ上でコールバック受信 (loopback redirect)
- Access Token をサーバアプリへ送信
- 複数の API 呼び出しテスト

**実装項目:**
- OAuth2 / OIDC ライブラリ (例: `golang.org/x/oauth2`)
- PKCE 生成・検証
- State パラメータ管理
- Token キャッシュ (Refresh Token での更新)
- ローカルサーバでコールバック待機
- システムブラウザ起動 (`os/exec`, `open` コマンド等)

**使用例:**
```bash
./client auth                      # ログイン開始、ブラウザ起動
./client call-api --endpoint=test  # API呼び出し (GET /test)
./client call-api --endpoint=users # API呼び出し (GET /users)
./client refresh                   # トークン更新
./client info                      # 保持中トークン情報表示
```

### 3.3 Golang サーバアプリ

**機能:**
- OAuth2 Resource Server として機能
- Keycloak 発行の Access Token を受信・検証
- JWT 署名検証 (JWKS から公開鍵取得)
- Access Token のクレーム確認 (sub, iss, aud, exp等)
- アプリ内の認可判定 (簡易DB)
- テスト用の複数エンドポイント提供

**実装項目:**
- HTTP サーバ (`net/http`, Gin等)
- JWT 検証ライブラリ (例: `github.com/golang-jwt/jwt`)
- JWKS キャッシュ・取得機構
- Bearer Token 抽出・検証
- テスト用エンドポイント

**提供エンドポイント:**

| エンドポイント | メソッド | 認証 | 説明 |
|---|---|---|---|
| `/` | GET | 不要 | ヘルスチェック |
| `/test` | GET | 必須 | トークン検証テスト用 (常に許可) |
| `/users` | GET | 必須 | ユーザ情報取得 (テスト用) |
| `/admin` | GET | 必須 | 管理者のみ許可 (権限テスト用) |
| `/protected` | GET | 必須 | 保護されたリソース |
| `/.well-known/jwks.json` | GET | 不要 | テスト用 JWKS (オプション) |

**実装例 (/test):**
```
GET /test
Authorization: Bearer <access_token>

レスポンス 200:
{
  "message": "Token verification successful",
  "user_id": "user123",
  "email": "user@example.com",
  "token_exp": "2024-01-01T12:00:00Z",
  "token_iss": "https://keycloak.example.com/realms/test-realm"
}

レスポンス 401: トークン検証失敗
レスポンス 403: 権限不足
```

**トークン検証プロセス:**
1. Authorization ヘッダから Bearer Token 抽出
2. Token なし → 401 Unauthorized
3. JWKS エンドポイント (`/.well-known/openid-connect/certs`) から公開鍵取得 (キャッシュ利用)
4. JWT 署名検証
5. 検証項目:
   - 署名 (Keycloak公開鍵)
   - exp (有効期限)
   - nbf / iat (発行時刻)
   - iss (Issuer, Keycloak Realm URL)
   - aud (Audience, `server-app`)
   - token_use = "access"
6. クレームから `sub` (ユーザID) 抽出
7. アプリ内 DB で ユーザ有効性確認
8. 要求された機能の権限確認 (簡易ロール)
9. 許可 → 200 + レスポンス、拒否 → 403 Forbidden

## 4. テストシナリオ

### シナリオ 1: 基本的な認証フロー

**目的:** Authorization Code + PKCE フロー全体の動作確認

**手順:**
1. クライアント起動: `./client auth`
2. ブラウザが Keycloak ログイン画面を開く
3. EntraID ユーザでログイン
4. クライアントが Access Token を取得
5. クライアントでトークン情報を表示: `./client info`
6. トークンに `sub`, `email`, `preferred_username` が含まれていることを確認

**期待結果:**
- Keycloak が Authorization Code を発行
- クライアントが Code → Token に交換
- Access Token は JWT形式で有効期限を持つ

---

### シナリオ 2: サーバでの JWT 検証

**目的:** サーバ側での Token 検証とユーザ識別

**手順:**
1. シナリオ 1 でトークンを取得した状態
2. クライアント: `./client call-api --endpoint=test`
3. サーバ側: Bearer Token 受信 → JWT 検証 → ユーザ情報抽出
4. サーバレスポンスをクライアントで確認

**期待結果:**
- サーバが `sub` を正しく抽出
- レスポンスに `user_id` と `email` が含まれる
- トークン有効期限が表示される

---

### シナリオ 3: トークン有効期限チェック

**目的:** Access Token の有効期限管理

**手順:**
1. トークン取得後、クライアント: `./client info` で exp (有効期限) を確認
2. Keycloak で Access Token Lifespan を短く設定 (テスト用: 60秒等)
3. 新規ログイン後、期限内に API 呼び出し
4. 期限切れまで待機後、API 呼び出し

**期待結果:**
- 有効期限内: 200 OK
- 有効期限後: 401 Unauthorized (署名検証またはexp検証で失敗)

---

### シナリオ 4: PKCE 検証

**目的:** PKCE メカニズムの動作確認

**手順:**
1. クライアント実装で `code_challenge` と `code_verifier` が正しく生成されているか確認
2. Keycloak で PKCE を必須に設定
3. PKCE なしでリクエストを送信 (テスト用スクリプト) → 失敗を確認
4. PKCE ありでリクエスト → 成功を確認

**期待結果:**
- PKCE なし: Keycloak から拒否 (400等)
- PKCE あり: 正常に Authorization Code 発行

---

### シナリオ 5: Refresh Token による再認証

**目的:** Access Token の更新フロー

**手順:**
1. トークン取得後、クライアント: `./client refresh`
2. Refresh Token を使用して新しい Access Token を取得
3. 新しい Token で API 呼び出し

**期待結果:**
- 新しい Access Token が取得できる
- JWT の `iat` (発行時刻) が新しくなっている
- `sub` 等のクレームは変わらない

---

### シナリオ 6: 認可判定 (簡易ロール)

**目的:** サーバ側でのロール/権限チェック

**手順:**
1. Keycloak でユーザに `admin` ロールを付与
2. クライアント: `./client call-api --endpoint=admin`
3. Keycloak でロール削除、再度テスト

**期待結果:**
- ロール あり: 200 OK
- ロール なし: 403 Forbidden

---

### シナリオ 7: Issuer / Audience 検証

**目的:** Token の正当性検証

**手順:**
1. サーバが Keycloak の Issuer URL を確認
2. aud (audience) が `server-app` であることを確認
3. aud が異なる値の場合、サーバでリクエスト拒否を確認

**期待結果:**
- iss 不一致: 401 Unauthorized
- aud 不一致: 401 Unauthorized

---

### シナリオ 8: クライアント側の独自キャッシュ

**目的:** クライアントでのトークンキャッシュ管理

**手順:**
1. 初回ログイン: `./client auth`
2. クライアント再起動
3. キャッシュからトークン読み込み → Refresh Token で更新
4. 有効期限切れ前に再度キャッシュ再利用

**期待結果:**
- キャッシュが正しく保存・読み込み
- Refresh Token で更新可能
- 不必要な再ログインが回避される

---

## 5. テスト環境構築手順

### 5.1 Keycloak (docker-compose)

**ファイル: `docker-compose.yml`**

```yaml
version: '3.9'

services:
  keycloak:
    image: quay.io/keycloak/keycloak:latest
    environment:
      KEYCLOAK_ADMIN: admin
      KEYCLOAK_ADMIN_PASSWORD: admin
      KC_HOSTNAME: localhost
      KC_HTTP_ENABLED: "true"
      KC_PROXY: "edge"
    ports:
      - "8080:8080"
    command:
      - start-dev
    volumes:
      - keycloak_data:/opt/keycloak/data

  # オプション: PostgreSQL for production-like setup
  # postgres:
  #   image: postgres:15
  #   environment:
  #     POSTGRES_DB: keycloak
  #     POSTGRES_USER: keycloak
  #     POSTGRES_PASSWORD: keycloak_password
  #   volumes:
  #     - postgres_data:/var/lib/postgresql/data

volumes:
  keycloak_data:
  # postgres_data:
```

**起動:**
```bash
docker-compose up -d
# http://localhost:8080 でアクセス可能
# Admin Console: Admin ユーザ (admin/admin)
```

### 5.2 Keycloak 初期設定

**手動または自動スクリプトで以下を実施:**

1. **Realm 作成**: `test-realm`
2. **Client 作成**: `client-app`
   - Access Type: Public
   - Standard Flow Enabled: On
   - PKCE Requirement: ON
   - Valid Redirect URIs: `http://localhost:3000/callback`
   - Web Origins: `http://localhost:3000`
3. **Client 作成**: `server-app` (Token Introspection 用、将来)
4. **Identity Provider**: EntraID 設定
5. **Test User**: (または EntraID ユーザ)

### 5.3 Golang クライアント・サーバ構築

**ディレクトリ構成:**
```
keycloak_test/
├── docker-compose.yml
├── client/
│   ├── main.go
│   ├── auth.go
│   ├── client.go
│   ├── go.mod
│   └── go.sum
├── server/
│   ├── main.go
│   ├── handler.go
│   ├── jwt_validator.go
│   ├── go.mod
│   └── go.sum
├── scripts/
│   ├── setup_keycloak.sh (初期設定自動化)
│   └── test_flow.sh (E2E テスト)
└── spec.md (本仕様書)
```

**ビルド:**
```bash
cd client && go build -o ../bin/client
cd ../server && go build -o ../bin/server
```

## 6. 実装の詳細要件

### 6.1 Golang クライアント

**必須機能:**
- OAuth2 ライブラリ (`golang.org/x/oauth2`)
- PKCE 実装 (RFC 7636)
- State パラメータ
- Token ローカルキャッシュ (ファイル: `~/.keycloak_test_token`)
- ローカル HTTP サーバ (`:3000`)
- システムブラウザ起動

**コマンド体系:**
```bash
client auth                    # ログイン
client info                    # トークン情報表示
client call-api <endpoint>     # API 呼び出し
client refresh                 # Token 更新
client logout                  # ログアウト
```

### 6.2 Golang サーバ

**必須機能:**
- JWT 署名検証 (`github.com/golang-jwt/jwt` 等)
- JWKS キャッシュ (TTL: 1時間)
- Bearer Token 抽出
- クレーム検証 (iss, aud, exp, nbf)
- エラーレスポンス (401, 403)
- テスト用ロール確認
- ヘルスチェック

**起動:**
```bash
server --keycloak-url=http://localhost:8080 --realm=test-realm --port=8081
# http://localhost:8081 で待機
```

## 7. テスト実行手順

### 7.1 全体フロー自動テスト

**スクリプト: `scripts/test_flow.sh`**

```bash
#!/bin/bash
set -e

echo "=== Keycloak 起動 ==="
docker-compose up -d

echo "=== クライアント・サーバビルド ==="
cd client && go build -o ../bin/client
cd ../server && go build -o ../bin/server
cd ..

echo "=== サーバ起動 ==="
./bin/server --port=8081 &
SERVER_PID=$!

echo "=== テストシナリオ 1: 基本認証 ==="
./bin/client auth
./bin/client info

echo "=== テストシナリオ 2: API 呼び出し ==="
./bin/client call-api --endpoint=test

echo "=== テストシナリオ 4: Token 更新 ==="
./bin/client refresh

echo "=== クリーンアップ ==="
kill $SERVER_PID
docker-compose down

echo "=== テスト完了 ==="
```

## 8. ログ・デバッグ

**ログレベル:**
```
クライアント: PKCE生成, State, Token取得, API呼び出し詳細
サーバ: JWT検証プロセス, JWKS取得, クレーム確認, 認可判定
```

**デバッグフラグ:**
```bash
client auth --debug               # 詳細ログ
server --debug --port=8081        # JWT検証詳細
```

## 9. 既知の制限・今後の拡張

- ユーザログアウト処理 (Keycloak セッション削除)
- Introspection Endpoint 検証 (機能テスト時点では JWT ローカル検証に集中)
- MFA テスト (EntraID での設定に依存)
- ネットワーク遅延シミュレーション
- 複数ユーザでの同時アクセステスト

## 10. 参考リンク

- [Keycloak Official Docs](https://www.keycloak.org/docs/latest/)
- [OAuth 2.0 Authorization Code Flow with PKCE (RFC 7636)](https://tools.ietf.org/html/rfc7636)
- [OpenID Connect Core 1.0](https://openid.net/specs/openid-connect-core-1_0.html)
- [RFC 8252 - OAuth 2.0 for Native Apps](https://tools.ietf.org/html/rfc8252)
