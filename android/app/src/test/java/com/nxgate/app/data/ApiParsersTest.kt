package com.nxgate.app.data

import com.nxgate.app.util.AppStringsEn
import com.nxgate.app.util.AppStringsZh
import com.nxgate.app.util.groupDiagnosticsFunnel
import com.nxgate.app.util.groupDiagnosticsHeadline
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ApiParsersTest {

    @Test
    fun parseTunnelItemReadsBackendThroughputBytesPerSecAndUnlockFields() {
        val payload = JSONObject(
            """
            {
              "id": "sstp-1",
              "dev_name": "sstp1",
              "dev_index": 1,
              "status": "connected",
              "uptime": 420,
              "latency_ms": 48,
              "is_userland": true,
              "node": {
                "id": "198.51.100.42:443",
                "ip": "198.51.100.42",
                "port": 443,
                "country_short": "JP",
                "country_long": "Japan",
                "is_favorite": true,
                "is_residential": true,
                "is_hosting": false,
                "risk_score": 12.5,
                "risk_level": "pure",
                "risk_label": "Pure Residential"
              },
              "unlock": {
                "is_probed": true,
                "openai": "unlocked",
                "claude": "unlocked",
                "gemini": "blocked",
                "netflix": "unlocked",
                "throughput_passed": true,
                "throughput_bytes_per_sec": 1250000
              }
            }
            """.trimIndent()
        )

        val item = parseTunnelItem(payload, 0)
        assertEquals("sstp-1", item.id)
        assertEquals("sstp1", item.devName)
        assertEquals(1, item.devIndex)
        assertEquals(48, item.latencyMs)
        assertEquals("198.51.100.42:443", item.nodeId)
        assertEquals("198.51.100.42", item.nodeIp)
        assertEquals(443, item.nodePort)
        assertEquals("JP", item.country)
        assertTrue(item.isUserland)
        assertTrue(item.isFavorite)
        assertTrue(item.isResidential)
        assertFalse(item.isHosting)
        assertEquals(1250000L, item.throughputBps)
        assertEquals("unlocked", item.openai)
        assertEquals("unlocked", item.claude)
        assertEquals("blocked", item.gemini)
        assertEquals("unlocked", item.netflix)

        // Legacy fallback key throughput_bps remains supported.
        val legacyPayload = JSONObject(
            """
            {
              "id": "tun-2",
              "dev_name": "tun2",
              "node": {"id": "n2", "ip": "203.0.113.5", "ping": 77},
              "unlock": {"throughput_bps": 640000}
            }
            """.trimIndent()
        )
        val legacy = parseTunnelItem(legacyPayload, 2)
        assertEquals(77, legacy.latencyMs)
        assertEquals(640000L, legacy.throughputBps)
        assertFalse(legacy.isUserland)
    }

    @Test
    fun parseMasterGatewayHandlesZeroTunAndKernelModes() {
        val vpnJson = JSONObject(
            """
            {
              "status": "connected",
              "active_node_id": "198.51.100.10:443",
              "zero_tun": true,
              "driver_mode": "userland",
              "uptime_seconds": 3720,
              "active_node": {
                "id": "198.51.100.10:443",
                "ip": "198.51.100.10",
                "country_short": "SG",
                "country_long": "Singapore",
                "latency_ms": 34,
                "is_favorite": true
              }
            }
            """.trimIndent()
        )

        val enInfo = parseMasterGateway(vpnJson, includeNodeDetails = true, isEn = true)
        assertTrue(enInfo.isConnected)
        assertTrue(enInfo.isZeroTun)
        assertTrue(enInfo.isFavorite)
        assertEquals("Zero-TUN Gateway", enInfo.devName)
        assertEquals("198.51.100.10", enInfo.nodeIp)
        assertEquals("SG", enInfo.country)
        assertEquals(34, enInfo.latencyMs)
        assertEquals("1h 2m", enInfo.uptimeStr)

        val zhDisconnected = parseMasterGateway(null, includeNodeDetails = true, isEn = false)
        assertFalse(zhDisconnected.isConnected)
        assertEquals("未连接", zhDisconnected.nodeName)
    }

    @Test
    fun parseDynamicGroupCardParsesDiagnosticsFunnelAndLocalization() {
        val groupJson = JSONObject(
            """
            {
              "id": "dg-jp-ai",
              "name": "JP AI Group",
              "enabled": true,
              "is_system": false,
              "country": "JP",
              "ip_type": "residential",
              "purity_level": "pure_residential",
              "connect_mode": "zero_tun",
              "unlock_filter": "ai",
              "sort_by": "latency",
              "target_count": 3,
              "interval_minutes": 15,
              "active_tunnel_ids": ["sstp-1"],
              "fallback_policy": "favorites",
              "in_fallback": true,
              "fallback_reason": "JP exhausted",
              "diagnostics": {
                "total_pool": 120,
                "after_blacklist": 95,
                "after_country": 18,
                "after_ip_type": 9,
                "after_unlock": 2,
                "after_busy": 1,
                "attempted": 2,
                "dial_failed": 1,
                "bottleneck": "dial_failed"
              }
            }
            """.trimIndent()
        )

        val card = parseDynamicGroupCard(groupJson, 0, isEn = true)
        assertEquals("dg-jp-ai", card.id)
        assertEquals("JP", card.country)
        assertEquals(listOf("sstp-1"), card.activeTunnelIds)
        assertTrue(card.inFallback)
        assertEquals("JP exhausted", card.fallbackReason)

        val diag = card.diagnostics
        assertNotNull(diag)
        assertEquals(120, diag!!.totalPool)
        assertEquals(95, diag.afterBlacklist)
        assertEquals(18, diag.afterCountry)
        assertEquals(9, diag.afterIpType)
        assertEquals(2, diag.afterUnlock)
        assertEquals(1, diag.afterBusy)
        assertEquals(2, diag.attempted)
        assertEquals(1, diag.dialFailed)
        assertEquals("dial_failed", diag.bottleneck)

        assertTrue(AppStringsEn.groupDiagnosticsHeadline(diag).contains("Dialed candidates"))
        assertTrue(AppStringsEn.groupDiagnosticsFunnel(diag).contains("Pool 120"))
        assertTrue(AppStringsEn.groupDiagnosticsFunnel(diag).contains("Dial fail 1/2"))
        assertTrue(AppStringsZh.groupDiagnosticsHeadline(diag).contains("拨号"))
        assertTrue(AppStringsZh.groupDiagnosticsFunnel(diag).contains("总池 120"))

        val noDiagCard = parseDynamicGroupCard(JSONObject("""{"id":"dg-min","name":"Min"}"""), 1, isEn = false)
        assertNull(noDiagCard.diagnostics)
    }

    @Test
    fun parseDeepProbeJobParsesProgressMetricsAndUnlocks() {
        val jobJson = JSONObject(
            """
            {
              "job_id": "probe-99",
              "status": "completed",
              "total": 2,
              "completed": 2,
              "results": [
                {
                  "node_id": "198.51.100.1:443",
                  "ip": "198.51.100.1",
                  "port": 443,
                  "proto": "tcp",
                  "country_short": "JP",
                  "status": "ok",
                  "driver": "sstp",
                  "tcp_reachable": true,
                  "tcp_latency_ms": 22,
                  "tunnel_connected": true,
                  "egress_reachable": true,
                  "egress_latency_ms": 84,
                  "sstp_port": 443,
                  "unlock": {
                    "is_probed": true,
                    "openai": "unlocked",
                    "claude": "unlocked",
                    "gemini": "unlocked",
                    "google": "unlocked",
                    "cloudflare": "unlocked",
                    "netflix": "blocked",
                    "throughput_bytes_per_sec": 2100000
                  }
                },
                {
                  "node_id": "198.51.100.2:1194",
                  "ip": "198.51.100.2",
                  "port": 1194,
                  "proto": "udp",
                  "country_short": "US",
                  "status": "failed",
                  "driver": "tcp_only",
                  "error": "SSTP handshake timeout"
                }
              ]
            }
            """.trimIndent()
        )

        val job = parseDeepProbeJob(jobJson)
        assertEquals("probe-99", job.jobId)
        assertEquals("completed", job.status)
        assertEquals(2, job.total)
        assertEquals(2, job.completed)
        assertEquals(2, job.results.size)

        val okRes = job.results[0]
        assertEquals("ok", okRes.status)
        assertEquals("sstp", okRes.driver)
        assertTrue(okRes.tcpReachable)
        assertEquals(22, okRes.tcpLatencyMs)
        assertTrue(okRes.tunnelConnected)
        assertTrue(okRes.egressReachable)
        assertEquals(84, okRes.egressLatencyMs)
        assertTrue(okRes.isProbed)
        assertEquals("unlocked", okRes.openai)
        assertEquals("blocked", okRes.netflix)
        assertEquals(2100000L, okRes.throughputBps)

        val failRes = job.results[1]
        assertEquals("failed", failRes.status)
        assertEquals("SSTP handshake timeout", failRes.error)
    }
}
