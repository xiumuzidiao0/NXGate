package com.nxgate.app.ui.screens.nodes

import com.nxgate.app.model.NodeCandidate

const val MAX_DEEP_PROBE_SELECTION = 20

data class CountryFilterOption(val code: String, val label: String)
data class IpTypeFilterOption(val key: String, val label: String)
data class SortFilterOption(val key: String, val label: String)

/**
 * Pure filter/sort criteria for the Android Node Square screen.
 * Decoupled from Compose/Context so filtering, sorting, and batch selection rules
 * are directly testable under fast JVM unit tests.
 */
data class NodeSquareFilterCriteria(
    val query: String = "",
    val countryCode: String = "",
    val ipTypeKey: String = "all",
    val quickChipIndex: Int = 0,
    val sortKey: String = "default"
)

fun filterAndSortNodes(
    nodes: List<NodeCandidate>,
    criteria: NodeSquareFilterCriteria
): List<NodeCandidate> {
    val q = criteria.query.trim()
    val countryCode = criteria.countryCode.trim()

    val filtered = nodes.filter { node ->
        val matchesQuery = q.isEmpty() ||
            node.ip.contains(q, ignoreCase = true) ||
            node.countryShort.contains(q, ignoreCase = true) ||
            node.countryLong.contains(q, ignoreCase = true) ||
            node.isp.contains(q, ignoreCase = true)

        val matchesCountry = countryCode.isEmpty() ||
            node.countryShort.equals(countryCode, ignoreCase = true)

        val matchesIpType = when (criteria.ipTypeKey) {
            "residential" -> node.isResidential || node.ipType == "residential"
            "hosting" -> node.isHosting || node.ipType == "hosting" || node.ipType == "datacenter"
            else -> true
        }

        val matchesChip = when (criteria.quickChipIndex) {
            1 -> node.isFavorite
            2 -> node.countryShort.equals("JP", ignoreCase = true)
            3 -> node.countryShort.equals("US", ignoreCase = true)
            4 -> node.isResidential || node.ipType == "residential"
            5 -> node.openai == "unlocked" && node.claude == "unlocked" && node.gemini == "unlocked"
            6 -> node.sstpPort > 0
            7 -> (node.riskScore in 0.0f..15.0f) || node.riskLevel == "pure"
            else -> true
        }
        matchesQuery && matchesCountry && matchesIpType && matchesChip
    }

    return when (criteria.sortKey) {
        "latency_asc" -> filtered.sortedBy { if (it.latencyMs > 0) it.latencyMs else 9999 }
        "speed_desc" -> filtered.sortedByDescending { it.speedBps }
        "score_desc" -> filtered.sortedByDescending { it.score }
        else -> filtered
    }
}

/**
 * Toggles a node ID in the batch deep-probe selection set while enforcing [maxSelection].
 * Returns the updated set and a boolean indicating whether the cap prevented adding.
 */
fun toggleNodeSelection(
    current: Set<String>,
    nodeId: String,
    maxSelection: Int = MAX_DEEP_PROBE_SELECTION
): Pair<Set<String>, Boolean> {
    if (nodeId.isBlank()) return current to false
    if (current.contains(nodeId)) {
        return (current - nodeId) to false
    }
    if (current.size >= maxSelection) {
        return current to true
    }
    return (current + nodeId) to false
}
