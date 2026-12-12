# Boxer 管理後台 OIDC

未設定任何下列變數時沿用 D2 Bearer API，僅本機開發可設 `BOXER_DEV=1`。啟用 OIDC 時須關閉開發模式並完整設定以下五項，否則啟動失敗。

| 環境變數 | 設定 |
| --- | --- |
| BOXER_OIDC_ISSUER | IdP 的 HTTPS issuer，須支援 Discovery 和 JWKS |
| BOXER_OIDC_ORIGIN | 瀏覽器使用的 HTTPS 來源，例如 `https://boxer.example`，不含路徑或尾端斜線 |
| BOXER_OIDC_CLIENT_ID | 在 IdP 註冊的機密用戶端 ID |
| BOXER_OIDC_CLIENT_SECRET | 由平台從機密儲存區注入 |
| BOXER_OIDC_MAPPINGS | JSON 陣列，將企業群組對應到既有工作區及角色 |

例如下列群組須由平台確認具備對應 Kong 工作區權限。Boxer 不會自動向 Kong 查詢群組。

```json
[
  {"group":"sales-review","workspaceId":"sales","role":"Viewer"},
  {"group":"sales-build","workspaceId":"sales","role":"Developer"},
  {"group":"ops-release","workspaceId":"ops","role":"Publisher"}
]
```

## 登入與登出

1. 反向代理以同一來源提供前端及 `/api/v1/`，保留 Host、Origin 與 Cookie，避免記錄 callback 查詢字串、Cookie 和 Authorization。後端仍只監聽 loopback。
2. 在 IdP 登記 `https://boxer.example/api/v1/auth/callback`，替換為實際來源。啟用 Authorization Code、PKCE S256、`openid groups` scope，簽發含字串陣列 `groups` 的 ID token。
3. 瀏覽器導向 `GET /api/v1/auth/login`。登入 cookie 有效五分鐘。callback 驗證成功後以 303 回到 `/`，再用 `GET /api/v1/workspaces` 取得可用工作區。Cookie 為 Secure、HttpOnly、SameSite=Lax，前端無須保存 token。
4. 使用 session cookie 寫入時，Origin 必須精確符合設定。以同來源 `POST /api/v1/auth/logout` 撤銷本機 session 並清除 cookie，成功回 204。企業 IdP 登入狀態仍保留。

## 權限與撤銷

以 issuer 和 sub 的摘要識別帳號。群組名稱區分大小寫，各工作區分別取最高角色（Viewer、Developer、Publisher、Admin）。每次成功驗證身分後取代此帳號的 memberships 並撤銷舊 session，無符合群組時清除原授權並回 403。請先建立對應工作區，資料庫寫入失敗時整筆回滾。

每個帳號只保留最近一次登入，session 最長一小時且不超過 ID token 效期。群組異動於下次登入同步，緊急停權須同步撤銷資料庫中該 actor 的 sessions 並移除 IdP 授權。每次 API 請求仍由 D2 檢查 session 效期與當下的工作區角色。若同時帶有 session cookie 與 Bearer，優先使用 cookie。
