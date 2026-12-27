// SPDX-License-Identifier: MPL-2.0

import Foundation

/// Offline help only. The rest of the app still uses the control names in these instructions.
struct SetupGuide: Decodable, Identifiable {
    let id: String
    let name: String
    let languages: String
    let automatic: String
    let listenTitle: String
    let micTitle: String
    let listen: [String]
    let mic: [String]

    static let guides: [SetupGuide] = {
        guard let url = Bundle.main.url(forResource: "micdrop-setup", withExtension: "json"),
            let data = try? Data(contentsOf: url),
            let entries = try? JSONDecoder().decode([SetupGuide].self, from: data)
        else { return [] }
        return entries
    }()

    static func language(_ identifier: String) -> String {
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
        case "pt": return "pt-BR"
        case "zh", "yue":
            let script = language.script?.identifier
            let region = language.region?.identifier
            if script == "Hans" || (script == nil && code == "yue" && region == "CN") { return "zh-Hans" }
            if region == "HK" || code == "yue" { return "zh-Hant-HK" }
            if script == "Hant" || region == "TW" || region == "MO" { return "zh-Hant" }
            return "zh-Hans"
        case "de", "ja", "hi", "bn", "ta", "te", "ko": return code
        default: return "en"
        }
    }

    static func selected(_ choice: String, preferred: String) -> SetupGuide? {
        let phone = language(preferred)
        return guides.first { $0.id == choice } ?? guides.first { $0.id == phone }
            ?? guides.first { $0.id == "en" }
    }
}
