# 移动版界面与邮箱账号

1.0.58 / 11509 引入独立 iOS / Android 界面。项目本身是一个 PS5 / PC 游戏存档工作台，包含备份、局域网主机流程、模块、主题和社区；此次移动版使用自己的页面树，桌面客户端的 PC 存档仍保留。

## 手机交互

- 首页：本机存档数量、占用、最近存档、导入和主机连接。
- 存档：按名称或游戏编号搜索，筛选系统导入 / 主机备份，查看详情、导出文件和删除导入副本。
- 设备：先说明同一 Wi-Fi 和本地网络用途，再由用户开始搜索，复用已有主机连接工作流。
- 我的：应用内邮箱登录 / 注册、系统 / 浅色 / 深色、隐私说明、政策、退出和注销账号。

手机页面没有 PC 存档、模块下载、主题商店、第三方账号主登录入口。触控目标至少 44 px，表单 16 px；支持安全区、屏幕旋转、iPad、320 px 小屏、系统深色、减少动态效果和系统缩放。注册和注销均需显式勾选确认，本地存档无需账号。

`features/mobile/MobileApp.tsx` 为页面入口，`MobileAuthDialog.tsx` 为邮箱与注销表单，`mobile-app.css` 为独立样式。现有桌面路由无需改动。

## 文件

导入用系统文件选择器，复制到应用内 `mobile-documents/<随机ID>/data`。元数据只记录名称、大小、时间和内部 ID；不解压或执行文件，单文件最大 512 MB，原文件不受影响。移动端主机备份位于应用自己的 `saves` 目录。

Wails 3.1.0 的 iOS 和 Android 没有可用的桌面保存窗口。导出在应用内生成临时副本，再使用原生分享面板；iOS 可选择“存储到文件”。Android 使用 FileProvider，只公开 `xcsave-exports` 中被选择的文件，授予临时只读权限。界面仅提示已打开导出面板，不把用户取消面板误报为保存成功。超过 24 小时的导出临时文件在下次导出前清理。

## 邮箱服务部署

需要同步部署本次 `module-server` 代码。客户端更新不会自动更新线上 API。服务端启动时运行现有 MariaDB / MySQL 迁移，新增 `hub_email_accounts` 和 `hub_email_sessions`，兼容现有第三方账号和桌面登录。

使用现有 `SMTP_HOST`、`SMTP_PORT`（465 或 587）、`SMTP_USER`、`SMTP_PASSWORD`、`SMTP_FROM`。SMTP 未配置时，接口明确返回服务未启用，不创建假账号。无需杂鱼 Client ID 或 Client Secret 即可使用邮箱账号。

接口使用现有 HTTPS API 源：

| 方法与路径 | 用途 |
| --- | --- |
| `POST /v2/auth/email/code` | `email`、`purpose`（login / register / delete），向邮箱发送验证码 |
| `POST /v2/auth/email/verify` | `challengeId`、`code`、`purpose`、`name`、`acceptedTerms` |
| `GET /v2/auth/me` | 返回当前公开资料 |
| `POST /v2/auth/logout` | 撤销当前会话 |
| `DELETE /v2/auth/account` | 当前会话 + 独立注销验证码 + `confirm:true`，永久删除邮箱账号 |

验证码通过系统随机源生成，10 分钟有效，最多尝试 5 次，使用后作废。响应不包含验证码。邮箱每分钟最多请求一次，同 IP 每小时最多请求 10 次；验证有独立限速。验证码摘要和挑战仅保存在单服务进程内，重启后需要重新获取；多副本部署前必须改为共享、原子消费的挑战存储和全局限流。

注册保留条款版本 `2026-12-25`，创建独立身份，不根据邮箱自动合并第三方账号，不自动订阅营销邮件。会话有效期 30 天；令牌由 Go 宿主保存在系统安全存储，不返回页面或 localStorage。邮箱会话不能获得管理后台 / 开发者角色。

注销清除账号、个人资料、收藏、关注、评论、站内消息、反馈、订阅、下载记录、关联分享与所有邮箱会话；分享 ZIP 物理删除失败时不返回成功。本机存档由用户单独管理，注销不删除原始文件。已有独立第三方服务的账号与数据需依其政策另行管理。

## iOS 分发

实现依据苹果当前 [App Review Guidelines](https://developer.apple.com/app-store/review/guidelines/)：2.5.2（沙盒和动态代码）、2.5.15（文件选择）、4.8（登录方式）、5.1.1（隐私、可选账号和应用内注销）。邮箱属于自有账号体系，不要求用户持有第三方账号。

- iOS 后端拒绝安装和启动外部模块，也拒绝下载 IPA 自更新；移动端不初始化桌面自定义主题引擎。
- 仅使用系统授权文件和应用沙盒；不要求 Root、越狱、相机、定位、广告跟踪权限。
- 添加 `PrivacyInfo.xcprivacy`，声明账号资料，以及用户主动使用存档服务时的游戏存档用途；不进行广告跟踪。文件元数据与运行计时原因见清单。打包任务和 Xcode 准备脚本均包含该资源。
- 发布用 entitlement 关闭 `get-task-allow`；保留本地网络用途说明与 HTTPS 限制。
- Windows 能构建 Android APK，不能生成合格签名的 iOS IPA。iOS 需要 Mac、完整 Xcode、Apple Developer Team 和适用的分发描述文件，再通过 Xcode 验证归档与签名。
- 真机核对文件选择、iCloud Files、导出取消、Keychain、后台返回、邮箱送达及 PS5 网络兼容性。UDP 广播发现还需核对 Apple 的 multicast entitlement 资格；未具备时使用已有的手动 IP 入口。
- 上架前确保线上完整隐私政策同步涵盖邮箱、验证码、保留与删除、SMTP 及用户选择的存档服务；App Store Connect 隐私标签与最终二进制、第三方 SDK 隐私报告一致，并提供可用审核账号或演示方式。新界面或清单本身不代表已经通过审核。

## 验证与交付

`npm --prefix desktop-wails/frontend run test:mobile` 用真实移动页面测试 iPhone、Android、iPad、320 px、小屏横向布局、邮箱错误与注册、注销、主题及文件入口；仅替换原生宿主边界。截图位于 `dist/mobile-preview/`，其中示例存档仅是测试数据。

Go 测试覆盖副本不改原件、导出不覆盖、路径校验、体积限制、令牌不越过前端边界、邮箱注册 / 登录 / 注销、验证码用途、时效、次数、限流与会话撤销。浏览器测试不替代原生文件面板、Android FileProvider 或 iOS 真机测试。

按仓库交付规则统一递增一次客户端版本，再分别构建 Windows 安装包与 Android APK；保留 SHA-256。iOS 准备代码与配置交付给 Mac 构建。
