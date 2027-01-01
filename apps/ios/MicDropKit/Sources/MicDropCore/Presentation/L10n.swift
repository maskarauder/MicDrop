import Foundation

/// Localized UI string lookup backed by `MicDropCore`'s `.lproj/Localizable.strings` resources.
///
/// Diagnostics, crash reports, logs, and wire protocol schemas stay fixed in English.
public enum L10n {
    /// Supported in-app UI locale codes (`en` baseline plus pilot locales).
    public static let supportedLocales = ["en", "es", "de", "ja"]

    /// Task-local locale override used by tests to verify every supported locale without mutating global state.
    @TaskLocal private static var overrideLocale: String?

    /// Executes `body` with lookups pinned to `locale` on the current task.
    public static func withLocale<T>(_ locale: String, _ body: () throws -> T) rethrows -> T {
        try $overrideLocale.withValue(locale, operation: body)
    }

    /// Looks up `key` in the active app locale, falling back to `fallback` (English).
    public static func string(_ key: String, fallback: String) -> String {
        if let locale = overrideLocale {
            return string(key, locale: locale, fallback: fallback)
        }
        #if canImport(Darwin)
            let sentinel = "\u{0000}MICDROP_MISSING\u{0000}"
            let resolved = Bundle.module.localizedString(forKey: key, value: sentinel, table: "Localizable")
            return resolved == sentinel ? fallback : resolved
        #else
            return table(forLocale: "en")[key] ?? fallback
        #endif
    }

    /// Looks up `key` in an explicit `locale` code, falling back to `en` and then `fallback`.
    public static func string(_ key: String, locale: String, fallback: String) -> String {
        table(forLocale: locale)[key] ?? table(forLocale: "en")[key] ?? fallback
    }

    /// Formats a localized template containing `%@` or `%1$@`-style positional placeholders.
    public static func format(_ key: String, fallback: String, _ arguments: String...) -> String {
        apply(string(key, fallback: fallback), arguments: arguments)
    }

    /// Formats a template in an explicit `locale` code.
    public static func format(_ key: String, locale: String, fallback: String, _ arguments: String...) -> String {
        apply(string(key, locale: locale, fallback: fallback), arguments: arguments)
    }

    /// Substitutes `%@`, `%1$@`, `%2$@`, ... and `%%` in a single pass without C variadic bridging.
    public static func apply(_ template: String, arguments: [String]) -> String {
        var result = ""
        result.reserveCapacity(template.count)
        var index = template.startIndex
        var implicitIndex = 0
        while index < template.endIndex {
            let ch = template[index]
            guard ch == "%" else {
                result.append(ch)
                index = template.index(after: index)
                continue
            }
            let next = template.index(after: index)
            guard next < template.endIndex else {
                result.append(ch)
                break
            }
            if template[next] == "%" {
                result.append("%")
                index = template.index(after: next)
                continue
            }
            if template[next] == "@" {
                if implicitIndex < arguments.count {
                    result.append(arguments[implicitIndex])
                }
                implicitIndex += 1
                index = template.index(after: next)
                continue
            }
            var scan = next
            var digits = ""
            while scan < template.endIndex, template[scan].isASCII, template[scan].isNumber {
                digits.append(template[scan])
                scan = template.index(after: scan)
            }
            if !digits.isEmpty, scan < template.endIndex, template[scan] == "$" {
                let spec = template.index(after: scan)
                if spec < template.endIndex, template[spec] == "@", let position = Int(digits), position >= 1 {
                    if position <= arguments.count {
                        result.append(arguments[position - 1])
                    }
                    index = template.index(after: spec)
                    continue
                }
            }
            result.append(ch)
            index = next
        }
        return result
    }

    /// Loads the `.lproj/Localizable.strings` key/value table for an explicit locale code.
    public static func table(forLocale locale: String) -> [String: String] {
        if let cached = cache.withLock({ $0[locale] }) {
            return cached
        }
        let loaded = loadStringsTable(locale: locale)
        cache.withLock { $0[locale] = loaded }
        return loaded
    }

    /// Parses a UTF-8 Apple `.strings` file (`"key" = "value";`), returning nil on syntax errors.
    public static func parseStrings(_ content: String) -> [String: String]? {
        var table: [String: String] = [:]
        var index = content.startIndex
        func skipWhitespaceAndComments() -> Bool {
            while index < content.endIndex {
                let ch = content[index]
                if ch.isWhitespace {
                    index = content.index(after: index)
                    continue
                }
                if ch == "/" {
                    let next = content.index(after: index)
                    guard next < content.endIndex else { return true }
                    if content[next] == "/" {
                        index = content.index(after: next)
                        while index < content.endIndex && content[index] != "\n" {
                            index = content.index(after: index)
                        }
                        continue
                    }
                    if content[next] == "*" {
                        index = content.index(after: next)
                        var closed = false
                        while index < content.endIndex {
                            if content[index] == "*" {
                                let afterStar = content.index(after: index)
                                if afterStar < content.endIndex && content[afterStar] == "/" {
                                    index = content.index(after: afterStar)
                                    closed = true
                                    break
                                }
                            }
                            index = content.index(after: index)
                        }
                        if !closed { return false }
                        continue
                    }
                }
                break
            }
            return true
        }
        func readQuotedString() -> String? {
            guard index < content.endIndex, content[index] == "\"" else { return nil }
            index = content.index(after: index)
            var value = ""
            while index < content.endIndex {
                let ch = content[index]
                if ch == "\"" {
                    index = content.index(after: index)
                    return value
                }
                if ch == "\\" {
                    index = content.index(after: index)
                    guard index < content.endIndex else { return nil }
                    let escaped = content[index]
                    index = content.index(after: index)
                    switch escaped {
                    case "n": value.append("\n")
                    case "r": value.append("\r")
                    case "t": value.append("\t")
                    case "\"": value.append("\"")
                    case "\\": value.append("\\")
                    case "U", "u":
                        var hex = ""
                        for _ in 0..<4 {
                            guard index < content.endIndex else { return nil }
                            hex.append(content[index])
                            index = content.index(after: index)
                        }
                        guard let scalarValue = UInt32(hex, radix: 16),
                            let scalar = Unicode.Scalar(scalarValue)
                        else { return nil }
                        value.append(Character(scalar))
                    default:
                        value.append(escaped)
                    }
                } else {
                    value.append(ch)
                    index = content.index(after: index)
                }
            }
            return nil
        }
        while true {
            guard skipWhitespaceAndComments() else { return nil }
            if index == content.endIndex { return table }
            guard let key = readQuotedString() else { return nil }
            guard skipWhitespaceAndComments(), index < content.endIndex, content[index] == "=" else { return nil }
            index = content.index(after: index)
            guard skipWhitespaceAndComments(), let value = readQuotedString() else { return nil }
            guard skipWhitespaceAndComments(), index < content.endIndex, content[index] == ";" else { return nil }
            index = content.index(after: index)
            table[key] = value
        }
    }

    private static let cache = Locked<[String: [String: String]]>([:])

    private static func loadStringsTable(locale: String) -> [String: String] {
        guard let url = stringsURL(forLocale: locale), let data = try? Data(contentsOf: url) else {
            return [:]
        }
        if let plist = try? PropertyListSerialization.propertyList(
            from: data, options: [], format: nil) as? [String: String]
        {
            return plist
        }
        guard let text = String(data: data, encoding: .utf8), let parsed = parseStrings(text) else {
            return [:]
        }
        return parsed
    }

    private static func stringsURL(forLocale locale: String) -> URL? {
        if let url = Bundle.module.url(
            forResource: "Localizable", withExtension: "strings", subdirectory: "\(locale).lproj")
        {
            return url
        }
        if let base = Bundle.module.resourceURL {
            let direct = base.appendingPathComponent("\(locale).lproj").appendingPathComponent("Localizable.strings")
            if FileManager.default.fileExists(atPath: direct.path) {
                return direct
            }
        }
        return Bundle.module.url(
            forResource: "Localizable", withExtension: "strings", subdirectory: nil, localization: locale)
    }
}
