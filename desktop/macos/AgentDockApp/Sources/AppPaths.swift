import Foundation

struct AppPaths {
    let home: URL
    let appBundle: URL

    init(
        home: URL = FileManager.default.homeDirectoryForCurrentUser,
        appBundle: URL = Bundle.main.bundleURL
    ) {
        self.home = home
        self.appBundle = appBundle
    }

    var binary: URL { appBundle.appendingPathComponent("Contents/Helpers/agentdock") }
    var legacyBundledCloudflared: URL { appBundle.appendingPathComponent("Contents/Helpers/cloudflared") }
    var coreSkillBundle: URL { appBundle.appendingPathComponent("Contents/Resources/core-skills") }
    var appSupport: URL { home.appendingPathComponent("Library/Application Support/AgentDock") }
    var environment: URL { appSupport.appendingPathComponent("agentdock.env") }
    var tunnelEnvironment: URL { appSupport.appendingPathComponent("cloudflared.env") }
    var tunnelTokenStore: URL { appSupport.appendingPathComponent("cloudflare-tunnel-token") }
    var quickTunnelURL: URL { appSupport.appendingPathComponent("quick-tunnel-url.txt") }
    var updateResult: URL { appSupport.appendingPathComponent("update-result.json") }
    var updateServiceState: URL { appSupport.appendingPathComponent("update-services.json") }
    var updateHandoff: URL { appSupport.appendingPathComponent("update-handoff.json") }
    var updateTransaction: URL { appSupport.appendingPathComponent("update/transaction.json") }
    var updateTerminalResult: URL { appSupport.appendingPathComponent("update/result.json") }
    var updateLog: URL { appSupport.appendingPathComponent("update.log") }
    var logs: URL { home.appendingPathComponent("Library/Logs/AgentDock") }
    var workDirectory: URL { home.appendingPathComponent("AgentDock") }
    var stateDirectory: URL { home.appendingPathComponent(".agentdock") }
    var nexusDeviceIdentity: URL {
        stateDirectory.appendingPathComponent("nexus").appendingPathComponent("device.json")
    }
}

enum MCPAppsMode: String, CaseIterable {
    case full
    case compact
    case off
}

enum TraceMode: String, CaseIterable, Identifiable {
    case off, memory, disk

    var id: String { rawValue }

    var title: String {
        switch self {
        case .off: return L10n.text("Off")
        case .memory: return L10n.text("Memory only")
        case .disk: return L10n.text("Memory + disk")
        }
    }
}

struct ServiceConfiguration: Equatable {
    static let editableKeys = [
        "AGENTDOCK_PORT",
        "AGENTDOCK_LOG_LEVEL",
        "AGENTDOCK_MCP_APPS_MODE",
        "AGENTDOCK_BROWSER_ENABLED",
        "AGENTDOCK_BROWSER_CDP_URL",
        "AGENTDOCK_BROWSER_REUSE_EXISTING_CDP",
        "AGENTDOCK_ACP_ENABLED",
        "AGENTDOCK_ACP_PROFILES_JSON",
        "AGENTDOCK_ACP_DEFAULT_PROFILE",
        "AGENTDOCK_TRACE_MODE",
        "AGENTDOCK_TRACE_RETENTION_DAYS",
        "AGENTDOCK_NETWORK_CAPTURE_ENABLED",
        "AGENTDOCK_NETWORK_CAPTURE_MAX",
    ]
    // 旧配置键只用于读取迁移或已停止使用；新版保存时统一清除，避免继续形成双写状态。
    static let removableLegacyKeys: Set<String> = [
        "AGENTDOCK_MCP_APPS_ENABLED",
        "AGENTDOCK_ACP_ALLOWED_ROOTS",
        "AGENTDOCK_ACP_AGENT",
        "AGENTDOCK_ACP_COMMAND",
        "AGENTDOCK_ACP_ARGS_JSON",
        "AGENTDOCK_ACP_ENV_FROM_ENV_JSON",
        "AGENTDOCK_NEXUS_ENDPOINT",
        "AGENTDOCK_NEXUS_TOKEN",
        "AGENTDOCK_HTTP_CAPTURE_ENABLED",
        "AGENTDOCK_HTTP_CAPTURE_MAX",
    ]

    let host: String
    let port: Int
    let publicURL: String?
    let authToken: String
    let oauthPassword: String
    let logLevel: String
    let mcpAppsMode: MCPAppsMode
    let browserEnabled: Bool
    let browserCDPURL: String
    let browserReuseExistingCDP: Bool
    let acpEnabled: Bool
    let acpProfiles: [ACPProfileConfiguration]
    let acpDefaultProfile: String
    let traceMode: TraceMode
    let traceRetentionDays: Int
    /// HTTP 抓包只存内存，开关与保留条数都写进 agentdock.env，下次 Core 启动生效。
    let networkCaptureEnabled: Bool
    let networkCaptureMax: Int

    var healthHost: String {
        switch host {
        case "0.0.0.0", "": return "127.0.0.1"
        case "::", "[::]": return "::1"
        default: return host
        }
    }

    var localMCPURL: URL? { endpoint(path: "/mcp") }
    var healthURL: URL? { endpoint(path: "/healthz") }

    var publicMCPURL: URL? {
        guard let publicURL, !publicURL.isEmpty else { return nil }
        return URL(string: publicURL.trimmingCharacters(in: CharacterSet(charactersIn: "/")) + "/mcp")
    }

    private func endpoint(path: String) -> URL? {
        var components = URLComponents()
        components.scheme = "http"
        components.host = healthHost
        components.port = port
        components.path = path
        return components.url
    }

    static func load(from path: URL) -> ServiceConfiguration? {
        guard let environment = try? ManagedEnvironment.load(from: path) else { return nil }
        let values = environment.values
        let host = values["AGENTDOCK_HOST"] ?? "127.0.0.1"
        guard let port = Int(values["AGENTDOCK_PORT"] ?? "8765"), (1...65535).contains(port) else { return nil }
        let publicURL = values["AGENTDOCK_SERVER_URL"].flatMap { $0.isEmpty ? nil : $0 }
        let acpEnabled = parseBool(values["AGENTDOCK_ACP_ENABLED"])
        guard let mcpAppsMode = parseMCPAppsMode(values) else { return nil }
        guard var acpProfiles = try? ACPDesktopConfiguration.decodeProfiles(values["AGENTDOCK_ACP_PROFILES_JSON"]) else {
            return nil
        }
        var acpDefaultProfile = values["AGENTDOCK_ACP_DEFAULT_PROFILE"]?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if acpProfiles.isEmpty {
            // 旧单 ACP 环境变量只在读取边界迁移；新版保存后会删除这些旧键。
            guard let legacyAgent = ACPAgentPreset.parse(values["AGENTDOCK_ACP_AGENT"] ?? "codex") else {
                return nil
            }
            acpProfiles = [ACPProfileConfiguration(
                id: legacyAgent.rawValue,
                kind: legacyAgent,
                command: values["AGENTDOCK_ACP_COMMAND"] ?? "",
                args: decodeStringArray(values["AGENTDOCK_ACP_ARGS_JSON"]),
                envFromEnv: decodeStringMap(values["AGENTDOCK_ACP_ENV_FROM_ENV_JSON"]),
                // 旧单 ACP 没有 Profile 级开关；迁移后保持“已配置”，只由全局开关控制是否启用。
                enabled: true
            )]
            acpDefaultProfile = legacyAgent.rawValue
        } else if acpDefaultProfile.isEmpty {
            acpDefaultProfile = acpProfiles.first(where: \.enabled)?.id ?? acpProfiles[0].id
        }
        guard acpProfiles.contains(where: { $0.id == acpDefaultProfile }) else {
            return nil
        }
        let rawTraceMode = values["AGENTDOCK_TRACE_MODE"]?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
        let traceMode = rawTraceMode.isEmpty ? .disk : TraceMode(rawValue: rawTraceMode) ?? .off
        let configuredRetention = Int(values["AGENTDOCK_TRACE_RETENTION_DAYS"]?.trimmingCharacters(in: .whitespacesAndNewlines) ?? "") ?? 0
        let traceRetentionDays = (0...30).contains(configuredRetention) ? configuredRetention : 0
        // 未知/越界的抓包配置回退到默认值；Core 启动时会严格校验，UI 不放大错误。
        let networkCaptureEnabled = parseBool(values["AGENTDOCK_NETWORK_CAPTURE_ENABLED"])
        let networkCaptureMax = Int(values["AGENTDOCK_NETWORK_CAPTURE_MAX"] ?? "200") ?? 200
        return ServiceConfiguration(
            host: host,
            port: port,
            publicURL: publicURL,
            authToken: values["AGENTDOCK_AUTH_TOKEN"] ?? "",
            oauthPassword: values["AGENTDOCK_OAUTH_PASSWORD"] ?? "",
            logLevel: normalizedLogLevel(values["AGENTDOCK_LOG_LEVEL"] ?? "info"),
            mcpAppsMode: mcpAppsMode,
            browserEnabled: parseBool(values["AGENTDOCK_BROWSER_ENABLED"]),
            browserCDPURL: values["AGENTDOCK_BROWSER_CDP_URL"] ?? "",
            browserReuseExistingCDP: parseBool(values["AGENTDOCK_BROWSER_REUSE_EXISTING_CDP"]),
            acpEnabled: acpEnabled,
            acpProfiles: acpProfiles,
            acpDefaultProfile: acpDefaultProfile,
            traceMode: traceMode,
            traceRetentionDays: traceRetentionDays,
            networkCaptureEnabled: networkCaptureEnabled,
            networkCaptureMax: (1...2000).contains(networkCaptureMax) ? networkCaptureMax : 200
        )
    }

    static func normalizedLogLevel(_ raw: String) -> String {
        let value = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return value == "warning" ? "warn" : (value.isEmpty ? "info" : value)
    }

    private static func parseMCPAppsMode(_ values: [String: String]) -> MCPAppsMode? {
        if let raw = values["AGENTDOCK_MCP_APPS_MODE"]?.trimmingCharacters(in: .whitespacesAndNewlines),
           !raw.isEmpty {
            return MCPAppsMode(rawValue: raw.lowercased())
        }
        return parseBool(values["AGENTDOCK_MCP_APPS_ENABLED"], defaultValue: true) ? .full : .off
    }

    private static func decodeStringArray(_ raw: String?) -> [String] {
        guard let raw, let data = raw.data(using: .utf8),
              let values = try? JSONDecoder().decode([String].self, from: data) else {
            return []
        }
        return values
    }

    private static func decodeStringMap(_ raw: String?) -> [String: String]? {
        guard let raw, let data = raw.data(using: .utf8),
              let values = try? JSONDecoder().decode([String: String].self, from: data),
              !values.isEmpty else {
            return nil
        }
        return values
    }

    private static func parseBool(_ raw: String?, defaultValue: Bool = false) -> Bool {
        switch raw?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "1", "true", "yes", "on": return true
        case "0", "false", "no", "off": return false
        default: return defaultValue
        }
    }
}

typealias RuntimeConfiguration = ServiceConfiguration

/// 一条 nexus 设备身份。凭据文件 v2 的 identities 列表项与 v1 的单条记录
/// 都会归一化成这个结构，界面因此只需要面对一种条目形状。
struct NexusDeviceIdentity: Identifiable, Equatable {
    /// 条目 id，形如 nx_ + 12 位小写 hex。
    let id: String
    /// 本地昵称；为空时界面退回展示 endpoint。
    let alias: String
    let endpoint: String
    let nodeID: String
    let deviceID: String
    /// Device Token 是否已落盘；界面只关心有没有，不接触 Token 本身。
    let deviceTokenStored: Bool
    let serverEdition: String
    let serverVersion: String
    let protocolVersion: String
    let contractVersion: String
    /// 是否是当前默认 nexus。凭据文件只会有一条为 true。
    var isActive: Bool

    /// 列表标题：优先昵称，其次 endpoint。
    var displayName: String {
        let trimmed = alias.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? endpoint : trimmed
    }
}

struct NexusDeviceStatus {
    let paired: Bool
    /// 默认 nexus 的 endpoint；未配对时为空。
    let endpoint: String
    /// 默认 nexus 的 node_id；未配对时为空。
    let nodeID: String
    /// 默认 nexus 的 Device Token 是否已落盘。
    let deviceTokenStored: Bool
    let error: String?
    /// 全部已配对的 nexus 条目，按凭据文件里的顺序排列。
    let identities: [NexusDeviceIdentity]
    /// 默认 nexus 的 id；未配对时为 nil。
    let activeID: String?

    /// 默认 nexus 条目。凭据文件里的 active 指向不存在的条目时退回第一条。
    var activeIdentity: NexusDeviceIdentity? {
        identities.first(where: \.isActive) ?? identities.first
    }

    static let empty = NexusDeviceStatus(
        paired: false,
        endpoint: "",
        nodeID: "",
        deviceTokenStored: false,
        error: nil,
        identities: [],
        activeID: nil
    )

    static func load(from path: URL) -> NexusDeviceStatus {
        guard FileManager.default.fileExists(atPath: path.path) else { return .empty }
        do {
            let file = try JSONDecoder().decode(NexusDeviceFile.self, from: Data(contentsOf: path))
            let identities = parseIdentities(file)
            guard !identities.isEmpty else {
                throw ValidationError(L10n.text("Device identity file is invalid. Pair again."))
            }
            // active 缺失或指向已删除的条目时，第一条即为默认，避免出现没有默认项的列表。
            let requested = (file.active ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let activeID = identities.first(where: { $0.id == requested })?.id ?? identities[0].id
            let resolved = identities.map { identity in
                var copy = identity
                copy.isActive = identity.id == activeID
                return copy
            }
            let active = resolved.first(where: \.isActive) ?? resolved[0]
            return NexusDeviceStatus(
                paired: true,
                endpoint: active.endpoint,
                nodeID: active.nodeID,
                deviceTokenStored: active.deviceTokenStored,
                error: nil,
                identities: resolved,
                activeID: active.id
            )
        } catch {
            return NexusDeviceStatus(
                paired: false,
                endpoint: "",
                nodeID: "",
                deviceTokenStored: false,
                error: L10n.format("Unable to read device identity: %@", error.localizedDescription),
                identities: [],
                activeID: nil
            )
        }
    }

    /// 把 v1 单条记录与 v2 identities 列表统一成条目数组。
    /// 缺少凭据字段的条目会被丢弃：文件由 Core 原子写入，残缺条目说明写入过程被打断。
    private static func parseIdentities(_ file: NexusDeviceFile) -> [NexusDeviceIdentity] {
        let records: [NexusDeviceIdentityRecord]
        if let list = file.identities {
            records = list
        } else if let endpoint = file.endpoint, !endpoint.isEmpty {
            // v1 文件只有一条记录且没有 id，用 endpoint+node_id 派生稳定 id，
            // 这样文件升级到 v2 之前界面也能展示与操作这一条。
            records = [NexusDeviceIdentityRecord(
                id: nil,
                alias: nil,
                endpoint: endpoint,
                nodeID: file.nodeID,
                deviceID: file.deviceID,
                deviceToken: file.deviceToken,
                serverEdition: nil,
                serverVersion: nil,
                protocolVersion: nil,
                contractVersion: nil
            )]
        } else {
            return []
        }

        var identities: [NexusDeviceIdentity] = []
        for record in records {
            let endpoint = (record.endpoint ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let nodeID = (record.nodeID ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let deviceID = (record.deviceID ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let deviceToken = (record.deviceToken ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            guard !endpoint.isEmpty, !nodeID.isEmpty, !deviceID.isEmpty, !deviceToken.isEmpty else { continue }
            identities.append(NexusDeviceIdentity(
                id: normalizedID(record.id) ?? syntheticID(endpoint: endpoint, nodeID: nodeID),
                alias: (record.alias ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
                endpoint: endpoint,
                nodeID: nodeID,
                deviceID: deviceID,
                deviceTokenStored: true,
                serverEdition: (record.serverEdition ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
                serverVersion: (record.serverVersion ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
                protocolVersion: (record.protocolVersion ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
                contractVersion: (record.contractVersion ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
                isActive: false
            ))
        }
        return identities
    }

    /// 只接受 nx_ + 12 位小写 hex 的 id；不合规的 id 退回合成 id。
    private static func normalizedID(_ raw: String?) -> String? {
        let id = (raw ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard id.hasPrefix("nx_"), id.count == 15 else { return nil }
        let suffix = id.dropFirst(3)
        guard suffix.allSatisfy({ $0.isHexDigit && !$0.isUppercase }) else { return nil }
        return id
    }

    /// 由 endpoint+node_id 派生稳定且合法的 nx_ id（FNV-1a 64 位取前 12 位十六进制）。
    private static func syntheticID(endpoint: String, nodeID: String) -> String {
        var hash: UInt64 = 0xcbf2_9ce4_8422_2325
        for byte in Array("\(endpoint)|\(nodeID)".utf8) {
            hash ^= UInt64(byte)
            hash = hash &* 0x0000_0100_0000_01B3
        }
        let hex = String(hash, radix: 16, uppercase: false)
        let padded = String(repeating: "0", count: max(0, 12 - hex.count)) + hex
        return "nx_" + String(padded.suffix(12))
    }
}

/// 凭据文件结构。v1 是单条扁平记录，v2 是 active + identities 列表，
/// 两种版本共用一个解码器，缺失字段一律当作 nil。
private struct NexusDeviceFile: Decodable {
    let version: Int?
    let active: String?
    let identities: [NexusDeviceIdentityRecord]?
    let endpoint: String?
    let nodeID: String?
    let deviceID: String?
    let deviceToken: String?

    private enum CodingKeys: String, CodingKey {
        case version
        case active
        case identities
        case endpoint
        case nodeID = "node_id"
        case deviceID = "device_id"
        case deviceToken = "device_token"
    }
}

private struct NexusDeviceIdentityRecord: Decodable {
    let id: String?
    let alias: String?
    let endpoint: String?
    let nodeID: String?
    let deviceID: String?
    let deviceToken: String?
    let serverEdition: String?
    let serverVersion: String?
    let protocolVersion: String?
    let contractVersion: String?

    private enum CodingKeys: String, CodingKey {
        case id
        case alias
        case endpoint
        case nodeID = "node_id"
        case deviceID = "device_id"
        case deviceToken = "device_token"
        case serverEdition = "server_edition"
        case serverVersion = "server_version"
        case protocolVersion = "protocol_version"
        case contractVersion = "contract_version"
    }
}
