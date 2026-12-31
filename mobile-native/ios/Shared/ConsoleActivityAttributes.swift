import ActivityKit
import Foundation

/// Deliberately contains only a fixed task label and a rounded percentage.
/// Console addresses, account values, file paths and service responses never leave the app.
enum ConsoleTaskPhase: String, Codable, Hashable {
    case preparing, discovering, pairing, connecting, downloading, processing
    case waitingConsole, returning, settling, exporting, cancelling
    case discoveryComplete, paired, catalogReady, downloaded, returned, exported
    case complete, pendingReceipt, cancelled, failed, needsAttention

    var title: String {
        switch self {
        case .preparing: return "正在准备主机任务"
        case .discovering: return "正在搜索主机"
        case .pairing: return "正在配对主机"
        case .connecting: return "正在读取主机目录"
        case .downloading: return "正在下载存档副本"
        case .processing: return "正在处理工作副本"
        case .waitingConsole: return "等待主机确认"
        case .returning: return "正在传回存档"
        case .settling: return "正在处理服务回执"
        case .exporting: return "正在导出旧版备份"
        case .cancelling: return "正在取消主机任务"
        case .discoveryComplete: return "主机搜索已结束"
        case .paired: return "主机配对已保存"
        case .catalogReady: return "主机目录已读取"
        case .downloaded: return "存档副本已准备"
        case .returned: return "主机已确认传回"
        case .exported: return "备份归档已准备"
        case .complete: return "主机任务已结束"
        case .pendingReceipt: return "主机已确认，回执待处理"
        case .cancelled: return "主机任务已取消"
        case .failed: return "主机任务未完成"
        case .needsAttention: return "请在应用内确认任务状态"
        }
    }

    var detail: String {
        switch self {
        case .waitingConsole: return "请按 PS5 屏幕提示确认，并保持应用在前台。"
        case .pendingReceipt: return "可在设备页重试服务回执，请勿重复传回。"
        case .failed: return "在设备页查看原因与恢复选项。"
        case .needsAttention: return "进度暂未更新，打开设备页核对当前状态。"
        case .discoveryComplete: return "在设备页查看搜索结果。"
        case .exported: return "归档已生成，请通过系统分享面板保存。"
        case .cancelled: return "在设备页检查已完成的数据和备份。"
        case .paired, .catalogReady, .downloaded, .returned, .complete:
            return "打开设备页查看结果与下一步。"
        default: return "保持应用在前台，任务将使用你选择的主机与副本。"
        }
    }

    var symbol: String {
        switch self {
        case .discovering: return "antenna.radiowaves.left.and.right"
        case .pairing, .connecting: return "link"
        case .downloading: return "arrow.down.doc.fill"
        case .returning: return "arrow.up.doc.fill"
        case .waitingConsole, .pendingReceipt: return "clock.fill"
        case .exporting, .exported: return "archivebox.fill"
        case .failed, .needsAttention: return "exclamationmark.triangle.fill"
        case .cancelled, .cancelling: return "xmark.circle.fill"
        case .discoveryComplete, .paired, .catalogReady, .downloaded, .returned, .complete:
            return "checkmark.circle.fill"
        default: return "gamecontroller.fill"
        }
    }

    var isRunning: Bool {
        switch self {
        case .preparing, .discovering, .pairing, .connecting, .downloading, .processing,
             .waitingConsole, .returning, .settling, .exporting, .cancelling:
            return true
        default: return false
        }
    }
}

@available(iOS 16.2, *)
struct ConsoleActivityAttributes: ActivityAttributes {
    struct ContentState: Codable, Hashable {
        var phase: ConsoleTaskPhase
        var percent: Int?
    }

    /// A display-only UUID, unrelated to the protocol operation ID or any service ticket.
    var sessionID: String
}
