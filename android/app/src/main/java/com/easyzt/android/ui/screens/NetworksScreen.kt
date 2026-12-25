package com.easyzt.android.ui.screens

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.ContentCopy
import androidx.compose.material.icons.filled.Sync
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.easyzt.android.core.JoinedNetworkEntry
import com.easyzt.android.core.VpnUiSnapshot
import com.easyzt.android.core.isValidNetworkId
import com.easyzt.android.ui.theme.DangerRed
import com.easyzt.android.ui.theme.SuccessGreen
import com.easyzt.android.ui.theme.WarningAmber

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NetworksScreen(
    snapshot: VpnUiSnapshot,
    onToggleVpn: (Boolean) -> Unit,
    onJoinNetwork: (String) -> Unit,
    onToggleNetwork: (String, Boolean) -> Unit,
    onLeaveNetwork: (String) -> Unit,
    onSyncNow: () -> Unit
) {
    val clipboard = LocalClipboardManager.current
    var showJoinDialog by remember { mutableStateOf(false) }
    var selectedNetwork by remember { mutableStateOf<JoinedNetworkEntry?>(null) }

    Scaffold(
        floatingActionButton = {
            ExtendedFloatingActionButton(
                onClick = { showJoinDialog = true },
                icon = { Icon(Icons.Default.Add, contentDescription = null) },
                text = { Text("加入网络") }
            )
        }
    ) { padding ->
        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .padding(horizontal = 16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
            contentPadding = PaddingValues(top = 14.dp, bottom = 88.dp)
        ) {
            item {
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(16.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text("EasyZT VPN", fontSize = 18.sp, fontWeight = FontWeight.Bold)
                            Spacer(modifier = Modifier.height(4.dp))
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                modifier = Modifier.clickable {
                                    clipboard.setText(AnnotatedString(snapshot.nodeId))
                                }
                            ) {
                                Text(
                                    text = "Node ID: ${snapshot.nodeId.ifBlank { "—" }}",
                                    fontFamily = FontFamily.Monospace,
                                    fontSize = 12.sp,
                                    color = MaterialTheme.colorScheme.secondary
                                )
                                Spacer(modifier = Modifier.width(6.dp))
                                Icon(
                                    Icons.Default.ContentCopy,
                                    contentDescription = "复制",
                                    modifier = Modifier.size(14.dp),
                                    tint = MaterialTheme.colorScheme.onSurfaceVariant
                                )
                            }
                            Text(
                                text = if (snapshot.controllerOnline) {
                                    "控制器在线 · ${snapshot.lastSyncAt ?: "刚刚"}"
                                } else {
                                    "控制器未连接"
                                },
                                fontSize = 11.sp,
                                color = if (snapshot.controllerOnline) SuccessGreen else MaterialTheme.colorScheme.onSurfaceVariant
                            )
                        }
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            IconButton(onClick = onSyncNow) {
                                Icon(Icons.Default.Sync, contentDescription = "同步")
                            }
                            Switch(
                                checked = snapshot.vpnRunning,
                                onCheckedChange = onToggleVpn
                            )
                        }
                    }
                }
            }

            if (snapshot.lastError != null) {
                item {
                    Surface(
                        color = DangerRed.copy(alpha = 0.16f),
                        shape = MaterialTheme.shapes.small,
                        modifier = Modifier.fillMaxWidth()
                    ) {
                        Text(
                            text = "同步错误: ${snapshot.lastError}",
                            color = DangerRed,
                            fontSize = 12.sp,
                            modifier = Modifier.padding(12.dp)
                        )
                    }
                }
            }

            if (snapshot.networks.isEmpty()) {
                item {
                    Card(
                        modifier = Modifier.fillMaxWidth(),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(28.dp),
                            horizontalAlignment = Alignment.CenterHorizontally
                        ) {
                            Text("尚未加入任何网络", fontWeight = FontWeight.SemiBold)
                            Spacer(modifier = Modifier.height(6.dp))
                            Text(
                                "点击右下角“加入网络”，输入 16 位十六进制 Network ID。",
                                fontSize = 12.sp,
                                color = MaterialTheme.colorScheme.onSurfaceVariant
                            )
                        }
                    }
                }
            } else {
                items(snapshot.networks, key = { it.networkId }) { net ->
                    NetworkCard(
                        net = net,
                        onClick = { selectedNetwork = net },
                        onToggle = { onToggleNetwork(net.networkId, it) }
                    )
                }
            }
        }
    }

    if (showJoinDialog) {
        var input by remember { mutableStateOf("") }
        var err by remember { mutableStateOf<String?>(null) }
        AlertDialog(
            onDismissRequest = { showJoinDialog = false },
            title = { Text("加入 EasyZT 网络") },
            text = {
                Column {
                    OutlinedTextField(
                        value = input,
                        onValueChange = {
                            input = it.trim().take(16)
                            err = null
                        },
                        label = { Text("16 位十六进制 Network ID") },
                        singleLine = true,
                        isError = err != null
                    )
                    if (err != null) {
                        Spacer(modifier = Modifier.height(4.dp))
                        Text(err!!, color = DangerRed, fontSize = 11.sp)
                    }
                }
            },
            confirmButton = {
                Button(onClick = {
                    if (!isValidNetworkId(input)) {
                        err = "请输入有效的 16 位十六进制 Network ID"
                        return@Button
                    }
                    onJoinNetwork(input.lowercase())
                    showJoinDialog = false
                }) { Text("加入") }
            },
            dismissButton = {
                TextButton(onClick = { showJoinDialog = false }) { Text("取消") }
            }
        )
    }

    selectedNetwork?.let { net ->
        ModalBottomSheet(onDismissRequest = { selectedNetwork = null }) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 20.dp)
                    .padding(bottom = 28.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Text(net.name.ifBlank { net.networkId }, fontSize = 18.sp, fontWeight = FontWeight.Bold)
                Text("Network ID: ${net.networkId}", fontFamily = FontFamily.Monospace, fontSize = 12.sp)
                Text("状态: ${statusLabel(net.status)} (rev ${net.revision})", fontSize = 13.sp)
                Text("Managed IPv4: ${net.assignedIp.ifBlank { "未分配" }}", fontFamily = FontFamily.Monospace)
                Text("CIDR: ${net.cidr.ifBlank { "—" }}", fontFamily = FontFamily.Monospace)
                if (net.relays.isNotEmpty()) {
                    Text("中继节点: ${net.relays.joinToString()}", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                if (net.routes.isNotEmpty()) {
                    Text("托管路由: ${net.routes.joinToString { it.target }}", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                if (net.easyTierToml.isNotBlank()) {
                    Text("EasyTier 配置 (已加密下发):", fontSize = 12.sp, fontWeight = FontWeight.Medium)
                    Surface(color = MaterialTheme.colorScheme.background, shape = MaterialTheme.shapes.small) {
                        Text(
                            text = net.easyTierToml.take(600),
                            fontFamily = FontFamily.Monospace,
                            fontSize = 10.sp,
                            modifier = Modifier.padding(10.dp)
                        )
                    }
                }
                Spacer(modifier = Modifier.height(6.dp))
                Button(
                    onClick = {
                        onLeaveNetwork(net.networkId)
                        selectedNetwork = null
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = DangerRed),
                    modifier = Modifier.fillMaxWidth()
                ) {
                    Text("退出网络")
                }
            }
        }
    }
}

@Composable
private fun NetworkCard(
    net: JoinedNetworkEntry,
    onClick: () -> Unit,
    onToggle: (Boolean) -> Unit
) {
    val (badgeColor, label) = when (net.status) {
        "authorized" -> SuccessGreen to "已授权"
        "pending_auth" -> WarningAmber to "待授权"
        "revoked" -> DangerRed to "已吊销"
        "not_found" -> DangerRed to "不存在"
        else -> MaterialTheme.colorScheme.onSurfaceVariant to "待同步"
    }
    Card(
        modifier = Modifier
            .fillMaxWidth()
            .clickable { onClick() },
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(14.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(net.name.ifBlank { "未命名网络" }, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                    Surface(color = badgeColor.copy(alpha = 0.16f), shape = MaterialTheme.shapes.small) {
                        Text(
                            label,
                            color = badgeColor,
                            fontSize = 11.sp,
                            modifier = Modifier.padding(horizontal = 7.dp, vertical = 2.dp)
                        )
                    }
                }
                Spacer(modifier = Modifier.height(4.dp))
                Text(net.networkId, fontFamily = FontFamily.Monospace, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Spacer(modifier = Modifier.height(2.dp))
                Text(
                    "IP: ${net.assignedIp.ifBlank { "等待分配" }} · rev ${net.revision}",
                    fontFamily = FontFamily.Monospace,
                    fontSize = 12.sp
                )
            }
            Switch(checked = net.enabled, onCheckedChange = onToggle)
        }
    }
}

private fun statusLabel(st: String): String = when (st) {
    "authorized" -> "已授权"
    "pending_auth" -> "等待管理员授权"
    "revoked" -> "已被吊销"
    "not_found" -> "网络不存在"
    else -> st
}
