#if os(macOS)
import Foundation
import Testing
import PortalCore
@testable import PortalApp

@Test("Sidebar groups only above seven local checkouts and searches every project")
func sidebarProjects() {
    let now = Date.now
    let cutoff = now.addingTimeInterval(-604800)
    let names = (1...8).map(String.init) + ["mirror", "remote"]
    var local = Dictionary(uniqueKeysWithValues: names.prefix(7).map {
        ($0, PeerProject(name: $0, placement: .checkedOut, modifiedAt: cutoff.addingTimeInterval(-1)))
    })
    local["mirror"] = PeerProject(name: "mirror", placement: .mirrored, modifiedAt: now)
    func groups(_ search: String = "") -> SidebarProjects {
        SidebarProjects(names: names, local: local, search: search, now: now)
    }
    #expect(groups().main == names)
    #expect(groups().older.isEmpty)
    local["8"] = PeerProject(name: "8", placement: .checkedOut, modifiedAt: cutoff)
    #expect(groups().main == ["8"])
    #expect(groups().older == names.filter { $0 != "8" })
    #expect(groups("REM").main == ["remote"])
    #expect(groups("1").main == ["1"])
    #expect(groups("1").older.isEmpty)
}
#endif
