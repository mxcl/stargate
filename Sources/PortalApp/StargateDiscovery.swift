#if os(macOS)
import Foundation
import PortalTerminal

struct StargateDiscovery: Sendable, Identifiable {
    let peer: TailnetPeer
    let alias: String?
    var id: String { peer.id }

    private struct Config: Decodable {
        struct Pin: Decodable { let IP, ID: String }
        let Owner: UInt64
        let Address: String
        let Peers: [String: Pin]?
    }

    static func discover() async throws -> [Self] {
        let file = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent(".config/stargate/transport.json")
        let config = try FileManager.default.fileExists(atPath: file.path)
            ? JSONDecoder().decode(Config.self, from: Data(contentsOf: file)) : nil
        let port = config.flatMap { UInt16($0.Address.split(separator: ":").last ?? "") } ?? 7298
        let peers = try TailnetPeer.online()
        return await withTaskGroup(of: Self?.self) { group in
            for peer in peers where config == nil || config?.Owner == peer.owner {
                let pin = config?.Peers?.first { $0.value.ID == peer.id && $0.value.IP == peer.address }
                group.addTask {
                    guard !Task.isCancelled, peer.listening(port: port) else { return nil }
                    return Self(peer: peer, alias: pin?.key)
                }
            }
            var found = [Self]()
            for await result in group {
                if let result { found.append(result) }
            }
            return found.sorted { $0.peer.name < $1.peer.name }
        }
    }

    static func link(_ arguments: [String]) async throws -> String {
        try await Task.detached {
            let process = Process()
            process.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/stargate-link")
            process.arguments = arguments
            let pipe = Pipe()
            process.standardOutput = pipe
            process.standardError = pipe
            try process.run()
            let result = String(decoding: pipe.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
                .trimmingCharacters(in: .whitespacesAndNewlines)
            process.waitUntilExit()
            guard process.terminationStatus == 0, !result.isEmpty else {
                throw NSError(domain: "Stargate", code: 1, userInfo: [
                    NSLocalizedDescriptionKey: result.isEmpty ? "The pairing helper failed." : result
                ])
            }
            return result
        }.value
    }
}
#endif
