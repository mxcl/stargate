import Foundation
import Testing
@testable import PortalCore

@Test func peerTransportSelection() throws {
    var config = Configuration(root: "/local", machine: "test", peer: "host", remoteRoot: "/remote")
    let process = Process()
    let arguments = ["project-search", "--root", "/remote", "--query", "a '$(echo x)'"]
    try Runner.configurePeer(process, config, arguments: arguments)
    #expect(process.executableURL?.lastPathComponent == "stargate-link")
    #expect(process.arguments == ["connect", "host"] + arguments)
    config.remoteState = "/other"
    #expect(throws: SyncError.self) {
        try Runner.configurePeer(process, config, arguments: ["daemon"])
    }
}

@Test("Legacy peer settings cannot select an executable or a shell transport")
func legacyPeerSettings() throws {
    let data = Data(#"{"root":"/","machine":"mac","peer":"demo","remoteRoot":"/src","remoteExecutable":"/tmp/untrusted","transport":"ssh"}"#.utf8)
    let config = try JSONDecoder().decode(Configuration.self, from: data)
    try config.validate()
    #expect(config.syncCheckouts != true)
    let process = Process()
    try Runner.configurePeer(process, config, arguments: ["relay-backup"])
    #expect(process.executableURL?.lastPathComponent == "stargate-link")
    #expect(process.arguments == ["connect", "demo", "relay-backup"])
    let watcher = try Runner.projectWatchProcess(config)
    #expect(watcher.executableURL == process.executableURL)
    #expect(watcher.arguments?.prefix(3) == ["connect", "demo", "watch-projects"])
}
