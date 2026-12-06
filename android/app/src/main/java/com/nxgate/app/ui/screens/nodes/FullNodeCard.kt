package com.nxgate.app.ui.screens.nodes

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Block
import androidx.compose.material.icons.rounded.Bookmark
import androidx.compose.material.icons.rounded.BookmarkBorder
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.Lan
import androidx.compose.material.icons.rounded.RocketLaunch
import androidx.compose.material.icons.rounded.Speed
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.nxgate.app.model.NodeCandidate
import com.nxgate.app.model.NodeDeepProbeResult
import com.nxgate.app.ui.components.ConnectedButtonGroup
import com.nxgate.app.ui.components.ConnectedButtonItem
import com.nxgate.app.ui.components.ConnectedButtonStyle
import com.nxgate.app.ui.components.UnlockPill
import com.nxgate.app.ui.components.countryDisplayName
import com.nxgate.app.ui.components.countryFlag
import com.nxgate.app.util.AppStringsEn
import com.nxgate.app.util.LocalAppStrings
import com.nxgate.app.util.localized

@Composable
fun FullNodeCard(
    node: NodeCandidate,
    isMaster: Boolean = false,
    isSelected: Boolean = false,
    onToggleSelect: () -> Unit = {},
    probeResult: NodeDeepProbeResult? = null,
    onDeepProbe: () -> Unit = {},
    onSetMaster: () -> Unit,
    isFavorite: Boolean,
    onToggleFavorite: () -> Unit,
    onStartTunnel: () -> Unit,
    onBlacklist: () -> Unit,
    modifier: Modifier = Modifier
) {
    val strings = LocalAppStrings.current
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(20.dp),
        colors = CardDefaults.cardColors(
            containerColor = MaterialTheme.colorScheme.surfaceContainer
        ),
        border = BorderStroke(
            width = if (isSelected) 1.5.dp else 1.dp,
            color = if (isSelected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outlineVariant
        ),
        elevation = CardDefaults.cardElevation(defaultElevation = 1.5.dp)
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            // Row 1: Checkbox + Country Flag + Country Name + IP:Port + (主连 Badge) + Latency Badge
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Row(
                    modifier = Modifier.weight(1f),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Checkbox(
                        checked = isSelected,
                        onCheckedChange = { onToggleSelect() },
                        modifier = Modifier.size(28.dp)
                    )
                    Spacer(Modifier.width(4.dp))
                    val displayName = node.countryLong.ifBlank { countryDisplayName(node.countryShort, isEnglish = strings == AppStringsEn) }
                    Text(
                        text = "${countryFlag(node.countryShort)} $displayName",
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.Bold,
                        color = MaterialTheme.colorScheme.onSurface,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                    Spacer(Modifier.width(6.dp))
                    Text(
                        text = "${node.ip}:${node.port}",
                        style = MaterialTheme.typography.bodySmall,
                        fontWeight = FontWeight.Medium,
                        color = MaterialTheme.colorScheme.onSurface,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                    if (isMaster) {
                        Surface(
                            shape = RoundedCornerShape(6.dp),
                            color = MaterialTheme.colorScheme.primaryContainer,
                            modifier = Modifier.padding(start = 6.dp)
                        ) {
                            Text(
                                text = strings.currentMaster,
                                style = MaterialTheme.typography.labelSmall,
                                fontWeight = FontWeight.Bold,
                                color = MaterialTheme.colorScheme.onPrimaryContainer,
                                modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp)
                            )
                        }
                    }
                }
                Spacer(Modifier.width(6.dp))

                val (latencyBg, latencyTextColor, latencyTierText) = when {
                    node.latencyMs in 1..60 -> Triple(
                        MaterialTheme.colorScheme.primary.copy(alpha = 0.15f),
                        MaterialTheme.colorScheme.primary,
                        strings.latencyFast
                    )
                    node.latencyMs in 61..130 -> Triple(
                        MaterialTheme.colorScheme.secondary.copy(alpha = 0.15f),
                        MaterialTheme.colorScheme.secondary,
                        strings.latencyGood
                    )
                    node.latencyMs in 131..220 -> Triple(
                        MaterialTheme.colorScheme.tertiary.copy(alpha = 0.15f),
                        MaterialTheme.colorScheme.tertiary,
                        strings.latencyFair
                    )
                    node.latencyMs > 220 -> Triple(
                        MaterialTheme.colorScheme.error.copy(alpha = 0.15f),
                        MaterialTheme.colorScheme.error,
                        strings.latencyHigh
                    )
                    else -> Triple(
                        MaterialTheme.colorScheme.surfaceContainerHigh,
                        MaterialTheme.colorScheme.onSurfaceVariant,
                        strings.latencyPending
                    )
                }
                Surface(
                    shape = RoundedCornerShape(8.dp),
                    color = latencyBg
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(5.dp)
                    ) {
                        Surface(
                            shape = CircleShape,
                            color = latencyTextColor,
                            modifier = Modifier.size(6.dp)
                        ) {}
                        Text(
                            text = if (node.latencyMs > 0) "${node.latencyMs} ms · $latencyTierText" else strings.localized("待测", "Not measured"),
                            style = MaterialTheme.typography.labelSmall,
                            fontWeight = FontWeight.Bold,
                            color = latencyTextColor
                        )
                    }
                }
            }

            // Row 2: ISP + SSTP Pre-warm Port + IP Type + Risk Score
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = strings.localized("运营商: ", "ISP: ") + node.isp.ifEmpty { strings.localized("全球骨干网络", "Unknown ISP") },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurface,
                    modifier = Modifier.weight(1f)
                )

                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp)
                ) {
                    if (!node.inActivePool) {
                        Surface(
                            shape = RoundedCornerShape(4.dp),
                            color = MaterialTheme.colorScheme.surfaceContainerHighest
                        ) {
                            Text(
                                text = strings.localized("冷库", "Cold"),
                                style = MaterialTheme.typography.labelSmall,
                                fontWeight = FontWeight.Medium,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.padding(horizontal = 5.dp, vertical = 2.dp)
                            )
                        }
                    }
                    if (node.sstpPort > 0) {
                        Surface(
                            shape = RoundedCornerShape(4.dp),
                            color = MaterialTheme.colorScheme.tertiaryContainer
                        ) {
                            Text(
                                text = strings.localized("免TUN ${node.sstpPort}", "No TUN · ${node.sstpPort}"),
                                style = MaterialTheme.typography.labelSmall,
                                fontWeight = FontWeight.SemiBold,
                                color = MaterialTheme.colorScheme.onTertiaryContainer,
                                modifier = Modifier.padding(horizontal = 5.dp, vertical = 2.dp)
                            )
                        }
                    }

                    val isRes = node.isResidential || node.ipType == "residential"
                    val isDc = node.isHosting || node.ipType == "hosting" || node.ipType == "datacenter"
                    Surface(
                        shape = RoundedCornerShape(4.dp),
                        color = if (isRes) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceContainer
                    ) {
                        Text(
                            text = if (isRes) strings.localized("原生家宽", "Residential") else if (isDc) strings.localized("机房托管", "Datacenter") else strings.localized("普通网络", "Other network"),
                            style = MaterialTheme.typography.labelSmall,
                            fontWeight = FontWeight.Medium,
                            color = if (isRes) MaterialTheme.colorScheme.onPrimaryContainer else MaterialTheme.colorScheme.onSurface,
                            modifier = Modifier.padding(horizontal = 5.dp, vertical = 2.dp)
                        )
                    }

                    if (node.riskScore >= 0) {
                        val riskBg = when {
                            node.riskScore <= 15 -> MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.5f)
                            node.riskScore <= 35 -> MaterialTheme.colorScheme.secondaryContainer.copy(alpha = 0.5f)
                            else -> MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.5f)
                        }
                        val riskColor = when {
                            node.riskScore <= 15 -> MaterialTheme.colorScheme.primary
                            node.riskScore <= 35 -> MaterialTheme.colorScheme.secondary
                            else -> MaterialTheme.colorScheme.error
                        }
                        Surface(
                            shape = RoundedCornerShape(4.dp),
                            color = riskBg
                        ) {
                            Text(
                                text = strings.localized("风控 %.1f", "Risk %.1f").format(node.riskScore),
                                style = MaterialTheme.typography.labelSmall,
                                fontWeight = FontWeight.SemiBold,
                                color = riskColor,
                                modifier = Modifier.padding(horizontal = 5.dp, vertical = 2.dp)
                            )
                        }
                    }
                }
            }

            // Row 3: Speed, Score & Quick Deep Test Button
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = node.speedMbStr,
                    style = MaterialTheme.typography.bodyMedium,
                    fontWeight = FontWeight.SemiBold,
                    color = MaterialTheme.colorScheme.onSurface
                )
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Text(
                        text = if (strings == AppStringsEn) "${node.score} pts" else "${node.score} 分",
                        style = MaterialTheme.typography.titleMedium,
                        color = MaterialTheme.colorScheme.primary,
                        fontWeight = FontWeight.Bold
                    )
                    val isDeepRunning = probeResult?.status in listOf("running", "pending")
                    OutlinedButton(
                        onClick = onDeepProbe,
                        enabled = !isDeepRunning,
                        modifier = Modifier.height(30.dp),
                        shape = RoundedCornerShape(10.dp),
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 0.dp)
                    ) {
                        Icon(Icons.Rounded.Speed, contentDescription = null, modifier = Modifier.size(14.dp))
                        Spacer(Modifier.width(4.dp))
                        Text(
                            text = if (isDeepRunning) strings.testingInProgress else strings.testNode,
                            style = MaterialTheme.typography.labelSmall,
                            fontWeight = FontWeight.SemiBold
                        )
                    }
                }
            }

            // Row 4: AI & Streaming Unlock Badges Row (可横滑防小屏溢出，去噪自解释)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(4.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                UnlockPill("ChatGPT", if (probeResult?.isProbed == true) probeResult.openai else node.openai)
                UnlockPill("Claude", if (probeResult?.isProbed == true) probeResult.claude else node.claude)
                UnlockPill("Gemini", if (probeResult?.isProbed == true) probeResult.gemini else node.gemini)
                UnlockPill("Netflix", if (probeResult?.isProbed == true) probeResult.netflix else node.netflix)
            }

            if (probeResult != null) {
                val (probeBg, probeColor, probeLabel) = when (probeResult.status) {
                    "ok" -> Triple(
                        MaterialTheme.colorScheme.primary.copy(alpha = 0.12f),
                        MaterialTheme.colorScheme.primary,
                        "${strings.egressOk} · TCP ${if (probeResult.tcpLatencyMs > 0) "${probeResult.tcpLatencyMs}ms" else "-"} / ${strings.localized("出网", "Egress")} ${probeResult.egressLatencyMs}ms"
                    )
                    "partial" -> Triple(
                        MaterialTheme.colorScheme.tertiary.copy(alpha = 0.15f),
                        MaterialTheme.colorScheme.tertiary,
                        "${strings.egressBlocked} (${probeResult.error.ifEmpty { strings.localized("握手正常但无法出网", "Tunnel established but egress blocked") }})"
                    )
                    "failed" -> Triple(
                        MaterialTheme.colorScheme.error.copy(alpha = 0.12f),
                        MaterialTheme.colorScheme.error,
                        "${strings.handshakeFailed}${if (probeResult.error.isNotEmpty()) " · ${probeResult.error}" else ""}"
                    )
                    else -> Triple(
                        MaterialTheme.colorScheme.surfaceContainerHigh,
                        MaterialTheme.colorScheme.onSurfaceVariant,
                        strings.testingInProgress
                    )
                }
                Surface(
                    shape = RoundedCornerShape(8.dp),
                    color = probeBg,
                    modifier = Modifier.fillMaxWidth()
                ) {
                    Text(
                        text = probeLabel,
                        style = MaterialTheme.typography.labelSmall,
                        color = probeColor,
                        fontWeight = FontWeight.Medium,
                        modifier = Modifier.padding(horizontal = 8.dp, vertical = 5.dp)
                    )
                }
            }

            Spacer(Modifier.height(2.dp))

            // Row 5: Action Button Group (设为主出口, 拉起网卡, 收藏, 屏蔽)
            ConnectedButtonGroup(
                items = listOf(
                    ConnectedButtonItem(
                        text = if (isMaster) strings.currentMaster else strings.setMaster,
                        style = if (isMaster) ConnectedButtonStyle.Tonal else ConnectedButtonStyle.Filled,
                        icon = if (isMaster) Icons.Rounded.CheckCircle else Icons.Rounded.Lan,
                        onClick = onSetMaster
                    ),
                    ConnectedButtonItem(
                        text = strings.startTunnel,
                        style = ConnectedButtonStyle.Tonal,
                        icon = Icons.Rounded.RocketLaunch,
                        onClick = onStartTunnel
                    ),
                    ConnectedButtonItem(
                        text = if (isFavorite) strings.favorited else strings.favorite,
                        style = if (isFavorite) ConnectedButtonStyle.Filled else ConnectedButtonStyle.Tonal,
                        icon = if (isFavorite) Icons.Rounded.Bookmark else Icons.Rounded.BookmarkBorder,
                        onClick = onToggleFavorite
                    ),
                    ConnectedButtonItem(
                        text = strings.blacklist,
                        style = ConnectedButtonStyle.Outlined,
                        icon = Icons.Rounded.Block,
                        onClick = onBlacklist
                    )
                ),
                height = 42.dp
            )
        }
    }
}
