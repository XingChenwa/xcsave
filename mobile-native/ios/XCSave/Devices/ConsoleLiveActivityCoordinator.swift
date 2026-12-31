import ActivityKit
import Foundation
import UIKit

struct ConsoleTaskPresentation: Hashable, Identifiable {
    let id: String
    var phase: ConsoleTaskPhase
    var percent: Int?
}

/// Serializes ActivityKit updates without blocking the protocol engine or requiring
/// ActivityKit on the app's iOS 16.0 deployment target.
@MainActor
final class ConsoleLiveActivityCoordinator {
    private struct Update {
        let presentation: ConsoleTaskPresentation?
        let foreground: Bool
    }

    var onAvailabilityNotice: ((String) -> Void)?
    private var driver: ConsoleActivityDriver?
    private var pending: Update?
    private var pump: Task<Void, Never>?

    init() {
        if #available(iOS 16.2, *) { driver = ActivityKitConsoleDriver() }
    }

    func synchronize(_ presentation: ConsoleTaskPresentation?, foreground: Bool) {
        pending = Update(presentation: presentation, foreground: foreground)
        guard pump == nil else { return }
        pump = Task { [weak self] in
            guard let self else { return }
            defer { self.pump = nil }
            while let update = self.pending {
                self.pending = nil
                if let driver = self.driver {
                    let notice = await driver.synchronize(update.presentation, foreground: update.foreground)
                    self.onAvailabilityNotice?(notice)
                } else if update.presentation?.phase.isRunning == true {
                    self.onAvailabilityNotice?("iOS 16.2 及以上可在锁屏显示实时活动；当前进度仍可在应用内查看。")
                }
            }
        }
    }
}

@MainActor
private protocol ConsoleActivityDriver: AnyObject {
    func synchronize(_ presentation: ConsoleTaskPresentation?, foreground: Bool) async -> String
}

@available(iOS 16.2, *)
@MainActor
private final class ActivityKitConsoleDriver: ConsoleActivityDriver {
    private var recovered = false
    private var activity: Activity<ConsoleActivityAttributes>?
    private var sessionID = ""
    private var suppressedSession = ""
    private var previous: ConsoleActivityAttributes.ContentState?
    private var lastUpdate = Date.distantPast

    func synchronize(_ presentation: ConsoleTaskPresentation?, foreground: Bool) async -> String {
        if !recovered {
            recovered = true
            // The in-process protocol does not survive app termination. Never
            // resurrect an old lock-screen activity as a successful transfer.
            for stale in Activity<ConsoleActivityAttributes>.activities {
                await stale.end(ActivityContent(state: .init(phase: .needsAttention, percent: nil), staleDate: nil),
                                dismissalPolicy: .immediate)
            }
        }

        guard let presentation else { return "" }
        let state = ConsoleActivityAttributes.ContentState(phase: presentation.phase, percent: presentation.percent)

        if sessionID != presentation.id {
            if let old = activity {
                await old.end(ActivityContent(state: .init(phase: .needsAttention, percent: nil), staleDate: nil),
                              dismissalPolicy: .immediate)
            }
            activity = nil; previous = nil; sessionID = presentation.id
        }

        if !presentation.phase.isRunning {
            if let activity {
                await activity.end(ActivityContent(state: state, staleDate: nil), dismissalPolicy: .after(Date().addingTimeInterval(45)))
            }
            activity = nil; previous = state; suppressedSession = presentation.id
            return ""
        }

        guard ActivityAuthorizationInfo().areActivitiesEnabled else {
            if let activity {
                await activity.end(ActivityContent(state: state, staleDate: nil), dismissalPolicy: .immediate)
                self.activity = nil
            }
            return "系统实时活动已关闭，任务进度仍可在应用内查看。"
        }

        if let activity, activity.activityState == .dismissed || activity.activityState == .ended {
            suppressedSession = presentation.id
            self.activity = nil
        }
        guard suppressedSession != presentation.id else { return "" }

        let content = ActivityContent(state: state, staleDate: Date().addingTimeInterval(30))
        if activity == nil {
            // ActivityKit requests are only made while the app is active. This
            // is presentation, not an entitlement to keep transfers running.
            guard foreground, UIApplication.shared.applicationState == .active else { return "" }
            do {
                activity = try Activity.request(attributes: ConsoleActivityAttributes(sessionID: presentation.id),
                                                content: content, pushType: nil)
                previous = state; lastUpdate = Date()
            } catch {
                suppressedSession = presentation.id
                return "本次未能显示系统实时活动，可继续在应用内查看任务。"
            }
        } else if previous?.phase != state.phase || Date().timeIntervalSince(lastUpdate) >= 1 && previous != state || Date().timeIntervalSince(lastUpdate) >= 10 {
            await activity?.update(content)
            previous = state; lastUpdate = Date()
        }
        return ""
    }
}
