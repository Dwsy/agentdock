import Darwin
import Foundation

struct EditableServiceSettings {
    let port: Int
    let logLevel: String
    let mcpAppsMode: MCPAppsMode
    let traceMode: TraceMode
    let traceRetentionDays: Int
    let networkCaptureEnabled: Bool
    let networkCaptureMax: Int

    init(
        port: Int,
        logLevel: String,
        mcpAppsMode: MCPAppsMode,
        traceMode: TraceMode,
        traceRetentionDays: Int,
        networkCaptureEnabled: Bool,
        networkCaptureMax: Int
    ) {
        self.port = port
        self.logLevel = logLevel
        self.mcpAppsMode = mcpAppsMode
        self.traceMode = traceMode
        self.traceRetentionDays = traceRetentionDays
        self.networkCaptureEnabled = networkCaptureEnabled
        self.networkCaptureMax = networkCaptureMax
    }

    func validated() throws -> EditableServiceSettings {
        try ServicePortValidation.validate(port)
        guard (0...30).contains(traceRetentionDays) else {
            throw ValidationError(L10n.text("Trace retention must be between 0 and 30 days. Use 0 for indefinite retention."))
        }
        // 与 Go 侧 AGENTDOCK_NETWORK_CAPTURE_MAX 的边界保持一致，避免写进 env 的值
        // 在 Core 启动时才报错。
        guard (1...2000).contains(networkCaptureMax) else {
            throw ValidationError(L10n.text("Network capture entries must be between 1 and 2000."))
        }
        let normalizedLogLevel = ServiceConfiguration.normalizedLogLevel(logLevel)
        guard ["debug", "info", "warn", "error"].contains(normalizedLogLevel) else {
            throw ValidationError(L10n.text("Log level must be debug, info, warn, or error."))
        }

        return EditableServiceSettings(
            port: port,
            logLevel: normalizedLogLevel,
            mcpAppsMode: mcpAppsMode,
            traceMode: traceMode,
            traceRetentionDays: traceRetentionDays,
            networkCaptureEnabled: networkCaptureEnabled,
            networkCaptureMax: networkCaptureMax
        )
    }
}

final class ServiceConfigurationController {
    private let service: ServiceController
    private let fileManager = FileManager.default

    init(service: ServiceController) {
        self.service = service
    }

    /// 只落盘配置，不重启 Core：用户可能正在跑任务，重启由用户显式触发。
    func apply(_ requested: EditableServiceSettings) async throws {
        let settings = try requested.validated()
        try await writeConfiguration(settings)
    }

    private func writeConfiguration(_ settings: EditableServiceSettings) async throws {
        let environmentURL = service.paths.environment
        _ = try readPrivateRegularFile(environmentURL)
        let environment = try ManagedEnvironment.load(from: environmentURL)
        var replacements = [
            "AGENTDOCK_PORT": String(settings.port),
            "AGENTDOCK_LOG_LEVEL": settings.logLevel,
            "AGENTDOCK_MCP_APPS_MODE": settings.mcpAppsMode.rawValue,
            "AGENTDOCK_NETWORK_CAPTURE_ENABLED": settings.networkCaptureEnabled ? "true" : "false",
            "AGENTDOCK_NETWORK_CAPTURE_MAX": String(settings.networkCaptureMax),
        ]
        let traceModeKey = "AGENTDOCK_TRACE_MODE"
        let traceRetentionKey = "AGENTDOCK_TRACE_RETENTION_DAYS"
        // Leave absent defaults to Core. Explicit values, including older 3-day
        // assignments with no provenance marker, remain editable overrides.
        if settings.traceMode != .disk || environment.values[traceModeKey] != nil {
            replacements[traceModeKey] = settings.traceMode.rawValue
        }
        if settings.traceRetentionDays != 0 || environment.values[traceRetentionKey] != nil {
            replacements[traceRetentionKey] = String(settings.traceRetentionDays)
        }
        let updatedData = try environment.dataByUpdating(replacements, removing: ServiceConfiguration.removableLegacyKeys)
        try await service.runInBackground {
            try self.writePrivateAtomically(updatedData, to: environmentURL)
        }
    }

    private func readPrivateRegularFile(_ url: URL) throws -> Data {
        let values = try url.resourceValues(forKeys: [.isRegularFileKey, .isSymbolicLinkKey])
        guard values.isRegularFile == true, values.isSymbolicLink != true else {
            throw ValidationError(L10n.text("AgentDock configuration must be a regular file, not a symbolic link."))
        }
        let attributes = try fileManager.attributesOfItem(atPath: url.path)
        if let owner = attributes[.ownerAccountID] as? NSNumber,
           owner.uint32Value != getuid() {
            throw ValidationError(L10n.text("AgentDock configuration file does not belong to the current user."))
        }
        if let permissions = attributes[.posixPermissions] as? NSNumber,
           permissions.intValue & 0o077 != 0 {
            throw ValidationError(L10n.text("AgentDock configuration file permissions are too broad. Restore them to 0600 first."))
        }
        return try Data(contentsOf: url)
    }

    private func writePrivateAtomically(_ data: Data, to url: URL) throws {
        let directory = url.deletingLastPathComponent()
        try fileManager.createDirectory(at: directory, withIntermediateDirectories: true)
        let temporary = directory.appendingPathComponent(".\(url.lastPathComponent).tmp.\(UUID().uuidString)")
        defer { try? fileManager.removeItem(at: temporary) }
        guard fileManager.createFile(
            atPath: temporary.path,
            contents: data,
            attributes: [.posixPermissions: 0o600]
        ) else {
            throw ValidationError(L10n.text("Unable to create the temporary AgentDock configuration file."))
        }
        try fileManager.setAttributes([.posixPermissions: 0o600], ofItemAtPath: temporary.path)
        if Darwin.rename(temporary.path, url.path) != 0 {
            throw ValidationError(L10n.format(
                "Unable to atomically replace AgentDock configuration: %@",
                String(cString: strerror(errno))
            ))
        }
    }
}
