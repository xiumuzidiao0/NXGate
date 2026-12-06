package com.nxgate.app.ui.screens.nodes

import com.nxgate.app.model.NodeCandidate
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class NodeSquareStateTest {

    private val fixtureNodes = listOf(
        NodeCandidate(
            id = "n-jp-res",
            ip = "198.51.100.1",
            port = 443,
            countryShort = "JP",
            countryLong = "Japan",
            isp = "NTT Residential",
            latencyMs = 45,
            speedBps = 50_000_000,
            score = 800,
            isFavorite = true,
            isResidential = true,
            ipType = "residential",
            riskScore = 10f,
            riskLevel = "pure",
            sstpPort = 443,
            openai = "unlocked",
            claude = "unlocked",
            gemini = "unlocked"
        ),
        NodeCandidate(
            id = "n-us-dc",
            ip = "203.0.113.2",
            port = 1194,
            countryShort = "US",
            countryLong = "United States",
            isp = "Cloud Datacenter",
            latencyMs = 160,
            speedBps = 200_000_000,
            score = 1200,
            isFavorite = false,
            isHosting = true,
            ipType = "hosting",
            riskScore = 55f,
            riskLevel = "high",
            sstpPort = 0,
            openai = "blocked",
            claude = "unknown",
            gemini = "unlocked"
        ),
        NodeCandidate(
            id = "n-sg-unprobed",
            ip = "192.0.2.3",
            port = 443,
            countryShort = "SG",
            countryLong = "Singapore",
            isp = "SingTel",
            latencyMs = 0,
            speedBps = 80_000_000,
            score = 950,
            isFavorite = false,
            isResidential = true,
            ipType = "residential",
            riskScore = 25f,
            riskLevel = "clean",
            sstpPort = 995
        )
    )

    @Test
    fun filterAndSortNodesAppliesQuickChipsSearchAndSort() {
        // Favorites chip (1)
        val favs = filterAndSortNodes(fixtureNodes, NodeSquareFilterCriteria(quickChipIndex = 1))
        assertEquals(listOf("n-jp-res"), favs.map { it.id })

        // Triple AI chip (5)
        val ai = filterAndSortNodes(fixtureNodes, NodeSquareFilterCriteria(quickChipIndex = 5))
        assertEquals(listOf("n-jp-res"), ai.map { it.id })

        // Zero-TUN chip (6)
        val zeroTun = filterAndSortNodes(fixtureNodes, NodeSquareFilterCriteria(quickChipIndex = 6))
        assertEquals(listOf("n-jp-res", "n-sg-unprobed"), zeroTun.map { it.id })

        // Pure IP chip (7)
        val pure = filterAndSortNodes(fixtureNodes, NodeSquareFilterCriteria(quickChipIndex = 7))
        assertEquals(listOf("n-jp-res"), pure.map { it.id })

        // Search by ISP + IP type filter
        val searchRes = filterAndSortNodes(
            fixtureNodes,
            NodeSquareFilterCriteria(query = "singtel", ipTypeKey = "residential")
        )
        assertEquals(listOf("n-sg-unprobed"), searchRes.map { it.id })

        // Latency ascending pushes unprobed (0ms) to the tail (9999)
        val byLatency = filterAndSortNodes(fixtureNodes, NodeSquareFilterCriteria(sortKey = "latency_asc"))
        assertEquals(listOf("n-jp-res", "n-us-dc", "n-sg-unprobed"), byLatency.map { it.id })

        // Speed descending
        val bySpeed = filterAndSortNodes(fixtureNodes, NodeSquareFilterCriteria(sortKey = "speed_desc"))
        assertEquals(listOf("n-us-dc", "n-sg-unprobed", "n-jp-res"), bySpeed.map { it.id })

        // Score descending
        val byScore = filterAndSortNodes(fixtureNodes, NodeSquareFilterCriteria(sortKey = "score_desc"))
        assertEquals(listOf("n-us-dc", "n-sg-unprobed", "n-jp-res"), byScore.map { it.id })
    }

    @Test
    fun toggleNodeSelectionEnforcesMaxSelectionCap() {
        var selected = emptySet<String>()
        for (i in 1..MAX_DEEP_PROBE_SELECTION) {
            val (next, capped) = toggleNodeSelection(selected, "node-$i")
            assertFalse(capped)
            selected = next
        }
        assertEquals(MAX_DEEP_PROBE_SELECTION, selected.size)

        // Adding a 21st node must be rejected cleanly with capped=true
        val (stillMax, capped) = toggleNodeSelection(selected, "node-overflow")
        assertTrue(capped)
        assertEquals(MAX_DEEP_PROBE_SELECTION, stillMax.size)
        assertFalse(stillMax.contains("node-overflow"))

        // Deselecting an existing node remains allowed even when at cap
        val (afterRemove, removeCapped) = toggleNodeSelection(stillMax, "node-1")
        assertFalse(removeCapped)
        assertEquals(MAX_DEEP_PROBE_SELECTION - 1, afterRemove.size)
    }
}
