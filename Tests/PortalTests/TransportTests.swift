import Foundation
import Testing
@testable import PortalCore

@Test func peerTransportSelection() throws {
    var config = Configuration(root: "/local", machine: "test", peer: "host", remoteRoot: "/remote")
    let process = Process()
    try Runner.configurePeer(process, config, arguments: ["check-backup"])
    #expect(process.executableURL?.path == "/usr/bin/ssh")
    config.transport = .tailscale
    let arguments = ["project-search", "--root", "/remote", "--query", "a '$(echo x)'"]
    try Runner.configurePeer(process, config, arguments: arguments)
    #expect(process.executableURL?.lastPathComponent == "stargate-link")
    #expect(process.arguments == ["connect", "host"] + arguments)
    config.remoteState = "/other"
    #expect(throws: SyncError.self) {
        try Runner.configurePeer(process, config, arguments: ["daemon"], streaming: true)
    }
    #expect(throws: DecodingError.self) {
        try JSONDecoder().decode(PeerTransport.self, from: Data(#""unknown""#.utf8))
    }
}
