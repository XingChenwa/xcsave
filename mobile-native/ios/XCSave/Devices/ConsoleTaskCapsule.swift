import SwiftUI

struct ConsoleTaskCapsule: View {
    @ObservedObject var store: NativeConsoleStore
    @EnvironmentObject private var app: AppStore
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var expanded = false
    @State private var cancelConfirm = false
    @State private var hiddenSession = ""
    private let accent = Color(red: 0.48, green: 0.90, blue: 0.76)

    var body: some View {
        Group {
            if let task = store.taskPresentation, hiddenSession != task.id {
                VStack(alignment: .leading, spacing: 0) {
                    HStack(spacing: 4) {
                        Button {
                            withAnimation(reduceMotion ? nil : .spring(response: 0.34, dampingFraction: 0.86)) { expanded.toggle() }
                        } label: {
                            HStack(spacing: 11) {
                                Image(systemName: task.phase.symbol).font(.subheadline.weight(.semibold))
                                    .foregroundStyle(accent).frame(width: 30, height: 30)
                                VStack(alignment: .leading, spacing: 3) {
                                    Text(task.phase.title).font(.subheadline.weight(.semibold)).foregroundStyle(.white)
                                        .fixedSize(horizontal: false, vertical: true)
                                    if expanded { Text("xcsave · 主机存档").font(.caption2).foregroundStyle(.white.opacity(0.6)) }
                                }
                                Spacer(minLength: 6)
                                if let percent = task.percent, task.phase.isRunning {
                                    Text("\(percent)%").font(.caption.weight(.semibold).monospacedDigit()).foregroundStyle(accent)
                                }
                                Image(systemName: expanded ? "chevron.up" : "chevron.down")
                                    .font(.caption2.weight(.semibold)).foregroundStyle(.white.opacity(0.5))
                            }.padding(.leading, 10).padding(.trailing, 9).padding(.vertical, 10).frame(minHeight: 48)
                                .contentShape(Rectangle())
                        }.buttonStyle(.plain).accessibilityLabel(task.phase.title)
                            .accessibilityHint(expanded ? "收起任务详情" : "展开任务详情")
                        if !task.phase.isRunning {
                            Button { hiddenSession = task.id } label: {
                                Image(systemName: "xmark").font(.caption.weight(.semibold)).foregroundStyle(.white.opacity(0.7))
                                    .frame(width: 44, height: 44)
                            }.buttonStyle(.plain).accessibilityLabel("关闭任务提示")
                        }
                    }
                    if expanded {
                        VStack(alignment: .leading, spacing: 12) {
                            if let percent = task.percent, task.phase.isRunning {
                                ProgressView(value: Double(percent), total: 100).tint(accent)
                                    .accessibilityLabel("任务进度").accessibilityValue("百分之\(percent)")
                            }
                            Text(task.phase.detail).font(.caption).foregroundStyle(.white.opacity(0.72))
                                .fixedSize(horizontal: false, vertical: true)
                            if !store.liveActivityNotice.isEmpty {
                                Text(store.liveActivityNotice).font(.caption2).foregroundStyle(.white.opacity(0.58))
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                            HStack {
                                Button { app.selectedTab = .devices; expanded = false } label: {
                                    Label("查看设备", systemImage: "arrow.up.right").font(.caption.weight(.semibold))
                                        .padding(.horizontal, 12).frame(minHeight: 44)
                                        .background(.white.opacity(0.1), in: Capsule())
                                }.buttonStyle(.plain).foregroundStyle(accent)
                                Spacer(minLength: 8)
                                if store.busy, task.phase != .cancelling {
                                    Button("取消任务", role: .destructive) { cancelConfirm = true }
                                        .font(.caption.weight(.semibold)).frame(minHeight: 44).tint(.white.opacity(0.75))
                                }
                            }
                        }.padding(.horizontal, 18).padding(.bottom, 15)
                    }
                }
                .background(Color(red: 0.065, green: 0.08, blue: 0.085), in: RoundedRectangle(cornerRadius: expanded ? 28 : 30, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: expanded ? 28 : 30, style: .continuous).strokeBorder(.white.opacity(0.08)))
                .shadow(color: .black.opacity(0.12), radius: 12, y: 5)
                .frame(maxWidth: 560).padding(.horizontal, 20).padding(.top, 6).padding(.bottom, 10)
                .task(id: task) {
                    guard !task.phase.isRunning else { return }
                    try? await Task.sleep(nanoseconds: 9_000_000_000)
                    guard !Task.isCancelled, store.taskPresentation == task, !expanded else { return }
                    hiddenSession = task.id
                }
                .confirmationDialog("取消当前主机任务？", isPresented: $cancelConfirm, titleVisibility: .visible) {
                    Button("取消任务", role: .destructive) { Task { await store.cancel() } }
                    Button("继续任务", role: .cancel) {}
                } message: { Text("已完成的数据由设备页记录；取消不会显示为传回成功。") }
            }
        }
    }
}
