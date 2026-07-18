# Keycloak OAuth2 テストツール

ひとまずSAML連係の勉強用。  
EntraID と Keycloak を組み合わせた OAuth2 Authorization Code Flow + PKCE の認証・認可フローをテストするためのツールセット。  
EntraID連係はまだテスト未実施

## 概要

このプロジェクトは以下を検証するための統合テスト環境を提供します：

- **Keycloak**: 認証ブローカーとして EntraID と連携
- **Golang クライアント**: Public Client として Authorization Code + PKCE フローを実装
- **Golang サーバ**: Resource Server として Access Token を検証
- **Docker Compose**: Keycloak をコンテナで簡単に起動

## アーキテクチャ

```
┌─────────────────┐
│    EntraID      │
│   (IDaaS)       │
└────────┬────────┘
         │ OIDC/SAML
         ↓
┌─────────────────────────────────┐
│ Keycloak (docker-compose)       │
│ - Identity Brokering             │
│ - OIDC Provider                  │
│ - SSO Session Management         │
└────────┬─────────────────────────┘
         │ Authorization Code + PKCE
    ┌────┴────┐
    ↓         ↓
┌────────┐  ┌──────────┐
│ Client │  │  Server  │
│(Golang)│  │ (Golang) │
└────────┘  └──────────┘
```

## ディレクトリ構成

```
keycloak_test/
├── docker-compose.yml           # Keycloak コンテナ定義
├── spec.md                       # 完全な仕様書
├── README.md                     # このファイル
├── client/                       # Golang OAuth2 クライアント
│   ├── main.go
│   ├── go.mod
│   └── go.sum
├── server/                       # Golang リソースサーバ
│   ├── main.go
│   ├── go.mod
│   └── go.sum
├── .env                          # 環境設定
└── scripts/
    ├── quickstart.sh             # クイックスタート
    ├── setup_keycloak.sh         # Keycloak 初期設定
    └── test_flow.sh              # E2E テスト
```

## クイックスタート

### 前提条件

- Docker & Docker Compose
- Go 1.21 以上
- curl

### 0. サーバ名を設定（オプション）

`.env` ファイルで `SERVER_NAME` を設定します。

```bash
# .env
SERVER_NAME=localhost  # または localhost、ホスト名など
```

### 1. Keycloak を起動

```bash
docker-compose up -d
```

Keycloak は `http://{SERVER_NAME}:8080` で起動します。

### 2. Keycloak を設定

`.env` で設定した `SERVER_NAME` に合わせて Admin Console にアクセスします:
- `http://{SERVER_NAME}:8080/admin`
- ユーザ: `admin`
- パスワード: `admin`

**Realm を作成:**
1. 「Master」をクリック → 「+ Create」
2. Name: `test-realm`
3. Create をクリック

**Client を作成:**
1. 左メニュー → Clients
2. 「+ Create」をクリック
3. Client ID: `client-app`
4. 「Next」をクリック
5. Client Authentication: OFF (Public Client)
6. Standard flow enabled: ON
7. Direct access grants disabled: ON
8. Save をクリック
9. PKCE Code Challenge Method: S256 に設定
10. Valid redirect URIs: `http://{SERVER_NAME}:3000/callback` (.env の SERVER_NAME に合わせる)
11. Save

### 3. クライアント・サーバをビルド

```bash
cd client && go build -o ../bin/client
cd ../server && go build -o ../bin/server
cd ..
```

### サーバーの JWT 検証テスト

`server/main_test.go` には、JWT の署名検証と claims 検証のテストが含まれています。テストでは `httptest` の JWKS サーバーを使用するため、Keycloak や Docker Compose を起動せずに実行できます。

`server` ディレクトリで以下を実行してください。`SERVER_NAME` はパッケージ初期化時に参照されるため、テストにも設定します。

```bash
cd server
SERVER_NAME=localhost go test ./...
```

race 検査を有効にする場合:

```bash
SERVER_NAME=localhost go test -race ./...
```

テストでは、正常な署名付きトークンに加えて、payload 改変、`alg=none`、未知の `kid`、issuer/audience 不一致が拒否されることを確認します。

### 4. サーバを起動（ターミナル 1）

```bash
./bin/server --realm=test-realm --port=8081 --debug
```

出力例:
```
Server starting on :8081
Keycloak URL: http://localhost:8080
Realm: test-realm
```

**注:** Keycloak URL は `.env` の `SERVER_NAME` から自動的に構築されます。

### 5. クライアントでログイン（ターミナル 2）

```bash
./bin/client --realm=test-realm --client-id=client-app auth
```

ブラウザが開き、Keycloak ログイン画面が表示されます。
ユーザでログインするか、EntraID を設定している場合はそれでログインします。

**注:** Keycloak URL と Redirect URI は `.env` の `SERVER_NAME` から自動的に構築されます。

### 6. トークン情報を確認

```bash
./bin/client --realm=test-realm info
```

出力例:
```
=== Cached Token Information ===
Access Token: eyJhbGciOiJSUzI1Ni...
Token Type: Bearer
Expires At: 2024-01-01T12:30:45Z

=== Token Claims ===
sub: xxxxxxxx
email: user@example.com
preferred_username: user
iat: 1704120600
exp: 1704124200
...
```

### 7. 保護されたエンドポイントを呼び出し

```bash
./bin/client --realm=test-realm call-api --endpoint=test
```

出力例:
```
Status: 200
Response:
{
  "message": "Token verification successful",
  "user_id": "xxxxxxxx",
  "email": "user@example.com",
  "token_exp": "2024-01-01T12:30:45Z",
  "token_iss": "http://localhost:8080/realms/test-realm"
}
```

**注:** サーバ URL も `.env` の `SERVER_NAME` から自動的に構築されます。

## クライアント コマンド

### 共通フラグ

以下のフラグは全てのコマンドで使用可能です。デフォルト値は `.env` の `SERVER_NAME` から自動的に構築されます：

- `--keycloak-url`: Keycloak URL (デフォルト: `http://{SERVER_NAME}:8080`)
- `--realm`: Realm 名 (デフォルト: `master`)
- `--client-id`: Client ID (デフォルト: `client-app`)
- `--redirect-uri`: Redirect URI (デフォルト: `http://{SERVER_NAME}:3000/callback`)
- `--debug`: デバッグモード

### `client auth`
OAuth2 Authorization Code Flow を開始

```bash
./bin/client auth [FLAGS]
```

**使用例:**
```bash
./bin/client --realm=test-realm --client-id=client-app auth
```

### `client info`
キャッシュされたトークン情報を表示

```bash
./bin/client info [FLAGS]
```

JWT ペイロードをデコードして表示します。

### `client call-api`
保護されたエンドポイントに認証済みリクエストを送信

```bash
./bin/client call-api [FLAGS]
```

**フラグ:**
- `-e, --endpoint`: エンドポイント名 (デフォルト: `test`)
- `-s, --server-url`: サーバ URL (デフォルト: `http://{SERVER_NAME}:8081`)

**利用可能なエンドポイント:**
- `/test`: 基本的なトークン検証テスト
- `/users`: ユーザ一覧取得
- `/admin`: 管理者のみアクセス可能
- `/protected`: 保護されたリソース

**使用例:**
```bash
./bin/client --realm=test-realm call-api --endpoint=test
```

### `client refresh`
Refresh Token を使用して新しい Access Token を取得

```bash
./bin/client refresh [FLAGS]
```

### `client logout`
キャッシュされたトークンをクリア

```bash
./bin/client logout [FLAGS]
```

## サーバ エンドポイント

### `GET /`
ヘルスチェック（認証不要）

```bash
curl http://{SERVER_NAME}:8081/
```

### `GET /test`
基本的なトークン検証テスト（認証必須）

```bash
curl -H "Authorization: Bearer <token>" http://{SERVER_NAME}:8081/test
```

### `GET /users`
ユーザ一覧取得（認証必須）

```bash
curl -H "Authorization: Bearer <token>" http://{SERVER_NAME}:8081/users
```

### `GET /admin`
管理者のみアクセス可能（認証必須、admin ロール必須）

```bash
curl -H "Authorization: Bearer <token>" http://{SERVER_NAME}:8081/admin
```

### `GET /protected`
保護されたリソース（認証必須）

```bash
curl -H "Authorization: Bearer <token>" http://{SERVER_NAME}:8081/protected
```

### `GET /.well-known/jwks.json`
JWKS エンドポイント（認証不要）

```bash
curl http://{SERVER_NAME}:8081/.well-known/jwks.json
```

**注:** `{SERVER_NAME}` は `.env` で設定した値に置き換えてください。

## テストシナリオ

spec.md を参照してください。以下のテストシナリオが定義されています：

1. **基本的な認証フロー**: Authorization Code + PKCE 全体の動作
2. **サーバでの JWT 検証**: Token 検証とユーザ識別
3. **トークン有効期限チェック**: exp クレームの検証
4. **PKCE 検証**: Code Challenge の検証
5. **Refresh Token**: トークン更新フロー
6. **認可判定**: ロールベースの権限チェック
7. **Issuer / Audience 検証**: トークンの正当性検証
8. **クライアント側キャッシュ**: トークンローカルキャッシュ管理

## トラブルシューティング

### Keycloak に接続できない

```bash
# Keycloak の状態を確認
docker-compose ps

# Keycloak のログを確認
docker-compose logs keycloak
```

### クライアント認証時にタイムアウト

1. Keycloak の Redirect URI が正しく設定されているか確認
2. ファイアウォール設定を確認
3. `{SERVER_NAME}` が正しく解決されるか確認: `ping {SERVER_NAME}`

### トークン検証失敗 (401)

1. Token が期限切れでないか確認: `./bin/client info`
2. Issuer が正しいか確認（spec.md の "Issuer / Audience 検証" を参照）
3. Audience が正しく設定されているか確認

### クライアント起動時にエラー

```bash
# デバッグモードで実行
./bin/client --debug auth
```

ログから詳細なエラー情報を確認できます。

## EntraID との連携設定

Entra ID を OpenID Connect の Identity Provider として Keycloak に連携します。以降の例では、Keycloak の Realm を `test-realm`、Keycloak の公開URLを `http://{SERVER_NAME}:8080` とします。Entra ID 側から到達できる Keycloak のURLを使用してください。本番環境では必ず HTTPS を使用します。

### 1. Entra ID でアプリ登録を作成

1. [Microsoft Entra 管理センター](https://entra.microsoft.com/) で対象テナントを開き、**アプリの登録** → **新規登録** を選択します。
2. 任意の名前（例: `keycloak-broker`）を入力します。
3. アカウントの種類を選択します。
   - 同一テナントのユーザーだけを許可する場合: **この組織ディレクトリ内のアカウントのみ**
   - 複数テナントのユーザーを許可する場合: 要件に合うマルチテナントの選択肢
4. **リダイレクト URI** は「Web」を選択し、次を登録します。

   ```text
   http://{SERVER_NAME}:8080/realms/test-realm/broker/azure/endpoint
   ```

   `azure` は後述する Keycloak の Identity Provider Alias です。Alias を変更した場合は、その値に合わせて URI も変更してください。
5. 登録後、**概要** から次の値を控えます。
   - **アプリケーション (クライアント) ID**
   - **ディレクトリ (テナント) ID**
6. **証明書とシークレット** → **新しいクライアント シークレット** を作成し、シークレットの**値**を安全な場所に保管します。値は作成直後にしか表示されません。

### 2. Keycloak に Identity Provider を登録

1. Keycloak Admin Console (`http://{SERVER_NAME}:8080/admin`) にログインし、`test-realm` を選択します。
2. **Identity Providers** → **Add provider** → **Microsoft Azure AD** を選択します。
3. 以下を設定して保存します。

   | Keycloak の項目 | 設定値 |
   | --- | --- |
   | Alias | `azure` |
   | Display name | `Entra ID`（任意） |
   | Client ID | Entra ID の「アプリケーション (クライアント) ID」 |
   | Client Secret | 作成したクライアントシークレットの値 |
   | Tenant ID | Entra ID の「ディレクトリ (テナント) ID」 |
   | Default Scopes | `openid profile email` |
   | Trust Email | Entra ID 側でメールアドレスの検証を信頼できる場合のみ ON |

4. 保存後に表示される **Redirect URI** が、Entra ID のアプリ登録に設定した URI と完全に一致することを確認します。

> **重要:** Client Secret は `.env`、README、Git のコミットに保存しないでください。Keycloak Admin Console で直接入力するか、運用環境ではシークレット管理サービスを利用してください。

### 3. 初回ログインと属性マッピングを設定

- 初回の Entra ID ログイン時は、既定の **First Broker Login Flow** により Keycloak ユーザーが作成または既存ユーザーとリンクされます。メールアドレスを一意の照合キーとして使う場合は、Keycloak と Entra ID でメールアドレスが取得できることを確認してください。
- `email`、`preferred_username`、氏名などをトークンに含める必要がある場合は、Identity Provider の **Mappers** で Entra ID の claim を Keycloak のユーザー属性へマッピングします。さらに Keycloak Client Scope の Protocol Mapper を設定して、必要なユーザー属性を Access Token／ID Token に追加します。
- Microsoft Graph の追加権限やグループ情報が必要な場合は、Entra ID の **API のアクセス許可** で必要最小限の委任されたアクセス許可を追加し、テナントの管理者同意が必要かを確認します。グループを認可に使用する場合は、Entra ID の Token Configuration と Keycloak の mapper を併せて設定してください。

### 4. 動作確認

1. `client-app` の Redirect URI が `http://{SERVER_NAME}:3000/callback` に設定されていることを確認します。
2. クライアントから認証を開始します。

   ```bash
   ./bin/client --realm=test-realm --client-id=client-app auth
   ```

3. Keycloak のログイン画面で **Entra ID** を選択し、Entra ID のユーザーで認証します。
4. コールバック後にトークンの claim を確認します。

   ```bash
   ./bin/client --realm=test-realm info
   ```

   `sub`、`email`、`preferred_username` が想定どおりに含まれることを確認してください。

### よくある設定エラー

- **AADSTS50011（Redirect URI の不一致）**: Entra ID のリダイレクト URI と Keycloak が表示する Redirect URI を、スキーム・ホスト名・ポート・パスまで完全に一致させます。
- **ログイン画面に Entra ID が表示されない**: Identity Provider が有効であること、および Realm の Browser Flow で IdP リダイレクトを強制していないことを確認します。
- **メールアドレスまたは名前がトークンにない**: Entra ID から返却される claim、Identity Provider Mapper、Client Scope の Protocol Mapper を順に確認します。
- **シークレットのエラー**: Client Secret の「値」を設定していること、有効期限が切れていないことを確認します。シークレット ID は認証には使用できません。

詳細は [Keycloak の Microsoft Azure AD Identity Provider ドキュメント](https://www.keycloak.org/docs/latest/server_admin/#microsoft-azure-ad) および [Microsoft Entra ID のアプリ登録ドキュメント](https://learn.microsoft.com/entra/identity-platform/quickstart-register-app) を参照してください。

## セキュリティに関する注意

このツールはテスト用です。本番環境では以下に注意してください：

1. **HTTPS の使用**: Bearer Token は TLS 上でのみ送信
2. **Token 寿命**: Access Token は短寿命に
3. **Signature 検証**: JWT の署名は必ず検証
4. **Audience 検証**: 毎回 audience をチェック
5. **クライアント側の判定**: サーバ側で必ず再検証

詳細は spec.md の「セキュリティに関する注意」を参照。

## 参考リンク

- [Keycloak 公式ドキュメント](https://www.keycloak.org/docs/)
- [OAuth 2.0 PKCE (RFC 7636)](https://tools.ietf.org/html/rfc7636)
- [RFC 8252 - OAuth 2.0 for Native Apps](https://tools.ietf.org/html/rfc8252)
- [OpenID Connect Core 1.0](https://openid.net/specs/openid-connect-core-1_0.html)

