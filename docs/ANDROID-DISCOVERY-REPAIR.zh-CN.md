# Android 手机搜索 PS5 的平台修复

用户反馈 1.0.71 的“搜索附近主机”列表为空。检查确认该版的安卓发现适配不完整；没有手机实际收发日志，尚不能仅据此判定这台手机命中了哪项问题。

## 已确认的缺口

- Go 的网卡枚举仍使用 NETLINK_ROUTE 与 RTM_GETLINK；Android 11+ 普通应用受到该接口限制。旧代码忽略错误，失去子网广播地址后只剩 255.255.255.255。
- 固定 11006 分支丢掉每条路由的源地址，单 wildcard socket 依赖默认网络；默认蜂窝或 VPN 与选中的局域网并不等价。
- 发包错误被忽略，读错误会终止唯一 reader，最终仍返回无错误的空列表。
- 上一轮发现测试指定目标 IPv4，只验证单播，没有覆盖 Android 网卡枚举和附近广播。主动搜索还被强制套用服务的 11006 端口，与上游临时端口行为不同。

依据：[Android 网络标识限制](https://developer.android.com/identity/user-data-ids#mac-address-availability-changes-in-android-11)。Go 的 UDP socket 已设置 SO_BROADCAST，修复不把这一项误记为原缺陷。

## 实现

Android 用 ConnectivityManager / LinkProperties 取得非 VPN 的 Wi-Fi 或以太网、地址、前缀和网络句柄；局域网不要求具备已验证的互联网访问。手动填写目标 IP 时，优先选择覆盖该地址的本地网络。通过 `console.network` 提交快照，相同网络保留目录会话；空闲切换网络使旧目录失效并要求重读，保留所有备份和编辑文件；运行中不切换网络。

PS5 的 UDP、TCP 和 IPv6 socket 经 NDK android_setsocknetwork 单独绑定这张网络。应用没有执行 bindProcessToNetwork，SaveNexus 和其他 HTTP 继续使用自己的默认网络。发现按原生 IPv4 和前缀计算子网广播，保留源 IP；主动查找使用临时 UDP 源端口，主机目标仍为 1006。配对和传回的手机服务继续监听 11004、11005、11006。

Wi-Fi 和多播租约在启动发现之前取得，并按具体操作回收；迟到的完成或取消回调不能释放新任务的租约。targetSdk 36 不再无条件要求附近设备许可才允许尝试局域网。权限失败仍如实报告。[Android 局域网权限规则](https://developer.android.com/privacy-and-security/local-network-permission)

设备页提供网络信息和“复制网络诊断”，包括所选网络与默认网络、地址/前缀、Android/target SDK、相关权限、锁状态、发包成功/失败、收包/解析/拒绝计数和有界原始错误。正常未收到回复与无法建立或发送发现报文分别显示，不统一伪装为“0 台”。诊断按允许字段输出，不带账号凭据，复制内容最多 32 KiB。

## 使用与证据

先打开 PS5 的数据传输页面，再在手机设备页搜索；也可以输入 PS5 局域网 IPv4 查找。若列表仍为空，复制网络诊断可区分无可用地址、权限/选路错误、已发出但未收到回复、收到后解析被拒绝等情况。

本轮包含真正的子网广播回归、故障诊断、源绑定、网络切换、socket 控制范围及原有传回链路检查。安卓模拟器若成功运行，只能证明相应普通 App UID、系统 API、NDK 绑定和模拟 NAT 收发；不能替代用户手机、路由器及实体 PS5 的验收。实际通过项目和日志以 `dist/RELEASE-*.zh-CN.md` 及本轮 validation 记录为准。
