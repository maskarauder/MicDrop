import Foundation

/// The single error-classification table of the iOS port (`A/ConnectionFailure.kt:39-91`).
///
/// Classification inspects error *types* only and never derives text from an error. Every
/// function walks the cause chain (`error`, then `UnderlyingErrorProviding.underlying`) up
/// to `maxCauseDepth` levels.
public enum ConnectionFailure {
    public static let maxCauseDepth = 8

    /// HTTP statuses that keep a status exchange inside the recovery window (`:44`).
    public static let retryableHTTPStatuses: Set<Int> = [429, 500, 502, 503, 504]

    /// HTTP statuses a pairing poll retries (`A/PairingClient.kt:117`).
    public static let pairingRetryableHTTPStatuses: Set<Int> = [429, 503]

    // MARK: Detail texts

    public static var keyUpdateDetail: String {
        L10n.string(
            "failure.key_update",
            fallback: "This phone identity was created by an older build without TLS signing support. "
                + "Tap Forget saved connection, then paste a new pairing invitation from the desktop app and tap "
                + "Connect.")
    }
    public static var certificateTimeDetail: String {
        L10n.string(
            "failure.certificate_time",
            fallback: "A secure connection certificate is outside its validity period. "
                + "Check device clocks and the server certificate, then try connecting again.")
    }
    public static var iceClockDetail: String {
        L10n.string(
            "failure.ice_clock",
            fallback: "The STUN / TURN configuration from the rendezvous server is outside the time window this "
                + "phone accepts. Check the date and time on this phone and on the server, then try connecting again.")
    }
    public static var tlsIdentityDetail: String {
        L10n.string(
            "failure.tls_identity",
            fallback: "The secure connection identity could not be verified. "
                + "Check the saved connection and server certificate before trying again.")
    }
    public static var tlsConnectionDetail: String {
        L10n.string(
            "failure.tls_connection",
            fallback: "The secure signaling connection failed. Copy the last stream report for details, "
                + "then try reconnecting.")
    }
    public static var streamEndedDetail: String {
        L10n.string(
            "failure.stream_ended",
            fallback: "The secure signaling connection was interrupted. Check network access and try reconnecting.")
    }
    /// iOS-only row inserted before `HOST_UNREACHABLE`.
    public static var localNetworkDetail: String {
        L10n.string(
            "failure.local_network",
            fallback: "Allow Local Network access for MicDrop in Settings > Privacy & Security > Local Network, "
                + "then try again.")
    }
    public static var hostUnreachableDetail: String {
        L10n.string(
            "failure.host_unreachable",
            fallback: "Cannot reach your computer. Check the displayed IP, the running desktop app, Wi-Fi, "
                + "and your firewall rules.")
    }
    public static var pairingTimeoutDetail: String {
        L10n.string(
            "failure.pairing_timeout",
            fallback: "Your computer did not respond in time. Check its IP, Wi-Fi/client isolation, and firewall, "
                + "then try connecting again.")
    }
    public static var stageTimeoutDetail: String {
        L10n.string(
            "failure.stage_timeout",
            fallback: "This connection stage timed out. Check the desktop app and try connecting again.")
    }
    /// Unreachable on iOS (WebRTC is linked); kept for completeness.
    public static var nativeLoadDetail: String {
        L10n.string(
            "failure.native_load",
            fallback: "The native audio library could not load. Reinstall the latest MicDrop build.")
    }
    public static var networkIODetail: String {
        L10n.string(
            "failure.network_io",
            fallback: "The network connection stopped. Check the desktop app and network access, "
                + "then try connecting again.")
    }
    public static var setupFailedDetail: String {
        L10n.string(
            "failure.setup_failed",
            fallback: "Audio connection setup failed. Report this stage and code, and the desktop app status, "
                + "without the invitation.")
    }

    private static func expiredLinkAdvice(_ action: String?) -> String {
        guard let action else {
            return L10n.string(
                "failure.expired_link_no_action",
                fallback: "If the link has expired, reopen the desktop app and paste a new link.")
        }
        return L10n.format(
            "failure.expired_link_with_action",
            fallback: "Use %1$@ if the link is still valid; otherwise reopen the desktop app and paste a new link.",
            action)
    }

    private static func activeSessionAdvice(_ action: String?) -> String {
        guard let action else {
            return L10n.string(
                "failure.active_session_no_action",
                fallback: "Stop a session or wait for the previous setup to finish.")
        }
        return L10n.format(
            "failure.active_session_with_action",
            fallback: "Stop a session or wait for the previous setup to finish, then tap %1$@.",
            action)
    }

    private static func checkDesktopAdvice(_ action: String?) -> String {
        guard let action else {
            return L10n.string("failure.check_desktop_no_action", fallback: "Check the desktop app.")
        }
        return L10n.format(
            "failure.check_desktop_with_action", fallback: "Check the desktop app, then try %1$@.", action)
    }

    private static func copyReportAdvice(_ action: String?) -> String {
        guard let action else {
            return L10n.string("failure.copy_report_no_action", fallback: "Copy the session report.")
        }
        return L10n.format(
            "failure.copy_report_with_action", fallback: "Copy the session report, then tap %1$@.", action)
    }

    private static func httpDefaultDetail(action: String) -> String {
        L10n.format(
            "failure.http_default", fallback: "Your computer could not complete this request. %1$@",
            checkDesktopAdvice(action))
    }

    private static func signalingUnavailableDetail(action: String) -> String {
        L10n.format(
            "failure.signaling_unavailable",
            fallback: "The control request could not complete through rendezvous or direct LAN. %1$@",
            copyReportAdvice(action))
    }

    static var checkNetworkAdvice: String {
        L10n.string("failure.check_network", fallback: "Check your network.")
    }

    /// Replaces a generated trailing retry sentence with its action-free counterpart across locales.
    static func replacingAdviceWithoutRetry(
        in text: String, action: String, sessionReportAvailable: Bool = true
    ) -> String? {
        func routeAdvice(_ retry: String?) -> String {
            if retry == nil && !sessionReportAvailable {
                return checkNetworkAdvice
            }
            return copyReportAdvice(retry)
        }
        let options: [(String?) -> String] = [expiredLinkAdvice, activeSessionAdvice, checkDesktopAdvice, routeAdvice]
        for advice in options {
            let suffix = advice(action)
            guard text.hasSuffix(suffix) else { continue }
            let prefix = text.dropLast(suffix.count)
            if prefix.isEmpty || prefix.hasSuffix(". ") || prefix.hasSuffix("。") {
                return String(prefix) + advice(nil)
            }
        }
        return nil
    }

    /// Returns true when `headline` matches the localized (or English) `describe` headline format.
    static func isDescribedHeadline(_ headline: String) -> Bool {
        if headline.hasSuffix("].") && headline.contains(" failed [") { return true }
        let template = L10n.string("failure.headline", fallback: "%1$@ failed [%2$@].")
        guard let first = template.range(of: "%1$@"),
            let second = template.range(of: "%2$@", range: first.upperBound..<template.endIndex)
        else { return false }
        let middle = template[first.upperBound..<second.lowerBound]
        let tail = template[second.upperBound...]
        return !middle.isEmpty && !tail.isEmpty && headline.contains(middle) && headline.hasSuffix(tail)
    }

    /// Rewrites an embedded Connect/Reconnect button name inside a failure detail line for all locales.
    static func replacingRetryAction(in detail: String, with retry: String) -> String {
        for oldAction in [Strings.connect, Strings.reconnect] where oldAction != retry {
            for pair in [
                (expiredLinkAdvice(oldAction), expiredLinkAdvice(retry)),
                (activeSessionAdvice(oldAction), activeSessionAdvice(retry)),
                (httpDefaultDetail(action: oldAction), httpDefaultDetail(action: retry)),
                (signalingUnavailableDetail(action: oldAction), signalingUnavailableDetail(action: retry)),
            ] where detail.contains(pair.0) {
                return detail.replacingOccurrences(of: pair.0, with: pair.1)
            }
        }
        var shown = detail
        for action in [Strings.connect, Strings.reconnect] where action != retry {
            shown =
                shown.replacingOccurrences(of: " \(action) ", with: " \(retry) ")
                .replacingOccurrences(of: " \(action).", with: " \(retry).")
        }
        return shown
    }

    /// Localized HTTP failure detail text for status codes returned by the desktop host.
    public static func httpDetail(status: Int, action: String) -> String {
        switch status {
        case 401:
            return L10n.string(
                "failure.http_401",
                fallback: "The connection link was rejected. Paste a new invitation from the running desktop app.")
        case 403:
            return L10n.string(
                "failure.http_403",
                fallback: "This phone is not approved on your computer, or its pairing was revoked. "
                    + "In the desktop app, open Phones → Pair a phone and pair again.")
        case 409, 410:
            return L10n.format(
                "failure.http_409_410",
                fallback: "The session or link has ended. %1$@",
                expiredLinkAdvice(action))
        case 423:
            return L10n.format(
                "failure.http_423",
                fallback: "This phone may still have an active session, "
                    + "or the computer has reached its 4-phone limit. %1$@",
                activeSessionAdvice(action))
        case 400:
            return L10n.string(
                "failure.http_400",
                fallback: "Your computer rejected a connection request. "
                    + "Copy the session report and check that both apps are up to date.")
        case 429, 503:
            return L10n.string(
                "failure.http_429_503",
                fallback: "Your computer is busy. Wait briefly, then try connecting again.")
        default:
            return httpDefaultDetail(action: action)
        }
    }

    // MARK: Cause chain

    /// `error` followed by its `underlying` causes, at most `maxCauseDepth` entries.
    public static func causes(of error: Error) -> [Error] {
        var chain: [Error] = [error]
        var current = error
        while chain.count < maxCauseDepth, let next = (current as? UnderlyingErrorProviding)?.underlying {
            chain.append(next)
            current = next
        }
        return chain
    }

    /// The first `HTTPFailure` status in the chain (terminal evidence `http_status`).
    public static func httpStatus(in error: Error) -> Int? {
        causes(of: error).lazy.compactMap { $0 as? HTTPFailure }.first?.status
    }

    /// Any TLS failure in the chain (Android `SSLException`/`CertificateException`).
    public static func isTLSFailure(_ error: Error) -> Bool {
        causes(of: error).contains { $0 is SignalingTLSFailure }
    }

    /// Android `IOException` family: `HTTPFailure`, `SignalingTLSFailure` (an `SSLException`),
    /// `SignalingStreamEnded`, `ControlIOError`, `RecoveryTimeout` (05).
    public static func isIOClass(_ error: Error) -> Bool {
        causes(of: error).contains(where: isIOClassCause)
    }

    /// `SessionStopped` or Swift `CancellationError` anywhere in the chain.
    public static func isCancellation(_ error: Error) -> Bool {
        causes(of: error).contains { $0 is SessionStopped || $0 is CancellationError }
    }

    /// A timeout-class cause: `ControlIOError(.timedOut)`, `RecoveryTimeout`, `StageTimeoutError`.
    public static func isTimeout(_ error: Error) -> Bool {
        causes(of: error).contains(where: isTimeoutCause)
    }

    // MARK: Retry

    /// `retryableStatus` (`:40-46`): TLS anywhere → false; else an `HTTPFailure` decides
    /// (429/500/502/503/504); else any I/O-class cause → true. `StageTimeoutError`,
    /// `PermissionDeniedError`, `ControlResponseError`, cancellation and everything else → false.
    public static func retryableStatus(_ error: Error, establishedSession: Bool = false) -> Bool {
        let chain = causes(of: error)
        if chain.contains(where: { $0 is OfferFallbackRequired || $0 is SessionStopped || $0 is CancellationError }) {
            return false
        }
        if chain.contains(where: { $0 is SignalingTLSFailure }) { return false }
        if let http = chain.lazy.compactMap({ $0 as? HTTPFailure }).first {
            return retryableHTTPStatuses.contains(http.status)
        }
        if chain.contains(where: { $0 is SignalingRoutesUnavailable }) { return establishedSession }
        return chain.contains(where: isIOClassCause)
    }

    /// Pairing poll retry rule (`A/PairingClient.kt:113-118`): an I/O-class error that is not TLS and not an
    /// `HTTPFailure` outside {429, 503}. `ControlIOError(.localNetworkDenied)` is retried.
    public static func pairingRetryable(_ error: Error) -> Bool {
        let chain = causes(of: error)
        guard chain.contains(where: isIOClassCause) else { return false }
        if chain.contains(where: { $0 is SignalingTLSFailure }) { return false }
        if let http = chain.lazy.compactMap({ $0 as? HTTPFailure }).first {
            return pairingRetryableHTTPStatuses.contains(http.status)
        }
        return true
    }

    // MARK: describe

    /// Formats a localized two-line failure message with a fixed English error code in brackets.
    public static func describe(stage: ConnectionStage, error: Error, action: String = Strings.reconnect) -> String {
        let parts = descriptionParts(stage: stage, error: error, action: action)
        return "\(parts.headline)\n\(parts.detail)"
    }

    static func descriptionParts(
        stage: ConnectionStage, error: Error, action: String
    ) -> (code: String, headline: String, detail: String) {
        let chain = causes(of: error)
        let row = classify(stage: stage, chain: chain, action: action)
        let label: String
        if chain.contains(where: { $0 is SignalingRoutesUnavailable }) {
            label = L10n.string("failure.label_connection_control", fallback: "Connection control")
        } else {
            label =
                usesSecureSignalingLabel(chain)
                ? L10n.string("failure.label_secure_signaling", fallback: "Secure signaling") : stage.label
        }
        let headline = L10n.format("failure.headline", fallback: "%1$@ failed [%2$@].", label, row.code)
        return (row.code, headline, row.detail)
    }

    /// Unlabeled spelling used by callers (`ConnectionFailure.describe(.pairing, error)`).
    public static func describe(
        _ stage: ConnectionStage, _ error: Error, action: String = Strings.reconnect
    ) -> String {
        describe(stage: stage, error: error, action: action)
    }

    /// The `<CODE>` that `describe` would print (e.g. `HTTP_403`, `LOCAL_NETWORK`).
    public static func code(stage: ConnectionStage, error: Error) -> String {
        classify(stage: stage, chain: causes(of: error), action: Strings.reconnect).code
    }

    /// Whether `describe` uses the `Secure signaling` label (`:89`).
    public static func usesSecureSignalingLabel(_ error: Error) -> Bool {
        usesSecureSignalingLabel(causes(of: error))
    }

    // MARK: Private

    private static func usesSecureSignalingLabel(_ chain: [Error]) -> Bool {
        chain.contains { $0 is SignalingTLSFailure || $0 is SignalingStreamEnded }
    }

    private static func isIOClassCause(_ cause: Error) -> Bool {
        cause is HTTPFailure || cause is SignalingTLSFailure || cause is SignalingStreamEnded
            || cause is ControlIOError || cause is RecoveryTimeout || cause is SignalingNetworkChanged
            || cause is SignalingRoutesUnavailable || cause is OfferFallbackRequired
    }

    private static func isTimeoutCause(_ cause: Error) -> Bool {
        if let io = cause as? ControlIOError, io.kind == .timedOut { return true }
        return cause is RecoveryTimeout || cause is StageTimeoutError
    }

    private static func controlIOKind(_ chain: [Error], _ kind: ControlIOError.Kind) -> Bool {
        chain.contains { ($0 as? ControlIOError)?.kind == kind }
    }

    /// First matching row of the `describe` table, in Android order with `LOCAL_NETWORK` inserted before
    /// `HOST_UNREACHABLE`.
    private static func classify(stage: ConnectionStage, chain: [Error], action: String) -> (
        code: String, detail: String
    ) {
        if chain.contains(where: { $0 is SignalingRoutesUnavailable }) {
            return ("SIGNALING_UNAVAILABLE", signalingUnavailableDetail(action: action))
        }
        if let route = chain.lazy.compactMap({ $0 as? MicrophoneRouteError }).first {
            return ("MICROPHONE_ROUTE", route.problem.detail)
        }
        if stage == .inputRoute {
            return ("MICROPHONE_ROUTE", MicrophoneRouteProblem.unverified.detail)
        }
        let tls = chain.lazy.compactMap { $0 as? SignalingTLSFailure }.first
        if tls?.problem == .keyUpdate {
            return ("PAIRING_KEY_UPDATE", keyUpdateDetail)
        }
        if let http = chain.lazy.compactMap({ $0 as? HTTPFailure }).first {
            return ("HTTP_\(http.status)", httpDetail(status: http.status, action: action))
        }
        if tls?.problem == .certificateTime {
            return ("CERTIFICATE_TIME", certificateTimeDetail)
        }
        if chain.contains(where: { ($0 as? ICEProtocolError) == ICEProtocolError.clockMismatch }) {
            return ("ICE_CONFIGURATION_CLOCK", iceClockDetail)
        }
        if tls?.problem == .identity {
            return ("TLS_IDENTITY", tlsIdentityDetail)
        }
        if tls != nil {
            return ("TLS_CONNECTION", tlsConnectionDetail)
        }
        if chain.contains(where: { $0 is SignalingStreamEnded }) {
            return ("NETWORK_IO", streamEndedDetail)
        }
        if controlIOKind(chain, .localNetworkDenied) {
            return ("LOCAL_NETWORK", localNetworkDetail)
        }
        if controlIOKind(chain, .unreachable) {
            return ("HOST_UNREACHABLE", hostUnreachableDetail)
        }
        if chain.contains(where: isTimeoutCause) {
            return ("TIMEOUT", stage == .pairing ? pairingTimeoutDetail : stageTimeoutDetail)
        }
        // NATIVE_LOAD: no Swift error type produces it on iOS.
        if chain.contains(where: isIOClassCause) {
            return ("NETWORK_IO", networkIODetail)
        }
        return ("SETUP_FAILED", setupFailedDetail)
    }
}
