import SwiftUI
import UIKit

enum Palette {
    static let accent = Color(uiColor: UIColor { traits in
        traits.userInterfaceStyle == .dark ? UIColor(red: 0.49, green: 0.69, blue: 1, alpha: 1) : UIColor(red: 0.15, green: 0.34, blue: 0.82, alpha: 1)
    })
    static let mint = Color(uiColor: UIColor { traits in
        traits.userInterfaceStyle == .dark ? UIColor(red: 0.12, green: 0.18, blue: 0.29, alpha: 1) : UIColor(red: 0.90, green: 0.94, blue: 1, alpha: 1)
    })
    static let ink = Color.primary
    static let canvas = Color(uiColor: UIColor { traits in
        traits.userInterfaceStyle == .dark ? UIColor(red: 0.055, green: 0.065, blue: 0.085, alpha: 1) : UIColor(red: 0.95, green: 0.96, blue: 0.98, alpha: 1)
    })
    static let card = Color(uiColor: .secondarySystemGroupedBackground)
    static let border = Color.primary.opacity(0.055)
}

struct Card<Content: View>: View {
    let content: Content
    let background: Color
    init(background: Color = Palette.card, @ViewBuilder content: () -> Content) { self.background = background; self.content = content() }
    var body: some View {
        VStack(alignment: .leading, spacing: 14) { content }
            .padding(20).frame(maxWidth: .infinity, alignment: .leading)
            .background(background, in: RoundedRectangle(cornerRadius: 22, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 22, style: .continuous).strokeBorder(Palette.border, lineWidth: 1))
    }
}

struct EmptyState: View {
    let symbol: String
    let title: String
    let detail: String
    var body: some View {
        VStack(spacing: 15) {
            Image(systemName: symbol).font(.system(size: 34, weight: .light)).foregroundStyle(Palette.accent)
                .frame(width: 82, height: 82).background(Palette.accent.opacity(0.09), in: RoundedRectangle(cornerRadius: 25))
            Text(title).font(.title3.bold()).multilineTextAlignment(.center)
            Text(detail).font(.subheadline).foregroundStyle(.secondary).multilineTextAlignment(.center).lineSpacing(4)
        }.frame(maxWidth: .infinity).padding(.vertical, 30).padding(.horizontal, 16)
            .accessibilityElement(children: .combine)
    }
}

struct Metric: View {
    let title: String
    let value: String
    let symbol: String
    var body: some View {
        VStack(alignment: .leading, spacing: 9) {
            Image(systemName: symbol).font(.body.weight(.medium)).foregroundStyle(Palette.accent).accessibilityHidden(true)
            Text(value).font(.title2.weight(.semibold)).monospacedDigit().fixedSize(horizontal: false, vertical: true)
            Text(title).font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        }.frame(maxWidth: .infinity, alignment: .leading).padding(15)
            .background(Palette.card, in: RoundedRectangle(cornerRadius: 18))
            .overlay(RoundedRectangle(cornerRadius: 18).strokeBorder(Palette.border, lineWidth: 1))
            .accessibilityElement(children: .ignore).accessibilityLabel(title + "，" + value)
    }
}

struct SaveRow: View {
    let save: LocalSave
    var body: some View {
        HStack(spacing: 14) {
            XCSymbol(symbol: save.fileType == "ZIP" ? "archivebox.fill" : "doc.fill", size: 46)
            VStack(alignment: .leading, spacing: 6) {
                Text(save.name).font(.subheadline.weight(.semibold)).fixedSize(horizontal: false, vertical: true)
                Text(save.byteDescription + " · " + save.importedAt.formatted(date: .abbreviated, time: .omitted))
                    .font(.caption).foregroundStyle(.secondary)
            }
            Spacer(minLength: 4)
            if save.favorite { Image(systemName: "star.fill").font(.caption).foregroundStyle(.orange).accessibilityLabel("已收藏") }
        }.padding(.vertical, 5)
    }
}

struct XCSymbol: View {
    let symbol: String
    var size: CGFloat = 48
    var color: Color = Palette.accent
    var body: some View {
        Image(systemName: symbol).font(.system(size: size * 0.42, weight: .medium))
            .foregroundStyle(color).frame(width: size, height: size)
            .background(color.opacity(0.10), in: RoundedRectangle(cornerRadius: size * 0.30, style: .continuous))
            .accessibilityHidden(true)
    }
}

struct StatusBadge: View {
    let title: String
    var symbol: String = "checkmark.circle.fill"
    var color: Color = Palette.accent
    var body: some View {
        Label(title, systemImage: symbol).font(.caption.weight(.semibold))
            .foregroundStyle(color).padding(.horizontal, 10).padding(.vertical, 6)
            .background(color.opacity(0.09), in: Capsule())
            .fixedSize(horizontal: false, vertical: true)
    }
}

struct PageIntro: View {
    let title: String
    let detail: String
    var body: some View {
        VStack(alignment: .leading, spacing: 9) {
            Text(title).font(.title2.weight(.bold)).fixedSize(horizontal: false, vertical: true)
            Text(detail).font(.subheadline).foregroundStyle(.secondary).lineSpacing(4)
                .fixedSize(horizontal: false, vertical: true)
        }.frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct InlineStatus: View {
    let message: String
    var symbol: String = "info.circle.fill"
    var color: Color = Palette.accent
    var body: some View {
        Label(title: { Text(message).fixedSize(horizontal: false, vertical: true).textSelection(.enabled) },
              icon: { Image(systemName: symbol).foregroundStyle(color).accessibilityHidden(true) })
            .font(.subheadline).labelStyle(.titleAndIcon).padding(.vertical, 5)
            .accessibilityElement(children: .combine)
    }
}

struct PrimaryActionStyle: ButtonStyle {
    @Environment(\.isEnabled) private var enabled
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.font(.headline).padding(.horizontal, 18).padding(.vertical, 15)
            .frame(maxWidth: .infinity, minHeight: 50)
            .foregroundStyle(Color(uiColor: .systemBackground))
            .background(Palette.accent.opacity(enabled ? (configuration.isPressed ? 0.72 : 1) : 0.35), in: RoundedRectangle(cornerRadius: 17, style: .continuous))
            .contentShape(RoundedRectangle(cornerRadius: 17, style: .continuous))
    }
}

struct DetailValue: View {
    let title: String
    let value: String
    @Environment(\.dynamicTypeSize) private var typeSize
    var body: some View {
        Group {
            if typeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 7) { titleView; valueView }
            } else {
                ViewThatFits(in: .horizontal) {
                    HStack(alignment: .firstTextBaseline, spacing: 20) { titleView; Spacer(minLength: 12); valueView.fixedSize() }
                    VStack(alignment: .leading, spacing: 7) { titleView; valueView }
                }
            }
        }.frame(maxWidth: .infinity, alignment: .leading).accessibilityElement(children: .combine)
    }
    private var titleView: some View { Text(title).foregroundStyle(.secondary) }
    private var valueView: some View { Text(value).textSelection(.enabled).fixedSize(horizontal: false, vertical: true) }
}

struct ShareSheet: UIViewControllerRepresentable {
    let url: URL
    @Environment(\.dismiss) private var dismiss
    func makeUIViewController(context: Context) -> UIViewController {
        SharePresenter(url: url, onFinished: { dismiss() })
    }
    func updateUIViewController(_ controller: UIViewController, context: Context) {}
}

private final class SharePresenter: UIViewController {
    private let url: URL
    private let onFinished: () -> Void
    private var presentedShare = false
    init(url: URL, onFinished: @escaping () -> Void) { self.url = url; self.onFinished = onFinished; super.init(nibName: nil, bundle: nil) }
    required init?(coder: NSCoder) { fatalError("Use the file URL initializer") }
    override func viewDidLoad() { super.viewDidLoad(); view.backgroundColor = .systemBackground }
    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        guard !presentedShare else { return }
        presentedShare = true
        let activity = UIActivityViewController(activityItems: [url], applicationActivities: nil)
        if let popover = activity.popoverPresentationController {
            popover.sourceView = view
            popover.sourceRect = CGRect(x: view.bounds.midX, y: view.bounds.midY, width: 1, height: 1)
            popover.permittedArrowDirections = []
        }
        // Cancellation dismisses the UI; it is never reported as a save.
        activity.completionWithItemsHandler = { [weak self] _, _, _, _ in Task { @MainActor in self?.onFinished() } }
        present(activity, animated: true)
    }
}

extension View {
    func nativePage() -> some View { background(Palette.canvas) }
    func nativeForm() -> some View { scrollContentBackground(.hidden).background(Palette.canvas).scrollDismissesKeyboard(.interactively) }
}

#if DEBUG
// The component preview does not sign in, access files or start a console task.
private struct NativeDesign_Previews: PreviewProvider {
    static var previews: some View {
        Group {
            catalog.preferredColorScheme(.light).previewDisplayName("浅色")
            catalog.preferredColorScheme(.dark).previewDisplayName("深色")
            catalog.environment(\.dynamicTypeSize, .accessibility3).previewDisplayName("辅助功能大字体")
        }
    }
    static var catalog: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 20) {
                PageIntro(title: "你的存档，随身同行。", detail: "原生组件预览 · 颜色、字体与间距跟随系统。")
                Card(background: Palette.mint) {
                    XCSymbol(symbol: "folder.badge.plus")
                    Text("下一段旅程，从这里继续。").font(.title2.bold())
                    Button("导入存档") {}.buttonStyle(PrimaryActionStyle())
                }
                Card {
                    StatusBadge(title: "任务进行中", symbol: "arrow.triangle.2.circlepath")
                    ProgressView(value: 0.65)
                    DetailValue(title: "工作副本", value: "我的游戏进度.zip")
                    InlineStatus(message: "修改保存在独立工作副本中。", symbol: "doc.on.doc")
                }
                Card { EmptyState(symbol: "tray", title: "从第一份存档开始", detail: "从“文件”选择需要保留的游戏进度。") }
            }.padding(20).frame(maxWidth: 760).frame(maxWidth: .infinity)
        }.background(Palette.canvas).tint(Palette.accent)
    }
}
#endif

