package com.nxgate.app.util

import com.nxgate.app.model.DynamicGroupCard
import com.nxgate.app.model.GroupDiagnostics
import com.nxgate.app.model.AvailableOutbound
import com.nxgate.app.model.InboundProtocolItem
import com.nxgate.app.model.PortRuleItem

fun AppStrings.policyLabel(rule: PortRuleItem): String = if (this != AppStringsEn) rule.policyDisplay else when (rule.policy) {
    "round_robin" -> "Round robin"
    "least_rtt" -> "Lowest latency"
    "interval" -> "Rotate every ${rule.intervalSeconds}s"
    "random" -> "Random"
    else -> rule.policy
}

fun AppStrings.bindingLabel(rule: PortRuleItem): String = if (this != AppStringsEn) rule.bindingDisplay else when {
    rule.boundGroupIds.isNotEmpty() -> "Bound to ${rule.boundGroupIds.size} egress groups"
    rule.boundTunnelIds.isNotEmpty() -> "Bound to ${rule.boundTunnelIds.size} specific tunnels"
    else -> "Bound to all healthy tunnels"
}

fun AppStrings.inboundTitle(inbound: InboundProtocolItem): String =
    if (this == AppStringsEn) "Inbound: ${inbound.protocol} (port ${inbound.port})" else inbound.title

private fun pluralUnit(count: Int, singular: String, plural: String): String =
    "$count ${if (count == 1) singular else plural}"

fun localizeOutboundLabel(ob: AvailableOutbound, isEn: Boolean): String = localizeOutboundLabel(
    label = ob.label,
    outbound = ob.addr,
    port = ob.port,
    isEn = isEn,
    isDefault = ob.isDefault,
    authEnabled = ob.authEnabled,
    tunnelCount = ob.tunnelCount,
    groupCount = ob.groupCount
)

fun localizeOutboundLabel(
    label: String,
    outbound: String = "direct",
    port: Int = 0,
    isEn: Boolean,
    isDefault: Boolean = false,
    authEnabled: Boolean? = null,
    tunnelCount: Int? = null,
    groupCount: Int? = null
): String {
    if (!isEn) {
        return label.ifEmpty { if (outbound == "direct") "直连出口 (VPS 本机原生网络)" else "出口指向: $outbound" }
    }
    if (outbound == "direct" && label.isEmpty()) {
        return "Direct (VPS network)"
    }
    if (label.startsWith("直连出口") || outbound == "direct") {
        return if (label.startsWith("直连出口")) "Direct Exit (VPS native network, no chain)" else label
    }
    val hasAuth = authEnabled ?: (label.contains("密码保护") || outbound.contains("@"))
    val auth = if (hasAuth) "Auth" else "No Auth"
    val parsedPort = Regex("""PORT\s+(\d+)""").find(label)?.groupValues?.get(1) ?: (if (port > 0) "$port" else "")

    if (isDefault || label.startsWith("NXGate 默认出口")) {
        val p = parsedPort.ifEmpty { "7928" }
        return "NXGate Default Exit (PORT $p - SOCKS5 TCP+UDP $auth)"
    }
    val tCount = tunnelCount ?: Regex("""(\d+)\s*隧道""").find(label)?.groupValues?.get(1)?.toIntOrNull()
    val gCount = groupCount ?: Regex("""(\d+)\s*动态组""").find(label)?.groupValues?.get(1)?.toIntOrNull()
    if (label.startsWith("多端口出口") || tCount != null || gCount != null) {
        val extras = listOfNotNull(
            tCount?.takeIf { it > 0 }?.let { pluralUnit(it, "tunnel", "tunnels") },
            gCount?.takeIf { it > 0 }?.let { pluralUnit(it, "group", "groups") }
        ).joinToString(", ")
        val suffix = if (extras.isNotEmpty()) " - $extras" else ""
        return "Multi-Port Exit (PORT $parsedPort - SOCKS5 TCP+UDP $auth$suffix)"
    }
    return label.ifEmpty { outbound }
}

fun AppStrings.inboundSubtitle(inbound: InboundProtocolItem): String {
    if (this != AppStringsEn) return inbound.subtitle
    val egress = localizeOutboundLabel(
        label = inbound.outboundLabel,
        outbound = inbound.outbound,
        port = inbound.outboundPort,
        isEn = true,
        authEnabled = inbound.outboundAuthEnabled,
        tunnelCount = inbound.outboundTunnelCount,
        groupCount = inbound.outboundGroupCount
    )
    return "Port ${inbound.port} • $egress"
}

fun AppStrings.groupDescription(group: DynamicGroupCard): String {
    if (this != AppStringsEn) return group.description
    val country = when {
        group.country.isEmpty() -> "All countries"
        group.country.equals("FAVORITES", true) -> "Favorites"
        else -> group.country
    }
    val network = when (group.ipType) {
        "residential" -> "Residential"
        "hosting" -> "Datacenter"
        else -> "All networks"
    }
    val risk = when (group.purityLevel) {
        "pure_residential" -> "Residential (risk ≤15)"
        "clean" -> "Low risk (≤35)"
        "datacenter" -> "Datacenter"
        else -> "Any risk level"
    }
    val mode = when (group.connectMode) {
        "zero_tun" -> "User-space SSTP"
        "kernel" -> "Kernel TUN"
        else -> "Automatic mode"
    }
    val access = when (group.unlockFilter) {
        "ai" -> "AI services"
        "connectivity" -> "HTTP 204 connectivity"
        "streaming" -> "Streaming services"
        "all" -> "AI and streaming services"
        else -> "Any"
    }
    val fallback = when (group.fallbackPolicy) {
        "favorites" -> "Favorites"
        "auto_low_latency" -> "Lowest latency"
        "auto_speed" -> "Highest bandwidth"
        "none" -> "Off"
        else -> group.fallbackPolicy
    }
    return "Country: $country\nNetwork and risk: $network • $risk • $mode\nService access: $access; fallback: $fallback\nTarget: ${group.targetCount} tunnels; evaluate every ${group.intervalMinutes} minutes"
}

fun AppStrings.groupDiagnosticsHeadline(diag: GroupDiagnostics): String {
    val isEn = this == AppStringsEn
    return when (diag.bottleneck) {
        "pool_empty" -> if (isEn) "Node pool empty, waiting for sync" else "节点池为空，正在等待同步上游节点"
        "all_blacklisted" -> if (isEn) "All candidates blacklisted or quarantined" else "全部候选节点已被拉黑或隔离"
        "no_country_match" -> if (isEn) "No nodes match country / favorites filter" else "当前无符合目标地区/收藏条件的节点"
        "no_ip_purity_match" -> if (isEn) "None match IP type / purity filter" else "目标地区节点均不满足 IP 类型/纯净度要求"
        "no_unlock_match" -> if (isEn) "None pass the unlock requirement" else "已有候选节点，但均不满足解锁要求"
        "all_in_use" -> if (isEn) "All matching nodes occupied by other groups" else "匹配节点均已被主出口或其他组占用"
        "dial_failed" -> if (isEn) "Dialed candidates failed handshake / egress / unlock" else "候选节点拨号或出网/解锁实测未通过"
        "fallback_active" -> if (isEn) "Primary rule exhausted; running on fallback" else "主规则候选枯竭，已触发降级兜底"
        "connecting" -> if (isEn) "Establishing matching exit tunnel..." else "正在建立匹配的出口隧道..."
        else -> if (isEn) "Candidate funnel diagnostics" else "候选筛选诊断"
    }
}

fun AppStrings.groupDiagnosticsFunnel(diag: GroupDiagnostics): String {
    val isEn = this == AppStringsEn
    val base = if (isEn) {
        "Pool ${diag.totalPool} → Active ${diag.afterBlacklist} → Region ${diag.afterCountry} → Purity ${diag.afterIpType} → Unlock ${diag.afterUnlock} → Free ${diag.afterBusy}"
    } else {
        "总池 ${diag.totalPool} → 未拉黑 ${diag.afterBlacklist} → 地区 ${diag.afterCountry} → 纯净度 ${diag.afterIpType} → 解锁 ${diag.afterUnlock} → 可用 ${diag.afterBusy}"
    }
    return if (diag.attempted > 0) {
        val dialPart = if (isEn) " • Dial fail ${diag.dialFailed}/${diag.attempted}" else " • 拨号失败 ${diag.dialFailed}/${diag.attempted}"
        base + dialPart
    } else {
        base
    }
}
