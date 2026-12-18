// swift-tools-version: 5.9

import PackageDescription

let package = Package(
    name: "stargate",
    platforms: [.macOS("26.0")],
    products: [
        .library(name: "PortalCore", targets: ["PortalCore"]),
        .executable(name: "portal", targets: ["portal"]),
        .executable(name: "portald", targets: ["portald"]),
        .executable(name: "PortalApp", targets: ["PortalApp"]),
        .executable(name: "PortalMenuBar", targets: ["PortalMenuBar"]),
    ],
    dependencies: [
        .package(path: "vendor/gitdiff"),
        .package(path: "Terminal"),
        .package(url: "https://github.com/gonzalezreal/textual.git", exact: "0.5.0"),
    ],
    targets: [
        .target(
            name: "PortalWatch",
            linkerSettings: [.linkedFramework("CoreServices", .when(platforms: [.macOS]))]
        ),
        .target(name: "PortalCore", dependencies: ["PortalWatch"]),
        .target(name: "PortalEngine", dependencies: ["PortalCore", .product(name: "PortalTerminal", package: "Terminal", condition: .when(platforms: [.macOS]))]),
        .target(name: "PortalGraph", dependencies: ["PortalCore"]),
        .executableTarget(name: "portal"),
        .executableTarget(name: "portald", dependencies: ["PortalCore"]),
        .executableTarget(
            name: "PortalApp",
            dependencies: [.product(name: "PortalTerminal", package: "Terminal", condition: .when(platforms: [.macOS])), "PortalCore", "PortalEngine", "PortalGraph", .product(name: "gitdiff", package: "gitdiff"),
                           .product(name: "Textual", package: "textual", condition: .when(platforms: [.macOS]))],
            resources: [.process("Resources")]
        ),
        .executableTarget(name: "PortalMenuBar", dependencies: ["PortalEngine"]),
        .testTarget(name: "PortalCLITests", dependencies: ["portal"]),
        .testTarget(name: "PortalTests", dependencies: ["PortalCore"]),
        .testTarget(name: "PortalGraphTests", dependencies: ["PortalGraph", "PortalCore"]),
        .testTarget(name: "PortalEngineTests", dependencies: ["PortalEngine"]),
        .testTarget(name: "PortalAppTests", dependencies: ["PortalApp"]),
    ]
)
