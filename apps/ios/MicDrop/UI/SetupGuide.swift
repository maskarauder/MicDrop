// SPDX-License-Identifier: MPL-2.0

import Foundation

/// Offline setup help. Localized UI languages cite translated control names; others cite English.
struct SetupGuide: Decodable, Identifiable {
    let id: String
    let name: String
    let languages: String
    let automatic: String
    let listenTitle: String
    let shareDesktopApp: String
    let micTitle: String
    let listen: [String]
    let mic: [String]

    var rightToLeft: Bool { id == "ar" || id == "he" }

    static let guides: [SetupGuide] = {
        guard let url = Bundle.main.url(forResource: "micdrop-setup", withExtension: "json"),
            let data = try? Data(contentsOf: url),
            let entries = try? JSONDecoder().decode([SetupGuide].self, from: data)
        else { return [] }
        return entries
    }()

    static func language(_ identifier: String) -> String? {
        // Use the requested script. Locale.Language infers one even when it was omitted.
        let language = Locale.Language.Components(identifier: identifier)
        let code = language.languageCode?.identifier ?? ""
        switch code {
        case "es":
            switch language.region?.identifier {
            case "AR": return "es-AR"
            case "ES": return "es-ES"
            default: return "es-419"
            }
        case "pt": return language.region?.identifier == "PT" ? "pt-PT" : "pt-BR"
        case "zh", "yue":
            let script = language.script?.identifier
            let region = language.region?.identifier
            if script == "Hans" || (script == nil && code == "yue" && region == "CN") { return "zh-Hans" }
            if region == "HK" || code == "yue" { return "zh-Hant-HK" }
            if script == "Hant" || region == "TW" || region == "MO" { return "zh-Hant" }
            return "zh-Hans"
        case "in": return "id"
        case "iw": return "he"
        case "en", "de", "ja", "hi", "bn", "ta", "te", "ko",
            "fr", "it", "nl", "pl", "ru", "tr", "vi", "id",
            "uk", "th", "ms", "mr", "gu", "kn", "ml",
            "ar", "he", "ro", "cs", "el", "hu", "sv", "da":
            return code
        default: return nil
        }
    }

    // A removed choice still follows the phone and needs a valid Picker tag.
    static func pickerChoice(_ choice: String) -> String {
        guides.contains(where: { $0.id == choice }) ? choice : ""
    }

    func automaticLabel(preferred: [String]) -> String {
        guard let phone = Self.selected("", preferred: preferred) else { return automatic }
        return "\(phone.name) · \(automatic)"
    }

    static func selected(_ choice: String, preferred: [String]) -> SetupGuide? {
        if let saved = guides.first(where: { $0.id == choice }) { return saved }
        // English can be an explicit preference. Skip unsupported languages before falling back to it.
        for identifier in preferred {
            guard let id = language(identifier) else { continue }
            if let guide = guides.first(where: { $0.id == id }) { return guide }
        }
        return guides.first { $0.id == "en" }
    }
}
