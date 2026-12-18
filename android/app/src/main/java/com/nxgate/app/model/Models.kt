package com.nxgate.app.model

data class ServerProfile(
    val id: String,
    val name: String,
    val host: String,
    val port: Int,
    val path: String,
    val username: String,
    val password: String,
    val isTls: Boolean = false,
    val allowInsecureTls: Boolean = false,
    val latencyMs: Int = 0,
    val isOnline: Boolean = false,
    val exitIp: String = "",
    val ipType: String = "",
    val ispName: String = "",
    val unlockStatus: String = "",
    val downSpeedStr: String = "0.0 Mb/s",
    val totalTrafficStr: String = "0.0 Mb",
    val activeConns: Int = 0,
    val orderIndex: Int = 0
) {
    val baseUrl: String
        get() {
            var rawHost = host.trim()
            var scheme = if (isTls) "https" else "http"
            if (rawHost.startsWith("http://", ignoreCase = true)) {
                scheme = "http"
                rawHost = rawHost.substring(7)
            } else if (rawHost.startsWith("https://", ignoreCase = true)) {
                scheme = "https"
                rawHost = rawHost.substring(8)
            }
            rawHost = rawHost.trim('/')
            var finalPort = port
            if (rawHost.contains(":")) {
                val parts = rawHost.split(":")
                rawHost = parts[0]
                val p = parts.getOrNull(1)?.toIntOrNull()
                if (p != null && p > 0) {
                    finalPort = p
                }
            }
            val cleanPath = path.trim().trim('/')
            return if (cleanPath.isNotEmpty()) {
                "$scheme://$rawHost:$finalPort/$cleanPath"
            } else {
                "$scheme://$rawHost:$finalPort"
            }
        }
}

data class ClusterSummary(
    val onlineCount: Int = 0,
    val offlineCount: Int = 0,
    val downSpeedStr: String = "0 B/s",
    val upSpeedStr: String = "0 B/s",
    val todayTrafficStr: String = "0 B"
)

enum class SpeedUnit {
    MB_S,
    MBPS,
    KB_S
}

data class LiveTrafficInfo(
    val downloadSpeedBps: Long = 0,
    val uploadSpeedBps: Long = 0,
    val totalDownloadBytes: Long = 0,
    val totalUploadBytes: Long = 0,
    val activeConnections: Int = 0
) {
    fun formattedDownSpeed(unit: SpeedUnit = SpeedUnit.MBPS): String {
        return when (unit) {
            SpeedUnit.MBPS -> {
                val mbps = (downloadSpeedBps * 8.0) / 1_000_000.0
                if (mbps >= 1.0) "%.2f Mb/s".format(mbps) else "%.1f Kb/s".format((downloadSpeedBps * 8.0) / 1_000.0)
            }
            SpeedUnit.MB_S -> {
                val mBps = downloadSpeedBps / (1024.0 * 1024.0)
                if (mBps >= 1.0) "%.2f MB/s".format(mBps) else "%.1f KB/s".format(downloadSpeedBps / 1024.0)
            }
            SpeedUnit.KB_S -> {
                "%.1f KB/s".format(downloadSpeedBps / 1024.0)
            }
        }
    }

    fun formattedUpSpeed(unit: SpeedUnit = SpeedUnit.MBPS): String {
        return when (unit) {
            SpeedUnit.MBPS -> {
                val mbps = (uploadSpeedBps * 8.0) / 1_000_000.0
                if (mbps >= 1.0) "%.2f Mb/s".format(mbps) else "%.1f Kb/s".format((uploadSpeedBps * 8.0) / 1_000.0)
            }
            SpeedUnit.MB_S -> {
                val mBps = uploadSpeedBps / (1024.0 * 1024.0)
                if (mBps >= 1.0) "%.2f MB/s".format(mBps) else "%.1f KB/s".format(uploadSpeedBps / 1024.0)
            }
            SpeedUnit.KB_S -> {
                "%.1f KB/s".format(uploadSpeedBps / 1024.0)
            }
        }
    }

    val downSpeedMbStr: String
        get() {
            val mbps = (downloadSpeedBps * 8.0) / 1_000_000.0
            return if (mbps >= 0.05) "%.2f Mb/s".format(mbps) else "0.0 Mb/s"
        }

    val upSpeedMbStr: String
        get() {
            val mbps = (uploadSpeedBps * 8.0) / 1_000_000.0
            return if (mbps >= 0.05) "%.2f Mb/s".format(mbps) else "0.0 Mb/s"
        }

    val totalTrafficGbStr: String
        get() {
            val totalBytes = totalDownloadBytes + totalUploadBytes
            val gb = (totalBytes * 8.0) / 1_000_000_000.0
            return if (gb >= 1.0) "%.2f Gb".format(gb) else "%.1f Mb".format((totalBytes * 8.0) / 1_000_000.0)
        }

    val totalDownloadStr: String
        get() = formatBytes(totalDownloadBytes)

    val totalUploadStr: String
        get() = formatBytes(totalUploadBytes)

    val totalCombinedStr: String
        get() = formatBytes(totalDownloadBytes + totalUploadBytes)

    companion object {
        fun formatBytes(bytes: Long): String {
            if (bytes <= 0) return "0.0 B"
            val b = bytes.toDouble()
            return when {
                b >= 1024.0 * 1024.0 * 1024.0 * 1024.0 -> "%.2f TB".format(b / (1024.0 * 1024.0 * 1024.0 * 1024.0))
                b >= 1024.0 * 1024.0 * 1024.0 -> "%.2f GB".format(b / (1024.0 * 1024.0 * 1024.0))
                b >= 1024.0 * 1024.0 -> "%.2f MB".format(b / (1024.0 * 1024.0))
                b >= 1024.0 -> "%.1f KB".format(b / 1024.0)
                else -> "$bytes B"
            }
        }
    }
}

data class ServerStatusData(
    val masterGateway: MasterGatewayInfo,
    val traffic: LiveTrafficInfo,
    val tunnels: List<TunnelItem> = emptyList()
)

data class MasterGatewayInfo(
    val devName: String = "tun0",
    val nodeName: String = "未连接",
    val nodeIp: String = "",
    val country: String = "",
    val countryLong: String = "",
    val latencyMs: Int = 0,
    val uptimeStr: String = "0秒",
    val status: String = "未连接",
    val isConnected: Boolean = false,
    val isZeroTun: Boolean = false,
    val driverMode: String = "kernel",
    val isFavorite: Boolean = false
)

data class AvailableOutbound(
    val port: Int,
    val addr: String,
    val label: String,
    val isDefault: Boolean = false,
    val authEnabled: Boolean? = null,
    val tunnelCount: Int? = null,
    val groupCount: Int? = null
)

data class SingBoxOverviewData(
    val nodes: List<InboundProtocolItem>,
    val availableOutbounds: List<AvailableOutbound>
)

data class TunnelItem(
    val id: String,
    val devName: String,
    val devIndex: Int = 0,
    val status: String = "connected",
    val latencyMs: Int = 0,
    val nodeId: String = "",
    val nodeIp: String = "",
    val nodePort: Int = 443,
    val country: String = "",
    val countryLong: String = "",
    val uptimeSeconds: Long = 0,
    val throughputBps: Long = 0,
    val isUserland: Boolean = false,
    val isFavorite: Boolean = false,
    val isResidential: Boolean = false,
    val isHosting: Boolean = false,
    val riskScore: Float = -1.0f,
    val riskLevel: String = "unknown",
    val riskLabel: String = "",
    val openai: String = "unknown",
    val claude: String = "unknown",
    val gemini: String = "unknown",
    val netflix: String = "unknown"
) {
    val isMaster: Boolean
        get() = devIndex == 0 || devName == "tun0" || id == "primary-userland"

    val modeBadge: String
        get() = if (isUserland || devName.startsWith("sstp")) "[免TUN]" else "[内核TUN]"

    val title: String
        get() = "$devName $modeBadge ${if (isMaster) "(系统主网关出口)" else "(并发独立出口)"} • 延迟${if (latencyMs > 0) "${latencyMs}ms" else "就绪"}"

    val subtitle: String
        get() {
            val c = if (country.isNotEmpty()) "$country 出口 " else ""
            val tp = if (throughputBps > 0) "• 吞吐 %.1f Mb/s".format(throughputBps / 1000000.0) else ""
            val hours = uptimeSeconds / 3600
            val mins = (uptimeSeconds % 3600) / 60
            val up = if (hours > 0) "${hours}h${mins}m" else "${mins}m"
            val res = if (isResidential) " [住宅]" else if (isHosting) " [机房]" else ""
            val risk = if (riskScore >= 0) " [评分: %.1f]".format(riskScore) else ""
            return "$c($nodeIp)$res$risk • 运行 $up $tp"
        }
}

data class PortRuleItem(
    val port: Int,
    val enabled: Boolean = true,
    val policy: String = "round_robin", // "round_robin", "least_rtt", "interval", "random"
    val intervalSeconds: Int = 300,
    val authMode: String = "random", // "none", "random", "custom"
    val authUser: String = "",
    val authPass: String = "",
    val boundTunnelIds: List<String> = emptyList(),
    val boundGroupIds: List<String> = emptyList()
) {
    val policyDisplay: String
        get() = when (policy) {
            "round_robin" -> "轮询"
            "least_rtt" -> "最低延迟 (Least-RTT)"
            "interval" -> "定时轮换 ${intervalSeconds}秒"
            "random" -> "随机"
            else -> policy
        }

    val authDisplay: String
        get() = when (authMode) {
            "random" -> "随机账密"
            "custom" -> "自定义账密"
            "none" -> "免密直连"
            else -> authMode
        }

    val bindingDisplay: String
        get() = when {
            boundGroupIds.isNotEmpty() -> "绑定 ${boundGroupIds.size} 个自适应组"
            boundTunnelIds.isNotEmpty() -> "绑定 ${boundTunnelIds.size} 个指定隧道"
            else -> "绑定全部健康隧道"
        }

    val title: String
        get() = "端口 $port ${if (enabled) "已启用" else "已停用"}"

    val subtitle: String
        get() = "策略：$policyDisplay；鉴权：$authDisplay；$bindingDisplay"
}

data class GroupDiagnostics(
    val totalPool: Int = 0,
    val afterBlacklist: Int = 0,
    val afterCountry: Int = 0,
    val afterIpType: Int = 0,
    val afterUnlock: Int = 0,
    val afterBusy: Int = 0,
    val attempted: Int = 0,
    val dialFailed: Int = 0,
    val bottleneck: String = ""
)

data class DynamicGroupCard(
    val id: String,
    val name: String,
    val enabled: Boolean = true,
    val isSystem: Boolean = false,
    val country: String = "",
    val ipType: String = "all", // "all", "residential", "hosting"
    val purityLevel: String = "any", // "any", "pure_residential", "clean", "datacenter"
    val connectMode: String = "any", // "any", "zero_tun", "kernel"
    val unlockFilter: String = "none", // "none", "connectivity", "ai", "streaming", "all"
    val sortBy: String = "latency", // "latency", "speed", "score"
    val targetCount: Int = 1,
    val intervalMinutes: Int = 30,
    val activeTunnelIds: List<String> = emptyList(),
    val fallbackPolicy: String = "none",
    val inFallback: Boolean = false,
    val fallbackReason: String = "",
    val diagnostics: GroupDiagnostics? = null
) {
    val title: String
        get() = name

    val description: String
        get() {
            val c = if (country.isNotEmpty()) (if (country.equals("FAVORITES", true)) "我的收藏池" else country) else "全部国家"
            val ip = when (ipType) {
                "residential" -> "住宅宽带"
                "hosting" -> "机房托管"
                else -> "全部网络"
            }
            val purity = when (purityLevel) {
                "pure_residential" -> "极度纯净家宽(评分<=15)"
                "clean" -> "清洁低风险(评分<=35)"
                "datacenter" -> "高速机房"
                else -> "不限纯净度"
            }
            val mode = when (connectMode) {
                "zero_tun" -> "免TUN直连"
                "kernel" -> "内核TUN"
                else -> "智能自适应"
            }
            val ul = when (unlockFilter) {
                "ai" -> "智能服务全通过"
                "connectivity" -> "网页 204 真实连通"
                "streaming" -> "流媒体全通过"
                "all" -> "智能与流媒体全解"
                else -> "不限"
            }
            val fb = when (fallbackPolicy) {
                "favorites" -> "收藏组"
                "auto_low_latency" -> "最低延迟"
                "auto_speed" -> "最高带宽"
                "none" -> "关闭"
                else -> fallbackPolicy
            }
            return "国家目标：$c\n网络与纯净：$ip • $purity • $mode\n解锁要求：$ul；兜底级联：$fb\n维持数量：$targetCount 个并发，评估周期：$intervalMinutes 分钟"
        }
}

data class InboundProtocolItem(
    val id: String,
    val name: String,
    val protocol: String,
    val port: Int,
    val outbound: String,
    val outboundPort: Int = 0,
    val outboundLabel: String = "",
    val outboundAuthEnabled: Boolean? = null,
    val outboundTunnelCount: Int? = null,
    val outboundGroupCount: Int? = null,
    val uuid: String = "",
    val password: String = "",
    val shareUrl: String = ""
) {
    val title: String
        get() = "入站协议: $protocol (外部端口 $port)"

    val subtitle: String
        get() {
            val ob = if (outboundLabel.isNotEmpty()) outboundLabel else (if (outbound == "direct") "直连出口 (VPS 本机原生网络)" else "出口指向: $outbound")
            return "外部端口 $port • $ob"
        }
}

data class NodeCandidate(
    val id: String,
    val ip: String,
    val port: Int,
    val countryShort: String,
    val countryLong: String = "",
    val latencyMs: Int = 0,
    val isp: String = "",
    val score: Int = 0,
    val speedBps: Long = 0,
    val ipType: String = "unknown",
    val isFavorite: Boolean = false,
    val isResidential: Boolean = false,
    val isHosting: Boolean = false,
    val riskScore: Float = -1.0f,
    val riskLevel: String = "unknown",
    val riskLabel: String = "",
    val sstpPort: Int = 0,
    val openai: String = "unknown",
    val claude: String = "unknown",
    val gemini: String = "unknown",
    val google: String = "unknown",
    val netflix: String = "unknown",
    val inActivePool: Boolean = true
) {
    val title: String
        get() = "${countryLong}节点 $ip 延迟${if (latencyMs > 0) "${latencyMs}ms" else "待测"}"

    val speedMbStr: String
        get() = "%.1f Mb/s".format(speedBps / 1000000.0)

    val ipTypeDisplay: String
        get() = when {
            isResidential || ipType == "residential" -> "原生家宽"
            isHosting || ipType == "hosting" || ipType == "datacenter" -> "机房托管"
            else -> "普通网络"
        }

    val riskDisplay: String
        get() = if (riskScore >= 0) "评分: %.1f (${riskLabel.ifEmpty { riskLevel }})".format(riskScore) else "待评"

    val sstpDisplay: String
        get() = if (sstpPort > 0) " [免TUN: $sstpPort]" else ""

    val unlockDisplay: String
        get() {
            val aiOk = openai == "unlocked" && claude == "unlocked" && gemini == "unlocked"
            return if (aiOk && netflix == "unlocked") {
                "智能服务与流媒体全通过"
            } else if (aiOk) {
                "三大智能服务全通过"
            } else if (openai == "unlocked") {
                "通义与双子通过，克劳德阻断"
            } else {
                "部分受阻"
            }
        }

    val description: String
        get() = "运营商：${isp.ifEmpty { "骨干运营商" }}，信誉评分 $score\n属性：$ipTypeDisplay$sstpDisplay，风险：$riskDisplay，速度 $speedMbStr\n实测解锁：$unlockDisplay"
}

data class BlacklistRecord(
    val nodeId: String,
    val ip: String,
    val country: String,
    val reason: String,
    val isPermanent: Boolean = false,
    val scope: String = "node"
)

data class SystemLogEntry(
    val timestamp: String = "",
    val level: String = "INFO",
    val module: String = "System",
    val message: String = ""
) {
    val formatted: String
        get() {
            val t = if (timestamp.length >= 19) timestamp.substring(11, 19) else timestamp
            val timePart = if (t.isNotEmpty()) "[$t] " else ""
            return "$timePart[$level] [$module] $message"
        }
}

sealed class ServerSseEvent {
    data class StatusUpdate(val status: ServerStatusData) : ServerSseEvent()
    data class LogEntry(val log: SystemLogEntry) : ServerSseEvent()
    data class RawEvent(val type: String, val data: String) : ServerSseEvent()
    data object Connected : ServerSseEvent()
    data class Error(val error: Throwable?) : ServerSseEvent()
}

data class ServerUpdateCheck(
    val ok: Boolean = false,
    val currentVersion: String = "",
    val latestVersion: String = "",
    val hasUpdate: Boolean = false,
    val releaseName: String = "",
    val releaseNotes: String = "",
    val publishedAt: String = "",
    val error: String = ""
)

data class ServerUpdateStatus(
    val inProgress: Boolean = false,
    val step: String = "",
    val version: String = "",
    val error: String = ""
)

data class ServerSettingsDTO(
    val uiPort: Int = 8787,
    val uiPath: String = "enter",
    val uiUsername: String = "admin",
    val uiPassword: String = "",
    val subToken: String = "",
    val subHost: String = "",
    val ageEncryptEnabled: Boolean = false,
    val agePublicKey: String = "",
    val proxyPort: Int = 7928,
    val proxyUser: String = "",
    val proxyPass: String = "",
    val nodeHotPoolSize: Int = 250,
    val nodeStoreMaxSize: Int = 600,
    val nodeMinPerCountry: Int = 3,
    val nodeMajorCountryCap: Int = 40,
    val autoRotateMinutes: Int = 0,
    val autoRotateIPType: String = "",
    val discoveryCountries: List<String> = emptyList(),
    val telegramBotToken: String = "",
    val telegramChatID: String = ""
)

data class AgeKeyGenerationResult(
    val ok: Boolean = false,
    val type: String = "x25519",
    val secretKey: String = "",
    val publicKey: String = "",
    val error: String = ""
)

data class NodeDeepProbeResult(
    val nodeId: String,
    val ip: String = "",
    val port: Int = 0,
    val proto: String = "",
    val countryShort: String = "",
    val status: String = "pending", // pending, running, ok, partial, failed, cancelled
    val driver: String = "",
    val tcpReachable: Boolean = false,
    val tcpLatencyMs: Int = 0,
    val tunnelConnected: Boolean = false,
    val egressReachable: Boolean = false,
    val egressLatencyMs: Int = 0,
    val sstpPort: Int = 0,
    val openai: String = "unknown",
    val claude: String = "unknown",
    val gemini: String = "unknown",
    val google: String = "unknown",
    val cloudflare: String = "unknown",
    val netflix: String = "unknown",
    val isProbed: Boolean = false,
    val throughputBps: Long = 0,
    val error: String = ""
)

data class NodeDeepProbeJob(
    val jobId: String,
    val status: String = "running",
    val total: Int = 0,
    val completed: Int = 0,
    val results: List<NodeDeepProbeResult> = emptyList()
)
