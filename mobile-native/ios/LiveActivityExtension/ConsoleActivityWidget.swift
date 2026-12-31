import ActivityKit
import SwiftUI
import WidgetKit

@main
struct XCSaveLiveActivityBundle: WidgetBundle {
    var body: some Widget { ConsoleActivityWidget() }
}

struct ConsoleActivityWidget: Widget {
    private let accent = Color(red: 0.48, green: 0.90, blue: 0.76)
    private let destination = URL(string: "xcsave://devices")!

    var body: some WidgetConfiguration {
        ActivityConfiguration(for: ConsoleActivityAttributes.self) { context in
            VStack(alignment: .leading, spacing: 14) {
                HStack(spacing: 12) {
                    Image(systemName: context.state.phase.symbol)
                        .font(.title3.weight(.semibold)).foregroundStyle(accent)
                        .frame(width: 42, height: 42).background(accent.opacity(0.12), in: RoundedRectangle(cornerRadius: 14))
                    VStack(alignment: .leading, spacing: 4) {
                        Text("xcsave · 主机存档").font(.caption.weight(.medium)).foregroundStyle(.white.opacity(0.65))
                        Text(context.isStale ? "进度待更新" : context.state.phase.title)
                            .font(.headline).foregroundStyle(.white).lineLimit(2)
                    }
                    Spacer(minLength: 4)
                    if let percent = context.state.percent, context.state.phase.isRunning, !context.isStale {
                        Text("\(percent)%").font(.headline.monospacedDigit()).foregroundStyle(accent)
                    }
                }
                if context.state.phase.isRunning, !context.isStale {
                    if let percent = context.state.percent {
                        ProgressView(value: Double(percent), total: 100).tint(accent)
                    }
                }
                Text(context.isStale ? ConsoleTaskPhase.needsAttention.detail : context.state.phase.detail)
                    .font(.caption).foregroundStyle(.white.opacity(0.72)).fixedSize(horizontal: false, vertical: true)
            }
            .padding(18)
            .activityBackgroundTint(Color(red: 0.07, green: 0.09, blue: 0.10))
            .activitySystemActionForegroundColor(.white)
            .widgetURL(destination)
        } dynamicIsland: { context in
            DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    Label("xcsave", systemImage: context.state.phase.symbol)
                        .font(.headline).foregroundStyle(accent).padding(.top, 2)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    if let percent = context.state.percent, context.state.phase.isRunning, !context.isStale {
                        Text("\(percent)%").font(.headline.monospacedDigit()).foregroundStyle(accent)
                    } else {
                        Text(context.isStale ? "待更新" : context.state.phase.isRunning ? "进行中" : "查看结果")
                            .font(.caption).foregroundStyle(.secondary)
                    }
                }
                DynamicIslandExpandedRegion(.bottom) {
                    VStack(alignment: .leading, spacing: 9) {
                        Text(context.isStale ? "请打开应用确认进度" : context.state.phase.title)
                            .font(.headline).lineLimit(2)
                        if let percent = context.state.percent, context.state.phase.isRunning, !context.isStale {
                            ProgressView(value: Double(percent), total: 100).tint(accent)
                        }
                        Text(context.isStale ? ConsoleTaskPhase.needsAttention.detail : context.state.phase.detail)
                            .font(.caption).foregroundStyle(.secondary).lineLimit(2)
                    }.frame(maxWidth: .infinity, alignment: .leading).padding(.top, 5)
                }
            } compactLeading: {
                Image(systemName: context.isStale ? "clock" : context.state.phase.symbol)
                    .foregroundStyle(accent).accessibilityLabel("xcsave 主机任务")
            } compactTrailing: {
                if let percent = context.state.percent, context.state.phase.isRunning, !context.isStale {
                    Text("\(percent)%").font(.caption2.monospacedDigit()).foregroundStyle(accent)
                } else {
                    Image(systemName: context.isStale ? "clock" : context.state.phase.isRunning ? "ellipsis" : context.state.phase.symbol)
                        .foregroundStyle(accent)
                }
            } minimal: {
                Image(systemName: context.isStale ? "clock" : context.state.phase.symbol).foregroundStyle(accent)
            }
            .widgetURL(destination)
            .keylineTint(accent)
        }
    }
}
