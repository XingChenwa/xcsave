import Foundation
import Darwin

/// Build mode, not a claim that an installed provisioning profile was approved.
/// A full LAN build still needs the matching Apple entitlement and user permission.
enum ConsoleNetworkAccess {
    static var fullLANEnabled: Bool {
        #if XCSAVE_LAN
        let value = Bundle.main.object(forInfoDictionaryKey: "XCSaveLANEnabled")
        if let flag = value as? Bool { return flag }
        return (value as? String)?.uppercased() == "YES"
        #else
        return false
        #endif
    }

    static var modeTitle: String { fullLANEnabled ? "完整局域网模式" : "标准模式" }
    static var modeDetail: String {
        fullLANEnabled
            ? "此构建包含广播发现与完整主机流程。真机仍需 Apple 已授权的多播签名和本地网络访问权限。"
            : "账号、文件库、编辑模块与存档服务可用。主机页可诊断指定 IP；广播发现、配对和完整存档传输需完整局域网构建。"
    }
    static let fullLANRequiredMessage = "此操作需要完整局域网构建及 Apple 授权的 Multicast Networking 描述文件。标准模式的手动 IP 诊断不能代替完整配对与传输。"

    /// The Standard build must never turn a blank, hostname or broadcast target
    /// into a broadcast discovery. Match the current interface prefix as well:
    /// a directed broadcast does not necessarily end in .255.
    static func validatedUnicastTarget(_ raw: String) throws -> String {
        let value = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        let parts = value.split(separator: ".", omittingEmptySubsequences: false)
        guard parts.count == 4 else { throw invalidTarget() }
        var octets: [UInt8] = []
        for part in parts {
            guard !part.isEmpty, part.count <= 3,
                  part.allSatisfy({ $0.isASCII && $0.isNumber }),
                  let number = UInt8(part), String(number) == String(part) else { throw invalidTarget() }
            octets.append(number)
        }
        let privateAddress = octets[0] == 10
            || (octets[0] == 172 && (16...31).contains(octets[1]))
            || (octets[0] == 192 && octets[1] == 168)
            || (octets[0] == 169 && octets[1] == 254)
        guard privateAddress, (1...254).contains(octets[3]) else { throw invalidTarget() }
        let address = octets.reduce(UInt32(0)) { ($0 << 8) | UInt32($1) }
        var interfaces: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&interfaces) == 0, let first = interfaces else {
            throw NativeError.message("暂时无法读取局域网连接，请连接与主机相同的 Wi-Fi 后重试。")
        }
        defer { freeifaddrs(first) }
        var cursor: UnsafeMutablePointer<ifaddrs>? = first
        var matched = false
        while let current = cursor {
            let item = current.pointee
            cursor = item.ifa_next
            guard let local = item.ifa_addr, let netmask = item.ifa_netmask,
                  local.pointee.sa_family == UInt8(AF_INET),
                  netmask.pointee.sa_family == UInt8(AF_INET),
                  item.ifa_flags & UInt32(IFF_UP) != 0,
                  item.ifa_flags & UInt32(IFF_BROADCAST) != 0,
                  item.ifa_flags & UInt32(IFF_LOOPBACK | IFF_POINTOPOINT) == 0 else { continue }
            let localValue = UnsafeRawPointer(local).assumingMemoryBound(to: sockaddr_in.self).pointee.sin_addr.s_addr
            let maskValue = UnsafeRawPointer(netmask).assumingMemoryBound(to: sockaddr_in.self).pointee.sin_addr.s_addr
            let localAddress = UInt32(bigEndian: localValue)
            let mask = UInt32(bigEndian: maskValue)
            guard mask != 0, (address & mask) == (localAddress & mask) else { continue }
            let network = localAddress & mask
            guard address != network, address != (network | ~mask) else { throw invalidTarget() }
            matched = true
        }
        guard matched else {
            throw NativeError.message("指定地址未匹配当前局域网。请将 iPhone 与主机连接到同一路由器后重试；标准模式不尝试广播或跨网段扫描。")
        }
        return value
    }

    private static func invalidTarget() -> NativeError {
        .message("请输入主机的局域网 IPv4，例如 192.168.1.20。标准模式仅诊断一个私有主机地址，不接受空值、域名、广播地址或以 .0 / .255 结尾的地址。")
    }
}
