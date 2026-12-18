package com.nxgate.app.ui.screens

import com.nxgate.app.util.localized

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.widget.Toast
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Article
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.CloudDownload
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.DeleteSweep
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.Key
import androidx.compose.material.icons.rounded.LinearScale
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.LockOpen
import androidx.compose.material.icons.rounded.Notifications
import androidx.compose.material.icons.rounded.Public
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Security
import androidx.compose.material.icons.rounded.Sync
import androidx.compose.material.icons.rounded.SystemUpdate
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material.icons.rounded.VpnKey
import androidx.compose.material.icons.rounded.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.nxgate.app.NXGateApplication
import com.nxgate.app.model.AgeKeyGenerationResult
import com.nxgate.app.model.ServerProfile
import com.nxgate.app.model.ServerSettingsDTO
import com.nxgate.app.model.ServerUpdateCheck
import com.nxgate.app.model.ServerUpdateStatus
import com.nxgate.app.model.SystemLogEntry
import com.nxgate.app.ui.components.AppExposedDropdown
import com.nxgate.app.ui.components.ConnectedButtonItem
import com.nxgate.app.ui.components.ConnectedButtonGroup
import com.nxgate.app.ui.components.ConnectedButtonStyle
import com.nxgate.app.ui.components.GlobalServerSwitcherTitle
import com.nxgate.app.util.AppStringsEn
import com.nxgate.app.util.LocalAppStrings
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import java.security.SecureRandom

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ServerSystemScreen(
    activeServer: ServerProfile?,
    allServers: List<ServerProfile>,
    onSelectServer: (String) -> Unit,
    onPreviousServer: () -> Unit,
    onNextServer: () -> Unit,
    modifier: Modifier = Modifier
) {
    val context = LocalContext.current
    val strings = LocalAppStrings.current
    val scope = rememberCoroutineScope()
    val scrollState = rememberScrollState()

    val configuration = LocalConfiguration.current
    val isTablet = configuration.screenWidthDp >= 600

    // Update state
    var updateInfo by remember { mutableStateOf<ServerUpdateCheck?>(null) }
    var isCheckingUpdate by remember { mutableStateOf(false) }
    var updateStatus by remember { mutableStateOf<ServerUpdateStatus?>(null) }
    var isUpdating by remember { mutableStateOf(false) }
    var showUpdateConfirmDialog by remember { mutableStateOf(false) }
    var showReleaseNotesDialog by remember { mutableStateOf(false) }

    // Server Settings state
    var serverSettings by remember { mutableStateOf<ServerSettingsDTO?>(null) }
    var isLoadingSettings by remember { mutableStateOf(false) }
    var isSavingSettings by remember { mutableStateOf(false) }

    // Age Encryption local draft
    var ageEnabled by remember { mutableStateOf(false) }
    var agePublicKey by remember { mutableStateOf("") }
    var showAgeGenDialog by remember { mutableStateOf(false) }
    var showAgeDeriveDialog by remember { mutableStateOf(false) }
    var ageGenType by remember { mutableStateOf("x25519") }
    var generatedAgeResult by remember { mutableStateOf<AgeKeyGenerationResult?>(null) }
    var isGeneratingAge by remember { mutableStateOf(false) }
    var deriveSecretKeyInput by remember { mutableStateOf("") }
    var isDerivingAge by remember { mutableStateOf(false) }

    // SubToken draft
    var subToken by remember { mutableStateOf("") }
    // Custom Subscription Bind Host / IP draft (blank = auto-detect)
    var subHost by remember { mutableStateOf("") }
    var detectedSubHost by remember { mutableStateOf("") }
    var effectiveSubHost by remember { mutableStateOf("") }
    var subHostSource by remember { mutableStateOf("") }
    var isDetectingSubHost by remember { mutableStateOf(false) }

    // Node Pool & Regional Balance drafts
    var nodeHotPoolSize by remember { mutableStateOf(250) }
    var nodeStoreMaxSize by remember { mutableStateOf(600) }
    var nodeMinPerCountry by remember { mutableStateOf(3) }
    var nodeMajorCountryCap by remember { mutableStateOf(40) }
    var isSavingPoolPolicy by remember { mutableStateOf(false) }

    // Telegram draft
    var telegramToken by remember { mutableStateOf("") }
    var telegramChatId by remember { mutableStateOf("") }
    var isTestingTelegram by remember { mutableStateOf(false) }

    // Maintenance toolkit actions
    var isRefreshingPool by remember { mutableStateOf(false) }
    var isResurrecting by remember { mutableStateOf(false) }
    var isClearingBlacklist by remember { mutableStateOf(false) }
    var showClearBlacklistDialog by remember { mutableStateOf(false) }

    // System logs bottom sheet
    var showLogsSheet by remember { mutableStateOf(false) }
    var systemLogs by remember { mutableStateOf<List<SystemLogEntry>>(emptyList()) }
    var isLoadingLogs by remember { mutableStateOf(false) }
    val logsSheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    // Backup & Migration
    var showImportBackupDialog by remember { mutableStateOf(false) }
    var importBackupInputText by remember { mutableStateOf("") }

    fun copyToClipboard(label: String, text: String) {
        val clipboard = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        clipboard.setPrimaryClip(ClipData.newPlainText(label, text))
        Toast.makeText(context, strings.localized("已复制 $label 到剪贴板", "Copied $label to clipboard"), Toast.LENGTH_SHORT).show()
    }

    fun loadAllServerData() {
        if (activeServer == null) return
        scope.launch {
            isLoadingSettings = true
            isCheckingUpdate = true
            val setRes = NXGateApplication.instance.apiClient.fetchServerSettings(activeServer)
            isLoadingSettings = false
            if (setRes.isSuccess) {
                val s = setRes.getOrNull()
                if (s != null) {
                    serverSettings = s
                    ageEnabled = s.ageEncryptEnabled
                    agePublicKey = s.agePublicKey
                    subToken = s.subToken
                    subHost = s.subHost
                    nodeHotPoolSize = s.nodeHotPoolSize
                    nodeStoreMaxSize = s.nodeStoreMaxSize
                    nodeMinPerCountry = s.nodeMinPerCountry
                    nodeMajorCountryCap = s.nodeMajorCountryCap
                    telegramToken = s.telegramBotToken
                    telegramChatId = s.telegramChatID
                }
            }

            val detectRes = NXGateApplication.instance.apiClient.detectSubHost(activeServer, refresh = false)
            if (detectRes.isSuccess) {
                detectRes.getOrNull()?.let { d ->
                    detectedSubHost = d.detectedHost
                    effectiveSubHost = d.effectiveSubHost
                    subHostSource = d.subHostSource
                }
            }

            val updRes = NXGateApplication.instance.apiClient.checkServerUpdate(activeServer)
            isCheckingUpdate = false
            if (updRes.isSuccess) {
                updateInfo = updRes.getOrNull()
            }
        }
    }

    LaunchedEffect(activeServer?.id) {
        loadAllServerData()
    }

    // Polling for update status while update is in progress
    LaunchedEffect(isUpdating) {
        if (!isUpdating || activeServer == null) return@LaunchedEffect
        var consecutiveErrors = 0
        while (isActive && isUpdating) {
            delay(1500)
            val res = NXGateApplication.instance.apiClient.fetchServerUpdateStatus(activeServer)
            if (res.isSuccess) {
                consecutiveErrors = 0
                val status = res.getOrNull()
                updateStatus = status
                if (status != null && !status.inProgress) {
                    isUpdating = false
                    if (status.error.isNotEmpty()) {
                        Toast.makeText(context, strings.localized("更新失败: ${status.error}", "Update failed: ${status.error}"), Toast.LENGTH_LONG).show()
                    } else {
                        Toast.makeText(context, strings.localized("网关更新成功，已重启服务！", "Gateway updated and service restarted"), Toast.LENGTH_LONG).show()
                        loadAllServerData()
                    }
                }
            } else {
                consecutiveErrors++
                if (consecutiveErrors >= 40) { // 60s without server response
                    isUpdating = false
                    Toast.makeText(context, strings.localized("查询更新超时，请手动刷新网关状态", "Update status timed out. Refresh the gateway status manually."), Toast.LENGTH_LONG).show()
                }
            }
        }
    }

    Scaffold(
        modifier = modifier.fillMaxSize(),
        topBar = {
            TopAppBar(
                title = {
                    GlobalServerSwitcherTitle(
                        activeServer = activeServer,
                        allServers = allServers,
                        onSelectServer = onSelectServer,
                        onPreviousServer = onPreviousServer,
                        onNextServer = onNextServer
                    )
                },
                actions = {
                    IconButton(
                        onClick = { loadAllServerData() },
                        modifier = Modifier.size(48.dp)
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.Refresh,
                            contentDescription = strings.localized("刷新系统配置", "Refresh system settings"),
                            tint = MaterialTheme.colorScheme.onSurface,
                            modifier = Modifier.size(24.dp)
                        )
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = MaterialTheme.colorScheme.surface
                )
            )
        },
        containerColor = MaterialTheme.colorScheme.surface
    ) { innerPadding ->
        Box(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .padding(horizontal = 16.dp)
        ) {
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .widthIn(max = if (isTablet) 960.dp else 500.dp)
                    .align(Alignment.TopCenter)
                    .verticalScroll(scrollState),
                verticalArrangement = Arrangement.spacedBy(16.dp)
            ) {
                Spacer(Modifier.height(4.dp))

                if (activeServer == null) {
                    Surface(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(16.dp),
                        color = MaterialTheme.colorScheme.surfaceContainerLow
                    ) {
                        Text(
                            text = strings.localized("请先在首页或设置中添加并选择一台在线的网关服务器。", "Add and select an online gateway in Dashboard or Settings first."),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(16.dp)
                        )
                    }
                } else {
                    // ==========================================
                    // 1. 服务端版本与自愈更新 (Server Update Card)
                    // ==========================================
                    Card(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(20.dp),
                        colors = CardDefaults.cardColors(
                            containerColor = MaterialTheme.colorScheme.surfaceContainer
                        ),
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant)
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(20.dp),
                            verticalArrangement = Arrangement.spacedBy(12.dp)
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    Icon(
                                        imageVector = Icons.Rounded.SystemUpdate,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.primary,
                                        modifier = Modifier.size(22.dp)
                                    )
                                    Text(
                                        text = strings.versionAndUpdates,
                                        style = MaterialTheme.typography.titleMedium,
                                        fontWeight = FontWeight.Bold,
                                        color = MaterialTheme.colorScheme.onSurface
                                    )
                                }

                                Surface(
                                    shape = RoundedCornerShape(8.dp),
                                    color = MaterialTheme.colorScheme.primaryContainer
                                ) {
                                    Text(
                                        text = updateInfo?.currentVersion?.takeIf { it.isNotBlank() }?.let { "v${it.removePrefix("v")}" } ?: "--",
                                        style = MaterialTheme.typography.labelSmall,
                                        fontWeight = FontWeight.Bold,
                                        color = MaterialTheme.colorScheme.onPrimaryContainer,
                                        modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp)
                                    )
                                }
                            }

                            Text(
                                text = strings.localized("目标服务器: ${activeServer.name} (${activeServer.host}:${activeServer.port})", "Target: ${activeServer.name} (${activeServer.host}:${activeServer.port})"),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant
                            )

                            // Status Banner
                            if (isUpdating) {
                                Surface(
                                    shape = RoundedCornerShape(12.dp),
                                    color = MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.5f),
                                    modifier = Modifier.fillMaxWidth()
                                ) {
                                    Column(
                                        modifier = Modifier.padding(14.dp),
                                        verticalArrangement = Arrangement.spacedBy(8.dp)
                                    ) {
                                        Row(
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(8.dp)
                                        ) {
                                            CircularProgressIndicator(
                                                modifier = Modifier.size(16.dp),
                                                strokeWidth = 2.dp,
                                                color = MaterialTheme.colorScheme.primary
                                            )
                                            Text(
                                                text = strings.localized("正在执行服务端更新: ", "Updating server: ") + (updateStatus?.step ?: strings.localized("准备中...", "Preparing...")),
                                                style = MaterialTheme.typography.bodyMedium,
                                                fontWeight = FontWeight.SemiBold,
                                                color = MaterialTheme.colorScheme.onPrimaryContainer
                                            )
                                        }
                                        LinearProgressIndicator(
                                            modifier = Modifier.fillMaxWidth(),
                                            color = MaterialTheme.colorScheme.primary
                                        )
                                    }
                                }
                            } else if (updateInfo != null) {
                                if (updateInfo!!.hasUpdate) {
                                    Surface(
                                        shape = RoundedCornerShape(12.dp),
                                        color = MaterialTheme.colorScheme.tertiaryContainer.copy(alpha = 0.6f),
                                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.tertiary.copy(alpha = 0.4f)),
                                        modifier = Modifier.fillMaxWidth()
                                    ) {
                                        Column(
                                            modifier = Modifier.padding(14.dp),
                                            verticalArrangement = Arrangement.spacedBy(6.dp)
                                        ) {
                                            Row(
                                                verticalAlignment = Alignment.CenterVertically,
                                                horizontalArrangement = Arrangement.spacedBy(8.dp)
                                            ) {
                                                Icon(
                                                    imageVector = Icons.Rounded.Warning,
                                                    contentDescription = null,
                                                    tint = MaterialTheme.colorScheme.tertiary,
                                                    modifier = Modifier.size(18.dp)
                                                )
                                                Text(
                                                    text = "${strings.hasUpdateAvailable}: v${updateInfo!!.latestVersion}",
                                                    style = MaterialTheme.typography.titleSmall,
                                                    fontWeight = FontWeight.Bold,
                                                    color = MaterialTheme.colorScheme.onTertiaryContainer
                                                )
                                            }
                                            if (updateInfo!!.releaseName.isNotEmpty()) {
                                                Text(
                                                    text = updateInfo!!.releaseName,
                                                    style = MaterialTheme.typography.bodySmall,
                                                    color = MaterialTheme.colorScheme.onTertiaryContainer
                                                )
                                            }
                                            if (updateInfo!!.publishedAt.isNotEmpty()) {
                                                Text(
                                                    text = strings.localized("发布时间: ${updateInfo!!.publishedAt.take(10)}", "Published: ${updateInfo!!.publishedAt.take(10)}"),
                                                    style = MaterialTheme.typography.labelSmall,
                                                    color = MaterialTheme.colorScheme.onTertiaryContainer.copy(alpha = 0.8f)
                                                )
                                            }
                                        }
                                    }
                                } else {
                                    Surface(
                                        shape = RoundedCornerShape(12.dp),
                                        color = MaterialTheme.colorScheme.surfaceContainerHighest,
                                        modifier = Modifier.fillMaxWidth()
                                    ) {
                                        Row(
                                            modifier = Modifier.padding(12.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(8.dp)
                                        ) {
                                            Icon(
                                                imageVector = Icons.Rounded.CheckCircle,
                                                contentDescription = null,
                                                tint = MaterialTheme.colorScheme.primary,
                                                modifier = Modifier.size(18.dp)
                                            )
                                            Text(
                                                text = "${strings.currentLatest} (v${updateInfo!!.currentVersion})",
                                                style = MaterialTheme.typography.bodyMedium,
                                                color = MaterialTheme.colorScheme.onSurface
                                            )
                                        }
                                    }
                                }
                            }

                            // Actions
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(10.dp)
                            ) {
                                OutlinedButton(
                                    onClick = {
                                        scope.launch {
                                            isCheckingUpdate = true
                                            val res = NXGateApplication.instance.apiClient.checkServerUpdate(activeServer)
                                            isCheckingUpdate = false
                                            if (res.isSuccess) {
                                                updateInfo = res.getOrNull()
                                                Toast.makeText(context, strings.localized("版本检测完成", "Update check complete"), Toast.LENGTH_SHORT).show()
                                            } else {
                                                Toast.makeText(context, strings.localized("检查更新失败: ${res.exceptionOrNull()?.message}", "Update check failed: ${res.exceptionOrNull()?.message}"), Toast.LENGTH_SHORT).show()
                                            }
                                        }
                                    },
                                    enabled = !isCheckingUpdate && !isUpdating,
                                    shape = RoundedCornerShape(12.dp),
                                    modifier = Modifier.weight(1f)
                                ) {
                                    if (isCheckingUpdate) {
                                        CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
                                    } else {
                                        Icon(Icons.Rounded.Sync, contentDescription = null, modifier = Modifier.size(16.dp))
                                        Spacer(Modifier.width(6.dp))
                                        Text(strings.checkUpdate)
                                    }
                                }

                                if (updateInfo?.hasUpdate == true) {
                                    Button(
                                        onClick = { showUpdateConfirmDialog = true },
                                        enabled = !isUpdating,
                                        shape = RoundedCornerShape(12.dp),
                                        colors = ButtonDefaults.buttonColors(
                                            containerColor = MaterialTheme.colorScheme.primary
                                        ),
                                        modifier = Modifier.weight(1f)
                                    ) {
                                        Icon(Icons.Rounded.SystemUpdate, contentDescription = null, modifier = Modifier.size(16.dp))
                                        Spacer(Modifier.width(6.dp))
                                        Text(strings.updateServer)
                                    }
                                } else if (updateInfo?.releaseNotes?.isNotBlank() == true) {
                                    OutlinedButton(
                                        onClick = { showReleaseNotesDialog = true },
                                        shape = RoundedCornerShape(12.dp),
                                        modifier = Modifier.weight(1f)
                                    ) {
                                        Icon(Icons.AutoMirrored.Rounded.Article, contentDescription = null, modifier = Modifier.size(16.dp))
                                        Spacer(Modifier.width(6.dp))
                                        Text(strings.releaseNotes)
                                    }
                                }
                            }
                        }
                    }

                    // ==========================================
                    // 2. age 端到端前向安全加密 (Age Encryption Card)
                    // ==========================================
                    Card(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(20.dp),
                        colors = CardDefaults.cardColors(
                            containerColor = MaterialTheme.colorScheme.surfaceContainer
                        ),
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant)
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(20.dp),
                            verticalArrangement = Arrangement.spacedBy(14.dp)
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    Icon(
                                        imageVector = Icons.Rounded.Security,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.primary,
                                        modifier = Modifier.size(22.dp)
                                    )
                                    Text(
                                        text = strings.ageE2EEncryption,
                                        style = MaterialTheme.typography.titleMedium,
                                        fontWeight = FontWeight.Bold,
                                        color = MaterialTheme.colorScheme.onSurface
                                    )
                                }
                            }

                            Text(
                                text = strings.ageDesc,
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                lineHeight = MaterialTheme.typography.bodySmall.lineHeight * 1.35f
                            )

                            // Toggle Switch Row
                            Surface(
                                shape = RoundedCornerShape(14.dp),
                                color = MaterialTheme.colorScheme.surfaceContainerHigh,
                                modifier = Modifier.fillMaxWidth()
                            ) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(horizontal = 14.dp, vertical = 10.dp),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically
                                ) {
                                    Column(modifier = Modifier.weight(1f)) {
                                        Text(
                                            text = strings.enableAgeProtection,
                                            style = MaterialTheme.typography.bodyMedium,
                                            fontWeight = FontWeight.SemiBold,
                                            color = MaterialTheme.colorScheme.onSurface
                                        )
                                        Text(
                                            text = if (ageEnabled) (if (strings == AppStringsEn) "Enabled: Unauthorized access only receives ciphertext" else "已启用: 未授权访问仅能拉取密文") else (if (strings == AppStringsEn) "Disabled: Standard Base64/YAML delivered" else "已停用: 下发普通 Base64/YAML"),
                                            style = MaterialTheme.typography.bodySmall,
                                            color = if (ageEnabled) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant
                                        )
                                    }
                                    Switch(
                                        checked = ageEnabled,
                                        onCheckedChange = { ageEnabled = it }
                                    )
                                }
                            }

                            // Public Key Input
                            OutlinedTextField(
                                value = agePublicKey,
                                onValueChange = { agePublicKey = it.trim() },
                                label = { Text(strings.ageRecipientPublicKey) },
                                placeholder = { Text("age1...") },
                                singleLine = false,
                                maxLines = 3,
                                shape = RoundedCornerShape(12.dp),
                                textStyle = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                                modifier = Modifier.fillMaxWidth()
                            )

                            // Key Pair Generation & Derivation Buttons
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                OutlinedButton(
                                    onClick = {
                                        generatedAgeResult = null
                                        showAgeGenDialog = true
                                    },
                                    shape = RoundedCornerShape(12.dp),
                                    modifier = Modifier.weight(1f)
                                ) {
                                    Icon(Icons.Rounded.VpnKey, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(6.dp))
                                    Text(strings.generateNewKeyPair, fontSize = 12.sp)
                                }

                                OutlinedButton(
                                    onClick = {
                                        deriveSecretKeyInput = ""
                                        showAgeDeriveDialog = true
                                    },
                                    shape = RoundedCornerShape(12.dp),
                                    modifier = Modifier.weight(1f)
                                ) {
                                    Icon(Icons.Rounded.Key, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(6.dp))
                                    Text(strings.deriveFromSecretKey, fontSize = 12.sp)
                                }
                            }

                            // Save Age Settings Button
                            Button(
                                onClick = {
                                    if (serverSettings == null) return@Button
                                    scope.launch {
                                        isSavingSettings = true
                                        val updated = serverSettings!!.copy(
                                            ageEncryptEnabled = ageEnabled,
                                            agePublicKey = agePublicKey
                                        )
                                        val res = NXGateApplication.instance.apiClient.saveServerSettings(activeServer, updated)
                                        isSavingSettings = false
                                        if (res.isSuccess) {
                                            serverSettings = updated
                                            Toast.makeText(context, if (strings == AppStringsEn) "age encryption settings saved!" else "age 加密策略配置已持久化保存！", Toast.LENGTH_SHORT).show()
                                        } else {
                                            Toast.makeText(context, strings.localized("保存失败: ${res.exceptionOrNull()?.message}", "Save failed: ${res.exceptionOrNull()?.message}"), Toast.LENGTH_LONG).show()
                                        }
                                    }
                                },
                                enabled = !isSavingSettings,
                                shape = RoundedCornerShape(12.dp),
                                colors = ButtonDefaults.buttonColors(
                                    containerColor = MaterialTheme.colorScheme.primary
                                ),
                                modifier = Modifier.fillMaxWidth()
                            ) {
                                if (isSavingSettings) {
                                    CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
                                } else {
                                    Icon(Icons.Rounded.Lock, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(6.dp))
                                    Text(strings.saveAgePolicy)
                                }
                            }
                        }
                    }

                    // ==========================================
                    // 3. 免密拉取令牌管理 (SubToken Card)
                    // ==========================================
                    Card(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(20.dp),
                        colors = CardDefaults.cardColors(
                            containerColor = MaterialTheme.colorScheme.surfaceContainer
                        ),
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant)
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(20.dp),
                            verticalArrangement = Arrangement.spacedBy(12.dp)
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    Icon(
                                        imageVector = Icons.Rounded.Key,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.primary,
                                        modifier = Modifier.size(22.dp)
                                    )
                                    Text(
                                        text = strings.subTokenTitle,
                                        style = MaterialTheme.typography.titleMedium,
                                        fontWeight = FontWeight.Bold,
                                        color = MaterialTheme.colorScheme.onSurface
                                    )
                                }
                            }

                            Text(
                                text = strings.subTokenDesc,
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant
                            )

                            OutlinedTextField(
                                value = subToken,
                                onValueChange = { subToken = it.trim() },
                                label = { Text(strings.localized("SubToken 安全令牌", "Subscription access token")) },
                                trailingIcon = {
                                    IconButton(onClick = { copyToClipboard("SubToken", subToken) }) {
                                        Icon(Icons.Rounded.ContentCopy, contentDescription = strings.localized("复制", "Copy"), modifier = Modifier.size(18.dp))
                                    }
                                },
                                singleLine = true,
                                shape = RoundedCornerShape(12.dp),
                                textStyle = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace),
                                modifier = Modifier.fillMaxWidth()
                            )

                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(10.dp)
                            ) {
                                OutlinedButton(
                                    onClick = {
                                        val chars = "abcdefghijklmnopqrstuvwxyz0123456789"
                                        val rnd = SecureRandom()
                                        val sb = StringBuilder(16)
                                        for (i in 0 until 16) {
                                            sb.append(chars[rnd.nextInt(chars.length)])
                                        }
                                        subToken = sb.toString()
                                        Toast.makeText(context, strings.localized("已生成随机新 Token，请点击保存", "New random token generated. Save to apply it."), Toast.LENGTH_SHORT).show()
                                    },
                                    shape = RoundedCornerShape(12.dp),
                                    modifier = Modifier.weight(1f)
                                ) {
                                    Icon(Icons.Rounded.Refresh, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(6.dp))
                                    Text(strings.resetToken)
                                }

                                Button(
                                    onClick = {
                                        if (serverSettings == null) return@Button
                                        scope.launch {
                                            isSavingSettings = true
                                            val updated = serverSettings!!.copy(subToken = subToken)
                                            val res = NXGateApplication.instance.apiClient.saveServerSettings(activeServer, updated)
                                            isSavingSettings = false
                                            if (res.isSuccess) {
                                                serverSettings = updated
                                                Toast.makeText(context, if (strings == AppStringsEn) "SubToken saved!" else "SubToken 已更新并生效！", Toast.LENGTH_SHORT).show()
                                            } else {
                                                Toast.makeText(context, strings.localized("保存失败: ${res.exceptionOrNull()?.message}", "Save failed: ${res.exceptionOrNull()?.message}"), Toast.LENGTH_LONG).show()
                                            }
                                        }
                                    },
                                    shape = RoundedCornerShape(12.dp),
                                    modifier = Modifier.weight(1f)
                                ) {
                                    Text(strings.saveToken)
                                }
                            }
                        }
                    }

                    // ==========================================
                    // 3.5 订阅绑定域名 / IP (默认自动获取)
                    // ==========================================
                    Card(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(20.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.5f)),
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f))
                    ) {
                        Column(
                            modifier = Modifier.padding(16.dp),
                            verticalArrangement = Arrangement.spacedBy(12.dp)
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                Icon(
                                    imageVector = Icons.Rounded.Public,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.primary,
                                    modifier = Modifier.size(22.dp)
                                )
                                Text(
                                    text = strings.subHostTitle,
                                    style = MaterialTheme.typography.titleMedium,
                                    fontWeight = FontWeight.Bold,
                                    color = MaterialTheme.colorScheme.onSurface
                                )
                            }

                            Text(
                                text = strings.subHostDesc,
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant
                            )

                            OutlinedTextField(
                                value = subHost,
                                onValueChange = { subHost = it.trim() },
                                label = { Text(strings.subHostLabel) },
                                placeholder = { Text("vpn.example.com / 203.0.113.10") },
                                singleLine = true,
                                shape = RoundedCornerShape(12.dp),
                                textStyle = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace),
                                modifier = Modifier.fillMaxWidth()
                            )

                            if (effectiveSubHost.isNotBlank() || detectedSubHost.isNotBlank()) {
                                val isEn = strings == AppStringsEn
                                val srcLabel = when (subHostSource) {
                                    "custom" -> if (isEn) "Custom" else "自定义"
                                    "request" -> if (isEn) "Request Host" else "访问域名/公网IP"
                                    "config" -> "UI_HOST"
                                    "auto_interface" -> if (isEn) "Auto NIC IP" else "自动获取(网卡公网IP)"
                                    "auto_public" -> if (isEn) "Auto Public IP" else "自动获取(公网探测)"
                                    "fallback" -> if (isEn) "Fallback" else "回退地址"
                                    else -> if (isEn) "Auto" else "自动获取"
                                }
                                val summary = buildString {
                                    if (effectiveSubHost.isNotBlank()) {
                                        append(if (isEn) "Active: $effectiveSubHost ($srcLabel)" else "当前生效: $effectiveSubHost（$srcLabel）")
                                    }
                                    if (detectedSubHost.isNotBlank() && subHostSource == "custom" && detectedSubHost != effectiveSubHost) {
                                        if (isNotEmpty()) append(" · ")
                                        append(if (isEn) "Auto: $detectedSubHost" else "自动探测: $detectedSubHost")
                                    }
                                }
                                Text(
                                    text = summary,
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.primary
                                )
                            }

                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(10.dp)
                            ) {
                                OutlinedButton(
                                    enabled = !isDetectingSubHost && !isSavingSettings,
                                    onClick = {
                                        if (serverSettings == null) return@OutlinedButton
                                        scope.launch {
                                            isDetectingSubHost = true
                                            val updated = serverSettings!!.copy(subHost = "")
                                            val saveRes = NXGateApplication.instance.apiClient.saveServerSettings(activeServer, updated)
                                            if (saveRes.isSuccess) {
                                                serverSettings = updated
                                                subHost = ""
                                                val detectRes = NXGateApplication.instance.apiClient.detectSubHost(activeServer, refresh = true)
                                                detectRes.getOrNull()?.let { d ->
                                                    detectedSubHost = d.detectedHost
                                                    effectiveSubHost = d.effectiveSubHost
                                                    subHostSource = d.subHostSource
                                                }
                                                Toast.makeText(
                                                    context,
                                                    strings.localized("已恢复自动获取公网 IP", "Reverted to auto public IP detection"),
                                                    Toast.LENGTH_SHORT
                                                ).show()
                                            } else {
                                                Toast.makeText(context, strings.localized("保存失败: ${saveRes.exceptionOrNull()?.message}", "Save failed: ${saveRes.exceptionOrNull()?.message}"), Toast.LENGTH_LONG).show()
                                            }
                                            isDetectingSubHost = false
                                        }
                                    },
                                    shape = RoundedCornerShape(12.dp),
                                    modifier = Modifier.weight(1f)
                                ) {
                                    Icon(Icons.Rounded.Refresh, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(6.dp))
                                    Text(strings.subHostResetAuto)
                                }

                                Button(
                                    enabled = !isSavingSettings && !isDetectingSubHost,
                                    onClick = {
                                        if (serverSettings == null) return@Button
                                        scope.launch {
                                            isSavingSettings = true
                                            val updated = serverSettings!!.copy(subHost = subHost.trim())
                                            val res = NXGateApplication.instance.apiClient.saveServerSettings(activeServer, updated)
                                            isSavingSettings = false
                                            if (res.isSuccess) {
                                                serverSettings = updated
                                                val detectRes = NXGateApplication.instance.apiClient.detectSubHost(activeServer, refresh = false)
                                                detectRes.getOrNull()?.let { d ->
                                                    detectedSubHost = d.detectedHost
                                                    effectiveSubHost = d.effectiveSubHost
                                                    subHostSource = d.subHostSource
                                                }
                                                Toast.makeText(
                                                    context,
                                                    strings.localized("订阅绑定地址已保存并生效！", "Subscription bind host saved!"),
                                                    Toast.LENGTH_SHORT
                                                ).show()
                                            } else {
                                                Toast.makeText(context, strings.localized("保存失败: ${res.exceptionOrNull()?.message}", "Save failed: ${res.exceptionOrNull()?.message}"), Toast.LENGTH_LONG).show()
                                            }
                                        }
                                    },
                                    shape = RoundedCornerShape(12.dp),
                                    modifier = Modifier.weight(1f)
                                ) {
                                    Text(strings.subHostSave)
                                }
                            }
                        }
                    }

                    // ==========================================
                    // 4. Telegram 告警推送与联动 (Telegram Card)
                    // ==========================================
                    Card(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(20.dp),
                        colors = CardDefaults.cardColors(
                            containerColor = MaterialTheme.colorScheme.surfaceContainer
                        ),
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant)
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(20.dp),
                            verticalArrangement = Arrangement.spacedBy(12.dp)
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    Icon(
                                        imageVector = Icons.Rounded.Notifications,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.primary,
                                        modifier = Modifier.size(22.dp)
                                    )
                                    Text(
                                        text = strings.telegramAlertsTitle,
                                        style = MaterialTheme.typography.titleMedium,
                                        fontWeight = FontWeight.Bold,
                                        color = MaterialTheme.colorScheme.onSurface
                                    )
                                }
                            }

                            Text(
                                text = strings.telegramDesc,
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant
                            )

                            OutlinedTextField(
                                value = telegramToken,
                                onValueChange = { telegramToken = it.trim() },
                                label = { Text("Bot Token") },
                                placeholder = { Text("123456789:ABCdefGhIJKlmNoP...") },
                                singleLine = true,
                                shape = RoundedCornerShape(12.dp),
                                textStyle = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                                modifier = Modifier.fillMaxWidth()
                            )

                            OutlinedTextField(
                                value = telegramChatId,
                                onValueChange = { telegramChatId = it.trim() },
                                label = { Text("Chat ID") },
                                placeholder = { Text(strings.localized("例如 987654321", "e.g. 987654321")) },
                                singleLine = true,
                                shape = RoundedCornerShape(12.dp),
                                textStyle = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                                modifier = Modifier.fillMaxWidth()
                            )

                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(10.dp)
                            ) {
                                OutlinedButton(
                                    onClick = {
                                        scope.launch {
                                            isTestingTelegram = true
                                            val res = NXGateApplication.instance.apiClient.testTelegram(activeServer)
                                            isTestingTelegram = false
                                            if (res.isSuccess) {
                                                Toast.makeText(context, res.getOrNull() ?: strings.localized("测试消息发送成功", "Test notification sent"), Toast.LENGTH_SHORT).show()
                                            } else {
                                                Toast.makeText(context, strings.localized("测试失败: ${res.exceptionOrNull()?.message}", "Test failed: ${res.exceptionOrNull()?.message}"), Toast.LENGTH_LONG).show()
                                            }
                                        }
                                    },
                                    enabled = !isTestingTelegram,
                                    shape = RoundedCornerShape(12.dp),
                                    modifier = Modifier.weight(1f)
                                ) {
                                    if (isTestingTelegram) {
                                        CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
                                    } else {
                                        Icon(Icons.AutoMirrored.Rounded.Send, contentDescription = null, modifier = Modifier.size(16.dp))
                                        Spacer(Modifier.width(6.dp))
                                        Text(strings.testAlert)
                                    }
                                }

                                Button(
                                    onClick = {
                                        if (serverSettings == null) return@Button
                                        scope.launch {
                                            isSavingSettings = true
                                            val updated = serverSettings!!.copy(
                                                telegramBotToken = telegramToken,
                                                telegramChatID = telegramChatId
                                            )
                                            val res = NXGateApplication.instance.apiClient.saveServerSettings(activeServer, updated)
                                            isSavingSettings = false
                                            if (res.isSuccess) {
                                                serverSettings = updated
                                                Toast.makeText(context, if (strings == AppStringsEn) "Telegram config saved!" else "Telegram 配置已保存", Toast.LENGTH_SHORT).show()
                                            } else {
                                                Toast.makeText(context, strings.localized("保存失败: ${res.exceptionOrNull()?.message}", "Save failed: ${res.exceptionOrNull()?.message}"), Toast.LENGTH_LONG).show()
                                            }
                                        }
                                    },
                                    shape = RoundedCornerShape(12.dp),
                                    modifier = Modifier.weight(1f)
                                ) {
                                    Text(strings.saveTelegramConfig)
                                }
                            }
                        }
                    }

                    // ==========================================
                    // 4.5 节点池与地区均衡策略 (Node Pool & Balance)
                    // ==========================================
                    Card(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(20.dp),
                        colors = CardDefaults.cardColors(
                            containerColor = MaterialTheme.colorScheme.surfaceContainer
                        ),
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant)
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(20.dp),
                            verticalArrangement = Arrangement.spacedBy(12.dp)
                        ) {
                            val isEn = strings == AppStringsEn
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                Icon(
                                    imageVector = Icons.Rounded.Public,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.primary,
                                    modifier = Modifier.size(22.dp)
                                )
                                Text(
                                    text = if (isEn) "Node Pool & Regional Balance" else "节点池与地区均衡策略",
                                    style = MaterialTheme.typography.titleMedium,
                                    fontWeight = FontWeight.Bold,
                                    color = MaterialTheme.colorScheme.onSurface
                                )
                            }

                            Text(
                                text = if (isEn) {
                                    "Adjust active pool capacity, total stored cap, and JP/KR/US limits so smaller regions stay visible while controlling refresh probing cost."
                                } else {
                                    "自定义活跃池容量、历史总库上限及日/韩/美 (JP/KR/US) 单国上限，既可覆盖全量节点、保留冷门地区，也能按设备性能自主权衡探测开销。"
                                },
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant
                            )

                            val hotPresets = remember(isEn, nodeHotPoolSize) {
                                val base = mutableListOf(
                                    150 to (if (isEn) "150 — Lightweight" else "150 — 轻量省资源"),
                                    250 to (if (isEn) "250 — Balanced (Default)" else "250 — 标准均衡（默认）"),
                                    500 to (if (isEn) "500 — Extended Coverage" else "500 — 扩展覆盖"),
                                    1000 to (if (isEn) "1000 — Extra Large" else "1000 — 超大池"),
                                    -1 to (if (isEn) "Unlimited — All Stored" else "不限 — 全量纳入活跃池")
                                )
                                if (base.none { it.first == nodeHotPoolSize }) {
                                    base.add(nodeHotPoolSize to "$nodeHotPoolSize")
                                }
                                base
                            }
                            AppExposedDropdown(
                                label = if (isEn) "Active Pool Limit" else "活跃节点池上限",
                                options = hotPresets,
                                selectedOption = hotPresets.first { it.first == nodeHotPoolSize },
                                onOptionSelected = { nodeHotPoolSize = it.first },
                                optionLabel = { it.second },
                                leadingIcon = Icons.Rounded.Tune,
                                modifier = Modifier.fillMaxWidth()
                            )

                            val storePresets = remember(isEn, nodeStoreMaxSize) {
                                val base = mutableListOf(
                                    600 to (if (isEn) "600 — Standard (Default)" else "600 — 标准（默认）"),
                                    1200 to (if (isEn) "1200 — Extended History" else "1200 — 扩展历史库"),
                                    2500 to (if (isEn) "2500 — Large History" else "2500 — 海量历史库"),
                                    -1 to (if (isEn) "Unlimited — Keep All" else "不限 — 永久增量累积")
                                )
                                if (base.none { it.first == nodeStoreMaxSize }) {
                                    base.add(nodeStoreMaxSize to "$nodeStoreMaxSize")
                                }
                                base
                            }
                            AppExposedDropdown(
                                label = if (isEn) "Stored Node Retention Limit" else "本地总库保留上限",
                                options = storePresets,
                                selectedOption = storePresets.first { it.first == nodeStoreMaxSize },
                                onOptionSelected = { nodeStoreMaxSize = it.first },
                                optionLabel = { it.second },
                                leadingIcon = Icons.Rounded.Dns,
                                modifier = Modifier.fillMaxWidth()
                            )

                            val minCountryPresets = remember(isEn, nodeMinPerCountry) {
                                val base = mutableListOf(
                                    0 to (if (isEn) "Off (Score cutoff only)" else "关闭（纯粹按总分截断）"),
                                    2 to (if (isEn) "At least 2 per region" else "每个地区保底 2 个"),
                                    3 to (if (isEn) "At least 3 per region (Default)" else "每个地区保底 3 个（默认）"),
                                    5 to (if (isEn) "At least 5 per region" else "每个地区保底 5 个"),
                                    10 to (if (isEn) "At least 10 per region" else "每个地区保底 10 个")
                                )
                                if (base.none { it.first == nodeMinPerCountry }) {
                                    base.add(nodeMinPerCountry to "$nodeMinPerCountry")
                                }
                                base
                            }
                            AppExposedDropdown(
                                label = if (isEn) "Min Slots per Country" else "按国家/地区保底名额",
                                options = minCountryPresets,
                                selectedOption = minCountryPresets.first { it.first == nodeMinPerCountry },
                                onOptionSelected = { nodeMinPerCountry = it.first },
                                optionLabel = { it.second },
                                leadingIcon = Icons.Rounded.Public,
                                modifier = Modifier.fillMaxWidth()
                            )

                            val majorCapPresets = remember(isEn, nodeMajorCountryCap) {
                                val base = mutableListOf(
                                    0 to (if (isEn) "No cap" else "不限制"),
                                    15 to (if (isEn) "Up to 15 per JP/KR/US" else "日/韩/美单国最多 15 个"),
                                    30 to (if (isEn) "Up to 30 per JP/KR/US" else "日/韩/美单国最多 30 个"),
                                    40 to (if (isEn) "Up to 40 per JP/KR/US (Default)" else "日/韩/美单国最多 40 个（默认）"),
                                    60 to (if (isEn) "Up to 60 per JP/KR/US" else "日/韩/美单国最多 60 个"),
                                    100 to (if (isEn) "Up to 100 per JP/KR/US" else "日/韩/美单国最多 100 个")
                                )
                                if (base.none { it.first == nodeMajorCountryCap }) {
                                    base.add(nodeMajorCountryCap to "$nodeMajorCountryCap")
                                }
                                base
                            }
                            AppExposedDropdown(
                                label = if (isEn) "JP/KR/US Active Pool Cap" else "日/韩/美 (JP/KR/US) 单国上限",
                                options = majorCapPresets,
                                selectedOption = majorCapPresets.first { it.first == nodeMajorCountryCap },
                                onOptionSelected = { nodeMajorCountryCap = it.first },
                                optionLabel = { it.second },
                                leadingIcon = Icons.Rounded.Tune,
                                modifier = Modifier.fillMaxWidth()
                            )

                            Button(
                                onClick = {
                                    if (serverSettings == null) return@Button
                                    scope.launch {
                                        isSavingPoolPolicy = true
                                        val updated = serverSettings!!.copy(
                                            nodeHotPoolSize = nodeHotPoolSize,
                                            nodeStoreMaxSize = nodeStoreMaxSize,
                                            nodeMinPerCountry = nodeMinPerCountry,
                                            nodeMajorCountryCap = nodeMajorCountryCap
                                        )
                                        val res = NXGateApplication.instance.apiClient.saveServerSettings(activeServer, updated)
                                        isSavingPoolPolicy = false
                                        if (res.isSuccess) {
                                            serverSettings = updated
                                            Toast.makeText(
                                                context,
                                                if (isEn) "Node pool policy saved and applied!" else "节点池策略已保存并立即生效！",
                                                Toast.LENGTH_SHORT
                                            ).show()
                                        } else {
                                            Toast.makeText(
                                                context,
                                                strings.localized("保存失败: ${res.exceptionOrNull()?.message}", "Save failed: ${res.exceptionOrNull()?.message}"),
                                                Toast.LENGTH_LONG
                                            ).show()
                                        }
                                    }
                                },
                                enabled = !isSavingPoolPolicy && serverSettings != null,
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.fillMaxWidth()
                            ) {
                                Text(if (isEn) "Save Node Pool Policy" else "保存节点池策略")
                            }
                        }
                    }

                    // ==========================================
                    // 5. 运维与自愈工具箱 (Maintenance Toolkit Card)
                    // ==========================================
                    Card(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(20.dp),
                        colors = CardDefaults.cardColors(
                            containerColor = MaterialTheme.colorScheme.surfaceContainer
                        ),
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant)
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(20.dp),
                            verticalArrangement = Arrangement.spacedBy(14.dp)
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                Icon(
                                    imageVector = Icons.Rounded.Tune,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.primary,
                                    modifier = Modifier.size(22.dp)
                                )
                                Text(
                                    text = strings.maintenanceToolkit,
                                    style = MaterialTheme.typography.titleMedium,
                                    fontWeight = FontWeight.Bold,
                                    color = MaterialTheme.colorScheme.onSurface
                                )
                            }

                            ConnectedButtonGroup(
                                items = listOf(
                                    ConnectedButtonItem(
                                        text = if (isRefreshingPool) "..." else strings.refreshMirror,
                                        style = ConnectedButtonStyle.Tonal,
                                        icon = Icons.Rounded.Refresh,
                                        onClick = {
                                            scope.launch {
                                                isRefreshingPool = true
                                                val res = NXGateApplication.instance.apiClient.refreshPool(activeServer)
                                                isRefreshingPool = false
                                                if (res.isSuccess) {
                                                    Toast.makeText(context, if (strings == AppStringsEn) "Triggered mirror refresh task" else "已触发服务端全量镜像拉取任务！", Toast.LENGTH_SHORT).show()
                                                } else {
                                                    Toast.makeText(context, strings.localized("触发失败: ${res.exceptionOrNull()?.message}", "Request failed: ${res.exceptionOrNull()?.message}"), Toast.LENGTH_SHORT).show()
                                                }
                                            }
                                        }
                                    ),
                                    ConnectedButtonItem(
                                        text = if (isResurrecting) "..." else strings.shadowProbe,
                                        style = ConnectedButtonStyle.Tonal,
                                        icon = Icons.Rounded.Sync,
                                        onClick = {
                                            scope.launch {
                                                isResurrecting = true
                                                val res = NXGateApplication.instance.apiClient.resurrectBlacklist(activeServer)
                                                isResurrecting = false
                                                if (res.isSuccess) {
                                                    Toast.makeText(context, if (strings == AppStringsEn) "Triggered shadow probing for blocked nodes" else "已触发对屏蔽隔离节点的深度 OpenVPN/TLS 影子探活！", Toast.LENGTH_SHORT).show()
                                                } else {
                                                    Toast.makeText(context, strings.localized("探活失败: ${res.exceptionOrNull()?.message}", "Probe failed: ${res.exceptionOrNull()?.message}"), Toast.LENGTH_SHORT).show()
                                                }
                                            }
                                        }
                                    ),
                                    ConnectedButtonItem(
                                        text = strings.clearBlacklist,
                                        style = ConnectedButtonStyle.Outlined,
                                        icon = Icons.Rounded.DeleteSweep,
                                        onClick = { showClearBlacklistDialog = true }
                                    ),
                                    ConnectedButtonItem(
                                        text = strings.liveLogs,
                                        style = ConnectedButtonStyle.Filled,
                                        icon = Icons.AutoMirrored.Rounded.Article,
                                        onClick = {
                                            showLogsSheet = true
                                            scope.launch {
                                                isLoadingLogs = true
                                                val res = NXGateApplication.instance.apiClient.fetchLogs(activeServer)
                                                isLoadingLogs = false
                                                if (res.isSuccess) {
                                                    systemLogs = res.getOrNull() ?: emptyList()
                                                }
                                            }
                                        }
                                    )
                                ),
                                height = 44.dp
                            )
                        }
                    }

                    // 6. 配置灾备与跨机迁移 (Backup & Migration Card)
                    Card(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(24.dp),
                        colors = CardDefaults.cardColors(
                            containerColor = MaterialTheme.colorScheme.surfaceContainer
                        )
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(20.dp),
                            verticalArrangement = Arrangement.spacedBy(16.dp)
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(10.dp)
                                ) {
                                    Icon(
                                        imageVector = Icons.Rounded.Dns,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.primary,
                                        modifier = Modifier.size(24.dp)
                                    )
                                    Column {
                                        Text(
                                            text = strings.backupTitle,
                                            style = MaterialTheme.typography.titleMedium,
                                            fontWeight = FontWeight.Bold
                                        )
                                        Text(
                                            text = strings.backupSubtitle,
                                            style = MaterialTheme.typography.bodySmall,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant
                                        )
                                    }
                                }
                            }

                            ConnectedButtonGroup(
                                items = listOf(
                                    ConnectedButtonItem(
                                        text = strings.exportBackupBtn,
                                        style = ConnectedButtonStyle.Filled,
                                        icon = Icons.Rounded.CloudDownload,
                                        onClick = {
                                            if (activeServer != null) {
                                                scope.launch {
                                                    val res = NXGateApplication.instance.apiClient.exportServerBackup(activeServer)
                                                    if (res.isSuccess) {
                                                        val jsonStr = res.getOrNull() ?: "{}"
                                                        val clipboard = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                                                        clipboard.setPrimaryClip(ClipData.newPlainText("nxgate-backup.json", jsonStr))
                                                        val sendIntent = Intent().apply {
                                                            action = Intent.ACTION_SEND
                                                            putExtra(Intent.EXTRA_TEXT, jsonStr)
                                                            type = "application/json"
                                                        }
                                                        context.startActivity(Intent.createChooser(sendIntent, strings.backupTitle))
                                                        Toast.makeText(context, strings.exportBackupSuccess, Toast.LENGTH_LONG).show()
                                                    } else {
                                                        Toast.makeText(context, strings.localized("导出失败: ${res.exceptionOrNull()?.message}", "Export failed: ${res.exceptionOrNull()?.message}"), Toast.LENGTH_SHORT).show()
                                                    }
                                                }
                                            }
                                        }
                                    ),
                                    ConnectedButtonItem(
                                        text = strings.importBackupBtn,
                                        style = ConnectedButtonStyle.Tonal,
                                        icon = Icons.Rounded.Sync,
                                        onClick = {
                                            importBackupInputText = ""
                                            showImportBackupDialog = true
                                        }
                                    )
                                ),
                                height = 44.dp
                            )
                        }
                    }

                    Spacer(Modifier.height(80.dp))
                }
            }
        }
    }

    // ==========================================
    // Update Confirmation Dialog
    // ==========================================
    if (showUpdateConfirmDialog && activeServer != null && updateInfo != null) {
        AlertDialog(
            onDismissRequest = { showUpdateConfirmDialog = false },
            shape = RoundedCornerShape(24.dp),
            title = {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Icon(
                        imageVector = Icons.Rounded.SystemUpdate,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.size(24.dp)
                    )
                    val isEn = strings == AppStringsEn
                    Text(if (isEn) "Confirm Gateway Core Upgrade" else "确认升级网关核心", fontWeight = FontWeight.Bold)
                }
            },
            text = {
                val isEn = strings == AppStringsEn
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        text = if (isEn) "About to perform upgrade for [${activeServer.name}]:" else "即将为服务器 [${activeServer.name}] 执行极速热升级：",
                        style = MaterialTheme.typography.bodyMedium
                    )
                    Surface(
                        shape = RoundedCornerShape(10.dp),
                        color = MaterialTheme.colorScheme.surfaceContainerHighest,
                        modifier = Modifier.fillMaxWidth()
                    ) {
                        Column(modifier = Modifier.padding(10.dp)) {
                            Text(if (isEn) "Current Version: v${updateInfo!!.currentVersion}" else "当前版本: v${updateInfo!!.currentVersion}", style = MaterialTheme.typography.bodySmall)
                            Text(if (isEn) "Target Version: v${updateInfo!!.latestVersion}" else "目标版本: v${updateInfo!!.latestVersion}", style = MaterialTheme.typography.bodySmall, fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.primary)
                            Text(if (isEn) "Release: ${updateInfo!!.releaseName}" else "发布说明: ${updateInfo!!.releaseName}", style = MaterialTheme.typography.bodySmall)
                        }
                    }
                    Text(
                        text = if (isEn) "The server will download the latest release from GitHub, verify SHA-256 hash, back up the binary, and gracefully restart the systemd service." else "服务端将通过 GitHub Release 下载最新预编译包，比对可信 SHA-256 哈希清单，备份当前可执行程序，并通过 systemd 平滑重启网关服务。",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant
                    )
                }
            },
            confirmButton = {
                val isEn = strings == AppStringsEn
                Button(
                    onClick = {
                        showUpdateConfirmDialog = false
                        isUpdating = true
                        scope.launch {
                            val res = NXGateApplication.instance.apiClient.triggerServerUpdate(activeServer)
                            if (res.isSuccess) {
                                Toast.makeText(context, if (isEn) "Update started, deploying automatically..." else "更新任务已启动，正在执行自动部署...", Toast.LENGTH_SHORT).show()
                            } else {
                                isUpdating = false
                                Toast.makeText(context, "${if (isEn) "Trigger failed: " else "触发更新失败: "}${res.exceptionOrNull()?.message}", Toast.LENGTH_LONG).show()
                            }
                        }
                    }
                ) {
                    Text(if (isEn) "Upgrade Now" else "立即升级")
                }
            },
            dismissButton = {
                val isEn = strings == AppStringsEn
                TextButton(onClick = { showUpdateConfirmDialog = false }) {
                    Text(if (isEn) "Cancel" else "取消")
                }
            }
        )
    }

    // ==========================================
    // Release Notes Dialog
    // ==========================================
    if (showReleaseNotesDialog && updateInfo != null) {
        val isEn = strings == AppStringsEn
        AlertDialog(
            onDismissRequest = { showReleaseNotesDialog = false },
            shape = RoundedCornerShape(24.dp),
            title = {
                Text(if (isEn) "Release Notes: v${updateInfo!!.latestVersion.ifEmpty { updateInfo!!.currentVersion }}" else "版本说明: v${updateInfo!!.latestVersion.ifEmpty { updateInfo!!.currentVersion }}", fontWeight = FontWeight.Bold)
            },
            text = {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(300.dp)
                        .verticalScroll(rememberScrollState())
                ) {
                    Text(
                        text = updateInfo!!.releaseNotes.ifEmpty { if (isEn) "No release notes available" else "暂无详细发布日志" },
                        style = MaterialTheme.typography.bodySmall,
                        fontFamily = FontFamily.Monospace
                    )
                }
            },
            confirmButton = {
                TextButton(onClick = { showReleaseNotesDialog = false }) {
                    Text(if (isEn) "Close" else "关闭")
                }
            }
        )
    }

    // ==========================================
    // Import Backup Dialog
    // ==========================================
    if (showImportBackupDialog && activeServer != null) {
        AlertDialog(
            onDismissRequest = { showImportBackupDialog = false },
            shape = RoundedCornerShape(24.dp),
            title = {
                Text(strings.importBackupDialogTitle, fontWeight = FontWeight.Bold)
            },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(strings.importBackupDialogPrompt, style = MaterialTheme.typography.bodySmall)
                    OutlinedTextField(
                        value = importBackupInputText,
                        onValueChange = { importBackupInputText = it },
                        modifier = Modifier.fillMaxWidth().height(160.dp),
                        placeholder = { Text("{\n  \"version\": \"2.6.5\",\n  ...\n}") }
                    )
                }
            },
            confirmButton = {
                Button(
                    onClick = {
                        val text = importBackupInputText.trim()
                        if (text.isNotEmpty()) {
                            scope.launch {
                                val res = NXGateApplication.instance.apiClient.importServerBackup(activeServer, text)
                                if (res.isSuccess) {
                                    Toast.makeText(context, strings.importBackupSuccess, Toast.LENGTH_SHORT).show()
                                    showImportBackupDialog = false
                                    loadAllServerData()
                                } else {
                                    Toast.makeText(context, strings.localized("导入失败: ${res.exceptionOrNull()?.message}", "Import failed: ${res.exceptionOrNull()?.message}"), Toast.LENGTH_LONG).show()
                                }
                            }
                        }
                    }
                ) {
                    Text(strings.confirm)
                }
            },
            dismissButton = {
                TextButton(onClick = { showImportBackupDialog = false }) {
                    Text(strings.cancel)
                }
            }
        )
    }

    // ==========================================
    // Generate age Key Pair Modal Dialog
    // ==========================================
    if (showAgeGenDialog && activeServer != null) {
        val isEn = strings == AppStringsEn
        AlertDialog(
            onDismissRequest = { showAgeGenDialog = false },
            shape = RoundedCornerShape(24.dp),
            title = {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Icon(Icons.Rounded.VpnKey, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                    Text(if (isEn) "Generate New age Key Pair" else "生成全新 age 密钥对", fontWeight = FontWeight.Bold)
                }
            },
            text = {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(10.dp)
                ) {
                    Text(
                        text = if (isEn) "Select Key Algorithm Specification:" else "选择密钥算法规范：",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant
                    )

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        FilterChip(
                            selected = ageGenType == "x25519",
                            onClick = { ageGenType = "x25519" },
                            label = { Text(if (isEn) "X25519 (Standard)" else "X25519 (标准)") },
                            modifier = Modifier.weight(1f)
                        )
                        FilterChip(
                            selected = ageGenType == "mlkem768x25519",
                            onClick = { ageGenType = "mlkem768x25519" },
                            label = { Text(if (isEn) "MLKEM768 (PQ Hybrid)" else "MLKEM768 (抗量子)") },
                            modifier = Modifier.weight(1f)
                        )
                    }

                    if (generatedAgeResult == null) {
                        Button(
                            onClick = {
                                scope.launch {
                                    isGeneratingAge = true
                                    val res = NXGateApplication.instance.apiClient.generateAgeKey(activeServer, ageGenType)
                                    isGeneratingAge = false
                                    if (res.isSuccess) {
                                        generatedAgeResult = res.getOrNull()
                                    } else {
                                        Toast.makeText(context, "${if (isEn) "Generation failed: " else "生成失败: "}${res.exceptionOrNull()?.message}", Toast.LENGTH_LONG).show()
                                    }
                                }
                            },
                            enabled = !isGeneratingAge,
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier.fillMaxWidth()
                        ) {
                            if (isGeneratingAge) {
                                CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
                            } else {
                                Text(if (isEn) "Generate Random Pair" else "立即随机生成")
                            }
                        }
                    } else {
                        val res = generatedAgeResult!!
                        Surface(
                            shape = RoundedCornerShape(12.dp),
                            color = MaterialTheme.colorScheme.surfaceContainerHighest,
                            modifier = Modifier.fillMaxWidth()
                        ) {
                            Column(
                                modifier = Modifier.padding(12.dp),
                                verticalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                Text(if (isEn) "Recipient Public Key (Shareable):" else "Recipient 公钥:", style = MaterialTheme.typography.labelSmall, fontWeight = FontWeight.Bold)
                                Text(res.publicKey, style = MaterialTheme.typography.bodySmall, fontFamily = FontFamily.Monospace)
                                OutlinedButton(
                                    onClick = { copyToClipboard(if (isEn) "Public Key" else "公钥", res.publicKey) },
                                    modifier = Modifier.fillMaxWidth()
                                ) {
                                    Icon(Icons.Rounded.ContentCopy, contentDescription = null, modifier = Modifier.size(14.dp))
                                    Spacer(Modifier.width(6.dp))
                                    Text(if (isEn) "Copy Public Key" else "复制公钥")
                                }

                                HorizontalDivider(modifier = Modifier.padding(vertical = 4.dp))

                                Text(if (isEn) "Identity Secret Key (Keep Secret!):" else "Identity 私钥 (请妥善离线保存!):", style = MaterialTheme.typography.labelSmall, fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.error)
                                Text(res.secretKey, style = MaterialTheme.typography.bodySmall, fontFamily = FontFamily.Monospace)
                                OutlinedButton(
                                    onClick = { copyToClipboard(if (isEn) "Secret Key" else "私钥", res.secretKey) },
                                    modifier = Modifier.fillMaxWidth()
                                ) {
                                    Icon(Icons.Rounded.ContentCopy, contentDescription = null, modifier = Modifier.size(14.dp))
                                    Spacer(Modifier.width(6.dp))
                                    Text(if (isEn) "Copy Secret Key" else "复制私钥")
                                }
                            }
                        }

                        Button(
                            onClick = {
                                agePublicKey = res.publicKey
                                showAgeGenDialog = false
                                Toast.makeText(context, if (isEn) "Applied public key to settings. Tap Save!" else "已将新生成的公钥填入配置，记得点击「保存」！", Toast.LENGTH_SHORT).show()
                            },
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier.fillMaxWidth()
                        ) {
                            Text(if (isEn) "Apply as Gateway Recipient" else "应用为此网关公钥")
                        }
                    }
                }
            },
            confirmButton = {
                TextButton(onClick = { showAgeGenDialog = false }) {
                    Text(if (isEn) "Close" else "关闭")
                }
            }
        )
    }

    // ==========================================
    // Derive age Key Dialog
    // ==========================================
    if (showAgeDeriveDialog && activeServer != null) {
        val isEn = strings == AppStringsEn
        AlertDialog(
            onDismissRequest = { showAgeDeriveDialog = false },
            shape = RoundedCornerShape(24.dp),
            title = {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Icon(Icons.Rounded.Key, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                    Text(if (isEn) "Derive Public Key from Secret Key" else "从已有私钥推导公钥", fontWeight = FontWeight.Bold)
                }
            },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text(
                        text = if (isEn) "Enter your age Identity secret key (AGE-SECRET-KEY-1...)：" else "输入已有的 age Identity 私钥 (AGE-SECRET-KEY-1...)：",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant
                    )
                    OutlinedTextField(
                        value = deriveSecretKeyInput,
                        onValueChange = { deriveSecretKeyInput = it.trim() },
                        label = { Text("Secret Key") },
                        singleLine = false,
                        maxLines = 3,
                        textStyle = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.fillMaxWidth()
                    )
                }
            },
            confirmButton = {
                Button(
                    onClick = {
                        if (deriveSecretKeyInput.isBlank()) {
                            Toast.makeText(context, if (isEn) "Please enter secret key text" else "请输入私钥文本", Toast.LENGTH_SHORT).show()
                            return@Button
                        }
                        scope.launch {
                            isDerivingAge = true
                            val res = NXGateApplication.instance.apiClient.deriveAgeKey(activeServer, deriveSecretKeyInput)
                            isDerivingAge = false
                            if (res.isSuccess) {
                                val pub = res.getOrNull()?.publicKey ?: ""
                                if (pub.isNotEmpty()) {
                                    agePublicKey = pub
                                    showAgeDeriveDialog = false
                                    Toast.makeText(context, if (isEn) "Derived successfully, filled Recipient public key!" else "推导成功，已自动填入 Recipient 公钥！", Toast.LENGTH_SHORT).show()
                                }
                            } else {
                                Toast.makeText(context, "${if (isEn) "Derivation failed: " else "推导失败: "}${res.exceptionOrNull()?.message}", Toast.LENGTH_LONG).show()
                            }
                        }
                    },
                    enabled = !isDerivingAge
                ) {
                    if (isDerivingAge) {
                        CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
                    } else {
                        Text(if (isEn) "Derive & Fill" else "推导并填入")
                    }
                }
            },
            dismissButton = {
                TextButton(onClick = { showAgeDeriveDialog = false }) {
                    Text(if (isEn) "Cancel" else "取消")
                }
            }
        )
    }

    // ==========================================
    // Clear Blacklist Dialog
    // ==========================================
    if (showClearBlacklistDialog && activeServer != null) {
        val isEn = strings == AppStringsEn
        AlertDialog(
            onDismissRequest = { showClearBlacklistDialog = false },
            shape = RoundedCornerShape(24.dp),
            title = { Text(if (isEn) "Clear Entire Blacklist" else "清空全部屏蔽库", fontWeight = FontWeight.Bold) },
            text = {
                Text(if (isEn) "Are you sure you want to clear all blocked nodes and quarantine records? Cleared nodes will be re-evaluated in the next probe cycle." else "确定要清空该服务器上的全部硬屏蔽节点与隔离记录吗？清空后，所有被拉黑的节点将在下一周期恢复探测。")
            },
            confirmButton = {
                Button(
                    onClick = {
                        showClearBlacklistDialog = false
                        scope.launch {
                            isClearingBlacklist = true
                            val res = NXGateApplication.instance.apiClient.clearBlacklist(activeServer)
                            isClearingBlacklist = false
                            if (res.isSuccess) {
                                Toast.makeText(context, if (isEn) "Blacklist cleared successfully!" else "已成功清空服务端屏蔽库！", Toast.LENGTH_SHORT).show()
                            } else {
                                Toast.makeText(context, "${if (isEn) "Clear failed: " else "清空失败: "}${res.exceptionOrNull()?.message}", Toast.LENGTH_SHORT).show()
                            }
                        }
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error)
                ) {
                    Text(if (isEn) "Confirm Clear" else "确认清空")
                }
            },
            dismissButton = {
                TextButton(onClick = { showClearBlacklistDialog = false }) {
                    Text(if (isEn) "Cancel" else "取消")
                }
            }
        )
    }

    // ==========================================
    // System Logs Modal Bottom Sheet
    // ==========================================
    if (showLogsSheet) {
        val isEn = strings == AppStringsEn
        ModalBottomSheet(
            onDismissRequest = { showLogsSheet = false },
            sheetState = logsSheetState,
            containerColor = MaterialTheme.colorScheme.surface
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(500.dp)
                    .padding(horizontal = 20.dp, vertical = 10.dp)
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text(
                        text = if (isEn) "Server Live Logs" else "服务端实时运行日志",
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.Bold
                    )
                    IconButton(onClick = { showLogsSheet = false }) {
                        Icon(Icons.Rounded.Close, contentDescription = if (isEn) "Close" else "关闭")
                    }
                }

                HorizontalDivider(modifier = Modifier.padding(vertical = 8.dp))

                if (isLoadingLogs) {
                    Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator()
                    }
                } else if (systemLogs.isEmpty()) {
                    Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        Text(if (isEn) "No log records available" else "暂无日志记录", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                } else {
                    LazyColumn(
                        modifier = Modifier.fillMaxSize(),
                        verticalArrangement = Arrangement.spacedBy(6.dp)
                    ) {
                        items(systemLogs) { log ->
                            Surface(
                                shape = RoundedCornerShape(8.dp),
                                color = MaterialTheme.colorScheme.surfaceContainerHighest,
                                modifier = Modifier.fillMaxWidth()
                            ) {
                                Text(
                                    text = log.formatted,
                                    style = MaterialTheme.typography.bodySmall,
                                    fontFamily = FontFamily.Monospace,
                                    fontSize = 11.sp,
                                    color = MaterialTheme.colorScheme.onSurface,
                                    modifier = Modifier.padding(8.dp)
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}
