#if os(macOS)
import Foundation
import Testing
@testable import PortalApp

@Test func liveStargateDiscovery() async throws {
    guard let expected = ProcessInfo.processInfo.environment["STARGATE_DISCOVERY_TEST"] else { return }
    let found = try await StargateDiscovery.discover()
    for alias in expected.components(separatedBy: ",") {
        #expect(found.contains { $0.alias == alias })
    }
}
#endif
