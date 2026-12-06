package com.nxgate.app.data

import com.nxgate.app.model.DynamicGroupCard
import com.nxgate.app.model.GroupDiagnostics
import com.nxgate.app.model.MasterGatewayInfo
import com.nxgate.app.model.NodeDeepProbeJob
import com.nxgate.app.model.NodeDeepProbeResult
import com.nxgate.app.model.TunnelItem
import org.json.JSONObject

internal fun parseTunnelItem(obj: JSONObject, index: Int): TunnelItem {
    val id = obj.optString("id", "tun-$index")
    val devName = obj.optString("dev_name", "tun$index")
    val devIndex = obj.optInt("dev_index", index)
    val tStatus = obj.optString("status", "connected")
    val uptime = obj.optLong("uptime", 0)
    val nodeObj = obj.optJSONObject("node")
    val nodeId = nodeObj?.optString("id", "") ?: ""
    val ip = nodeObj?.optString("ip", "") ?: ""
    val port = nodeObj?.optInt("port", 443) ?: 443
    val isFav = nodeObj?.optBoolean("is_favorite", false) ?: false
    val cShort = nodeObj?.optString("country_short", "") ?: ""
    val cLong = nodeObj?.optString("country_long", "") ?: ""
    val country = if (cShort.isNotEmpty()) cShort else (if (cLong.isNotEmpty()) cLong else "JP")

    val latFromObj = if (obj.has("latency_ms")) obj.optInt("latency_ms", 0) else 0
    val latFromNode = if (nodeObj != null && nodeObj.has("latency_ms")) nodeObj.optInt("latency_ms", 0) else 0
    val pingFromNode = nodeObj?.optInt("ping", 0) ?: 0
    val latency = when {
        latFromObj > 0 -> latFromObj
        latFromNode > 0 -> latFromNode
        pingFromNode > 0 -> pingFromNode
        else -> 0
    }

    val unlockObj = obj.optJSONObject("unlock")
    val throughputBps = unlockObj?.optLong("throughput_bytes_per_sec", 0)?.takeIf { it > 0 }
        ?: unlockObj?.optLong("throughput_bps", 0) ?: 0

    val isUserland = obj.optBoolean("is_userland", false) || devName.startsWith("sstp")
    val isResidential = nodeObj?.optBoolean("is_residential", false) ?: false
    val isHosting = nodeObj?.optBoolean("is_hosting", false) ?: (nodeObj?.optString("ip_type") == "hosting" || nodeObj?.optString("ip_type") == "datacenter")
    val riskScore = nodeObj?.optDouble("risk_score", -1.0)?.toFloat() ?: -1.0f
    val riskLevel = nodeObj?.optString("risk_level", "unknown") ?: "unknown"
    val riskLabel = nodeObj?.optString("risk_label", "") ?: ""

    return TunnelItem(
        id = id,
        devName = devName,
        devIndex = devIndex,
        status = tStatus,
        uptimeSeconds = uptime,
        latencyMs = latency,
        nodeId = nodeId,
        nodeIp = ip,
        nodePort = port,
        country = country,
        countryLong = cLong,
        throughputBps = throughputBps,
        isUserland = isUserland,
        isFavorite = isFav,
        isResidential = isResidential,
        isHosting = isHosting,
        riskScore = riskScore,
        riskLevel = riskLevel,
        riskLabel = riskLabel,
        openai = unlockObj?.optString("openai", "unknown") ?: "unknown",
        claude = unlockObj?.optString("claude", "unknown") ?: "unknown",
        gemini = unlockObj?.optString("gemini", "unknown") ?: "unknown",
        netflix = unlockObj?.optString("netflix", "unknown") ?: "unknown"
    )
}

internal fun parseMasterGateway(vpnObj: JSONObject?, includeNodeDetails: Boolean, isEn: Boolean): MasterGatewayInfo {
    val activeNode = vpnObj?.optString("active_node_id", "") ?: ""
    val activeNodeObj = if (includeNodeDetails) vpnObj?.optJSONObject("active_node") else null
    val masterIp = if (includeNodeDetails) (activeNodeObj?.optString("ip", activeNode) ?: activeNode) else ""
    val masterCShort = activeNodeObj?.optString("country_short", "") ?: ""
    val masterCLong = activeNodeObj?.optString("country_long", "") ?: ""
    val masterLat = if (activeNodeObj != null && activeNodeObj.has("latency_ms") && activeNodeObj.optInt("latency_ms") > 0) {
        activeNodeObj.optInt("latency_ms")
    } else {
        activeNodeObj?.optInt("ping", 0) ?: 0
    }
    val status = vpnObj?.optString("status", "disconnected") ?: "disconnected"
    val uptimeSec = vpnObj?.optLong("uptime_seconds", 0) ?: 0
    val hours = uptimeSec / 3600
    val mins = (uptimeSec % 3600) / 60
    val uptimeStr = if (isEn) {
        if (hours > 0) "${hours}h ${mins}m" else "${mins}m"
    } else {
        if (hours > 0) "${hours}小时${mins}分" else "${mins}分钟"
    }
    val isConnected = status == "connected"
    val isZeroTun = vpnObj?.optBoolean("zero_tun", false) ?: false
    val driverMode = vpnObj?.optString("driver_mode", if (isZeroTun) "userland" else "kernel") ?: if (isZeroTun) "userland" else "kernel"
    val masterFav = activeNodeObj?.optBoolean("is_favorite", false) ?: false
    val devLabel = when {
        isZeroTun && isEn -> "Zero-TUN Gateway"
        isZeroTun -> "主网关 (免TUN)"
        isEn -> "Primary NIC (tun0)"
        else -> "主网卡零号 (tun0)"
    }
    val disconnectedLabel = if (isEn) "Disconnected" else "未连接"
    return MasterGatewayInfo(
        devName = devLabel,
        nodeName = activeNode.ifEmpty { disconnectedLabel },
        nodeIp = masterIp,
        country = masterCShort,
        countryLong = masterCLong,
        latencyMs = masterLat,
        uptimeStr = uptimeStr,
        status = if (isConnected) (if (isEn) "Healthy" else "断流检测通过") else disconnectedLabel,
        isConnected = isConnected,
        isZeroTun = isZeroTun,
        driverMode = driverMode,
        isFavorite = masterFav
    )
}

internal fun parseDeepProbeJob(obj: JSONObject): NodeDeepProbeJob {
    val arr = obj.optJSONArray("results")
    val results = mutableListOf<NodeDeepProbeResult>()
    if (arr != null) {
        for (i in 0 until arr.length()) {
            val item = arr.optJSONObject(i) ?: continue
            val unlockObj = item.optJSONObject("unlock")
            results.add(
                NodeDeepProbeResult(
                    nodeId = item.optString("node_id", ""),
                    ip = item.optString("ip", ""),
                    port = item.optInt("port", 0),
                    proto = item.optString("proto", ""),
                    countryShort = item.optString("country_short", ""),
                    status = item.optString("status", "pending"),
                    driver = item.optString("driver", ""),
                    tcpReachable = item.optBoolean("tcp_reachable", false),
                    tcpLatencyMs = item.optInt("tcp_latency_ms", 0),
                    tunnelConnected = item.optBoolean("tunnel_connected", false),
                    egressReachable = item.optBoolean("egress_reachable", false),
                    egressLatencyMs = item.optInt("egress_latency_ms", 0),
                    sstpPort = item.optInt("sstp_port", 0),
                    openai = unlockObj?.optString("openai", "unknown") ?: "unknown",
                    claude = unlockObj?.optString("claude", "unknown") ?: "unknown",
                    gemini = unlockObj?.optString("gemini", "unknown") ?: "unknown",
                    google = unlockObj?.optString("google", "unknown") ?: "unknown",
                    cloudflare = unlockObj?.optString("cloudflare", "unknown") ?: "unknown",
                    netflix = unlockObj?.optString("netflix", "unknown") ?: "unknown",
                    isProbed = unlockObj?.optBoolean("is_probed", false) ?: false,
                    throughputBps = unlockObj?.optLong("throughput_bytes_per_sec", 0) ?: 0,
                    error = item.optString("error", "")
                )
            )
        }
    }
    return NodeDeepProbeJob(
        jobId = obj.optString("job_id", ""),
        status = obj.optString("status", "running"),
        total = obj.optInt("total", results.size),
        completed = obj.optInt("completed", 0),
        results = results
    )
}

internal fun parseGroupDiagnostics(obj: JSONObject?): GroupDiagnostics? {
    if (obj == null) return null
    return GroupDiagnostics(
        totalPool = obj.optInt("total_pool", 0),
        afterBlacklist = obj.optInt("after_blacklist", 0),
        afterCountry = obj.optInt("after_country", 0),
        afterIpType = obj.optInt("after_ip_type", 0),
        afterUnlock = obj.optInt("after_unlock", 0),
        afterBusy = obj.optInt("after_busy", 0),
        attempted = obj.optInt("attempted", 0),
        dialFailed = obj.optInt("dial_failed", 0),
        bottleneck = obj.optString("bottleneck", "")
    )
}

internal fun parseDynamicGroupCard(obj: JSONObject, index: Int, isEn: Boolean): DynamicGroupCard {
    val tidsArr = obj.optJSONArray("active_tunnel_ids")
    val activeTids = mutableListOf<String>()
    if (tidsArr != null) {
        for (j in 0 until tidsArr.length()) {
            val tid = tidsArr.optString(j)
            if (tid.isNotEmpty()) activeTids.add(tid)
        }
    }
    return DynamicGroupCard(
        id = obj.optString("id", "dg-$index"),
        name = obj.optString("name", if (isEn) "Adaptive Group" else "自适应组"),
        enabled = obj.optBoolean("enabled", true),
        isSystem = obj.optBoolean("is_system", false),
        country = obj.optString("country", ""),
        ipType = obj.optString("ip_type", "all"),
        purityLevel = obj.optString("purity_level", "any"),
        connectMode = obj.optString("connect_mode", "any"),
        unlockFilter = obj.optString("unlock_filter", "none"),
        sortBy = obj.optString("sort_by", "latency"),
        targetCount = obj.optInt("target_count", 3),
        intervalMinutes = obj.optInt("interval_minutes", 15),
        activeTunnelIds = activeTids,
        fallbackPolicy = obj.optString("fallback_policy", "none"),
        inFallback = obj.optBoolean("in_fallback", false),
        fallbackReason = obj.optString("fallback_reason", ""),
        diagnostics = parseGroupDiagnostics(obj.optJSONObject("diagnostics"))
    )
}
