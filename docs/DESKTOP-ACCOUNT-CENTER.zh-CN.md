# 桌面端 Beta · 杂鱼账号中心登录（OAuth 2.0）

官网：https://xcsave.fun

登录、模块、投稿等业务以及客户端更新检查统一连接 `https://api.xcsave.fun/v2`。旧版更新地址由服务端为老客户端继续兼容，不再写入客户端源码。本地工作台可以离线使用。PS5 的 GarlicSaves / SaveNexus(CN) 个人存档授权独立运行。

## 隐私设计

账号登录采用浏览器 OAuth 2.0 授权，客户端按“只拿必要信息”的原则处理凭据：

- **客户端不接触密码**：用户在系统浏览器中通过杂鱼账号（`https://account.uuze.cn`）完成登录，客户端不提供密码输入框，也不会收到用户密码。
- **应用密钥只在服务端**：OAuth 授权码兑换和 `client_secret` 仅由 Go 服务端使用，客户端二进制中不包含任何应用密钥或第三方密钥。
- **本地只保存自己的会话**：客户端仅保存 `xcsave` 服务端签发的会话令牌，以及展示所需的公开资料（xcsave ID、昵称、邮箱、头像、权限）。
- **令牌加密存储**：Windows 使用当前用户范围的 DPAPI，macOS 使用 Keychain，Android / iOS 使用系统安全存储；令牌不以明文保存在普通配置文件中。
- **令牌不进入前端页面**：Bearer 会话令牌只保存在 Go 进程内，由 Go 侧请求时附加，不经过 Wails 前端边界，也不写入客户端日志。
- **同机回环确认**：浏览器授权完成后只回调本机随机端口（`127.0.0.1`），一次性的 `proof` 与 `pollToken` 由服务端校验，登录请求 5 分钟有效，超时或取消即失效。
- **最小权限范围**：只申请 `user_id` 和 `user_email`，权限列表仅保留 `experimental_progress` 与 `experimental_import`。
- **可随时退出**：退出登录会通知服务端失效会话并清理本地令牌；本地工作台和已安装模块仍可离线使用。

## 授权与登录

按[杂鱼账号 OAuth 文档](https://account.uuze.cn/developer/docs)登记完整回调 `https://save.xiaohaweb.com/oauth/callback`，启用 `user_id`、`user_email`。

桌面端在浏览器打开 `https://xcsave.fun/auth/browser/<43>`，完成页为 `https://xcsave.fun/auth/complete`。保留已在杂鱼登记的回调地址，旧站将回调转交给 `https://api.xcsave.fun/v2/oauth/callback`。状态校验、兑换授权码和会话发放由 API 完成。

请保持客户端打开，在同一台电脑的系统浏览器中完成杂鱼账号授权。登录请求五分钟有效。浏览器将一次性凭证交回本机，登录成功后客户端自动恢复窗口并继续刚才的操作。若系统没有切换窗口，授权完成页提供「打开 xcsave」按钮。Windows 安装器为当前用户注册 `xcsave://open`，只唤醒应用，不接收登录参数或访问令牌。超时或取消后，请从客户端重新登录。

旧版配对码流程已停用。首次从旧接口切换需[手动安装新版](MODULE-DISTRIBUTION-DELIVERY.zh-CN.md)并重新授权。

只有 Go 服务端使用应用密钥兑换授权码，查询当前用户并核对同一应用的 open_id、账号 ID 及绑定邮箱。OAuth 状态与发起浏览器绑定且只能消费一次。桌面会话与后台 Cookie 分开，桌面会话无法调用管理接口。

| 步骤 | 调用 | 说明 |
| --- | --- | --- |
| 开始登录 | `POST /v2/auth/start` `{deviceId, loopbackPort, website: true}` | 设备标识为持久化的 32 位小写十六进制字符串；`website` 表示接受网站域名下的登录链接；返回 `loginId`、`pollToken`、`browserUrl`、`interval`、`expiresAt` |
| 打开浏览器 | 系统默认浏览器 | `Desktop` 用 Wails `Browser.OpenURL` 打开 `browserUrl`；前端不持有 `pollToken` |
| 同机确认 | `GET http://127.0.0.1:<loopbackPort>/xcsave/<loginId>?proof=…` | Go 只在本机随机端口监听，检查 Host、登录路径和凭证格式，接收一次后跳转至完成页 |
| 轮询 | `POST /v2/auth/poll/{loginId}`，`Bearer pollToken` | Go 发送 `{proof}`，收到回调前为空，服务端校验两项凭证后才发放会话。每 3 秒一次；`pending` / `complete` / `error` |
| 读取资料 | `GET /v2/auth/me`，`Bearer <会话 token>` | 登录后读取 xcsave ID、邮箱、昵称、头像与权限 |
| 取消 | `DELETE /v2/auth/poll/{loginId}`，`Bearer pollToken` | 前端取消等待时尽力通知账号中心 |
| 刷新 | `GET /v2/auth/me` | 启动时校验本地缓存会话；授权撤销后清理本地会话 |
| 退出 | `POST /v2/auth/logout`，`Bearer <会话 token>` | 退出后清空本地会话，仍可使用本地功能 |

响应校验：会话 token 必须匹配 `^[A-Za-z0-9_-]{43}$`；用户 ID 必须匹配 `^[1-9][0-9]{0,19}$`；浏览器地址必须是 `https://xcsave.fun/auth/browser/<43>`，不接受其他域名或带参数的地址；头像只接受 HTTPS 地址。`permissions` 只保留 `experimental_progress` 与 `experimental_import`。

## xcsave ID 与头像

服务端使用杂鱼提供的身份信息核验账号。在首次登录或导入已有账号时，MariaDB 的 `hub_account_ids` 表分配独立的数字编号，从 `10000001` 开始。用户中心、账号设置、开发者页面和后台显示 xcsave ID。修改昵称或头像不会改变编号。服务端继续使用内部关联键匹配原有的投稿、存档和会话。恢复备份时需要保留这张映射表。

头像使用[杂鱼 OAuth 文档](https://account.uuze.cn/developer/docs#oauth-profile)中 `user.avatar` 的完整 HTTPS 地址，图片请求不携带网站 Referrer。客户端和后台在图片不可用时显示昵称首字。

管理中心只在独立域名的 [`/yuanshen`](https://savexq.xcsave.fun/yuanshen) 提供，该域名的其他路径（包括根路径）和网站域名下的 `/yuanshen` 均返回 404。访问时，未登录的浏览器会先显示登录按钮。只有点击后才会前往杂鱼授权。有效会话直接打开概览。用户名、昵称和 xcsave ID 均不用于管理员鉴权。

## 本地存储与隐私

应用和单实例标识均为 `fun.xcsave`。从 0.1.3 起，客户端使用独立的资料目录，内置浏览器缓存和本地存储位于其中的 `webview` 子目录。旧登录状态和设备标识不会自动导入。需要账号时再登录。

- 数据目录：`%APPDATA%\fun.xcsave\profile`（可用 `XCSAVE_DATA_DIR` 覆盖，仅用于开发/测试）。
- `device-id`：首次启动生成的设备标识，退出登录不会清除。
- `account-hub-v1.json`：会话 token、用户资料、权限。Windows 使用当前用户范围的 **DPAPI**（`CryptProtectData`）加密；macOS 使用钥匙串（Keychain）；Android / iOS 使用移动端系统安全存储；其他开发平台仍为仅本用户可读的文件，不用于正式发布。
- Bearer token 不经过 Wails 前端边界，只由 Go 侧在请求账号中心时附加。
- 登录请求、token、cookie 不写入应用日志。

## 何时需要登录

- 启动直接进入工作台。客户端在后台校验已有会话。访客可管理本地存档、使用已安装的模块、查看模块商店和公开分享、检查和安装客户端更新。
- 下载或更新模块、从 PS5 或社区下载存档、发布分享、收藏、关注、评价、查看收件箱和提交反馈时会提示登录。取消后留在原处。PS5 存档服务仍使用各自的授权。
- 在侧栏或设置中可以主动登录。退出后仍可使用本地功能，个人消息和个人分享不再显示。

## 服务端会话

服务端在 MariaDB 的 `hub_sessions` 表中保存会话摘要和加密的 OAuth 凭据。桌面会话最长 30 天，后台会话最长 8 小时，访问凭据到期时轮换刷新令牌。刷新凭据无效后需重新授权。登录中途服务重启会取消尚未完成的授权请求。

后台仅允许账号平台返回的绑定邮箱与服务器环境变量 `HUB_ADMIN_EMAIL` 中任一邮箱完全一致的用户；多个管理员邮箱用英文逗号分隔，未配置时关闭后台。每次管理请求均重新获取资料，若无法验证则拒绝操作。部署配置见[服务说明](../module-server/README.md)。

## 限制

- 非 Windows / macOS / Android / iOS 的开发平台未接入系统安全存储。
- 不提供 QQ 移动端登录与原生验证码/密码登录。

## 验证

- Go：`go test ./...`；`account_test.go` 覆盖开始登录、轮询、`/me`、会话恢复、退出、跨源登录地址拒绝与 Windows 会话文件不以明文保存 token。
- 前端：`npm run build` 通过。
- 本地模拟验证覆盖了访客工作台、取消登录、授权后继续下载、更新提示与强制更新。真实账号授权由用户在系统浏览器中完成。
